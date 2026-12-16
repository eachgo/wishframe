package bridge

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

// DiscoveryFileName 是连接发现文件名。它默认落在原型文件所在目录（或 GUI 的
// 工作目录），已在 .gitignore 中排除，权限 0600。
const DiscoveryFileName = ".wf-bridge.json"

// 发现文件相关的错误。
var (
	// ErrNoBridge 表示当前目录没有可用的在线 GUI。
	ErrNoBridge = errors.New("bridge: no live wishframe GUI found")
	// ErrInvalidDiscovery 表示发现文件存在但内容不可用。
	ErrInvalidDiscovery = errors.New("bridge: invalid discovery file")
)

// Discovery 是连接发现信息：GUI 启动 Bridge 后写入，CLI 读取后直接与之通信。
type Discovery struct {
	PID       int       `json:"pid"`
	Addr      string    `json:"addr"` // 127.0.0.1:port
	Token     string    `json:"token"`
	FilePath  string    `json:"file_path,omitempty"`
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version,omitempty"`
}

// URL 返回 RPC 端点地址。
func (d Discovery) URL() string { return "http://" + d.Addr + PathRPC }

// DiscoveryPath 返回某个目录下的发现文件绝对路径。
func DiscoveryPath(dir string) string {
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, DiscoveryFileName)
}

// WriteDiscovery 把发现信息原子写入 dir 下的 .wf-bridge.json，并返回路径。
// 文件权限固定 0600：同机其它用户不该拿到 token。
func WriteDiscovery(dir string, d Discovery) (string, error) {
	if d.Addr == "" || d.Token == "" || d.PID <= 0 {
		return "", fmt.Errorf("%w: addr, token and pid are required", ErrInvalidDiscovery)
	}
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("bridge: create discovery dir: %w", err)
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return "", fmt.Errorf("bridge: encode discovery: %w", err)
	}
	data = append(data, '\n')

	path := DiscoveryPath(dir)
	tmp, err := os.CreateTemp(dir, "."+DiscoveryFileName+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("bridge: create temp discovery: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return "", fmt.Errorf("bridge: write discovery: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return "", fmt.Errorf("bridge: sync discovery: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("bridge: close discovery: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("bridge: chmod discovery: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("bridge: rename discovery: %w", err)
	}
	return path, nil
}

// ReadDiscovery 读取并校验发现文件。
func ReadDiscovery(path string) (Discovery, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Discovery{}, err
	}
	var d Discovery
	if err := json.Unmarshal(data, &d); err != nil {
		return Discovery{}, fmt.Errorf("%w: %v", ErrInvalidDiscovery, err)
	}
	if d.Addr == "" || d.Token == "" {
		return Discovery{}, fmt.Errorf("%w: addr and token are required", ErrInvalidDiscovery)
	}
	if _, _, err := net.SplitHostPort(d.Addr); err != nil {
		return Discovery{}, fmt.Errorf("%w: bad addr %q", ErrInvalidDiscovery, d.Addr)
	}
	return d, nil
}

// RemoveDiscovery 删除发现文件；文件本来就不存在时返回 nil。
func RemoveDiscovery(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Reachable 报告发现信息指向的服务能否建立 TCP 连接。
// 只做连接探测，不发认证请求，因此不会泄露 token。
func (d Discovery) Reachable(timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = time.Second
	}
	conn, err := net.DialTimeout("tcp", d.Addr, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// FindBridge 在 dir 里查找可用的在线 GUI。
//
// 发现文件存在但服务已不可达（GUI 被强杀、机器重启留下的残骸）时，
// 顺手清理掉该文件再返回 ErrNoBridge，避免 CLI 反复撞上一个死端口。
func FindBridge(dir string) (Discovery, error) {
	path := DiscoveryPath(dir)
	d, err := ReadDiscovery(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Discovery{}, ErrNoBridge
		}
		return Discovery{}, err
	}
	if !d.Reachable(time.Second) {
		_ = RemoveDiscovery(path)
		return Discovery{}, ErrNoBridge
	}
	return d, nil
}

// Cleanup 清理 dir 里过期的发现文件，返回是否真的删掉了文件。
func Cleanup(dir string) (bool, error) {
	path := DiscoveryPath(dir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	d, err := ReadDiscovery(path)
	if err != nil {
		// 内容已经不可解析：一样属于残骸，直接清掉。
		return true, RemoveDiscovery(path)
	}
	if d.Reachable(time.Second) {
		return false, nil
	}
	return true, RemoveDiscovery(path)
}

// newToken 生成 32 字节随机 token（十六进制 64 字符）。
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("bridge: generate token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
