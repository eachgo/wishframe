package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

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
	if err := storage.OpenStore(path).Save(path, b.bus.Document()); err != nil {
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
