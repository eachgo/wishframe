// Package mcp 实现愿型（Wishframe）的 MCP（Model Context Protocol）服务器：
// 一个只走 stdin/stdout 的 JSON-RPC 2.0 端点，把 Bridge 的能力包装成
// 强类型工具，供 Claude Desktop、Cursor 等 MCP 客户端直接调用。
//
// 硬性约束：
//   - 只依赖标准库与 internal/{bridge,command,document}，绝不 import mygo；
//   - stdout 只写协议帧（一行一个 JSON 对象），日志与诊断一律走 stderr，
//     否则客户端会因为解析到半截日志而断开；
//   - 工具执行失败按 MCP 规范返回 isError:true 的**结果**，而不是 JSON-RPC
//     错误，这样会话不会中断，模型可以读到错误原因并自行纠正。
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
)

// 协议版本。客户端请求里的版本原样回显（我们只在语义上兼容 2024-11-05 起的工具接口）。
const (
	ProtocolVersion = "2024-11-05"
	serverName      = "wishframe"
)

// maxLineBytes 限制单帧大小：stdin 是外部输入，不能无上限地吃内存。
const maxLineBytes = 16 << 20

// Caller 是工具执行所需的传输门面：Live 模式接 bridge.Client，
// Headless 模式接进程内的 bridge.Handler。*bridge.Client 与 cli 的
// handlerCaller 都满足它，因此 MCP 与 CLI 共用同一套方法语义。
type Caller interface {
	Call(ctx context.Context, method string, params, result any) error
}

// Config 是服务器配置。
type Config struct {
	// Caller 必填：工具通过它调用 bridge 方法。
	Caller Caller
	// Autosave 在 patch 成功后调用；Headless 模式用它把结果写回磁盘。
	// Live 模式应为 nil（磁盘由 GUI 负责）。
	Autosave func(ctx context.Context) error
	// Log 接诊断输出，默认 stderr。
	Log *log.Logger
	// Version 出现在 serverInfo 里，默认取 bridge.Version()。
	Version string
}

// Server 是 stdio MCP 服务器。
type Server struct {
	caller   Caller
	autosave func(ctx context.Context) error
	log      *log.Logger
	version  string
	tools    []Tool
	index    map[string]Tool
}

// New 创建服务器。
func New(cfg Config) *Server {
	logger := cfg.Log
	if logger == nil {
		logger = log.New(os.Stderr, "wishframe-mcp: ", log.LstdFlags)
	}
	if cfg.Caller == nil {
		cfg.Caller = failingCaller{}
	}
	s := &Server{
		caller:   cfg.Caller,
		autosave: cfg.Autosave,
		log:      logger,
		version:  cfg.Version,
		index:    make(map[string]Tool),
	}
	if s.version == "" {
		s.version = bridge.Version()
	}
	s.tools = s.defineTools()
	for _, t := range s.tools {
		s.index[t.Name] = t
	}
	return s
}

// Tools 返回全部工具定义（顺序稳定，供 tools/list 与测试使用）。
func (s *Server) Tools() []Tool { return append([]Tool(nil), s.tools...) }

// Serve 从 in 逐行读取请求并写回 out，直到 EOF 或 ctx 取消。
//
// 返回的错误只表示"流本身坏了"（读失败、写失败）；单个请求的协议错误
// 会以 JSON-RPC 错误帧返回，不会终止会话。
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	in = nonNilReader(in)
	if out == nil {
		return errors.New("mcp: nil output")
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	encoder := json.NewEncoder(out)

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resp, ok := s.HandleLine(ctx, line)
		if !ok {
			continue // 通知：不回帧
		}
		if err := encoder.Encode(resp); err != nil {
			return fmt.Errorf("mcp: write response: %w", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("mcp: read request: %w", err)
	}
	return nil
}

// HandleLine 处理一帧原始 JSON 文本，返回应当写回的响应。
// 第二个返回值为 false 表示这是通知（无 id），不需要响应。
func (s *Server) HandleLine(ctx context.Context, line string) (any, bool) {
	var req request
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		s.log.Printf("bad frame: %v", err)
		return errorResponse(nil, codeParseError, "parse error", err.Error()), true
	}
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		return errorResponse(req.ID, codeInvalidRequest, "unsupported jsonrpc version", req.JSONRPC), true
	}
	if req.Method == "" {
		return errorResponse(req.ID, codeInvalidRequest, "method is required", ""), true
	}

	result, rerr := s.dispatch(ctx, req)
	notification := len(req.ID) == 0 || string(req.ID) == "null"

	switch {
	case notification:
		if rerr != nil {
			s.log.Printf("notification %s failed: %s", req.Method, rerr.Message)
		}
		return nil, false
	case rerr != nil:
		return errorResponse(req.ID, rerr.Code, rerr.Message, rerr.Data), true
	default:
		return response{JSONRPC: "2.0", ID: req.ID, Result: result}, true
	}
}

// dispatch 按方法名分发。
func (s *Server) dispatch(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.initialize(req.Params), nil
	case "notifications/initialized", "initialized":
		s.log.Printf("client ready")
		return struct{}{}, nil
	case "ping":
		return struct{}{}, nil
	case "tools/list":
		return listToolsResult{Tools: s.tools}, nil
	case "tools/call":
		return s.callTool(ctx, req.Params)
	case "notifications/cancelled", "shutdown":
		return struct{}{}, nil
	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: "unknown method " + req.Method}
	}
}

func (s *Server) initialize(raw json.RawMessage) any {
	version := ProtocolVersion
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err == nil && params.ProtocolVersion != "" {
			// 客户端说什么版本就回什么版本：我们的工具接口向后兼容。
			version = params.ProtocolVersion
		}
	}
	return initializeResult{
		ProtocolVersion: version,
		Capabilities:    capabilities{Tools: toolCapability{ListChanged: false}},
		ServerInfo:      serverInfo{Name: serverName, Version: s.version},
	}
}

// toolError 是"带结构化信封的失败"。
//
// 工具失败时缺省只回一句人话（err.Error()），模型要自己解析。像 patch 这种
// "整批回滚"的失败，机器可读的 {dry_run, valid, error} 更有用——于是允许工具
// 返回 toolError：isError 仍为 true，但 content 里是那份 JSON。
type toolError struct {
	// Payload 会编成 JSON 放进 content[0].text。
	Payload any
	// Err 只用于日志与回退文案（Payload 编码失败时）。
	Err error
}

// Error 实现 error。
func (e *toolError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "tool failed"
}

// toolErrorPayload 把 err 里的结构化信封取出来（没有则返回 false）。
func toolErrorPayload(err error) (any, bool) {
	var te *toolError
	if errors.As(err, &te) && te.Payload != nil {
		return te.Payload, true
	}
	return nil, false
}

// callTool 执行工具；失败按 MCP 规范返回 isError 结果而不是协议错误。
func (s *Server) callTool(ctx context.Context, raw json.RawMessage) (any, *rpcError) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "invalid tools/call params", Data: err.Error()}
	}
	tool, ok := s.index[params.Name]
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool " + params.Name}
	}

	out, err := tool.Call(ctx, params.Arguments)
	if err != nil {
		// 事务回滚、页面不存在等都属于"工具执行失败"：模型能读、会话不断。
		s.log.Printf("tool %s failed: %v", tool.Name, err)
		if payload, ok := toolErrorPayload(err); ok {
			if text, encErr := json.Marshal(payload); encErr == nil {
				return toolResult{
					Content: []content{{Type: "text", Text: string(text)}},
					IsError: true,
				}, nil
			}
		}
		return toolResult{
			Content: []content{{Type: "text", Text: err.Error()}},
			IsError: true,
		}, nil
	}
	if img, ok := out.(toolImage); ok {
		meta, err := json.Marshal(img.Meta)
		if err != nil {
			return toolResult{
				Content: []content{{Type: "text", Text: "encode result: " + err.Error()}},
				IsError: true,
			}, nil
		}
		return toolResult{Content: []content{
			{Type: "text", Text: string(meta)},
			{Type: "image", Data: img.Base64, MimeType: img.MimeType},
		}}, nil
	}
	text, err := json.Marshal(out)
	if err != nil {
		return toolResult{
			Content: []content{{Type: "text", Text: "encode result: " + err.Error()}},
			IsError: true,
		}, nil
	}
	return toolResult{Content: []content{{Type: "text", Text: string(text)}}}, nil
}

// ── 线上类型 ────────────────────────────────────────────────────────────────

const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError 是协议级错误（不是工具执行失败）。
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func errorResponse(id json.RawMessage, code int, message, data string) response {
	return response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}}
}

type initializeResult struct {
	ProtocolVersion string       `json:"protocolVersion"`
	Capabilities    capabilities `json:"capabilities"`
	ServerInfo      serverInfo   `json:"serverInfo"`
}

type capabilities struct {
	Tools toolCapability `json:"tools"`
}

type toolCapability struct {
	ListChanged bool `json:"listChanged"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type listToolsResult struct {
	Tools []Tool `json:"tools"`
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	// Data / MimeType 是 image 内容块的载荷（base64 与 image/png）。
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// toolImage 是"这个工具想直接给模型看图"的返回值。
//
// MCP 的 image 内容块是多模态客户端唯一认得的图片形态：把 PNG 的 base64
// 放进 data、声明 image/png，模型就能看图；同时再附一段紧凑的 text 元数据
// 块，让不支持图片的客户端不至于什么都拿不到。
type toolImage struct {
	MimeType string
	Base64   string
	Meta     any
}

type toolResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// ── 小工具 ──────────────────────────────────────────────────────────────────

type failingCaller struct{}

func (failingCaller) Call(context.Context, string, any, any) error {
	return errors.New("mcp: no transport configured")
}

func nonNilReader(r io.Reader) io.Reader {
	if r == nil {
		return strings.NewReader("")
	}
	return r
}
