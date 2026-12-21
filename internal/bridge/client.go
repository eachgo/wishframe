package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// 客户端侧错误。
var (
	// ErrTransport 表示连不上在线 GUI（进程已退出、端口不对等）。
	ErrTransport = errors.New("bridge: cannot reach the live GUI")
	// ErrUnauthorized 表示 token 与服务端不一致。
	ErrUnauthorized = errors.New("bridge: unauthorized")
	// ErrResponseTooLarge 表示响应体超过了客户端能接受的上限（通常是一次
	// 倍率过大的 PNG 快照）。
	ErrResponseTooLarge = errors.New("bridge: response is too large")
)

// Client 是 JSON-RPC 2.0 客户端：CLI 的 Live 模式与测试共用它。
type Client struct {
	// URL 是完整端点地址，如 http://127.0.0.1:50000/rpc。
	URL string
	// Token 是发现文件里的认证 token。
	Token string
	// HTTP 允许注入自定义客户端（超时、测试传输层）。
	HTTP *http.Client
}

// NewClient 以发现信息创建客户端。
func NewClient(d Discovery) *Client {
	return &Client{URL: d.URL(), Token: d.Token, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// NewClientFor 以地址与 token 创建客户端，便于测试与自定义部署。
func NewClientFor(addr, token string) *Client {
	return &Client{URL: "http://" + addr + PathRPC, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Call 发起一次调用；params 为 nil 时不发送 params，result 为 nil 时丢弃结果。
// 服务端返回的 RPCError 会原样作为 error 返回，CLI 据此决定退出码。
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	req := Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("bridge: encode params for %s: %w", method, err)
		}
		req.Params = raw
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("bridge: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("bridge: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set(HeaderToken, c.Token)

	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTransport, err)
	}
	defer func() { _ = resp.Body.Close() }()

	// 读上限 + 1 字节：刚好读到上限时无法区分"正好这么大"和"被截断"，多读
	// 一个字节才判断得出。超限时给出明确的错误，而不是让 json.Unmarshal 报
	// 一句莫名其妙的 unexpected end of JSON input。
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("%w: read response: %v", ErrTransport, err)
	}
	if len(payload) > maxResponseBytes {
		return fmt.Errorf("%w: response to %s exceeds %d MiB (set a smaller scale for page.snapshot?)",
			ErrResponseTooLarge, method, maxResponseBytes>>20)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}

	var rpcResp wireResponse
	if err := json.Unmarshal(payload, &rpcResp); err != nil {
		return fmt.Errorf("bridge: decode response (status %d): %w", resp.StatusCode, err)
	}
	if rpcResp.Error != nil {
		return rpcResp.Error
	}
	if result == nil || len(rpcResp.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(rpcResp.Result, result); err != nil {
		return fmt.Errorf("bridge: decode %s result: %w", method, err)
	}
	return nil
}

// wireResponse 是客户端侧的响应外壳：Result 保持原始 JSON，
// 以便按调用方期望的类型解码，避免 any 带来的二次编码。
type wireResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// ── 强类型便捷方法 ──────────────────────────────────────────────────────────

// Ping 探活并取出修订号与文件路径。
func (c *Client) Ping(ctx context.Context) (PingResult, error) {
	var out PingResult
	err := c.Call(ctx, MethodPing, nil, &out)
	return out, err
}

// Summary 读取文档概览。
func (c *Client) Summary(ctx context.Context) (document.Summary, error) {
	var out document.Summary
	err := c.Call(ctx, MethodSummary, nil, &out)
	return out, err
}

// Tree 读取页面语义树。
func (c *Client) Tree(ctx context.Context, page string) (document.TreeNode, error) {
	var out document.TreeNode
	err := c.Call(ctx, MethodTree, TreeParams{Page: page}, &out)
	return out, err
}

// Inspect 检查单个部件。
func (c *Client) Inspect(ctx context.Context, page, target string) (InspectResult, error) {
	var out InspectResult
	err := c.Call(ctx, MethodInspect, InspectParams{Page: page, Target: target}, &out)
	return out, err
}

// Diff 读取自 sinceRevision 以来的增量。
func (c *Client) Diff(ctx context.Context, sinceRevision int64) (document.DocumentDiff, error) {
	var out document.DocumentDiff
	err := c.Call(ctx, MethodDiff, DiffParams{SinceRevision: sinceRevision}, &out)
	return out, err
}

// Apply 提交一批智能体事务。
func (c *Client) Apply(ctx context.Context, summary string, ops []command.Op) (command.Event, error) {
	var out command.Event
	err := c.Call(ctx, MethodApply, ApplyParams{Summary: summary, Ops: ops}, &out)
	return out, err
}

// Annotations 列出批注（可按页面 / 分类 / 状态过滤）。
func (c *Client) Annotations(ctx context.Context, page, kind, status string) (AnnotationsResult, error) {
	var out AnnotationsResult
	err := c.Call(ctx, MethodAnnotations, AnnotationsParams{Page: page, Kind: kind, Status: status}, &out)
	return out, err
}

// CheckPage 对单页做几何与文本体检。
//
// doc.check 现在恒返回 CheckSet；这个便捷方法取出那一页的报告（单页请求
// 一定恰好有一页）。
func (c *Client) CheckPage(ctx context.Context, page string) (document.CheckReport, error) {
	var set document.CheckSet
	if err := c.Call(ctx, MethodCheck, CheckParams{Page: page}, &set); err != nil {
		return document.CheckReport{}, err
	}
	if len(set.Pages) == 0 {
		return document.CheckReport{}, fmt.Errorf("bridge: doc.check returned no page for %q", page)
	}
	return set.Pages[0], nil
}

// CheckPages 对多页做体检（all 为真或 pages 为空时检查全部页面）。
func (c *Client) CheckPages(ctx context.Context, all bool, pages []string) (document.CheckSet, error) {
	var out document.CheckSet
	err := c.Call(ctx, MethodCheck, CheckParams{Pages: pages, All: all}, &out)
	return out, err
}

// Search 在 name / label / text / placeholder / items 里做子串搜索。
func (c *Client) Search(ctx context.Context, page, query string) (SearchResult, error) {
	var out SearchResult
	err := c.Call(ctx, MethodSearch, SearchParams{Page: page, Query: query}, &out)
	return out, err
}

// Undo 让共享撤销栈回退一步（作者记为 agent）。
func (c *Client) Undo(ctx context.Context) (command.Event, error) {
	var out command.Event
	err := c.Call(ctx, MethodUndo, nil, &out)
	return out, err
}

// Redo 让共享撤销栈重做一步（作者记为 agent）。
func (c *Client) Redo(ctx context.Context) (command.Event, error) {
	var out command.Event
	err := c.Call(ctx, MethodRedo, nil, &out)
	return out, err
}

// Preview 在文档副本上试跑一批事务（不写盘、不推送、不进历史栈）。
func (c *Client) Preview(ctx context.Context, summary string, ops []command.Op, check bool) (PreviewResult, error) {
	var out PreviewResult
	err := c.Call(ctx, MethodPreview, PreviewParams{Summary: summary, Ops: ops, Check: check}, &out)
	return out, err
}

// Snapshot 渲染一页的 SVG 快照；inline 为真时结果里带 SVG 文本。
func (c *Client) Snapshot(ctx context.Context, page string, annotations, inline bool) (SnapshotResult, error) {
	var out SnapshotResult
	err := c.Call(ctx, MethodSnapshot, SnapshotParams{Page: page, Annotations: annotations, Inline: inline}, &out)
	return out, err
}

// Save 保存当前文档。
func (c *Client) Save(ctx context.Context, path string) (SaveResult, error) {
	var out SaveResult
	err := c.Call(ctx, MethodSave, SaveParams{Path: path}, &out)
	return out, err
}
