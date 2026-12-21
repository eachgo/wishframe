package bridge

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// HeaderToken 是每个请求都必须携带的认证头。
	HeaderToken = "X-Wishframe-Token"
	// PathRPC 是唯一的 RPC 端点。
	PathRPC = "/rpc"
	// maxRequestBytes 限制单次请求体积，避免同机进程把 GUI 的堆吃光。
	maxRequestBytes = 8 << 20
	// maxResponseBytes 是客户端读响应的上限。它比请求上限大得多：一次
	// `page.snapshot format=png` 的 base64 就有 24 MP × 4 字节 × 4/3 的量级，
	// 8 MiB 会把合法响应截断。
	maxResponseBytes = 32 << 20
	// shutdownGrace 是 Close 等待在飞请求收尾的上限。
	shutdownGrace = 3 * time.Second
)

// Server 是本地回环上的 JSON-RPC 服务。
//
// 它只监听 127.0.0.1 的随机端口，启动时生成随机 token 并写入发现文件；
// 每个请求都要带 HeaderToken，否则直接 401。Close 会优雅停服并删除发现文件，
// 保证 GUI 退出后不会留下指向死端口的残骸。
type Server struct {
	backend Backend
	handler *Handler
	http    *http.Server
	ln      net.Listener

	// discMu 保护 disc / discPath：RelocateDiscovery 会在运行期间改它们，
	// 而 Discovery()、authorized() 与 Close() 可能来自其它协程。
	discMu   sync.RWMutex
	disc     Discovery
	discPath string

	activityMu sync.RWMutex
	onActivity func(time.Time)
	requests   atomic.Int64

	closeOnce sync.Once
	closed    atomic.Bool
}

// Start 在 127.0.0.1 的随机端口上启动 Bridge，并把发现文件写进 dir。
// dir 为空时落在进程当前工作目录。
func Start(b Backend, dir string) (*Server, error) {
	if b == nil {
		return nil, errors.New("bridge: nil backend")
	}
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("bridge: listen: %w", err)
	}

	s := &Server{
		backend: b,
		handler: NewHandler(b),
		ln:      ln,
		disc: Discovery{
			PID:       pid(),
			Addr:      ln.Addr().String(),
			Token:     token,
			FilePath:  b.FilePath(),
			StartedAt: time.Now().UTC(),
			Version:   version,
		},
	}
	s.discPath, err = WriteDiscovery(dir, s.disc)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc(PathRPC, s.serveRPC)
	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// 监听被意外关闭：把可观测状态留给探活（发现文件已被 Close 清理）。
			s.closed.Store(true)
		}
	}()
	return s, nil
}

// Addr 返回监听地址（127.0.0.1:port）。
func (s *Server) Addr() string { return s.disc.Addr }

// Discovery 返回启动时写下的发现信息（含 token）。
func (s *Server) Discovery() Discovery {
	s.discMu.RLock()
	defer s.discMu.RUnlock()
	return s.disc
}

// DiscoveryPath 返回发现文件路径。
func (s *Server) DiscoveryPath() string {
	s.discMu.RLock()
	defer s.discMu.RUnlock()
	return s.discPath
}

// RelocateDiscovery 把发现文件搬到 dir，并把当前文件路径记为 filePath。
//
// "另存为"换了目录时使用：新目录写入 {addr, token, file_path} 之后，只有
// 旧文件的 token 与本进程一致才删除（不会误删别的实例写下的文件），最后把
// s.discPath 指向新文件——因此进程退出时的 Close 清理的是迁移后的那一份，
// 不会在旧目录留下残骸，也不会让新目录的发现文件变成孤儿。
func (s *Server) RelocateDiscovery(dir, filePath string) error {
	if filePath == "" {
		return errors.New("bridge: relocate requires a file path")
	}

	s.discMu.Lock()
	if s.closed.Load() {
		s.discMu.Unlock()
		return errors.New("bridge: server is closed")
	}
	next := s.disc
	next.FilePath = filePath
	oldPath := s.discPath
	s.discMu.Unlock()

	path, err := WriteDiscovery(dir, next)
	if err != nil {
		return err
	}

	s.discMu.Lock()
	s.disc = next
	s.discPath = path
	s.discMu.Unlock()

	if path == oldPath {
		return nil
	}
	// 只清理自己写的那一份。
	if old, err := ReadDiscovery(oldPath); err == nil && old.Token == next.Token {
		_ = RemoveDiscovery(oldPath)
	}
	return nil
}

// Handler 返回底层分发器，CLI 无头模式可复用同一份方法实现。
func (s *Server) Handler() *Handler { return s.handler }

// Requests 返回已处理的请求数（含鉴权失败的请求）。
func (s *Server) Requests() int64 { return s.requests.Load() }

// OnActivity 注册活动回调：每个请求处理前带着时间戳调用一次，
// GUI 用它把"agent: offline"升级成实时在线状态。
func (s *Server) OnActivity(fn func(time.Time)) {
	s.activityMu.Lock()
	s.onActivity = fn
	s.activityMu.Unlock()
}

// Close 优雅停服：停止接收新连接、等待在飞请求收尾、删除发现文件。
// 重复调用是安全的。
func (s *Server) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if s.http != nil {
			err = s.http.Shutdown(ctx)
		}
		if s.ln != nil {
			_ = s.ln.Close()
		}
		s.discMu.RLock()
		path := s.discPath
		token := s.disc.Token
		s.discMu.RUnlock()
		// 只删属于本实例的发现文件：两个窗口共用一个目录时，后启动的那个
		// 会覆盖 .wf-bridge.json；先退出的窗口若无条件删除，就把活着的那份
		// 发现文件删掉了（与 RelocateDiscovery 的归属校验保持一致）。
		if path != "" {
			if cur, readErr := ReadDiscovery(path); readErr == nil && cur.Token == token {
				if rmErr := RemoveDiscovery(path); rmErr != nil && err == nil {
					err = rmErr
				}
			}
		}
	})
	return err
}

// Closed 报告服务是否已停止。
func (s *Server) Closed() bool { return s.closed.Load() }

func (s *Server) noteActivity() {
	s.requests.Add(1)
	now := time.Now()
	s.activityMu.RLock()
	fn := s.onActivity
	s.activityMu.RUnlock()
	if fn != nil {
		fn(now)
	}
}

// serveRPC 是 /rpc 的 HTTP 入口。
func (s *Server) serveRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "bridge: use POST "+PathRPC, http.StatusMethodNotAllowed)
		return
	}
	// 防 DNS 重绑定：浏览器把某个域名解析到 127.0.0.1 后，页面就能用
	// fetch 打到本机端口（同源策略只在 host 不同时生效，而攻击者的域名
	// 就是"自己的源"）。两道闸：Host 必须是我们的回环地址，且请求不得
	// 携带 Origin（本工具没有浏览器前端，任何 Origin 都是可疑的）。
	if reason := s.sameOrigin(r); reason != "" {
		s.requests.Add(1)
		http.Error(w, "bridge: "+reason, http.StatusForbidden)
		return
	}
	if !s.authorized(r) {
		s.requests.Add(1)
		writeJSON(w, http.StatusUnauthorized, Response{
			JSONRPC: JSONRPCVersion,
			Error: newError(CodeUnauthorized, nil,
				"missing or wrong %s header", HeaderToken),
		})
		return
	}

	body := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	defer func() { _ = r.Body.Close() }()

	var req Request
	dec := json.NewDecoder(body)
	if err := dec.Decode(&req); err != nil {
		if !errors.Is(err, io.EOF) {
			s.noteActivity()
			writeJSON(w, http.StatusOK, Response{
				JSONRPC: JSONRPCVersion,
				Error:   newError(CodeParseError, &ErrorData{Reason: err.Error()}, "parse error"),
			})
			return
		}
	}

	s.noteActivity()
	writeJSON(w, http.StatusOK, s.handler.Handle(req))
}

// sameOrigin 校验请求来自本机客户端，返回空串表示放行。
//
// 判据刻意写死而不是"配置"：
//   - Host 必须等于监听地址（127.0.0.1:<port>）：重绑定攻击的请求会带
//     攻击者域名做 Host；
//   - Origin 必须为空：命令行 / MCP 客户端（curl、wf、node）从不发 Origin，
//     而浏览器发的任何请求都带。
func (s *Server) sameOrigin(r *http.Request) string {
	want := s.Discovery().Addr
	if want != "" && !strings.EqualFold(r.Host, want) {
		return "host " + r.Host + " is not the loopback listener " + want
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		return "requests with an Origin header are refused (this bridge serves local clients only)"
	}
	return ""
}

func (s *Server) authorized(r *http.Request) bool {
	got := r.Header.Get(HeaderToken)
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.Discovery().Token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
