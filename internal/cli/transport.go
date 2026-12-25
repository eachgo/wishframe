package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/storage"
)

// flagSet 创建一个静默子命令 FlagSet：所有诊断都由 CLI 自己格式化，
// 不用标准库默认的"flag provided but not defined"噪声。
func (a *app) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseFlags 解析子命令参数，允许 flag 写在位置参数之后。
//
// 标准库的 flag 一遇到位置参数就停止解析，于是 `wf inspect node --page p`
// 会把 --page 当成第二个位置参数。这里先把 flag 与位置参数分开，再交给 flag，
// 两种写法因此都成立。
func parseFlags(fs *flag.FlagSet, args []string) error {
	flags := make([]string, 0, len(args))
	positional := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			// 之后全是位置参数。
			positional = append(positional, args[i+1:]...)
			i = len(args)
		case arg == "" || arg == "-" || arg[0] != '-':
			positional = append(positional, arg)
		case strings.Contains(arg, "="):
			flags = append(flags, arg)
		case takesValue(arg):
			flags = append(flags, arg)
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		default:
			flags = append(flags, arg)
		}
	}
	// 先喂 flag、再喂位置参数：NArg()/Arg() 因此仍然可用。
	return fs.Parse(append(flags, positional...))
}

// takesValue 报告该 flag 是否一定带一个独立取值（即不像 -v/--json 那样是布尔）。
func takesValue(arg string) bool {
	switch strings.TrimLeft(arg, "-") {
	case "page", "file", "bridge", "ops", "ops-file", "summary", "since", "path",
		"title", "viewport", "layout", "name",
		"depth", "kind", "status", "out", "query", "section", "format",
		// kit 子命令的参数
		"nodes", "kit", "kit-name", "desc", "tags", "stencil", "x", "y", "parent",
		"state":
		return true
	}
	return false
}

// wantsHelp 报告子命令参数里是否请求了帮助（-h / --help / help）。
func wantsHelp(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "-h", "-help", "--help", "help":
			return true
		}
	}
	return false
}

// headlessBackend 是"直接用磁盘文件"的 bridge.Backend 实现：
// 与 GUI 的 BridgeBackend 只差在事务的宿主——这里是 CLI 进程内的内存文档。
//
// 落盘时按目标路径的扩展名选存储，因此 `--file x.json` 打开、`save --path x.wishframe`
// 也能写成 ZIP 归档（反之亦然）。
type headlessBackend struct {
	bus  *command.Bus
	path string
}

var _ bridge.Backend = (*headlessBackend)(nil)

// Bus 返回命令总线。
func (b *headlessBackend) Bus() *command.Bus { return b.bus }

// FilePath 返回当前文档路径。
func (b *headlessBackend) FilePath() string { return b.path }

// Save 原子写回磁盘，并把路径记为当前文件。
func (b *headlessBackend) Save(path string) error {
	if path == "" {
		path = b.path
	}
	// 与 GUI 一致：写回已有文件前先滚动 3 代 .bak（M6.1）。备份失败不影响保存。
	if _, err := storage.SaveWithBackup(storage.OpenStore(path), path, b.bus.Document(), ""); err != nil {
		return err
	}
	b.path = path
	return nil
}

// handlerCaller 让 CLI 的 Headless 模式复用 Live 模式的分发器：
// 同一个 bridge.Handler、同一套参数校验、错误码与回滚语义。
type handlerCaller struct {
	h *bridge.Handler
}

var _ caller = handlerCaller{}

// Call 直接调用分发器，并把结果按 JSON 往返一次，
// 保证两种模式的输出字节完全一致。
func (c handlerCaller) Call(_ context.Context, method string, params, result any) error {
	req := bridge.Request{JSONRPC: bridge.JSONRPCVersion, ID: json.RawMessage("1"), Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("编码参数: %w", err)
		}
		req.Params = raw
	}
	resp := c.h.Handle(req)
	if resp.Error != nil {
		return resp.Error
	}
	if result == nil || resp.Result == nil {
		return nil
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		return fmt.Errorf("编码结果: %w", err)
	}
	if err := json.Unmarshal(raw, result); err != nil {
		return fmt.Errorf("解码结果: %w", err)
	}
	return nil
}

// writeFileAtomic 把 data 原子写到 path：同目录临时文件 → 写 → Sync → Close → Rename。
// 与 storage 层的做法一致，失败时目标文件保持原样。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录 %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("创建临时文件: %w", err)
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("写入 %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("同步 %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("关闭 %s: %w", name, err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("重命名到 %s: %w", path, err)
	}
	return nil
}

// splitList 把逗号分隔的清单拆成去空的切片（--pages 等参数共用）。
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
