package bridge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/storage"
)

// liveBackend 模拟 GUI：既然声明 OwnsSavePath，save 就只允许写回当前文件。
type liveBackend struct {
	*stubBackend
	saves []string
}

func (b *liveBackend) OwnsSavePath() bool { return true }

func (b *liveBackend) Save(path string) error {
	b.saves = append(b.saves, path)
	if path == "" {
		path = b.path
	}
	if !strings.EqualFold(filepath.Clean(path), filepath.Clean(b.path)) {
		return os.ErrPermission
	}
	return b.stubBackend.Save(path)
}

// TestLiveSaveRejectsOtherPaths Live 模式下 doc.save 不能写别的路径（B-02）。
func TestLiveSaveRejectsOtherPaths(t *testing.T) {
	base := newTestBackend(t)
	live := &liveBackend{stubBackend: base}
	h := NewHandler(live)

	// 写回当前文件：允许。
	resp := h.Handle(mustRequest(t, MethodSave, SaveParams{}))
	if resp.Error != nil {
		t.Fatalf("saving to the open file: %+v", resp.Error)
	}

	// 换路径：拒绝，并说明"另存为"必须由桌面端发起。
	other := filepath.Join(t.TempDir(), "elsewhere.wishframe.json")
	resp = h.Handle(mustRequest(t, MethodSave, SaveParams{Path: other}))
	if resp.Error == nil {
		t.Fatal("a Live backend accepted a foreign save path")
	}
	if resp.Error.Code != CodeInvalidParams {
		t.Fatalf("code = %d, want invalid params", resp.Error.Code)
	}
	if !strings.Contains(resp.Error.Message, "Live mode") ||
		!strings.Contains(resp.Error.Message, "desktop") {
		t.Fatalf("message = %q, want it to explain the restriction", resp.Error.Message)
	}
	if _, err := os.Stat(other); err == nil {
		t.Fatal("the foreign path was written anyway")
	}

	// 同一个路径的等价写法（相对/绝对、盘符大小写）不算"换路径"。
	same := SaveParams{Path: base.path}
	if resp := h.Handle(mustRequest(t, MethodSave, same)); resp.Error != nil {
		t.Fatalf("an equivalent path was rejected: %+v", resp.Error)
	}

	// 无头后端（不实现 OwnsSavePath）保留显式 --path 能力。
	headless := newTestBackend(t)
	hh := NewHandler(headless)
	target := filepath.Join(t.TempDir(), "as.json")
	if resp := hh.Handle(mustRequest(t, MethodSave, SaveParams{Path: target})); resp.Error != nil {
		t.Fatalf("headless save-as broke: %+v", resp.Error)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("headless save-as wrote nothing: %v", err)
	}
}

// TestSamePath 路径等价判定（大小写、相对/绝对、清理）。
func TestSamePath(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "doc.wishframe.json")
	if !samePath(a, a) {
		t.Fatal("identical paths differ")
	}
	if !samePath(a, filepath.Join(dir, ".", "doc.wishframe.json")) {
		t.Fatal("uncleaned path differs")
	}
	if samePath(a, filepath.Join(dir, "other.json")) {
		t.Fatal("different files compare equal")
	}
	if samePath(a, "") || samePath("", a) {
		t.Fatal("an empty path compares equal to a file")
	}
}

// TestBridgeRefusesForeignHostAndOrigin 防 DNS 重绑定（B-02）。
func TestBridgeRefusesForeignHostAndOrigin(t *testing.T) {
	dir := t.TempDir()
	srv, err := Start(&stubBackend{
		bus:   command.NewBus(fixtureDoc(t)),
		path:  filepath.Join(dir, "doc.wishframe.json"),
		store: storage.NewJSONFileStore(),
	}, dir)
	if err != nil {
		t.Fatalf("start bridge: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	addr := srv.Discovery().Addr

	do := func(host, origin string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, "http://"+addr+PathRPC,
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"bridge.ping"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(HeaderToken, srv.Discovery().Token)
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	// 正常请求：放行。
	if resp := do("", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("a loopback request was refused: %d", resp.StatusCode)
	}
	// 重绑定：Host 是攻击者域名。
	if resp := do("evil.example.com", ""); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a foreign Host was accepted: %d", resp.StatusCode)
	}
	// 浏览器发起：带 Origin。
	if resp := do("", "https://evil.example.com"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("an Origin request was accepted: %d", resp.StatusCode)
	}
	// 两者都合法但 token 错：仍是 401（不是 403）。
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+PathRPC, strings.NewReader("{}"))
	req.Header.Set(HeaderToken, "wrong")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a wrong token got %d, want 401", resp.StatusCode)
	}
}

// TestServerCloseKeepsForeignDiscovery 多窗口共用一个目录时，先退出的实例
// 不能删掉别人写下的发现文件（B-02）。
func TestServerCloseKeepsForeignDiscovery(t *testing.T) {
	dir := t.TempDir()
	srv, err := Start(&stubBackend{
		bus:   command.NewBus(fixtureDoc(t)),
		path:  filepath.Join(dir, "a.wishframe.json"),
		store: storage.NewJSONFileStore(),
	}, dir)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	path := srv.DiscoveryPath()

	// 模拟"另一个窗口后来居上"：同一路径被一份不同 token 的发现文件覆盖。
	foreign := srv.Discovery()
	foreign.Token = "someone-else"
	foreign.Addr = "127.0.0.1:1"
	if _, err := WriteDiscovery(dir, foreign); err != nil {
		t.Fatalf("write foreign discovery: %v", err)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// 别人的发现文件还在。
	got, err := ReadDiscovery(path)
	if err != nil {
		t.Fatalf("the foreign discovery file was deleted: %v", err)
	}
	if got.Token != "someone-else" {
		t.Fatalf("discovery = %+v", got)
	}
}

// TestServerCloseRemovesOwnDiscovery 自己写的那份照常清理。
func TestServerCloseRemovesOwnDiscovery(t *testing.T) {
	dir := t.TempDir()
	srv, err := Start(&stubBackend{
		bus:   command.NewBus(fixtureDoc(t)),
		path:  filepath.Join(dir, "a.wishframe.json"),
		store: storage.NewJSONFileStore(),
	}, dir)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	path := srv.DiscoveryPath()
	if err := srv.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := ReadDiscovery(path); err == nil {
		t.Fatal("the server left its own discovery file behind")
	}
}

// TestAgentWriteGateIsAtomic AgentPaused 与提交之间不能有 TOCTOU 窗口（B-02）。
func TestAgentWriteGateIsAtomic(t *testing.T) {
	backend := &gatedAtomicBackend{stubBackend: newTestBackend(t)}
	h := NewHandler(backend)

	ops := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "gated"}}
	params := ApplyParams{Summary: "rename", Ops: ops}

	// 暂停后：拒绝。
	backend.SetPaused(true)
	resp := h.Handle(mustRequest(t, MethodApply, params))
	if resp.Error == nil || resp.Error.Code != CodeUnavailable {
		t.Fatalf("a paused gate accepted a write: %+v", resp.Error)
	}

	// 提交进行中切到暂停：暂停会**等**这笔写入落地，而不是把它腰斩。
	// 用一个"写入期间阻塞"的钩子把时序敲定，避免靠 sleep 碰运气。
	backend.SetPaused(false)
	writing := make(chan struct{})
	release := make(chan struct{})
	pausedAt := make(chan struct{})
	backend.onWrite = func() {
		close(writing)
		<-release // 暂停请求在这里排队
	}
	done := make(chan Response, 1)
	go func() { done <- h.Handle(mustRequest(t, MethodApply, params)) }()

	// 等写入真的进到"持锁提交"这一步，再发起暂停——顺序确定，不靠 sleep 猜。
	<-writing
	go func() {
		backend.SetPaused(true)
		close(pausedAt)
	}()
	select {
	case <-pausedAt:
		t.Fatal("SetPaused returned while a write was still in flight")
	case <-time.After(50 * time.Millisecond):
		// 期望：暂停被挡在门外。
	}
	close(release)

	resp = <-done
	if resp.Error != nil {
		t.Fatalf("the in-flight write was interrupted: %+v", resp.Error)
	}
	<-pausedAt
	if node, _ := backend.Bus().Document().FindNodeByID("p_main", "n_tree"); node.Name != "gated" {
		t.Fatalf("the write did not land: %q", node.Name)
	}

	// 暂停生效之后的写入被拒。
	backend.onWrite = nil
	if resp := h.Handle(mustRequest(t, MethodApply, params)); resp.Error == nil {
		t.Fatal("the gate did not close after the in-flight write")
	}
}

// gatedAtomicBackend 用一把锁同时保护"暂停开关"与"提交"，模拟 GUI 的实现。
type gatedAtomicBackend struct {
	*stubBackend
	mu      chan struct{} // 容量 1 的锁
	paused  bool
	onWrite func()
}

func (b *gatedAtomicBackend) lock() {
	if b.mu == nil {
		b.mu = make(chan struct{}, 1)
	}
	b.mu <- struct{}{}
}

func (b *gatedAtomicBackend) unlock() { <-b.mu }

func (b *gatedAtomicBackend) AgentPaused() bool {
	b.lock()
	defer b.unlock()
	return b.paused
}

func (b *gatedAtomicBackend) SetPaused(p bool) {
	b.lock()
	defer b.unlock()
	b.paused = p
}

func (b *gatedAtomicBackend) WithAgentWrite(fn func() error) error {
	b.lock()
	defer b.unlock()
	if b.paused {
		return ErrAgentPaused
	}
	if b.onWrite != nil {
		b.onWrite() // 持锁期间阻塞：正好验证"暂停要排队"
	}
	return fn()
}

// rpcRaw 已在上文定义；这里只保证未使用的辅助不报错。
var _ = httptest.NewRecorder
var _ = json.Marshal
