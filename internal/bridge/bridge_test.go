package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── 测试夹具 ────────────────────────────────────────────────────────────────

// stubBackend 是 Bridge 的最小后端：一份内存文档 + 真实的 JSON 存储。
type stubBackend struct {
	mu    sync.Mutex
	bus   *command.Bus
	path  string
	store storage.Store
	saves []string
}

func (b *stubBackend) Bus() *command.Bus { return b.bus }

func (b *stubBackend) FilePath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.path
}

func (b *stubBackend) Save(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if path == "" {
		path = b.path
	}
	if err := b.store.Save(path, b.bus.Document()); err != nil {
		return err
	}
	b.path = path
	b.saves = append(b.saves, path)
	return nil
}

func (b *stubBackend) saveCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.saves)
}

// fixtureDoc 构造一份小而有代表性的文档：两页、若干容器与部件、一条批注。
func fixtureDoc(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("Bridge Fixture")
	doc.Pages = []document.Page{
		{
			ID: "p_main", Name: "main_window", Viewport: document.Viewport{W: 1280, H: 800},
			Root: &document.Node{
				ID: "n_root", Name: "window_root", Kind: document.KindContainer,
				Rect: document.Rect{W: 1280, H: 800},
				Children: []*document.Node{
					{
						ID: "n_tb", Name: "top_toolbar", Kind: document.KindToolbar,
						Rect:     document.Rect{X: 0, Y: 0, W: 1280, H: 44},
						Props:    &document.NodeProps{Items: []string{"Open", "Save"}},
						Layout:   nil,
						States:   nil,
						Children: nil,
					},
					{
						ID: "n_body", Name: "workspace_split", Kind: document.KindSplitPane,
						Rect:  document.Rect{X: 0, Y: 44, W: 1280, H: 712},
						Props: &document.NodeProps{Direction: "horizontal", Ratio: 0.25},
						Children: []*document.Node{
							{
								ID: "n_tree", Name: "sidebar_tree", Kind: document.KindTree,
								Rect: document.Rect{X: 0, Y: 44, W: 320, H: 712},
							},
						},
					},
				},
			},
		},
		{
			ID: "p_dlg", Name: "settings_dialog", Viewport: document.Viewport{W: 480, H: 320},
			Root: &document.Node{
				ID: "n_dlg", Name: "dialog_root", Kind: document.KindModal,
				Rect: document.Rect{W: 480, H: 320},
			},
		},
	}
	doc.Annotations = []document.Annotation{{
		ID: "a_0001", Author: document.AuthorHuman, Kind: document.AnnotationBehavior,
		Body: "双击直接改名", Status: document.StatusOpen,
		Target: document.AnnotationTarget{NodeID: "n_tree", PageID: "p_main"},
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return doc
}

func newTestBackend(t *testing.T) *stubBackend {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.wishframe.json")
	b := &stubBackend{
		bus:   command.NewBus(fixtureDoc(t)),
		path:  path,
		store: storage.NewJSONFileStore(),
	}
	return b
}

// rpc 是对 Handler 的一次调用，返回解码后的结果与原始响应。
func rpc(t *testing.T, h *Handler, method string, params any) (Response, json.RawMessage) {
	t.Helper()
	req := Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatalf("marshal params for %s: %v", method, err)
		}
		req.Params = raw
	}
	resp := h.Handle(req)
	if resp.JSONRPC != JSONRPCVersion {
		t.Fatalf("%s: jsonrpc = %q", method, resp.JSONRPC)
	}
	if string(resp.ID) != "1" {
		t.Fatalf("%s: id = %s, want 1", method, resp.ID)
	}
	if resp.Error != nil {
		t.Fatalf("%s: unexpected error %v", method, resp.Error)
	}
	if resp.Result == nil {
		t.Fatalf("%s: nil result", method)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatalf("%s: marshal result: %v", method, err)
	}
	return resp, raw
}

// ── Handler ─────────────────────────────────────────────────────────────────

func TestPing(t *testing.T) {
	b := newTestBackend(t)
	_, raw := rpc(t, NewHandler(b), MethodPing, nil)

	var got PingResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.PID <= 0 {
		t.Fatalf("pid = %d", got.PID)
	}
	if got.Revision != 0 {
		t.Fatalf("revision = %d, want 0", got.Revision)
	}
	if got.FilePath != b.FilePath() {
		t.Fatalf("file_path = %q, want %q", got.FilePath, b.FilePath())
	}
	if got.Version == "" {
		t.Fatal("version is empty")
	}
}

func TestSummary(t *testing.T) {
	b := newTestBackend(t)
	_, raw := rpc(t, NewHandler(b), MethodSummary, nil)

	var got document.Summary
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.PageCount != 2 {
		t.Fatalf("page_count = %d, want 2", got.PageCount)
	}
	if got.OpenAnnotationCount != 1 {
		t.Fatalf("open_annotation_count = %d, want 1", got.OpenAnnotationCount)
	}
	if got.Revision != 0 {
		t.Fatalf("revision = %d", got.Revision)
	}
}

func TestTreeDefaultsToFirstPageAndAcceptsName(t *testing.T) {
	h := NewHandler(newTestBackend(t))

	_, raw := rpc(t, h, MethodTree, nil)
	var def document.TreeNode
	if err := json.Unmarshal(raw, &def); err != nil {
		t.Fatal(err)
	}
	if def.ID != "n_root" {
		t.Fatalf("default tree root = %q, want n_root", def.ID)
	}

	// 传页面名与页面 ID 都必须命中同一页。
	for _, page := range []string{"settings_dialog", "p_dlg"} {
		_, raw := rpc(t, h, MethodTree, TreeParams{Page: page})
		var tree document.TreeNode
		if err := json.Unmarshal(raw, &tree); err != nil {
			t.Fatal(err)
		}
		if tree.ID != "n_dlg" {
			t.Fatalf("page %q tree root = %q, want n_dlg", page, tree.ID)
		}
	}

	// 方位标签必须派生出来，且批注计数可见。
	_, raw = rpc(t, h, MethodTree, TreeParams{Page: "p_main"})
	var main document.TreeNode
	if err := json.Unmarshal(raw, &main); err != nil {
		t.Fatal(err)
	}
	if len(main.Children) != 2 {
		t.Fatalf("children = %d, want 2", len(main.Children))
	}
	if main.Children[0].SpatialHint != document.SpatialTopBar {
		t.Fatalf("toolbar hint = %q, want %q", main.Children[0].SpatialHint, document.SpatialTopBar)
	}
}

func TestInspectByNameAndByID(t *testing.T) {
	h := NewHandler(newTestBackend(t))

	byName, raw := rpc(t, h, MethodInspect, InspectParams{Target: "sidebar_tree"})
	if byName.Error != nil {
		t.Fatal(byName.Error)
	}
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.NodeID != "n_tree" {
		t.Fatalf("node_id = %q, want n_tree", got.NodeID)
	}
	if got.ParentID != "n_body" || got.ParentName != "workspace_split" {
		t.Fatalf("parent = %q/%q", got.ParentID, got.ParentName)
	}
	if got.SpatialHint != document.SpatialLeftSidebar {
		t.Fatalf("hint = %q, want %q", got.SpatialHint, document.SpatialLeftSidebar)
	}
	if len(got.Annotations) != 1 || got.Annotations[0].ID != "a_0001" {
		t.Fatalf("annotations = %+v", got.Annotations)
	}
	if got.Node == nil || got.Node.Kind != document.KindTree {
		t.Fatalf("node = %+v", got.Node)
	}

	byID, raw := rpc(t, h, MethodInspect, InspectParams{Target: "n_tree", Page: "main_window"})
	if byID.Error != nil {
		t.Fatal(byID.Error)
	}
	var got2 InspectResult
	if err := json.Unmarshal(raw, &got2); err != nil {
		t.Fatal(err)
	}
	if got2.NodeID != got.NodeID {
		t.Fatalf("by id = %q, by name = %q", got2.NodeID, got.NodeID)
	}

	// 未知目标与未知页面都要给出 not found。
	resp := h.Handle(mkRequest(t, MethodInspect, InspectParams{Target: "nope"}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown node err = %+v", resp.Error)
	}
	resp = h.Handle(mkRequest(t, MethodInspect, InspectParams{Target: "n_tree", Page: "nope"}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown page err = %+v", resp.Error)
	}
}

func TestInspectRequiresTarget(t *testing.T) {
	h := NewHandler(newTestBackend(t))
	resp := h.Handle(mkRequest(t, MethodInspect, InspectParams{}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("err = %+v, want invalid params", resp.Error)
	}
}

func TestApplyForcesAgentAuthor(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	moved := document.Rect{X: 0, Y: 44, W: 360, H: 712}
	_, raw := rpc(t, h, MethodApply, ApplyParams{
		Summary: "agent widens the sidebar",
		Ops: []command.Op{{
			Type: command.OpMoveResize, PageID: "p_main", NodeID: "n_tree", Rect: &moved,
		}},
	})
	var ev command.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Author != document.AuthorAgent {
		t.Fatalf("author = %q, want agent", ev.Author)
	}
	if ev.Revision != 1 {
		t.Fatalf("revision = %d, want 1", ev.Revision)
	}
	if len(ev.ChangedNodeIDs) != 1 || ev.ChangedNodeIDs[0] != "n_tree" {
		t.Fatalf("changed = %v", ev.ChangedNodeIDs)
	}
}

func TestApplyRollsBackOnInvalidOp(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)
	before := b.Bus().Document()

	// 第二个 op 改名撞车（与已有节点同名）：整批必须回滚。
	resp := h.Handle(mkRequest(t, MethodApply, ApplyParams{
		Summary: "bad batch",
		Ops: []command.Op{
			{Type: command.OpMoveResize, PageID: "p_main", NodeID: "n_tree",
				Rect: &document.Rect{X: 1, Y: 2, W: 3, H: 4}},
			{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "top_toolbar"},
		},
	}))
	if resp.Error == nil {
		t.Fatal("expected an error")
	}
	if resp.Error.Code != CodeRollback {
		t.Fatalf("code = %d, want %d (rollback)", resp.Error.Code, CodeRollback)
	}
	if resp.Error.Data == nil || resp.Error.Data.Reason == "" {
		t.Fatalf("error data = %+v, want a reason", resp.Error.Data)
	}
	if b.Bus().Revision() != 0 {
		t.Fatalf("revision = %d, want 0 after rollback", b.Bus().Revision())
	}
	after := b.Bus().Document()
	tree, ok := after.Pages[0].FindNode("n_tree")
	if !ok {
		t.Fatal("node vanished despite rollback")
	}
	if tree.Rect.W != 320 || tree.Name != "sidebar_tree" {
		t.Fatalf("node changed despite rollback: %+v", tree)
	}
	if len(after.Annotations) != len(before.Annotations) {
		t.Fatal("annotations changed despite rollback")
	}
}

func TestApplyEmptyAndUnknownTargets(t *testing.T) {
	h := NewHandler(newTestBackend(t))

	resp := h.Handle(mkRequest(t, MethodApply, ApplyParams{Summary: "empty"}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("empty ops err = %+v", resp.Error)
	}

	resp = h.Handle(mkRequest(t, MethodApply, ApplyParams{
		Summary: "unknown node",
		Ops:     []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_ghost", Name: "x"}},
	}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown node err = %+v", resp.Error)
	}
}

func TestDiffTracksHumanAndAgentEdits(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// 人类移动一次。
	if _, err := b.Bus().Apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "human drags the toolbar",
		Ops: []command.Op{{
			Type: command.OpMoveResize, PageID: "p_main", NodeID: "n_tb",
			Rect: &document.Rect{X: 0, Y: 0, W: 1280, H: 48},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// 智能体改名一次。
	_, raw := rpc(t, h, MethodApply, ApplyParams{
		Summary: "agent renames the tree",
		Ops:     []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "outline_tree"}},
	})
	var ev command.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}

	_, raw = rpc(t, h, MethodDiff, DiffParams{SinceRevision: 0})
	var diff document.DocumentDiff
	if err := json.Unmarshal(raw, &diff); err != nil {
		t.Fatal(err)
	}
	if diff.BeforeRevision != 0 || diff.AfterRevision != 2 {
		t.Fatalf("revisions = %d → %d, want 0 → 2", diff.BeforeRevision, diff.AfterRevision)
	}
	names := make(map[string]bool)
	for _, n := range diff.ChangedNodes {
		names[n.Name] = true
	}
	if !names["top_toolbar"] || !names["outline_tree"] {
		t.Fatalf("changed nodes = %+v", diff.ChangedNodes)
	}

	// 从最新修订开始读 → 空 diff。
	_, raw = rpc(t, h, MethodDiff, DiffParams{SinceRevision: 2})
	var empty document.DocumentDiff
	if err := json.Unmarshal(raw, &empty); err != nil {
		t.Fatal(err)
	}
	if !empty.IsEmpty() {
		t.Fatalf("diff = %+v, want empty", empty)
	}

	// 超前修订号 → 参数错误。
	resp := h.Handle(mkRequest(t, MethodDiff, DiffParams{SinceRevision: 99}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("ahead err = %+v", resp.Error)
	}
}

func TestSaveWritesThroughBackend(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)
	path := filepath.Join(t.TempDir(), "saved.wishframe.json")

	_, raw := rpc(t, h, MethodSave, SaveParams{Path: path})
	var got SaveResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Path != path {
		t.Fatalf("path = %q, want %q", got.Path, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}
	if b.saveCount() != 1 {
		t.Fatalf("save count = %d, want 1", b.saveCount())
	}

	// 不传 path 时写回后端当前文件（Save 成功后当前路径会跟着变）。
	rpc(t, h, MethodSave, nil)
	if _, err := os.Stat(b.FilePath()); err != nil {
		t.Fatalf("default save missing: %v", err)
	}
	if b.saveCount() != 2 {
		t.Fatalf("save count = %d, want 2", b.saveCount())
	}
}

func TestSaveWithoutPathFails(t *testing.T) {
	b := &stubBackend{bus: command.NewBus(fixtureDoc(t)), store: storage.NewJSONFileStore()}
	resp := NewHandler(b).Handle(mkRequest(t, MethodSave, nil))
	if resp.Error == nil || resp.Error.Code != CodeUnavailable {
		t.Fatalf("err = %+v, want unavailable", resp.Error)
	}
}

func TestProtocolErrors(t *testing.T) {
	h := NewHandler(newTestBackend(t))

	// 未知方法。
	resp := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: "doc.nope"})
	if resp.Error == nil || resp.Error.Code != CodeMethodNotFound {
		t.Fatalf("unknown method err = %+v", resp.Error)
	}
	if resp.Error.Data == nil || resp.Error.Data.Method != "doc.nope" {
		t.Fatalf("error data = %+v", resp.Error.Data)
	}

	// 空方法名。
	resp = h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1")})
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("empty method err = %+v", resp.Error)
	}

	// 版本不符。
	resp = h.Handle(Request{JSONRPC: "1.0", ID: json.RawMessage("1"), Method: MethodPing})
	if resp.Error == nil || resp.Error.Code != CodeInvalidRequest {
		t.Fatalf("bad version err = %+v", resp.Error)
	}

	// 参数类型错误。
	resp = h.Handle(Request{
		JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: MethodDiff,
		Params: json.RawMessage(`{"since_revision":"not-a-number"}`),
	})
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("bad params err = %+v", resp.Error)
	}

	// 缺省参数等价于空参数（ping 不需要参数）。
	if _, raw := rpc(t, h, MethodPing, nil); len(raw) == 0 {
		t.Fatal("ping with no params failed")
	}
}

func TestHandleNilAndEmptyJSONRPCVersionAccepted(t *testing.T) {
	h := NewHandler(newTestBackend(t))
	// 宽松接受空版本号：stdin 拼出来的请求常常省掉它。
	resp := h.Handle(Request{ID: json.RawMessage("1"), Method: MethodPing})
	if resp.Error != nil {
		t.Fatalf("err = %v", resp.Error)
	}
}

// ── HTTP 服务 ───────────────────────────────────────────────────────────────

func startTestServer(t *testing.T) (*Server, *stubBackend) {
	t.Helper()
	b := newTestBackend(t)
	srv, err := Start(b, t.TempDir())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, b
}

func TestServerRequiresToken(t *testing.T) {
	srv, _ := startTestServer(t)
	addr := srv.Addr()

	// 无 token。
	resp, err := http.Post("http://"+addr+PathRPC, "application/json",
		stringReader(`{"jsonrpc":"2.0","id":1,"method":"bridge.ping"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	var body Response
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error == nil || body.Error.Code != CodeUnauthorized {
		t.Fatalf("error = %+v", body.Error)
	}

	// 错误 token。
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+PathRPC, stringReader(`{}`))
	req.Header.Set(HeaderToken, "wrong")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp2.Body.Close() }()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp2.StatusCode)
	}

	// 正确 token。
	c := NewClient(srv.Discovery())
	if _, err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping with token: %v", err)
	}
}

func TestServerRejectsNonPost(t *testing.T) {
	srv, _ := startTestServer(t)
	resp, err := http.Get("http://" + srv.Addr() + PathRPC)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
}

func TestServerParseErrorIsJSONRPC(t *testing.T) {
	srv, _ := startTestServer(t)
	req, _ := http.NewRequest(http.MethodPost, "http://"+srv.Addr()+PathRPC, stringReader(`{not json`))
	req.Header.Set(HeaderToken, srv.Discovery().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body Response
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error == nil || body.Error.Code != CodeParseError {
		t.Fatalf("error = %+v", body.Error)
	}
}

func TestServerAllMethodsOverHTTP(t *testing.T) {
	srv, b := startTestServer(t)
	c := NewClient(srv.Discovery())
	ctx := context.Background()

	ping, err := c.Ping(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ping.Revision != 0 || ping.FilePath != b.FilePath() {
		t.Fatalf("ping = %+v", ping)
	}

	sum, err := c.Summary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.PageCount != 2 {
		t.Fatalf("summary = %+v", sum)
	}

	tree, err := c.Tree(ctx, "p_main")
	if err != nil {
		t.Fatal(err)
	}
	if tree.ID != "n_root" {
		t.Fatalf("tree = %+v", tree)
	}

	inspect, err := c.Inspect(ctx, "p_main", "top_toolbar")
	if err != nil {
		t.Fatal(err)
	}
	if inspect.NodeID != "n_tb" || inspect.ParentID != "n_root" {
		t.Fatalf("inspect = %+v", inspect)
	}

	ev, err := c.Apply(ctx, "agent moves the toolbar", []command.Op{{
		Type: command.OpMoveResize, PageID: "p_main", NodeID: "n_tb",
		Rect: &document.Rect{X: 0, Y: 0, W: 1280, H: 52},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Author != document.AuthorAgent || ev.Revision != 1 {
		t.Fatalf("event = %+v", ev)
	}

	diff, err := c.Diff(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.ChangedNodes) != 1 || diff.ChangedNodes[0].Name != "top_toolbar" {
		t.Fatalf("diff = %+v", diff)
	}

	saved, err := c.Save(ctx, filepath.Join(t.TempDir(), "out.wishframe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 1 {
		t.Fatalf("save = %+v", saved)
	}

	// 未授权客户端拿不到任何数据。
	bad := NewClientFor(srv.Addr(), "nope")
	if _, err := bad.Summary(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestServerActivityHook(t *testing.T) {
	b := newTestBackend(t)
	srv, err := Start(b, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	var mu sync.Mutex
	var seen []time.Time
	srv.OnActivity(func(at time.Time) {
		mu.Lock()
		seen = append(seen, at)
		mu.Unlock()
	})

	c := NewClient(srv.Discovery())
	if _, err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Summary(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	n := len(seen)
	mu.Unlock()
	if n != 2 {
		t.Fatalf("activity callbacks = %d, want 2", n)
	}
	if got := srv.Requests(); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
}

func TestServerConcurrentCalls(t *testing.T) {
	srv, _ := startTestServer(t)
	c := NewClient(srv.Discovery())
	ctx := context.Background()

	const workers, rounds = 8, 12
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < rounds; j++ {
				if _, err := c.Summary(ctx); err != nil {
					errs <- fmt.Errorf("worker %d summary: %w", i, err)
					return
				}
				// 按 ID 查询：并发的改名会让语义名不断变化。
				if _, err := c.Inspect(ctx, "", "n_tree"); err != nil {
					errs <- fmt.Errorf("worker %d inspect: %w", i, err)
					return
				}
				// 并发写：命令总线保证整批原子，任何一批要么生效要么报错。
				_, err := c.Apply(ctx, fmt.Sprintf("worker %d move %d", i, j), []command.Op{{
					Type: command.OpRename, PageID: "p_main", NodeID: "n_tree",
					Name: fmt.Sprintf("tree_%d_%d", i, j),
				}})
				if err != nil {
					errs <- fmt.Errorf("worker %d apply: %w", i, err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

// ── 发现文件 ────────────────────────────────────────────────────────────────

func TestDiscoveryRoundTripAndClose(t *testing.T) {
	dir := t.TempDir()
	srv, err := Start(newTestBackend(t), dir)
	if err != nil {
		t.Fatal(err)
	}

	path := DiscoveryPath(dir)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("discovery file missing: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("perm = %o, want 600", perm)
		}
	}
	if srv.DiscoveryPath() != path {
		t.Fatalf("DiscoveryPath = %q, want %q", srv.DiscoveryPath(), path)
	}

	d, err := ReadDiscovery(path)
	if err != nil {
		t.Fatal(err)
	}
	if d.Addr != srv.Addr() || len(d.Token) < 32 {
		t.Fatalf("discovery = %+v", d)
	}
	if d.URL() != "http://"+srv.Addr()+PathRPC {
		t.Fatalf("url = %q", d.URL())
	}

	found, err := FindBridge(dir)
	if err != nil {
		t.Fatalf("FindBridge: %v", err)
	}
	if found.Addr != d.Addr {
		t.Fatalf("found = %+v, want %+v", found, d)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !srv.Closed() {
		t.Fatal("server not closed")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("discovery file still present: %v", err)
	}
	// 重复关闭是安全的。
	if err := srv.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestFindBridgeCleansStaleFile(t *testing.T) {
	dir := t.TempDir()

	// 指向一个已经关闭的端口：连接必然失败。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	if _, err := WriteDiscovery(dir, Discovery{
		PID: os.Getpid(), Addr: addr, Token: "deadbeef", StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := FindBridge(dir); !errors.Is(err, ErrNoBridge) {
		t.Fatalf("FindBridge = %v, want ErrNoBridge", err)
	}
	if _, err := os.Stat(DiscoveryPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale discovery file was not cleaned up")
	}

	// 空目录同样返回 ErrNoBridge。
	empty := t.TempDir()
	if _, err := FindBridge(empty); !errors.Is(err, ErrNoBridge) {
		t.Fatalf("empty dir = %v, want ErrNoBridge", err)
	}

	// Cleanup 对空目录不报错、不删除。
	removed, err := Cleanup(empty)
	if err != nil || removed {
		t.Fatalf("Cleanup(empty) = %v, %v", removed, err)
	}
}

func TestWriteDiscoveryValidation(t *testing.T) {
	dir := t.TempDir()
	if _, err := WriteDiscovery(dir, Discovery{Addr: "127.0.0.1:1"}); !errors.Is(err, ErrInvalidDiscovery) {
		t.Fatalf("err = %v, want ErrInvalidDiscovery", err)
	}
	if _, err := WriteDiscovery(dir, Discovery{PID: 1, Token: "t", Addr: "not-an-addr"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := ReadDiscovery(DiscoveryPath(dir)); !errors.Is(err, ErrInvalidDiscovery) {
		t.Fatalf("read bad addr = %v, want ErrInvalidDiscovery", err)
	}
	// 坏内容同样被识别为无效。
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDiscovery(bad); !errors.Is(err, ErrInvalidDiscovery) {
		t.Fatalf("read bad json = %v, want ErrInvalidDiscovery", err)
	}
}

func TestRemoveDiscoveryMissingIsNil(t *testing.T) {
	if err := RemoveDiscovery(filepath.Join(t.TempDir(), "nope.json")); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

// ── 小工具 ──────────────────────────────────────────────────────────────────

func mkRequest(t *testing.T, method string, params any) Request {
	t.Helper()
	req := Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		req.Params = raw
	}
	return req
}

func stringReader(s string) io.Reader { return strings.NewReader(s) }

// ── 自动布局计算结果 ────────────────────────────────────────────────────────

// TestInspectReportsComputedRect 自动布局容器下的部件，其"声明位置"与
// "最终落点"可能不同：node.inspect 要把计算结果一并给出。
func TestInspectReportsComputedRect(t *testing.T) {
	doc := fixtureDoc(t)
	// 把 body 改成横向自动布局：工具栏与侧栏会被重排。
	body, ok := doc.Pages[0].FindNode("n_body")
	if !ok {
		t.Fatal("fixture node missing")
	}
	body.Layout = &document.Layout{Mode: document.LayoutRow, Padding: 12, Gap: 10}

	b := &stubBackend{bus: command.NewBus(doc), store: storage.NewJSONFileStore()}
	h := NewHandler(b)

	// 侧栏声明在 (0,44)，行布局会把它放到 (12,12)，因此必须出现 computed_rect。
	_, raw := rpc(t, h, MethodInspect, InspectParams{Target: "sidebar_tree"})
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.ComputedRect == nil {
		t.Fatal("computed_rect missing under a row container")
	}
	// body 自身在 (0,44)，行布局从 padding 处开始 → (12, 44+12)。
	want := document.Rect{X: 12, Y: 56, W: 320, H: 712}
	if !got.ComputedRect.Equal(want) {
		t.Fatalf("computed_rect = %+v, want %+v", *got.ComputedRect, want)
	}
	if got.Node.Rect.Equal(*got.ComputedRect) {
		t.Fatal("computed_rect should differ from the declared rect here")
	}

	// 自由布局下没有 computed_rect。
	if resp := h.Handle(mkRequest(t, MethodInspect, InspectParams{Target: "n_tb"})); resp.Error != nil {
		t.Fatal(resp.Error)
	} else {
		var plain InspectResult
		raw, err := json.Marshal(resp.Result)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &plain); err != nil {
			t.Fatal(err)
		}
		if plain.ComputedRect != nil {
			t.Fatalf("free layout reported computed_rect %+v", *plain.ComputedRect)
		}
	}
}

// ── M4：placement 与基于计算坐标的方位标签 ──────────────────────────────────

func TestInspectReportsPlacement(t *testing.T) {
	doc := fixtureDoc(t)
	tree, ok := doc.Pages[0].FindNode("n_tree")
	if !ok {
		t.Fatal("fixture node missing")
	}
	tree.Placement = &document.PlacementSpec{
		Position: document.PlacementOverlay,
		Anchor:   document.AnchorBottomCenter,
		WMode:    document.SizePercent, WPct: f64(80),
		OffsetY: -12,
	}
	b := &stubBackend{bus: command.NewBus(doc), store: storage.NewJSONFileStore()}
	h := NewHandler(b)

	_, raw := rpc(t, h, MethodInspect, InspectParams{Target: "sidebar_tree"})
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Placement == nil {
		t.Fatal("inspect did not report the placement")
	}
	if got.Placement.Anchor != document.AnchorBottomCenter || *got.Placement.WPct != 80 ||
		got.Placement.OffsetY != -12 {
		t.Fatalf("placement = %+v", got.Placement)
	}
	// 相对父容器的锚点定位改变了实际落点，因此必须给出 computed_rect。
	if got.ComputedRect == nil {
		t.Fatal("computed_rect missing for an overlay node")
	}
	// 宽 80%×1280 = 1024 居中于 (0,44,1280,712)；底部对齐再上移 12。
	if !got.ComputedRect.Equal(document.Rect{X: 128, Y: 32, W: 1024, H: 712}) {
		t.Fatalf("computed_rect = %+v", *got.ComputedRect)
	}

	// 没有 placement 的节点不出现该字段。
	if resp := h.Handle(mkRequest(t, MethodInspect, InspectParams{Target: "top_toolbar"})); resp.Error != nil {
		t.Fatal(resp.Error)
	} else {
		raw, _ := json.Marshal(resp.Result)
		var plain InspectResult
		if err := json.Unmarshal(raw, &plain); err != nil {
			t.Fatal(err)
		}
		if plain.Placement != nil {
			t.Fatalf("unexpected placement %+v", plain.Placement)
		}
	}
}

func TestTreeHintsUseComputedLayout(t *testing.T) {
	doc := fixtureDoc(t)
	// 根节点切成 row：两个子节点会分别落到左上与右上，声明的 rect 与此不符。
	root := doc.Pages[0].Root
	root.Layout = &document.Layout{
		Mode: document.LayoutRow, Padding: 50, Justify: document.JustifySpaceBetween,
	}
	// 让两个子节点都是 200x80，避免工具栏/分栏的超宽尺寸影响方位判定。
	root.Children[0].Rect = document.Rect{X: 0, Y: 0, W: 200, H: 80}
	root.Children[1].Rect = document.Rect{X: 200, Y: 200, W: 200, H: 80}

	b := &stubBackend{bus: command.NewBus(doc), store: storage.NewJSONFileStore()}
	h := NewHandler(b)

	_, raw := rpc(t, h, MethodTree, nil)
	var tree document.TreeNode
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Children) != 2 {
		t.Fatalf("children = %d", len(tree.Children))
	}
	// 计算后：第一个在 (50,50)，第二个贴在右侧 → top-left / top-right。
	if tree.Children[0].SpatialHint != document.SpatialTopLeft {
		t.Fatalf("first hint = %q, want %q (computed 50,50)",
			tree.Children[0].SpatialHint, document.SpatialTopLeft)
	}
	if tree.Children[1].SpatialHint != document.SpatialTopRight {
		t.Fatalf("second hint = %q, want %q (computed right edge)",
			tree.Children[1].SpatialHint, document.SpatialTopRight)
	}
	// rect 仍然是声明的几何，不被计算覆盖。
	if tree.Children[1].Rect.X != 200 {
		t.Fatalf("declared rect changed: %+v", tree.Children[1].Rect)
	}
}

func TestApplyPlacementOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// 通过 tx.apply 给节点加一个 overlay 定位。
	set := document.PlacementSpec{
		Position: document.PlacementOverlay,
		Anchor:   document.AnchorBottomRight,
		WMode:    document.SizePercent, WPct: f64(30), OffsetX: -8, OffsetY: -8,
	}
	_, raw := rpc(t, h, MethodApply, ApplyParams{
		Summary: "dock the tree",
		Ops: []command.Op{{
			Type: command.OpUpdateProps, PageID: "p_main", NodeID: "n_tree", Placement: &set,
		}},
	})
	var ev command.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].PlacementChanged {
		t.Fatalf("diff = %+v", ev.Diff.ChangedNodes)
	}

	_, raw = rpc(t, h, MethodInspect, InspectParams{Target: "n_tree"})
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Placement == nil || got.Placement.Anchor != document.AnchorBottomRight {
		t.Fatalf("placement = %+v", got.Placement)
	}

	// clear_placement 把定位撤掉。
	rpc(t, h, MethodApply, ApplyParams{
		Summary: "undock",
		Ops: []command.Op{{
			Type: command.OpUpdateProps, PageID: "p_main", NodeID: "n_tree", ClearPlacement: true,
		}},
	})
	_, raw = rpc(t, h, MethodInspect, InspectParams{Target: "n_tree"})
	var cleared InspectResult
	if err := json.Unmarshal(raw, &cleared); err != nil {
		t.Fatal(err)
	}
	if cleared.Placement != nil {
		t.Fatalf("placement not cleared: %+v", cleared.Placement)
	}
}

// f64 返回指针，便于构造 PlacementSpec 的百分比字段。
func f64(v float64) *float64 { return &v }

// TestRelocateDiscoveryMovesAndCloseCleansUp 另存为换目录后，发现文件跟着走，
// 旧目录不留残骸，退出时清理的是新文件（C-209 的闭环）。
func TestRelocateDiscoveryMovesAndCloseCleansUp(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()

	srv, err := Start(newTestBackend(t), oldDir)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	oldPath := srv.DiscoveryPath()
	token := srv.Discovery().Token
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old discovery missing: %v", err)
	}

	target := filepath.Join(newDir, "moved.wfp")
	if err := srv.RelocateDiscovery(newDir, target); err != nil {
		t.Fatalf("RelocateDiscovery: %v", err)
	}

	// 旧目录的文件被清掉，新目录的写着新路径。
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old discovery file survived: %v", err)
	}
	newPath := DiscoveryPath(newDir)
	if srv.DiscoveryPath() != newPath {
		t.Fatalf("DiscoveryPath = %q, want %q", srv.DiscoveryPath(), newPath)
	}
	disc, err := ReadDiscovery(newPath)
	if err != nil {
		t.Fatalf("new discovery: %v", err)
	}
	if disc.FilePath != target {
		t.Fatalf("file_path = %q, want %q", disc.FilePath, target)
	}
	if disc.Token != token || disc.Addr != srv.Addr() {
		t.Fatalf("discovery changed identity: %+v", disc)
	}

	// 迁移之后服务照旧可用（token 与地址没变）。
	c := NewClient(disc)
	if _, err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping after relocate: %v", err)
	}

	// 退出时清掉的是迁移后的文件。
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(newPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("relocated discovery file survived Close: %v", err)
	}
}

// TestRelocateDiscoveryValidations 空路径与关闭后的迁移都要报错。
func TestRelocateDiscoveryValidations(t *testing.T) {
	srv, err := Start(newTestBackend(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.RelocateDiscovery(t.TempDir(), ""); err == nil {
		t.Fatal("an empty file path must be rejected")
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if err := srv.RelocateDiscovery(t.TempDir(), "/tmp/x.wfp"); err == nil {
		t.Fatal("relocating a closed server must fail")
	}
}

// ── 可观测性原语：annotations / check / snapshot ────────────────────────────

func TestAnnotationsOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// 不加过滤：夹具里就一条批注。
	_, raw := rpc(t, h, MethodAnnotations, AnnotationsParams{})
	var all AnnotationsResult
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	if all.Count != 1 || all.Annotations[0].ID != "a_0001" {
		t.Fatalf("annotations = %+v", all)
	}

	// 按页面过滤：夹具的批注在 p_main。
	_, raw = rpc(t, h, MethodAnnotations, AnnotationsParams{Page: "main_window"})
	var onMain AnnotationsResult
	if err := json.Unmarshal(raw, &onMain); err != nil {
		t.Fatal(err)
	}
	if onMain.Count != 1 || onMain.PageID != "p_main" {
		t.Fatalf("page filter = %+v", onMain)
	}
	// 另一页没有批注。
	_, raw = rpc(t, h, MethodAnnotations, AnnotationsParams{Page: "settings_dialog"})
	var onDlg AnnotationsResult
	if err := json.Unmarshal(raw, &onDlg); err != nil {
		t.Fatal(err)
	}
	if onDlg.Count != 0 {
		t.Fatalf("settings_dialog annotations = %+v", onDlg)
	}

	// 未知枚举是参数错误。
	for _, p := range []AnnotationsParams{{Kind: "nope"}, {Status: "maybe"}} {
		resp := h.Handle(mkRequest(t, MethodAnnotations, p))
		if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
			t.Fatalf("%+v: err = %+v, want invalid params", p, resp.Error)
		}
	}
}

func TestCheckOverRPC(t *testing.T) {
	doc := fixtureDoc(t)
	// 让工具栏压到分栏上：应当报出 overlaps。
	body, _ := doc.Pages[0].FindNode("n_body")
	body.Rect.Y = 20
	b := &stubBackend{bus: command.NewBus(doc), store: storage.NewJSONFileStore()}
	h := NewHandler(b)

	_, raw := rpc(t, h, MethodCheck, CheckParams{Page: "main_window"})
	var report document.CheckReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.Counts[document.IssueOverlaps] == 0 {
		t.Fatalf("check missed the overlap: %v", report.Counts)
	}
	if report.PageID != "p_main" || report.PageName != "main_window" {
		t.Fatalf("report header = %+v", report)
	}

	resp := h.Handle(mkRequest(t, MethodCheck, CheckParams{Page: "nope"}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown page err = %+v", resp.Error)
	}
}

func TestSnapshotOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// Inline：带 SVG 文本。
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Inline: true, Annotations: true})
	var snap SnapshotResult
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.PageID != "p_main" || snap.Width <= 0 || snap.Height <= 0 || snap.Bytes == 0 {
		t.Fatalf("snapshot meta = %+v", snap)
	}
	if !strings.HasPrefix(snap.SVG, "<svg ") || !strings.Contains(snap.SVG, "</svg>") {
		t.Fatalf("snapshot svg is not SVG: %q", snap.SVG[:min(len(snap.SVG), 60)])
	}
	if snap.Bytes != len(snap.SVG) {
		t.Fatalf("bytes = %d, svg len = %d", snap.Bytes, len(snap.SVG))
	}
	// 夹具的工具栏 props.items 是 Open / Save：快照里应当画出来。
	if !strings.Contains(snap.SVG, "Open") || !strings.Contains(snap.SVG, "Save") {
		t.Fatalf("snapshot does not render the fixture toolbar: %s", snap.SVG)
	}

	// 非 Inline：只给元数据。
	_, raw = rpc(t, h, MethodSnapshot, SnapshotParams{})
	var meta SnapshotResult
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.SVG != "" || meta.Bytes == 0 {
		t.Fatalf("non-inline snapshot = %+v", meta)
	}
}

// ── 多页体检、预检与 abs_rect ───────────────────────────────────────────────

func TestCheckAllPagesOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// 单页：旧结构。
	_, raw := rpc(t, h, MethodCheck, CheckParams{Page: "main_window"})
	var single document.CheckReport
	if err := json.Unmarshal(raw, &single); err != nil {
		t.Fatal(err)
	}
	if single.PageID != "p_main" || single.PageName != "main_window" {
		t.Fatalf("single report = %+v", single)
	}

	// --all：按页分组。
	_, raw = rpc(t, h, MethodCheck, CheckParams{All: true})
	var all document.CheckSet
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(all.Pages))
	}
	if all.Revision != b.Bus().Revision() {
		t.Fatalf("revision = %d", all.Revision)
	}

	// --pages：只查列举的页面。
	_, raw = rpc(t, h, MethodCheck, CheckParams{Pages: []string{"settings_dialog"}})
	var one document.CheckSet
	if err := json.Unmarshal(raw, &one); err != nil {
		t.Fatal(err)
	}
	if len(one.Pages) != 1 || one.Pages[0].PageID != "p_dlg" {
		t.Fatalf("pages = %+v", one.Pages)
	}

	// 未知页面是 not found。
	resp := h.Handle(mkRequest(t, MethodCheck, CheckParams{All: true, Pages: []string{"ghost"}}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown page err = %+v", resp.Error)
	}
}

// TestPreviewDoesNotTouchDocument 预检不推进修订号、不入历史栈、不广播事件。
func TestPreviewDoesNotTouchDocument(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	var events int
	unsub := b.Bus().Subscribe(func(command.Event) { events++ })
	defer unsub()

	rev := b.Bus().Revision()
	_, raw := rpc(t, h, MethodPreview, PreviewParams{
		Summary: "dry rename",
		Ops: []command.Op{{
			Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "dry_tree",
		}},
		Check: true,
	})
	var res PreviewResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Event.Summary != "dry rename" {
		t.Fatalf("preview = %+v", res)
	}
	if res.Event.Revision != rev+1 {
		t.Fatalf("preview revision = %d, want %d (the next one)", res.Event.Revision, rev+1)
	}
	if res.Check == nil || len(res.Check.Pages) != 1 || res.Check.Pages[0].PageID != "p_main" {
		t.Fatalf("preview check = %+v", res.Check)
	}

	if b.Bus().Revision() != rev {
		t.Fatalf("preview bumped the revision to %d", b.Bus().Revision())
	}
	if events != 0 {
		t.Fatalf("preview dispatched %d events", events)
	}
	if b.Bus().CanUndo() {
		t.Fatal("preview pushed an undo entry")
	}
	node, _ := b.Bus().Document().Pages[0].FindNode("n_tree")
	if node.Name != "sidebar_tree" {
		t.Fatalf("preview mutated the document: %q", node.Name)
	}

	// 会被拒绝的事务：valid=false + 错误原因，仍然不改文档。
	_, raw = rpc(t, h, MethodPreview, PreviewParams{
		Summary: "bad",
		Ops: []command.Op{{
			Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "top_toolbar",
		}},
	})
	var rejected PreviewResult
	if err := json.Unmarshal(raw, &rejected); err != nil {
		t.Fatal(err)
	}
	if rejected.Valid || !strings.Contains(rejected.Error, "duplicate node name") {
		t.Fatalf("rejected = %+v", rejected)
	}
	if b.Bus().Revision() != rev {
		t.Fatalf("rejected preview bumped the revision")
	}
}

// TestInspectReportsAbsRect inspect 与 tree 的 abs_rect 一致。
func TestInspectReportsAbsRect(t *testing.T) {
	doc := fixtureDoc(t)
	body, _ := doc.Pages[0].FindNode("n_body")
	body.Layout = &document.Layout{Mode: document.LayoutRow, Padding: 10, Gap: 6}
	b := &stubBackend{bus: command.NewBus(doc), store: storage.NewJSONFileStore()}
	h := NewHandler(b)

	_, raw := rpc(t, h, MethodInspect, InspectParams{Target: "sidebar_tree"})
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.AbsRect == nil {
		t.Fatal("inspect lacks abs_rect")
	}
	// 与 tree 的 abs_rect 必须一致。
	_, raw = rpc(t, h, MethodTree, TreeParams{Page: "main_window"})
	var tree document.TreeNode
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	var find func(n document.TreeNode) *document.TreeNode
	find = func(n document.TreeNode) *document.TreeNode {
		if n.ID == "n_tree" {
			return &n
		}
		for _, c := range n.Children {
			if found := find(c); found != nil {
				return found
			}
		}
		return nil
	}
	node := find(tree)
	if node == nil || node.AbsRect == nil {
		t.Fatal("tree lacks abs_rect for n_tree")
	}
	if !node.AbsRect.Equal(*got.AbsRect) {
		t.Fatalf("tree abs_rect = %+v, inspect abs_rect = %+v", *node.AbsRect, *got.AbsRect)
	}
}

// TestAnnotationsResultShapeStable 带/不带页面过滤时顶层键一致。
func TestAnnotationsResultShapeStable(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	_, rawAll := rpc(t, h, MethodAnnotations, AnnotationsParams{})
	_, rawPage := rpc(t, h, MethodAnnotations, AnnotationsParams{Page: "p_main"})

	var all, onPage map[string]json.RawMessage
	if err := json.Unmarshal(rawAll, &all); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawPage, &onPage); err != nil {
		t.Fatal(err)
	}
	if len(all) != len(onPage) {
		t.Fatalf("keys differ: %v vs %v", all, onPage)
	}
	for key := range onPage {
		if _, ok := all[key]; !ok {
			t.Fatalf("key %q missing without a page filter", key)
		}
	}
	var empty string
	if err := json.Unmarshal(all["page_id"], &empty); err != nil || empty != "" {
		t.Fatalf("unfiltered page_id = %q (%v)", empty, err)
	}
}

// TestCheckResultNormalizesShapes doc.check 的两种返回形态都归约成确定的形状，
// 客户端不再依据"我请求了几页"去猜服务端回了什么。
func TestCheckResultNormalizesShapes(t *testing.T) {
	single := json.RawMessage(`{"revision":4,"page_id":"p_main","page_name":"main",
		"issues":[{"kind":"overlaps","severity":"warning","node_id":"n1","message":"m"}],
		"counts":{"overlaps":1},"errors":0,"warnings":1}`)
	grouped := json.RawMessage(`{"revision":4,"pages":[{"revision":4,"page_id":"p_main",
		"issues":[{"kind":"overlaps","severity":"warning","node_id":"n1","message":"m"}],
		"counts":{"overlaps":1},"warnings":1},{"page_id":"p_dlg","issues":[],"counts":{}}],
		"errors":0,"warnings":1}`)

	// 单页请求 + 单页返回 → 单页报告（既有输出结构不变）。
	out, err := CheckResult(single, true)
	if err != nil {
		t.Fatal(err)
	}
	report, ok := out.(document.CheckReport)
	if !ok {
		t.Fatalf("single result = %T, want document.CheckReport", out)
	}
	if report.PageID != "p_main" || report.Warnings != 1 || len(report.Issues) != 1 {
		t.Fatalf("report = %+v", report)
	}

	// 单页请求但服务端回了多页集合 → 保持集合（不丢页、也不假装只有一页）。
	out, err = CheckResult(grouped, true)
	if err != nil {
		t.Fatal(err)
	}
	kept, ok := out.(document.CheckSet)
	if !ok {
		t.Fatalf("two-page result = %T, want document.CheckSet", out)
	}
	if len(kept.Pages) != 2 || kept.Pages[1].PageID != "p_dlg" {
		t.Fatalf("pages lost: %+v", kept.Pages)
	}

	// 多页请求 + 单页返回 → 包成一个一页的集合。
	out, err = CheckResult(single, false)
	if err != nil {
		t.Fatal(err)
	}
	set, ok := out.(document.CheckSet)
	if !ok {
		t.Fatalf("multi result = %T, want document.CheckSet", out)
	}
	if len(set.Pages) != 1 || set.Pages[0].PageID != "p_main" || set.Warnings != 1 {
		t.Fatalf("normalized = %+v", set)
	}

	// 空入参：明确报错，而不是悄悄返回空报告。
	if _, err := CheckResult(nil, false); err == nil {
		t.Fatal("empty payload decoded without an error")
	}
}

// gatedBackend 在后端之上加一个"人类暂停接收"开关（C-204）。
type gatedBackend struct {
	*stubBackend
	paused bool
}

func (b *gatedBackend) AgentPaused() bool { return b.paused }

// TestApplyRefusedWhenAgentPaused 暂停期间 tx.apply 被拒绝并说明原因，
// 其它写（save）与读接口不受影响。
func TestApplyRefusedWhenAgentPaused(t *testing.T) {
	base := newTestBackend(t)
	backend := &gatedBackend{stubBackend: base}
	h := NewHandler(backend)

	ops := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "renamed"}}
	params := ApplyParams{Summary: "rename", Ops: ops}
	// 直接调 Handle：这里要用到"失败"的响应，rpc 助手遇到错误会直接终止。
	apply := func() Response {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		return h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"),
			Method: MethodApply, Params: raw})
	}

	// 未暂停：正常生效。
	if resp := apply(); resp.Error != nil {
		t.Fatalf("apply while running: %+v", resp.Error)
	}

	backend.paused = true
	resp := apply()
	if resp.Error == nil {
		t.Fatal("a paused backend accepted an agent write")
	}
	if resp.Error.Code != CodeUnavailable {
		t.Fatalf("code = %d, want %d", resp.Error.Code, CodeUnavailable)
	}
	if !strings.Contains(resp.Error.Message, "暂停") {
		t.Fatalf("message = %q, want it to explain the pause", resp.Error.Message)
	}
	// 读取仍然可用：暂停不等于断线。
	if resp, _ := rpc(t, h, MethodSummary, nil); resp.Error != nil {
		t.Fatalf("reads broke while paused: %+v", resp.Error)
	}
	// 恢复后又能写。
	backend.paused = false
	if resp := apply(); resp.Error != nil {
		t.Fatalf("apply after resuming: %+v", resp.Error)
	}
}

// TestAddNodeDefaultsToTheOnlyPage 单页文档里省略 page_id 时落到唯一那一页；
// 多页文档仍然必须显式指定（歧义不猜）。
func TestAddNodeDefaultsToTheOnlyPage(t *testing.T) {
	// 单页文档（注意 Bus.Document() 返回克隆体，构造时要先填好再交给 Bus）。
	doc := document.NewDocument("blank")
	doc.Pages = []document.Page{{
		ID: "p_only", Name: "main", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 800, H: 600}},
	}}
	single := command.NewBus(doc)
	h := NewHandler(&stubBackend{bus: single, store: storage.NewJSONFileStore()})

	ops := []command.Op{{Type: command.OpAddNode, Node: &document.Node{
		ID: "n_box", Name: "box", Kind: document.KindCard,
		Rect: document.Rect{X: 10, Y: 10, W: 100, H: 80},
	}}}
	resp := h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "add box", Ops: ops}))
	if resp.Error != nil {
		t.Fatalf("a single-page document should default the page: %+v", resp.Error)
	}
	if page, ok := single.Document().FindPage("p_only"); !ok {
		t.Fatal("page vanished")
	} else if _, found := page.FindNode("n_box"); !found {
		t.Fatalf("the node did not land on the only page: %+v", page.Root.Children)
	}

	// 多页文档：同样的 op 仍然被拒。
	two := command.NewBus(fixtureDoc(t))
	h2 := NewHandler(&stubBackend{bus: two, store: storage.NewJSONFileStore()})
	resp = h2.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "add box", Ops: ops}))
	if resp.Error == nil {
		t.Fatal("a multi-page document must not guess which page an op means")
	}
	if resp.Error.Code != CodeRollback {
		t.Fatalf("code = %d, want a rollback", resp.Error.Code)
	}
	// 原因在 data.reason 里（Message 是给用户看的一句话概括）。
	if resp.Error.Data == nil || !strings.Contains(resp.Error.Data.Reason, "page_id") {
		t.Fatalf("error data = %+v, want it to name page_id", resp.Error.Data)
	}

	// 预检（tx.preview）走同一套默认：换一个还没被占用的节点 ID。
	previewOps := []command.Op{{Type: command.OpAddNode, Node: &document.Node{
		ID: "n_box2", Name: "box2", Kind: document.KindCard,
		Rect: document.Rect{X: 10, Y: 10, W: 100, H: 80},
	}}}
	b, err := json.Marshal(PreviewParams{Summary: "add box", Ops: previewOps})
	if err != nil {
		t.Fatal(err)
	}
	preview := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("2"),
		Method: MethodPreview, Params: b})
	if preview.Error != nil {
		t.Fatalf("preview: %+v", preview.Error)
	}
	raw, _ := json.Marshal(preview.Result)
	var pv PreviewResult
	if err := json.Unmarshal(raw, &pv); err != nil {
		t.Fatal(err)
	}
	if !pv.Valid {
		t.Fatalf("preview rejected a single-page add_node: %+v", pv)
	}
}

// mustRequest 组装一次 JSON-RPC 请求。
func mustRequest(t *testing.T, method string, params any) Request {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: method, Params: raw}
}

// TestInspectDefaultsToAllPages page 为空时遍历所有页面（P1 #3）。
func TestInspectDefaultsToAllPages(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)

	// 唯一命中：不指定 page 也能找到（fixture 的第二页里有个独有节点）。
	doc := backend.Bus().Document()
	second := &doc.Pages[1]
	second.Root.Children = append(second.Root.Children, &document.Node{
		ID: "n_only_dlg", Name: "only_in_dialog", Kind: document.KindButton,
		Rect: document.Rect{X: 10, Y: 10, W: 100, H: 30},
	})
	backend.bus = command.NewBus(doc)

	resp, raw := rpc(t, h, MethodInspect, InspectParams{Target: "only_in_dialog"})
	if resp.Error != nil {
		t.Fatalf("inspect without page: %+v", resp.Error)
	}
	var got InspectResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.PageID != second.ID || got.NodeID != "n_only_dlg" {
		t.Fatalf("inspect = page %q node %q, want the second page", got.PageID, got.NodeID)
	}

	// 多页同名：报错并列出候选页面，而不是猜一个。
	doc = backend.Bus().Document()
	for i := range doc.Pages {
		doc.Pages[i].Root.Children = append(doc.Pages[i].Root.Children, &document.Node{
			ID: "n_dup_" + doc.Pages[i].ID, Name: "shared_name", Kind: document.KindText,
			Rect: document.Rect{X: 5, Y: 5, W: 50, H: 20},
		})
	}
	backend.bus = command.NewBus(doc)
	resp, _ = rpcRaw(t, h, MethodInspect, InspectParams{Target: "shared_name"})
	if resp.Error == nil {
		t.Fatal("an ambiguous target was accepted")
	}
	if resp.Error.Code != CodeInvalidParams {
		t.Fatalf("code = %d, want invalid params", resp.Error.Code)
	}
	if !strings.Contains(resp.Error.Message, "p_main") || !strings.Contains(resp.Error.Message, "p_dlg") {
		t.Fatalf("error = %q, want both candidate pages", resp.Error.Message)
	}
	if !strings.Contains(resp.Error.Message, "page") {
		t.Fatalf("error = %q, want it to tell the caller to pass page", resp.Error.Message)
	}

	// 显式指定 page 仍然只查那一页。
	resp, _ = rpcRaw(t, h, MethodInspect, InspectParams{Page: "p_main", Target: "shared_name"})
	if resp.Error != nil {
		t.Fatalf("inspect with page: %+v", resp.Error)
	}

	// 完全不存在的目标 → not found。
	resp, _ = rpcRaw(t, h, MethodInspect, InspectParams{Target: "nope"})
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("resp = %+v, want not found", resp.Error)
	}
}

// rpcRaw 与 rpc 相同，但允许响应是错误（不中途终止测试）。
func rpcRaw(t *testing.T, h *Handler, method string, params any) (Response, json.RawMessage) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"), Method: method, Params: raw}), nil
}

// TestInspectExposesStates inspect 能读回节点状态（P1 #5b）。
func TestInspectExposesStates(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)

	ops := []command.Op{{
		Type: command.OpSetState, PageID: "p_main", NodeID: "n_tb", Activate: true,
		State: &document.NodeState{Name: "compact", Text: "工具条", Visible: []string{"n_tb"}},
	}}
	if resp := h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "state", Ops: ops})); resp.Error != nil {
		t.Fatalf("set_state: %+v", resp.Error)
	}

	resp := h.Handle(mustRequest(t, MethodInspect, InspectParams{Page: "p_main", Target: "n_tb"}))
	if resp.Error != nil {
		t.Fatalf("inspect: %+v", resp.Error)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatal(err)
	}
	var out InspectResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.ActiveState != "compact" {
		t.Fatalf("active_state = %q", out.ActiveState)
	}
	if len(out.States) != 1 || out.States[0].Name != "compact" || out.States[0].Text != "工具条" {
		t.Fatalf("states = %+v", out.States)
	}
	if len(out.States[0].Visible) != 1 || out.States[0].Visible[0] != "n_tb" {
		t.Fatalf("visible whitelist = %+v", out.States[0].Visible)
	}
}

// TestPreviewMarksDryRun 预检结果显式带 dry_run（P1 #5c）。
func TestPreviewMarksDryRun(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)
	ops := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tb", Name: "bar"}}

	resp := h.Handle(mustRequest(t, MethodPreview, PreviewParams{Summary: "rename", Ops: ops}))
	if resp.Error != nil {
		t.Fatalf("preview: %+v", resp.Error)
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out["dry_run"] != true {
		t.Fatalf("dry_run = %v, want true", out["dry_run"])
	}
	if out["valid"] != true {
		t.Fatalf("valid = %v", out["valid"])
	}

	// 被拒的批次同样带 dry_run。
	bad := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tb", Name: "  "}}
	resp = h.Handle(mustRequest(t, MethodPreview, PreviewParams{Summary: "bad", Ops: bad}))
	raw, _ = json.Marshal(resp.Result)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out["dry_run"] != true || out["valid"] != false {
		t.Fatalf("invalid preview = %v", out)
	}
}

// TestSchemaCarriesRenderAndCheckRules 自描述里带上渲染/体检的隐性规则（P1 #5a）。
func TestSchemaCarriesRenderAndCheckRules(t *testing.T) {
	schema := BuildSchema()
	if len(schema.RenderRules) < 5 {
		t.Fatalf("render rules = %d, want the documented set", len(schema.RenderRules))
	}
	if len(schema.CheckRules) < 5 {
		t.Fatalf("check rules = %d", len(schema.CheckRules))
	}
	seen := map[string]bool{}
	for _, r := range append(append([]SchemaRule{}, schema.RenderRules...), schema.CheckRules...) {
		if r.Key == "" || r.Rule == "" {
			t.Fatalf("empty rule: %+v", r)
		}
		if seen[r.Key] {
			t.Fatalf("duplicate rule key %q", r.Key)
		}
		seen[r.Key] = true
	}
	for _, want := range []string{"caption_band", "text_metrics", "state_visible", "overlay_exempt", "table_cells"} {
		if !seen[want] {
			t.Fatalf("rule %q missing", want)
		}
	}
	// 20 个图标清单也在里面（体检未知图标时给的 known= 与它同源）。
	if len(schema.Icons) != 20 {
		t.Fatalf("icons = %d", len(schema.Icons))
	}
}
