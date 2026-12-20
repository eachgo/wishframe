package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── 夹具 ────────────────────────────────────────────────────────────────────

// testBackend 是一个进程内的 Bridge 后端（模拟 GUI 或磁盘文档）。
type testBackend struct {
	mu    sync.Mutex
	bus   *command.Bus
	path  string
	store storage.Store
	saved int
}

func newTestBackend(t *testing.T, dir string) *testBackend {
	t.Helper()
	return &testBackend{
		bus:   command.NewBus(fixtureDocument(t)),
		path:  filepath.Join(dir, "fixture.wishframe.json"),
		store: storage.NewJSONFileStore(),
	}
}

func (b *testBackend) Bus() *command.Bus { return b.bus }

func (b *testBackend) FilePath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.path
}

func (b *testBackend) Save(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if path == "" {
		path = b.path
	}
	if err := b.store.Save(path, b.bus.Document()); err != nil {
		return err
	}
	b.path = path
	b.saved++
	return nil
}

func fixtureDocument(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("MCP Fixture")
	doc.Pages = []document.Page{{
		ID: "p_main", Name: "main_window", Viewport: document.Viewport{W: 1280, H: 800},
		Root: &document.Node{
			ID: "n_root", Name: "window_root", Kind: document.KindContainer,
			Rect: document.Rect{W: 1280, H: 800},
			Children: []*document.Node{
				{ID: "n_tb", Name: "top_toolbar", Kind: document.KindToolbar,
					Rect:  document.Rect{W: 1280, H: 44},
					Props: &document.NodeProps{Items: []string{"Open", "Save"}}},
				{ID: "n_tree", Name: "sidebar_tree", Kind: document.KindTree,
					Rect: document.Rect{Y: 44, W: 320, H: 712}},
			},
		},
	}}
	doc.Annotations = []document.Annotation{{
		ID: "a_0001", Author: document.AuthorHuman, Kind: document.AnnotationBehavior,
		Body: "双击改名", Status: document.StatusOpen,
		Target: document.AnnotationTarget{NodeID: "n_tree", PageID: "p_main"},
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return doc
}

// handlerCaller 让 MCP 直接跑在进程内的 bridge.Handler 上（无头模式）。
type handlerCaller struct{ h *bridge.Handler }

func (c handlerCaller) Call(_ context.Context, method string, params, result any) error {
	req := bridge.Request{JSONRPC: bridge.JSONRPCVersion, ID: json.RawMessage("1"), Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return err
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
		return err
	}
	return json.Unmarshal(raw, result)
}

// harness 把一个真实的 stdio 会话包起来：写一行请求、读一行响应。
//
// 收发各走一个后台协程 + 缓冲通道，而不是直接读写 io.Pipe：
// 裸 Pipe 是零缓冲的同步握手，测试端一旦在"写请求"里等（服务端还没把上一条
// 响应读走），服务端就在"写响应"里等测试端来读——两个方向的 Pipe 各占一头，
// 就成了只有负载足够高才会现形的死锁（CI 上真的挂过一次 10 分钟）。
// 后台协程把两个方向解耦，写永不阻塞、读从通道取。
type harness struct {
	t    *testing.T
	srv  *Server
	in   *io.PipeWriter
	out  *io.PipeReader
	outQ chan any
	inQ  chan wireResponse
	// pending 是最近写出、还等着回帧的方法名（超时消息里用）。
	pending string
}

func newHarness(t *testing.T, cfg Config) *harness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	srv := New(cfg)

	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background(), inR, outW) }()

	h := &harness{
		t:    t,
		srv:  srv,
		in:   inW,
		out:  outR,
		outQ: make(chan any, 64),
		inQ:  make(chan wireResponse, 64),
	}
	go func() {
		enc := json.NewEncoder(inW)
		for frame := range h.outQ {
			if err := enc.Encode(frame); err != nil {
				return
			}
		}
	}()
	go func() {
		dec := json.NewDecoder(outR)
		for {
			var resp wireResponse
			if err := dec.Decode(&resp); err != nil {
				close(h.inQ)
				return
			}
			h.inQ <- resp
		}
	}()
	t.Cleanup(func() {
		close(h.outQ)
		_ = inW.Close()
		_ = outW.Close()
		select {
		case <-done:
		default:
		}
	})
	return h
}

// send 写一帧请求。
func (h *harness) send(id any, method string, params any) {
	h.t.Helper()
	frame := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		frame["id"] = id
	}
	if params != nil {
		frame["params"] = params
	}
	h.pending = method
	h.outQ <- frame
}

// recv 读一帧响应。
//
// 带超时：解码器读的是一条管道，服务端如果没有回帧（协程退出、写到别处），
// 裸 Decode 会一直阻塞到 go test 的 10 分钟总超时——那既拖慢 CI，也不告诉你
// 卡在哪一个方法上。这里 20 秒内没响应就带着待等的方法名直接失败。
func (h *harness) recv() wireResponse {
	h.t.Helper()
	select {
	case resp, ok := <-h.inQ:
		if !ok {
			h.t.Fatalf("the server closed the session while waiting for %q", h.pending)
		}
		return resp
	case <-time.After(20 * time.Second):
		h.t.Fatalf("no response for %q within 20s", h.pending)
		return wireResponse{}
	}
}

type wireResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// callTool 调用一个工具并返回原始结果。
func (h *harness) callTool(id any, name string, args any) toolResult {
	h.t.Helper()
	h.send(id, "tools/call", map[string]any{"name": name, "arguments": args})
	resp := h.recv()
	if resp.Error != nil {
		h.t.Fatalf("tools/call %s: protocol error %+v", name, resp.Error)
	}
	var out toolResult
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		h.t.Fatalf("decode tool result: %v", err)
	}
	return out
}

// text 返回工具结果里的第一段文本。
func (r toolResult) text(t *testing.T) string {
	t.Helper()
	if len(r.Content) == 0 {
		t.Fatal("tool result has no content")
	}
	return r.Content[0].Text
}

// ── 协议 ────────────────────────────────────────────────────────────────────

func TestInitializeToolsListAndPing(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// initialize 必须回显协议版本、声明 tools 能力并报出服务端信息。
	h.send(1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"clientInfo":      map[string]any{"name": "test"},
	})
	resp := h.recv()
	if resp.Error != nil {
		t.Fatalf("initialize error: %+v", resp.Error)
	}
	var init initializeResult
	if err := json.Unmarshal(resp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != "2024-11-05" || init.ServerInfo.Name != serverName {
		t.Fatalf("initialize = %+v", init)
	}
	if init.ServerInfo.Version == "" || init.Capabilities.Tools.ListChanged {
		t.Fatalf("capabilities = %+v", init.Capabilities)
	}

	// initialized 是通知：不能有响应帧。
	h.send(nil, "notifications/initialized", nil)

	// ping → 空对象结果。
	h.send(2, "ping", nil)
	resp = h.recv()
	if resp.Error != nil || string(resp.Result) != "{}" {
		t.Fatalf("ping = %+v result=%s", resp.Error, resp.Result)
	}

	// tools/list → 每个工具都有 name/description/inputSchema。
	h.send(3, "tools/list", nil)
	resp = h.recv()
	var list listToolsResult
	if err := json.Unmarshal(resp.Result, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != len(ToolNames) {
		t.Fatalf("tools = %d, want %d", len(list.Tools), len(ToolNames))
	}
	for i, want := range ToolNames {
		got := list.Tools[i]
		if got.Name != want {
			t.Fatalf("tool #%d = %q, want %q", i, got.Name, want)
		}
		if got.Description == "" {
			t.Fatalf("%s has no description", got.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(got.InputSchema, &schema); err != nil {
			t.Fatalf("%s schema: %v", got.Name, err)
		}
		if schema["type"] != "object" {
			t.Fatalf("%s schema type = %v", got.Name, schema["type"])
		}
	}
}

func TestProtocolErrors(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// 未知方法 → JSON-RPC 错误，会话继续可用。
	h.send(1, "does/not/exist", nil)
	resp := h.recv()
	if resp.Error == nil || resp.Error.Code != codeMethodNotFound {
		t.Fatalf("unknown method = %+v", resp.Error)
	}

	// 未知工具 → invalid params。
	h.send(2, "tools/call", map[string]any{"name": "wishframe_nope"})
	resp = h.recv()
	if resp.Error == nil || resp.Error.Code != codeInvalidParams {
		t.Fatalf("unknown tool = %+v", resp.Error)
	}

	// 坏帧 → parse error，且会话不断。
	if _, err := h.in.Write([]byte("{not json\n")); err != nil {
		t.Fatal(err)
	}
	resp = h.recv()
	if resp.Error == nil || resp.Error.Code != codeParseError {
		t.Fatalf("bad frame = %+v", resp.Error)
	}

	// 之后照常工作。
	if got := h.callTool(3, ToolSummary, nil); got.IsError {
		t.Fatalf("summary after errors = %+v", got)
	}
}

// ── 工具（无头后端） ────────────────────────────────────────────────────────

func TestToolsHeadless(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	h := newHarness(t, Config{
		Caller: handlerCaller{h: bridge.NewHandler(backend)},
		// 模拟 wf mcp --headless 的自动写盘。
		Autosave: func(ctx context.Context) error { return backend.Save("") },
	})

	// ping
	res := h.callTool(1, ToolPing, map[string]any{})
	if res.IsError {
		t.Fatalf("ping = %s", res.text(t))
	}
	var ping bridge.PingResult
	if err := json.Unmarshal([]byte(res.text(t)), &ping); err != nil {
		t.Fatal(err)
	}
	if ping.Revision != 0 || ping.FilePath != backend.FilePath() {
		t.Fatalf("ping = %+v", ping)
	}

	// summary
	res = h.callTool(2, ToolSummary, nil)
	var sum document.Summary
	if err := json.Unmarshal([]byte(res.text(t)), &sum); err != nil {
		t.Fatal(err)
	}
	if sum.PageCount != 1 || sum.OpenAnnotationCount != 1 {
		t.Fatalf("summary = %+v", sum)
	}

	// tree
	res = h.callTool(3, ToolTree, map[string]any{"page": "main_window"})
	var tree document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &tree); err != nil {
		t.Fatal(err)
	}
	if tree.ID != "n_root" || len(tree.Children) != 2 {
		t.Fatalf("tree = %+v", tree)
	}

	// inspect 按名字
	res = h.callTool(4, ToolInspect, map[string]any{"target": "sidebar_tree"})
	var ins bridge.InspectResult
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if ins.NodeID != "n_tree" || ins.ParentID != "n_root" || len(ins.Annotations) != 1 {
		t.Fatalf("inspect = %+v", ins)
	}

	// patch：一条真实事务 + 自动写盘
	ops := []map[string]any{{
		"type": "move_resize", "page_id": "p_main", "node_id": "n_tb",
		"rect": map[string]any{"x": 0, "y": 0, "w": 1280, "h": 52},
	}}
	res = h.callTool(5, ToolPatch, map[string]any{"summary": "taller toolbar", "ops": ops})
	if res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}
	var ev command.Event
	if err := json.Unmarshal([]byte(res.text(t)), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Revision != 1 || ev.Author != document.AuthorAgent {
		t.Fatalf("event = %+v", ev)
	}
	if backend.saved != 1 {
		t.Fatalf("autosave count = %d, want 1", backend.saved)
	}
	onDisk, err := storage.NewJSONFileStore().Load(backend.FilePath())
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if node, ok := onDisk.FindNodeByID("p_main", "n_tb"); !ok || node.Rect.H != 52 {
		t.Fatalf("disk node = %+v", node)
	}

	// diff 看得见刚才那笔
	res = h.callTool(6, ToolDiff, map[string]any{"since_revision": 0})
	var diff document.DocumentDiff
	if err := json.Unmarshal([]byte(res.text(t)), &diff); err != nil {
		t.Fatal(err)
	}
	if len(diff.ChangedNodes) != 1 || !diff.ChangedNodes[0].Resized {
		t.Fatalf("diff = %+v", diff)
	}

	// save 到显式路径
	target := filepath.Join(dir, "mcp-out.wishframe.json")
	res = h.callTool(7, ToolSave, map[string]any{"path": target})
	var saved bridge.SaveResult
	if err := json.Unmarshal([]byte(res.text(t)), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Path != target {
		t.Fatalf("saved = %+v", saved)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}
}

// TestPatchRollbackIsToolError / 非法事务必须是 isError 结果，且文档零变更。
func TestPatchRollbackIsToolError(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	before := backend.bus.Document()
	// 第二个 op 改名撞车：整批回滚。
	ops := []map[string]any{
		{"type": "move_resize", "page_id": "p_main", "node_id": "n_tree",
			"rect": map[string]any{"x": 1, "y": 2, "w": 3, "h": 4}},
		{"type": "rename", "page_id": "p_main", "node_id": "n_tree", "name": "top_toolbar"},
	}
	res := h.callTool(1, ToolPatch, map[string]any{"summary": "doomed", "ops": ops})
	if !res.IsError {
		t.Fatalf("invalid patch must be a tool error, got %+v", res)
	}
	if text := res.text(t); !strings.Contains(text, "rolled back") {
		t.Fatalf("error text = %q", text)
	}
	if backend.bus.Revision() != 0 {
		t.Fatalf("revision = %d, want 0", backend.bus.Revision())
	}
	after := backend.bus.Document()
	if len(after.Annotations) != len(before.Annotations) {
		t.Fatal("document changed after a rolled back patch")
	}
	if node, _ := after.FindNodeByID("p_main", "n_tree"); node.Rect.W != 320 {
		t.Fatalf("node changed: %+v", node.Rect)
	}

	// 会话仍然可用。
	if res := h.callTool(2, ToolSummary, nil); res.IsError {
		t.Fatalf("summary after a failed patch = %s", res.text(t))
	}
}

func TestToolArgumentValidation(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	cases := []struct {
		name string
		tool string
		args any
		want string
	}{
		{"inspect without target", ToolInspect, map[string]any{}, "target"},
		{"diff without since", ToolDiff, map[string]any{}, "since_revision"},
		{"patch without summary", ToolPatch, map[string]any{"ops": []any{}}, "summary"},
		{"patch without ops", ToolPatch, map[string]any{"summary": "x"}, "op"},
		{"unknown page", ToolTree, map[string]any{"page": "nope"}, "unknown page"},
		{"unknown node", ToolInspect, map[string]any{"target": "nope"}, "unknown node"},
	}
	for i, tc := range cases {
		res := h.callTool(100+i, tc.tool, tc.args)
		if !res.IsError {
			t.Fatalf("%s: expected a tool error", tc.name)
		}
		if text := res.text(t); !strings.Contains(text, tc.want) {
			t.Fatalf("%s: error text = %q, want it to mention %q", tc.name, text, tc.want)
		}
	}
}

// ── Live 模式（真 HTTP Bridge） ──────────────────────────────────────────────

func TestToolsLiveOverHTTP(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	srv, err := bridge.Start(backend, dir)
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	defer func() { _ = srv.Close() }()

	client := bridge.NewClient(srv.Discovery())
	h := newHarness(t, Config{Caller: client, Log: log.New(io.Discard, "", 0)})

	h.send(1, "initialize", map[string]any{"protocolVersion": "2024-11-05"})
	if resp := h.recv(); resp.Error != nil {
		t.Fatalf("initialize: %+v", resp.Error)
	}
	h.send(nil, "notifications/initialized", nil)

	// tools/list
	h.send(2, "tools/list", nil)
	if resp := h.recv(); resp.Error != nil {
		t.Fatalf("tools/list: %+v", resp.Error)
	}

	// 读
	res := h.callTool(3, ToolSummary, nil)
	if res.IsError {
		t.Fatalf("summary = %s", res.text(t))
	}
	res = h.callTool(4, ToolInspect, map[string]any{"target": "top_toolbar"})
	if res.IsError {
		t.Fatalf("inspect = %s", res.text(t))
	}

	// 写：Live 模式不该自动保存（没有人替 GUI 决定何时落盘）。
	ops := []map[string]any{{
		"type": "rename", "page_id": "p_main", "node_id": "n_tree", "name": "outline_tree",
	}}
	res = h.callTool(5, ToolPatch, map[string]any{"summary": "rename", "ops": ops})
	if res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}
	if backend.saved != 0 {
		t.Fatalf("live mode must not autosave (saved = %d)", backend.saved)
	}
	if node, _ := backend.bus.Document().FindNodeByID("p_main", "n_tree"); node.Name != "outline_tree" {
		t.Fatalf("live patch did not reach the backend: %q", node.Name)
	}

	// 非法事务 → isError，且文档不变。
	bad := []map[string]any{{
		"type": "rename", "page_id": "p_main", "node_id": "n_tree", "name": "top_toolbar",
	}}
	res = h.callTool(6, ToolPatch, map[string]any{"summary": "duplicate", "ops": bad})
	if !res.IsError {
		t.Fatal("duplicate rename must be a tool error")
	}

	// 会话仍可继续。
	if res := h.callTool(7, ToolPing, nil); res.IsError {
		t.Fatalf("ping after error = %s", res.text(t))
	}
}

// TestStdoutCarriesOnlyProtocolFrames 诊断信息绝不能污染 stdout。
func TestStdoutCarriesOnlyProtocolFrames(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	var stderr strings.Builder
	var stdout strings.Builder

	srv := New(Config{
		Caller: handlerCaller{h: bridge.NewHandler(backend)},
		Log:    log.New(&stderr, "wf mcp: ", 0),
	})
	in := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wishframe_inspect","arguments":{"target":"ghost"}}}` + "\n")
	if err := srv.Serve(context.Background(), in, &stdout); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout lines = %d, want 2 responses (one per request with an id): %q", len(lines), stdout.String())
	}
	for _, line := range lines {
		var frame map[string]any
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			t.Fatalf("stdout line is not JSON: %q", line)
		}
		if frame["jsonrpc"] != "2.0" {
			t.Fatalf("stdout frame = %v", frame)
		}
	}
	if !strings.Contains(stderr.String(), "ghost") {
		t.Fatalf("diagnostics missing from stderr: %q", stderr.String())
	}
}

func TestServeStopsAtEOF(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	srv := New(Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}, Log: log.New(io.Discard, "", 0)})
	if err := srv.Serve(context.Background(), strings.NewReader(""), io.Discard); err != nil {
		t.Fatalf("empty stream: %v", err)
	}
	var out strings.Builder
	err := srv.Serve(context.Background(), strings.NewReader("\n\n  \n"), &out)
	if err != nil || out.Len() != 0 {
		t.Fatalf("blank lines: err=%v out=%q", err, out.String())
	}
}

func TestServerWithoutCaller(t *testing.T) {
	srv := New(Config{Log: log.New(io.Discard, "", 0)})
	var out strings.Builder
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wishframe_ping"}}` + "\n")
	if err := srv.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var resp wireResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &resp); err != nil {
		t.Fatal(err)
	}
	var res toolResult
	if err := json.Unmarshal(resp.Result, &res); err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.text(t), "no transport") {
		t.Fatalf("result = %+v", res)
	}
}

func TestCancelledContext(t *testing.T) {
	srv := New(Config{Log: log.New(io.Discard, "", 0)})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := srv.Serve(ctx, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), io.Discard)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// ── M4：placement 与新的 layout 字段 ────────────────────────────────────────

// TestPatchPlacementAndInspectIt 智能体能通过 MCP 给节点加定位，再把它读回来。
func TestPatchPlacementAndInspectIt(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	ops := []map[string]any{{
		"type": "update_props", "page_id": "p_main", "node_id": "n_tree",
		"placement": map[string]any{
			"position": "overlay",
			"anchor":   "bottom-center",
			"w_mode":   "percent",
			"w_pct":    80,
			"offset_y": -12,
		},
	}}
	res := h.callTool(1, ToolPatch, map[string]any{"summary": "dock the tree", "ops": ops})
	if res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}

	res = h.callTool(2, ToolInspect, map[string]any{"target": "sidebar_tree"})
	if res.IsError {
		t.Fatalf("inspect = %s", res.text(t))
	}
	var got bridge.InspectResult
	if err := json.Unmarshal([]byte(res.text(t)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Placement == nil {
		t.Fatal("inspect did not return the placement")
	}
	if got.Placement.Anchor != document.AnchorBottomCenter || got.Placement.OffsetY != -12 {
		t.Fatalf("placement = %+v", got.Placement)
	}
	if got.ComputedRect == nil {
		t.Fatal("computed_rect missing for the overlay node")
	}

	// layout v2 字段同样可写。
	layoutOps := []map[string]any{{
		"type": "update_props", "page_id": "p_main", "node_id": "n_root",
		"layout": map[string]any{
			"mode": "row", "gap": 8, "justify": "space-between",
			"align": "stretch", "clip": true,
		},
	}}
	if res := h.callTool(3, ToolPatch, map[string]any{"summary": "row it", "ops": layoutOps}); res.IsError {
		t.Fatalf("layout patch = %s", res.text(t))
	}
	page, _ := backend.bus.Document().FindPage("p_main")
	if page.Root.Layout == nil ||
		page.Root.Layout.Justify != document.JustifySpaceBetween ||
		page.Root.Layout.Align != document.AlignStretch || !page.Root.Layout.Clip {
		t.Fatalf("layout = %+v", page.Root.Layout)
	}

	// clear_placement 把定位撤掉。
	if res := h.callTool(4, ToolPatch, map[string]any{
		"summary": "undock",
		"ops": []map[string]any{{
			"type": "update_props", "page_id": "p_main", "node_id": "n_tree",
			"clear_placement": true,
		}},
	}); res.IsError {
		t.Fatalf("clear = %s", res.text(t))
	}
	node, _ := backend.bus.Document().FindPage("p_main")
	n, _ := node.FindNode("n_tree")
	if n.Placement != nil {
		t.Fatalf("placement not cleared: %+v", n.Placement)
	}
}

// TestNewKindsThroughMCP 三个新控件都能被创建，而且 schema 里写清了枚举。
func TestNewKindsThroughMCP(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	for i, kind := range []string{"card", "segmented", "slider"} {
		ops := []map[string]any{{
			"type": "add_node", "page_id": "p_main",
			"node": map[string]any{
				"name": "new_" + kind, "kind": kind,
				"rect": map[string]any{"x": 10, "y": 10, "w": 200, "h": 60},
			},
		}}
		if res := h.callTool(10+i, ToolPatch, map[string]any{"summary": "add " + kind, "ops": ops}); res.IsError {
			t.Fatalf("add %s = %s", kind, res.text(t))
		}
	}

	// tools/list 的 patch schema 要能让模型发现 placement 与新控件。
	h.send(20, "tools/list", nil)
	var list listToolsResult
	if err := json.Unmarshal(h.recv().Result, &list); err != nil {
		t.Fatal(err)
	}
	var patch Tool
	for _, tool := range list.Tools {
		if tool.Name == ToolPatch {
			patch = tool
		}
	}
	schema := string(patch.InputSchema)
	for _, want := range []string{"placement", "clear_placement", "segmented", "slider", "card", "justify", "clip", "anchor"} {
		if !strings.Contains(schema, want) {
			t.Fatalf("patch schema does not mention %q", want)
		}
	}
}

// ── 新工具：annotations / check / snapshot ──────────────────────────────────

func TestToolsAnnotationsCheckSnapshot(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// tools/list 里能看到三个新工具。
	h.send(1, "tools/list", nil)
	var list listToolsResult
	if err := json.Unmarshal(h.recv().Result, &list); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{ToolAnnotations, ToolCheck, ToolSnapshot} {
		if !names[want] {
			t.Fatalf("tools/list lacks %q", want)
		}
	}

	// annotations：夹具里有一条未解决批注。
	res := h.callTool(2, ToolAnnotations, map[string]any{"status": "open"})
	if res.IsError {
		t.Fatalf("annotations = %s", res.text(t))
	}
	var anns bridge.AnnotationsResult
	if err := json.Unmarshal([]byte(res.text(t)), &anns); err != nil {
		t.Fatal(err)
	}
	if anns.Count != 1 || anns.Annotations[0].ID != "a_0001" {
		t.Fatalf("annotations = %+v", anns)
	}

	// check：把工具栏压到分栏上，应当报出重叠。
	ops := []map[string]any{{
		"type": "move_resize", "page_id": "p_main", "node_id": "n_tree",
		"rect": map[string]any{"x": 0, "y": 0, "w": 1280, "h": 44},
	}}
	if res := h.callTool(3, ToolPatch, map[string]any{"summary": "overlap the toolbar", "ops": ops}); res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}
	res = h.callTool(4, ToolCheck, map[string]any{"page": "main_window"})
	if res.IsError {
		t.Fatalf("check = %s", res.text(t))
	}
	// wishframe_check 恒返回按页分组的报告（单页请求就是只有一页的集合）。
	var checkSet document.CheckSet
	if err := json.Unmarshal([]byte(res.text(t)), &checkSet); err != nil {
		t.Fatal(err)
	}
	if len(checkSet.Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(checkSet.Pages))
	}
	if report := checkSet.Pages[0]; report.Counts[document.IssueOverlaps] == 0 {
		t.Fatalf("check missed the overlap: %v", report.Counts)
	}

	// snapshot：返回 SVG 文本与尺寸。
	res = h.callTool(5, ToolSnapshot, map[string]any{"page": "main_window", "annotations": true})
	if res.IsError {
		t.Fatalf("snapshot = %s", res.text(t))
	}
	var snap bridge.SnapshotResult
	if err := json.Unmarshal([]byte(res.text(t)), &snap); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(snap.SVG, "<svg ") || snap.Width <= 0 || snap.Bytes != len(snap.SVG) {
		t.Fatalf("snapshot = %+v", snap)
	}

	// 错误路径：未知页面变成 isError，不中断会话。
	res = h.callTool(6, ToolCheck, map[string]any{"page": "nope"})
	if !res.IsError {
		t.Fatal("checking an unknown page must be a tool error")
	}
	if res := h.callTool(7, ToolPing, nil); res.IsError {
		t.Fatalf("session broke after the error: %s", res.text(t))
	}
}

// TestCheckToolGroupedShape wishframe_check 的多页形态。
func TestCheckToolGroupedShape(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// all=true → 按页分组的 CheckSet。
	res := h.callTool(1, ToolCheck, map[string]any{"all": true})
	if res.IsError {
		t.Fatalf("check all = %s", res.text(t))
	}
	var set document.CheckSet
	if err := json.Unmarshal([]byte(res.text(t)), &set); err != nil {
		t.Fatalf("grouped shape: %v", err)
	}
	if len(set.Pages) != 1 || set.Pages[0].PageID != "p_main" {
		t.Fatalf("pages = %+v", set.Pages)
	}

	// page=… → 也只有一页的集合（形状统一）。
	res = h.callTool(2, ToolCheck, map[string]any{"page": "main_window"})
	var single document.CheckSet
	if err := json.Unmarshal([]byte(res.text(t)), &single); err != nil {
		t.Fatalf("single shape: %v", err)
	}
	if len(single.Pages) != 1 || single.Pages[0].PageID != "p_main" {
		t.Fatalf("single = %+v", single)
	}
}

// TestToolCheckShapes wishframe_check 在默认（多页）与单页调用下都返回完整报告。
// 回归点：多页文档下默认调用曾返回 {"issues":null,"counts":null}，把问题藏起来。
func TestToolCheckShapes(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	h := newHarness(t, Config{
		Caller:   handlerCaller{h: bridge.NewHandler(backend)},
		Autosave: func(ctx context.Context) error { return backend.Save("") },
	})

	// 造出第二页，并让它在视口外有一个节点。
	ops := []map[string]any{
		{"type": "add_page", "page": map[string]any{
			"name": "settings", "viewport": map[string]any{"w": 480, "h": 320},
			"root_layout": map[string]any{"mode": "free"},
		}},
	}
	res := h.callTool(1, ToolPatch, map[string]any{"summary": "add page", "ops": ops})
	if res.IsError {
		t.Fatalf("add_page = %s", res.text(t))
	}
	ops = []map[string]any{{
		"type": "add_node", "page_id": "settings",
		"node": map[string]any{
			"id": "n_far", "name": "far", "kind": "text",
			"rect":  map[string]any{"x": 900, "y": 700, "w": 80, "h": 20},
			"props": map[string]any{"text": "off"},
		},
	}}
	if res := h.callTool(2, ToolPatch, map[string]any{"summary": "add far", "ops": ops}); res.IsError {
		t.Fatalf("add_node = %s", res.text(t))
	}

	// 默认调用（不带 page/pages/all）：按页分组的集合，两页都在。
	res = h.callTool(3, ToolCheck, map[string]any{})
	if res.IsError {
		t.Fatalf("check = %s", res.text(t))
	}
	body := res.text(t)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"pages", "errors", "warnings"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("keys %v lack %q (body = %s)", raw, key, body)
		}
	}
	if string(raw["pages"]) == "null" {
		t.Fatalf("pages is null: %s", body)
	}
	var set document.CheckSet
	if err := json.Unmarshal([]byte(body), &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Pages) < 2 {
		t.Fatalf("pages = %d, want every page", len(set.Pages))
	}
	found := false
	for _, p := range set.Pages {
		if p.Issues == nil || p.Counts == nil {
			t.Fatalf("page %q has null issues/counts", p.PageID)
		}
		if p.PageName == "settings" && p.Counts[document.IssueOutOfViewport] > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the out-of-viewport node on the new page was not reported: %+v", set.Pages)
	}

	// 单页调用：也只有一页的集合（形状统一）。
	res = h.callTool(4, ToolCheck, map[string]any{"page": "main_window"})
	if res.IsError {
		t.Fatalf("check single = %s", res.text(t))
	}
	var singleSet document.CheckSet
	if err := json.Unmarshal([]byte(res.text(t)), &singleSet); err != nil {
		t.Fatalf("single report: %v", err)
	}
	if len(singleSet.Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(singleSet.Pages))
	}
	if report := singleSet.Pages[0]; report.PageID != "p_main" || report.Issues == nil || report.Counts == nil {
		t.Fatalf("single report = %+v", report)
	}
}

// ── 0.4.0 盲测前补齐：schema / patch 的可选参数 / tree 过滤 ──────────────────

// TestToolSchemaMatchesCLI wishframe_schema 与 wf schema 必须逐字节同源，
// 否则"MCP 说能写"和"CLI 说能写"迟早会漂移（第 1 项）。
func TestToolSchemaMatchesCLI(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	if !contains(ToolNames, ToolSchema) {
		t.Fatalf("ToolNames lacks %q: %v", ToolSchema, ToolNames)
	}
	res := h.callTool(1, ToolSchema, nil)
	if res.IsError {
		t.Fatalf("schema = %s", res.text(t))
	}
	body := res.text(t)

	// 与 CLI 的 BuildSchema() 编码结果一致。
	want, err := bridge.MarshalSchema()
	if err != nil {
		t.Fatal(err)
	}
	var got, expected map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatal("wishframe_schema and wf schema disagree")
	}

	// 盲测报告点名的四项必须在内。
	if kinds, _ := got["kinds"].([]any); len(kinds) != 21 {
		t.Fatalf("kinds = %d, want 21", len(kinds))
	}
	if icons, _ := got["icons"].([]any); len(icons) < 20 {
		t.Fatalf("icons = %d, want at least 28", len(icons))
	}
	layout, _ := got["layout"].(map[string]any)
	if layout == nil || len(layout["fields"].([]any)) < 7 || len(layout["examples"].([]any)) < 2 {
		t.Fatalf("layout section incomplete: %v", layout)
	}
	if rule, _ := got["annotation_target_rule"].(string); !strings.Contains(rule, "node_id") {
		t.Fatalf("annotation target rule = %q", rule)
	}
	if example, _ := got["add_annotation_example"].(string); example == "" {
		t.Fatal("add_annotation_example missing")
	}
	// table 的 "|" 分列说明在内。
	found := false
	for _, k := range got["kinds"].([]any) {
		m := k.(map[string]any)
		if m["kind"] == "table" {
			sem, _ := m["items_semantics"].(string)
			found = strings.Contains(sem, "|")
		}
	}
	if !found {
		t.Fatal("table items_semantics does not mention the | separator")
	}
	// ops 示例齐全。
	if ops, _ := got["ops"].([]any); len(ops) < 15 {
		t.Fatalf("ops = %d, want all 15", len(ops))
	}
}

// TestToolPatchDryRun dry_run 不落盘、不产生修订，并返回预检事件（第 2 项）。
func TestToolPatchDryRun(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	h := newHarness(t, Config{
		Caller:   handlerCaller{h: bridge.NewHandler(backend)},
		Autosave: func(ctx context.Context) error { return backend.Save("") },
	})

	before := backend.Bus().Revision()
	ops := []map[string]any{{
		"type": "rename", "page_id": "p_main", "node_id": "n_tree", "name": "sidebar_v2",
	}}
	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "rename", "ops": ops, "dry_run": true,
	})
	if res.IsError {
		t.Fatalf("dry run = %s", res.text(t))
	}
	var preview bridge.PreviewResult
	if err := json.Unmarshal([]byte(res.text(t)), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Valid {
		t.Fatalf("preview rejected a valid batch: %+v", preview)
	}
	// 文档没变、也没有自动写盘。
	if got := backend.Bus().Revision(); got != before {
		t.Fatalf("dry run bumped the revision %d → %d", before, got)
	}
	if backend.saved != 0 {
		t.Fatalf("dry run triggered %d saves", backend.saved)
	}
	if node, ok := backend.Bus().Document().FindNodeByID("p_main", "n_tree"); !ok || node.Name == "sidebar_v2" {
		t.Fatal("dry run changed the document")
	}
}

// TestToolPatchErrorEnvelope 事务失败在两种模式下都是 isError + 同一组键
// （dry_run / valid:false / error），调用方不必写两套分支。
func TestToolPatchErrorEnvelope(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	ops := []map[string]any{{
		"type": "move_resize", "page_id": "p_main", "node_id": "n_tree",
		"rect": map[string]any{"x": 0, "y": 0, "w": -5, "h": 10},
	}}

	type envelope struct {
		DryRun bool   `json:"dry_run"`
		Valid  bool   `json:"valid"`
		Error  string `json:"error"`
	}
	for _, dry := range []bool{true, false} {
		res := h.callTool(1, ToolPatch, map[string]any{
			"summary": "bad size", "ops": ops, "dry_run": dry,
		})
		if !res.IsError {
			t.Fatalf("dry_run=%v: a rejected batch must be isError: %s", dry, res.text(t))
		}
		var env envelope
		if err := json.Unmarshal([]byte(res.text(t)), &env); err != nil {
			t.Fatalf("dry_run=%v: the error content is not JSON: %v (%s)", dry, err, res.text(t))
		}
		if env.DryRun != dry {
			t.Fatalf("dry_run=%v: envelope says dry_run=%v", dry, env.DryRun)
		}
		if env.Valid {
			t.Fatalf("dry_run=%v: an invalid batch was reported valid", dry)
		}
		if env.Error == "" {
			t.Fatalf("dry_run=%v: no reason in the envelope", dry)
		}
	}

	// 两种模式的键集合一致（dry_run 的失败多带 revision/event，是 PreviewResult）。
	keys := func(dry bool) map[string]bool {
		res := h.callTool(2, ToolPatch, map[string]any{
			"summary": "bad size", "ops": ops, "dry_run": dry,
		})
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(res.text(t)), &raw); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for k := range raw {
			out[k] = true
		}
		return out
	}
	real := keys(false)
	for _, want := range []string{"dry_run", "valid", "error"} {
		if !real[want] {
			t.Fatalf("the non-dry-run envelope lacks %q: %v", want, real)
		}
	}
	preview := keys(true)
	for k := range real {
		if !preview[k] {
			t.Fatalf("the dry-run envelope lacks %q (preview keys: %v)", k, preview)
		}
	}
}

// TestToolPatchCheck check 把体检结果附在 patch 结果里（第 2 项）。
func TestToolPatchCheck(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{
		Caller:   handlerCaller{h: bridge.NewHandler(backend)},
		Autosave: func(ctx context.Context) error { return nil },
	})

	// 造一个越界节点：体检必然报出来。
	ops := []map[string]any{{
		"type": "add_node", "page_id": "p_main",
		"node": map[string]any{
			"id": "n_far", "name": "far_away", "kind": "text",
			"rect":  map[string]any{"x": 1800, "y": 1200, "w": 80, "h": 20},
			"props": map[string]any{"text": "off canvas"},
		},
	}}
	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "add far", "ops": ops, "check": true,
	})
	if res.IsError {
		t.Fatalf("patch with check = %s", res.text(t))
	}
	var out struct {
		Revision int64             `json:"revision"`
		Check    document.CheckSet `json:"check"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &out); err != nil {
		t.Fatalf("result is not JSON: %v (%s)", err, res.text(t))
	}
	if out.Revision == 0 {
		t.Fatalf("the event is missing from the result: %s", res.text(t))
	}
	if len(out.Check.Pages) == 0 {
		t.Fatalf("no check report attached: %s", res.text(t))
	}
	found := false
	for _, p := range out.Check.Pages {
		if p.Counts[document.IssueOutOfViewport] > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the off-canvas node was not reported: %+v", out.Check.Pages)
	}
}

// TestToolPatchTopLevelPageID 顶层 page_id 作为省略时的默认值（第 2 项）。
func TestToolPatchTopLevelPageID(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// 加第二页，然后只在顶层指定它。
	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "add page",
		"ops": []map[string]any{{
			"type": "add_page",
			"page": map[string]any{"name": "settings", "viewport": map[string]any{"w": 480, "h": 320}},
		}},
	})
	if res.IsError {
		t.Fatalf("add page = %s", res.text(t))
	}

	// op 不带 page_id：应当继承顶层 page_id 落到第二页。
	ops := []map[string]any{{
		"type": "add_node",
		"node": map[string]any{
			"id": "n_dlg", "name": "dialog_root_child", "kind": "button",
			"rect": map[string]any{"x": 20, "y": 20, "w": 100, "h": 32},
		},
	}}
	res = h.callTool(2, ToolPatch, map[string]any{
		"summary": "child on the new page", "ops": ops, "page_id": "settings",
	})
	if res.IsError {
		t.Fatalf("patch with top-level page_id = %s", res.text(t))
	}
	doc := backend.Bus().Document()
	page, ok := doc.FindPage("settings")
	if !ok {
		t.Fatal("the second page is gone")
	}
	if _, found := page.FindNode("n_dlg"); !found {
		t.Fatalf("the node did not land on the defaulted page: %+v", page.Root)
	}
	// 第一页不受影响。
	if main, _ := doc.FindPage("p_main"); main != nil {
		if _, found := main.FindNode("n_dlg"); found {
			t.Fatal("the node also landed on the first page")
		}
	}
}

// TestToolTreeDepthAndKind depth / kind 过滤与 wf tree 语义一致（第 3 项）。
func TestToolTreeDepthAndKind(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// 完整树：n_root → (n_tb toolbar, n_tree tree)。
	res := h.callTool(1, ToolTree, map[string]any{"page": "main_window"})
	var full document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &full); err != nil {
		t.Fatal(err)
	}
	if len(full.Children) != 2 {
		t.Fatalf("fixture tree = %+v", full)
	}

	// depth=1：根 + 直接子节点，孙子被裁掉。
	res = h.callTool(2, ToolTree, map[string]any{"page": "main_window", "depth": 1})
	var shallow document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &shallow); err != nil {
		t.Fatal(err)
	}
	if len(shallow.Children) != 2 {
		t.Fatalf("depth=1 kept %d children", len(shallow.Children))
	}
	for _, c := range shallow.Children {
		if len(c.Children) != 0 {
			t.Fatalf("depth=1 kept grandchildren: %+v", c)
		}
	}

	// depth=0：只有根。
	res = h.callTool(3, ToolTree, map[string]any{"page": "main_window", "depth": 0})
	var rootOnly document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &rootOnly); err != nil {
		t.Fatal(err)
	}
	if len(rootOnly.Children) != 0 {
		t.Fatalf("depth=0 kept %d children", len(rootOnly.Children))
	}

	// kind=toolbar：只剩工具条，路径节点保留但只带命中后代。
	res = h.callTool(4, ToolTree, map[string]any{"page": "main_window", "kind": "toolbar"})
	var onlyToolbar document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &onlyToolbar); err != nil {
		t.Fatal(err)
	}
	if onlyToolbar.Kind != document.KindContainer {
		t.Fatalf("filtering dropped the root: %+v", onlyToolbar)
	}
	if len(onlyToolbar.Children) != 1 || onlyToolbar.Children[0].Kind != document.KindToolbar {
		t.Fatalf("kind filter = %+v", onlyToolbar.Children)
	}

	// 未知 kind：参数错误。
	res = h.callTool(5, ToolTree, map[string]any{"page": "main_window", "kind": "chart"})
	if !res.IsError {
		t.Fatal("an unknown kind was accepted")
	}
	if text := res.text(t); !strings.Contains(text, "unknown kind") {
		t.Fatalf("error = %q", text)
	}
	// 负 depth：参数错误。
	res = h.callTool(6, ToolTree, map[string]any{"page": "main_window", "depth": -1})
	if !res.IsError {
		t.Fatal("a negative depth was accepted")
	}
}

// contains 报告切片里是否含 want。
func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// TestToolInspectAcrossPages wishframe_inspect 省略 page 时遍历所有页面（P1 #3），
// 多页同名时给出候选页面而不是猜。
func TestToolInspectAcrossPages(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// fixture 的两页里都有 n_root 吗？用唯一名字验证"跨页查找生效"。
	doc := backend.Bus().Document()
	if len(doc.Pages) < 2 {
		// 造第二页：把一个节点放进去。
		res := h.callTool(1, ToolPatch, map[string]any{
			"summary": "add page",
			"ops": []map[string]any{{
				"type": "add_page",
				"page": map[string]any{"name": "second", "viewport": map[string]any{"w": 400, "h": 300}},
			}},
		})
		if res.IsError {
			t.Fatalf("add page = %s", res.text(t))
		}
		if res := h.callTool(2, ToolPatch, map[string]any{
			"summary": "node on second",
			"page_id": "second",
			"ops": []map[string]any{{
				"type": "add_node",
				"node": map[string]any{"id": "n_only", "name": "only_here", "kind": "button",
					"rect": map[string]any{"x": 10, "y": 10, "w": 90, "h": 30}},
			}},
		}); res.IsError {
			t.Fatalf("add node = %s", res.text(t))
		}
	}

	// 不传 page：也能找到（第二页上的节点）。
	res := h.callTool(3, ToolInspect, map[string]any{"target": "only_here"})
	if res.IsError {
		t.Fatalf("inspect without page = %s", res.text(t))
	}
	var ins bridge.InspectResult
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if ins.NodeID != "n_only" {
		t.Fatalf("inspect = %+v", ins)
	}

	// 造一个两页同名的节点：必须报错并列出候选。
	for _, pageID := range []string{"p_main", "second"} {
		if res := h.callTool(10, ToolPatch, map[string]any{
			"summary": "dup",
			"page_id": pageID,
			"ops": []map[string]any{{
				"type": "add_node",
				"node": map[string]any{"name": "shared", "kind": "text",
					"rect": map[string]any{"x": 5, "y": 5, "w": 50, "h": 20}},
			}},
		}); res.IsError {
			t.Fatalf("add dup on %s = %s", pageID, res.text(t))
		}
	}
	res = h.callTool(11, ToolInspect, map[string]any{"target": "shared"})
	if !res.IsError {
		t.Fatal("an ambiguous target was accepted")
	}
	body := res.text(t)
	if !strings.Contains(body, "p_main") || !strings.Contains(body, "second") {
		t.Fatalf("error = %q, want both candidate pages", body)
	}

	// 带上 page 就正常。
	res = h.callTool(12, ToolInspect, map[string]any{"target": "shared", "page": "p_main"})
	if res.IsError {
		t.Fatalf("inspect with page = %s", res.text(t))
	}
}

// TestToolInspectShowsStates 写完 set_state 后能通过 inspect 读回状态（P1 #5b）。
func TestToolInspectShowsStates(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "add state",
		"ops": []map[string]any{{
			"type": "set_state", "page_id": "p_main", "node_id": "n_tb", "activate": true,
			"state": map[string]any{"name": "compact", "text": "工具条"},
		}},
	})
	if res.IsError {
		t.Fatalf("set_state = %s", res.text(t))
	}

	res = h.callTool(2, ToolInspect, map[string]any{"target": "n_tb", "page": "p_main"})
	if res.IsError {
		t.Fatalf("inspect = %s", res.text(t))
	}
	var ins struct {
		ActiveState string                  `json:"active_state"`
		States      []document.StateSummary `json:"states"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if ins.ActiveState != "compact" || len(ins.States) != 1 || ins.States[0].Text != "工具条" {
		t.Fatalf("inspect states = %+v", ins)
	}

	// summary 里也能看到（页面级状态 + 节点级都走同一套明细）。
	res = h.callTool(3, ToolSummary, nil)
	if body := res.text(t); strings.Contains(body, `"states"`) {
		// 页面本身没定义状态时会省略字段，这里只要求不报错。
		t.Logf("summary carries states: %s", body)
	}
}

// TestToolPatchDryRunMarksItself dry_run 的返回显式带 dry_run:true（P1 #5c）。
func TestToolPatchDryRunMarksItself(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "probe", "dry_run": true,
		"ops": []map[string]any{{
			"type": "rename", "page_id": "p_main", "node_id": "n_tb", "name": "probed",
		}},
	})
	if res.IsError {
		t.Fatalf("dry run = %s", res.text(t))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.text(t)), &out); err != nil {
		t.Fatal(err)
	}
	if out["dry_run"] != true {
		t.Fatalf("dry_run = %v, want true in %s", out["dry_run"], res.text(t))
	}
	// 真实提交不带这个字段（它是"预检"的标志）。
	res = h.callTool(2, ToolPatch, map[string]any{
		"summary": "really rename",
		"ops": []map[string]any{{
			"type": "rename", "page_id": "p_main", "node_id": "n_tb", "name": "probed2",
		}},
	})
	if res.IsError {
		t.Fatalf("apply = %s", res.text(t))
	}
	var applied map[string]any
	if err := json.Unmarshal([]byte(res.text(t)), &applied); err != nil {
		t.Fatal(err)
	}
	if _, ok := applied["dry_run"]; ok {
		t.Fatalf("a real transaction reports dry_run: %s", res.text(t))
	}
}

// TestToolSchemaHasRenderAndCheckRules wishframe_schema 带上隐性规则（P1 #5a）。
func TestToolSchemaHasRenderAndCheckRules(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	res := h.callTool(1, ToolSchema, nil)
	if res.IsError {
		t.Fatalf("schema = %s", res.text(t))
	}
	var schema struct {
		RenderRules []bridge.SchemaRule `json:"render_rules"`
		CheckRules  []bridge.SchemaRule `json:"check_rules"`
		Icons       []string            `json:"icons"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.RenderRules) < 5 || len(schema.CheckRules) < 5 {
		t.Fatalf("rules = %d render / %d check", len(schema.RenderRules), len(schema.CheckRules))
	}
	keys := map[string]bool{}
	for _, r := range append(schema.RenderRules, schema.CheckRules...) {
		keys[r.Key] = true
	}
	for _, want := range []string{"caption_band", "text_metrics", "state_visible", "overlay_exempt"} {
		if !keys[want] {
			t.Fatalf("rule %q missing from the MCP schema", want)
		}
	}
	if len(schema.Icons) != 28 {
		t.Fatalf("icons = %d, want 28", len(schema.Icons))
	}
}

// TestToolsV05Additions v0.5 的四项能力在 MCP 上都能用：
// 字号档位、表格列宽/选中行、批注编辑删除、tree 的 query 搜索。
func TestToolsV05Additions(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	h := newHarness(t, Config{
		Caller:   handlerCaller{h: bridge.NewHandler(backend)},
		Autosave: func(ctx context.Context) error { return backend.Save("") },
	})

	// 1) 字号档位 + 表格列宽/选中行（一次事务里写进去）。
	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "visual",
		"ops": []map[string]any{
			{"type": "add_node", "page_id": "p_main", "node": map[string]any{
				"name": "kpi", "kind": "text", "rect": map[string]any{"x": 20, "y": 20, "w": 300, "h": 60},
				"props": map[string]any{"text": "42%", "font_size": "xl", "font_weight": "bold"},
			}},
			{"type": "add_node", "page_id": "p_main", "node": map[string]any{
				"name": "orders", "kind": "table", "rect": map[string]any{"x": 20, "y": 100, "w": 600, "h": 220},
				"props": map[string]any{
					"columns": []any{"文件", "模型"}, "items": []any{"a.wav|sensevoice-small"},
					"column_widths": []any{3, 1}, "selected_row": 0,
				},
			}},
		},
	})
	if res.IsError {
		t.Fatalf("patch visuals = %s", res.text(t))
	}
	// 读回确认两个新字段真的落地了。
	res = h.callTool(2, ToolInspect, map[string]any{"target": "kpi", "page": "p_main"})
	var ins bridge.InspectResult
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if ins.Node.Props.FontSize != "xl" || ins.Node.Props.FontWeight != "bold" {
		t.Fatalf("font tier = %+v", ins.Node.Props)
	}
	kpiID := ins.NodeID
	res = h.callTool(3, ToolInspect, map[string]any{"target": "orders", "page": "p_main"})
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if len(ins.Node.Props.ColumnWidths) != 2 || ins.Node.Props.SelectedRow == nil || *ins.Node.Props.SelectedRow != 0 {
		t.Fatalf("table props = %+v", ins.Node.Props)
	}
	tableID := ins.NodeID

	// 2) update_props merge：只改字重，文本与字号不丢。
	res = h.callTool(4, ToolPatch, map[string]any{
		"summary": "merge font",
		"ops": []map[string]any{{
			"type": "update_props", "page_id": "p_main", "node_id": kpiID, "merge": true,
			"props": map[string]any{"font_weight": "medium"},
		}},
	})
	if res.IsError {
		t.Fatalf("merge = %s", res.text(t))
	}
	res = h.callTool(5, ToolInspect, map[string]any{"target": "kpi", "page": "p_main"})
	if err := json.Unmarshal([]byte(res.text(t)), &ins); err != nil {
		t.Fatal(err)
	}
	if ins.Node.Props.Text != "42%" || ins.Node.Props.FontSize != "xl" {
		t.Fatalf("merge dropped untouched props: %+v", ins.Node.Props)
	}
	if ins.Node.Props.FontWeight != "medium" {
		t.Fatalf("merge did not apply font_weight: %+v", ins.Node.Props)
	}
	// 表格的属性不能被误改（校验按 kind 生效）。
	res = h.callTool(41, ToolPatch, map[string]any{
		"summary": "bad merge",
		"ops": []map[string]any{{
			"type": "update_props", "page_id": "p_main", "node_id": tableID, "merge": true,
			"props": map[string]any{"font_weight": "medium"},
		}},
	})
	if !res.IsError {
		t.Fatal("a table accepted font_weight; kind validation should reject it")
	}

	// 3) 批注编辑与删除。
	res = h.callTool(6, ToolPatch, map[string]any{
		"summary": "note",
		"ops": []map[string]any{{
			"type": "add_annotation",
			"annotation": map[string]any{
				"target": map[string]any{"node_id": "n_tree"},
				"kind":   "question", "body": "几行？",
			},
		}},
	})
	if res.IsError {
		t.Fatalf("annotate = %s", res.text(t))
	}
	res = h.callTool(7, ToolAnnotations, map[string]any{})
	var anns bridge.AnnotationsResult
	if err := json.Unmarshal([]byte(res.text(t)), &anns); err != nil {
		t.Fatal(err)
	}
	// fixture 里本来就有一条人类批注，按正文找我们刚加的那条。
	annID := ""
	for _, a := range anns.Annotations {
		if a.Body == "几行？" {
			annID = a.ID
		}
	}
	if annID == "" {
		t.Fatalf("the new annotation is missing: %+v", anns.Annotations)
	}
	before := anns.Count

	res = h.callTool(8, ToolPatch, map[string]any{
		"summary": "edit note",
		"ops": []map[string]any{{
			"type": "update_annotation", "annotation_id": annID, "body": "要 3 行",
		}},
	})
	if res.IsError {
		t.Fatalf("update annotation = %s", res.text(t))
	}
	res = h.callTool(9, ToolAnnotations, map[string]any{})
	if err := json.Unmarshal([]byte(res.text(t)), &anns); err != nil {
		t.Fatal(err)
	}
	edited := ""
	for _, a := range anns.Annotations {
		if a.ID == annID {
			edited = a.Body
		}
	}
	if edited != "要 3 行" {
		t.Fatalf("body = %q", edited)
	}

	res = h.callTool(10, ToolPatch, map[string]any{
		"summary": "drop note",
		"ops":     []map[string]any{{"type": "delete_annotation", "annotation_id": annID}},
	})
	if res.IsError {
		t.Fatalf("delete annotation = %s", res.text(t))
	}
	res = h.callTool(11, ToolAnnotations, map[string]any{})
	if err := json.Unmarshal([]byte(res.text(t)), &anns); err != nil {
		t.Fatal(err)
	}
	if anns.Count != before-1 {
		t.Fatalf("annotations = %d, want %d", anns.Count, before-1)
	}
	for _, a := range anns.Annotations {
		if a.ID == annID {
			t.Fatal("the annotation survived deletion")
		}
	}

	// 4) tree 的 query 搜索（跨页 / 单页）。
	res = h.callTool(12, ToolTree, map[string]any{"query": "42%"})
	if res.IsError {
		t.Fatalf("search = %s", res.text(t))
	}
	var found bridge.SearchResult
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count != 1 || found.Hits[0].Field != "text" && found.Hits[0].Field != "name" {
		t.Fatalf("search hits = %+v", found.Hits)
	}
	res = h.callTool(13, ToolTree, map[string]any{"query": "sensevoice", "page": "p_main"})
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count != 1 || found.Hits[0].Field != "items" {
		t.Fatalf("table cell search = %+v", found.Hits)
	}
	// 搜索模式下 depth/kind 不参与（返回的仍是命中列表）。
	res = h.callTool(14, ToolTree, map[string]any{"query": "orders", "depth": 1})
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatalf("search with depth should still return hits: %v (%s)", err, res.text(t))
	}
	if found.Count == 0 {
		t.Fatalf("search with depth lost the hits: %+v", found)
	}
}

// TestToolSchemaSections wishframe_schema 支持按节拉取，未知节点名报错。
func TestToolSchemaSections(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	full := h.callTool(1, ToolSchema, nil)
	if full.IsError {
		t.Fatalf("schema = %s", full.text(t))
	}
	var whole map[string]json.RawMessage
	if err := json.Unmarshal([]byte(full.text(t)), &whole); err != nil {
		t.Fatal(err)
	}

	overview := h.callTool(2, ToolSchema, map[string]any{"section": "overview"})
	if overview.IsError {
		t.Fatalf("overview = %s", overview.text(t))
	}
	var ov map[string]json.RawMessage
	if err := json.Unmarshal([]byte(overview.text(t)), &ov); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"kinds", "ops", "render_rules"} {
		if _, ok := ov[key]; ok {
			t.Fatalf("the overview slice carries %q", key)
		}
	}
	if _, ok := ov["icons"]; !ok {
		t.Fatal("the overview slice lacks icons")
	}
	// 每个分片都明显小于全量。
	if len(overview.text(t)) >= len(full.text(t))/2 {
		t.Fatalf("overview is %d bytes vs %d for the whole", len(overview.text(t)), len(full.text(t)))
	}

	// 未知分片是工具错误，且列出合法值。
	bad := h.callTool(3, ToolSchema, map[string]any{"section": "nope"})
	if !bad.IsError {
		t.Fatal("an unknown section was accepted")
	}
	if body := bad.text(t); !strings.Contains(body, "overview") {
		t.Fatalf("error = %q, want the valid sections", body)
	}

	// all 与默认一致。
	all := h.callTool(4, ToolSchema, map[string]any{"section": "all"})
	if all.text(t) != full.text(t) {
		t.Fatal("section=all differs from the default")
	}
}

// TestToolTreeQuerySearch tree 的 query 在 MCP 上返回命中列表。
func TestToolTreeQuerySearch(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	res := h.callTool(1, ToolTree, map[string]any{"query": "sidebar"})
	if res.IsError {
		t.Fatalf("search = %s", res.text(t))
	}
	var found bridge.SearchResult
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count == 0 || found.Hits[0].NodeID != "n_tree" {
		t.Fatalf("hits = %+v", found.Hits)
	}
	if found.Hits[0].Path == "" || found.Hits[0].Field == "" {
		t.Fatalf("hit lacks path/field: %+v", found.Hits[0])
	}
}

// TestToolPatchSetStateHidden set_state 的 hidden 名单经 MCP 生效；
// 写成名字会得到带正确 id 的错误。
func TestToolPatchSetStateHidden(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	// 先加一个容器，作为状态宿主（它的直接子节点才是名单的合法取值）。
	res := h.callTool(1, ToolPatch, map[string]any{
		"summary": "panel",
		"ops": []map[string]any{
			{"type": "add_node", "page_id": "p_main", "node": map[string]any{
				"id": "n_panel", "name": "panel", "kind": "container",
				"rect": map[string]any{"x": 10, "y": 10, "w": 300, "h": 200},
			}},
			{"type": "add_node", "page_id": "p_main", "parent_id": "n_panel", "node": map[string]any{
				"id": "n_keep", "name": "keep", "kind": "text",
				"rect": map[string]any{"x": 20, "y": 20, "w": 100, "h": 20},
			}},
			{"type": "add_node", "page_id": "p_main", "parent_id": "n_panel", "node": map[string]any{
				"id": "n_drop", "name": "drop", "kind": "text",
				"rect": map[string]any{"x": 20, "y": 50, "w": 100, "h": 20},
			}},
		},
	})
	if res.IsError {
		t.Fatalf("seed = %s", res.text(t))
	}

	// 写名字：错误里带正确 ID。
	res = h.callTool(2, ToolPatch, map[string]any{
		"summary": "bad state",
		"ops": []map[string]any{{
			"type": "set_state", "page_id": "p_main", "node_id": "n_panel", "activate": true,
			"state": map[string]any{"name": "lean", "hidden": []any{"drop"}},
		}},
	})
	if !res.IsError {
		t.Fatal("a name in hidden was accepted")
	}
	if body := res.text(t); !strings.Contains(body, "n_drop") {
		t.Fatalf("error = %q, want the correct id", body)
	}

	// 写 ID：生效并可从 tree 读回。
	res = h.callTool(3, ToolPatch, map[string]any{
		"summary": "lean state",
		"ops": []map[string]any{{
			"type": "set_state", "page_id": "p_main", "node_id": "n_panel", "activate": true,
			"state": map[string]any{"name": "lean", "hidden": []any{"n_drop"}},
		}},
	})
	if res.IsError {
		t.Fatalf("valid hidden = %s", res.text(t))
	}
	res = h.callTool(4, ToolTree, map[string]any{"page": "main_window"})
	var tree document.TreeNode
	if err := json.Unmarshal([]byte(res.text(t)), &tree); err != nil {
		t.Fatal(err)
	}
	var panel *document.TreeNode
	var walk func(n *document.TreeNode)
	walk = func(n *document.TreeNode) {
		if n.ID == "n_panel" {
			panel = n
			return
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
	}
	walk(&tree)
	if panel == nil || len(panel.States) != 1 || len(panel.States[0].Hidden) != 1 {
		t.Fatalf("panel states = %+v", panel)
	}
	if panel.States[0].Hidden[0] != "n_drop" {
		t.Fatalf("hidden = %v", panel.States[0].Hidden)
	}
}

// TestToolArgumentsRejectUnknownFields MCP 参数里的未知字段必须报错（B-01）。
func TestToolArgumentsRejectUnknownFields(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	cases := []struct {
		name, tool, want string
		args             map[string]any
	}{
		{"patch 顶层", ToolPatch, "colour", map[string]any{
			"summary": "x", "colour": "red",
			"ops": []map[string]any{{"type": "rename", "page_id": "p_main",
				"node_id": "n_tree", "name": "x"}},
		}},
		{"node 上的键", ToolPatch, "title", map[string]any{
			"summary": "x",
			"ops": []map[string]any{{"type": "add_node", "page_id": "p_main",
				"node": map[string]any{"name": "n", "kind": "text", "title": "hi",
					"rect": map[string]any{"x": 0, "y": 0, "w": 1, "h": 1}}}},
		}},
		{"props 上的键", ToolPatch, "fontSize", map[string]any{
			"summary": "x",
			"ops": []map[string]any{{"type": "update_props", "page_id": "p_main",
				"node_id": "n_tree", "props": map[string]any{"fontSize": "lg"}}},
		}},
		{"tree 的未知参数", ToolTree, "colour", map[string]any{
			"page": "main_window", "colour": "red",
		}},
	}
	for _, tc := range cases {
		res := h.callTool(1, tc.tool, tc.args)
		if !res.IsError {
			t.Fatalf("%s: the unknown field was accepted: %s", tc.name, res.text(t))
		}
		if body := res.text(t); !strings.Contains(body, tc.want) {
			t.Fatalf("%s: error = %q, want it to name %q", tc.name, body, tc.want)
		}
	}

	// 空 arguments 与合法参数仍然好用。
	if res := h.callTool(2, ToolSummary, nil); res.IsError {
		t.Fatalf("summary with no arguments: %s", res.text(t))
	}
	if res := h.callTool(3, ToolTree, map[string]any{"page": "main_window", "depth": 1}); res.IsError {
		t.Fatalf("a valid tree call: %s", res.text(t))
	}
}
