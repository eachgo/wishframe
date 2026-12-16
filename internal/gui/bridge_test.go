package gui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// 这些测试把「智能体 → Bridge → 命令总线 → GUI」整条链路真跑一遍：
// 真实的 127.0.0.1 监听、真实的 HTTP 往返、真实的撤销栈与 diff。

func startLiveBridge(t *testing.T, c *Controller) (*bridge.Server, *bridge.Client) {
	t.Helper()
	srv, err := bridge.Start(BridgeBackend{Controller: c}, t.TempDir())
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, bridge.NewClient(srv.Discovery())
}

func TestLiveBridgeDrivesController(t *testing.T) {
	c := NewDefaultController(storage.NewJSONFileStore())
	srv, cl := startLiveBridge(t, c)
	path := srv.DiscoveryPath()
	if path == "" {
		t.Fatal("discovery path is empty")
	}
	ctx := context.Background()

	ping, err := cl.Ping(ctx)
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if ping.Revision != 0 || ping.PID != ping.PID || ping.PID <= 0 {
		t.Fatalf("ping = %+v", ping)
	}

	summary, err := cl.Summary(ctx)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.PageCount != 1 || summary.Revision != 0 {
		t.Fatalf("summary = %+v", summary)
	}

	tree, err := cl.Tree(ctx, "")
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	if tree.Name != "window_root" {
		t.Fatalf("tree root = %q", tree.Name)
	}

	// 智能体插入一个按钮并命名为 primary_cta。
	button := &document.Node{
		Name:  "primary_cta",
		Kind:  document.KindButton,
		Rect:  document.Rect{X: 48, Y: 96, W: 120, H: 36},
		Props: &document.NodeProps{Label: "Continue"},
	}
	ev, err := cl.Apply(ctx, "agent adds the primary CTA", []command.Op{{
		Type: command.OpAddNode, PageID: summary.Pages[0].ID, Node: button,
	}})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if ev.Author != document.AuthorAgent || ev.Revision != 1 {
		t.Fatalf("event = %+v", ev)
	}
	if len(ev.ChangedNodeIDs) != 1 {
		t.Fatalf("changed = %v", ev.ChangedNodeIDs)
	}
	newID := ev.ChangedNodeIDs[0]

	// 画布侧：该部件被自动高亮，文档变脏，活动摘要可读。
	if got := c.HighlightedNodeIDs(); len(got) != 1 || got[0] != newID {
		t.Fatalf("highlighted = %v, want [%s]", got, newID)
	}
	if !c.Dirty() {
		t.Fatal("agent transaction must mark the document dirty")
	}
	if _, sum := c.LastAgentActivity(); sum != "agent adds the primary CTA" {
		t.Fatalf("agent summary = %q", sum)
	}

	// 智能体随后按下名字 inspect 自己刚建的东西。
	inspect, err := cl.Inspect(ctx, "", "primary_cta")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if inspect.NodeID != newID || inspect.Node.Props.Label != "Continue" {
		t.Fatalf("inspect = %+v", inspect)
	}

	// 增量读取：从 0 开始能看见这次新增。
	diff, err := cl.Diff(ctx, 0)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if len(diff.AddedNodes) != 1 || diff.AddedNodes[0].Name != "primary_cta" {
		t.Fatalf("diff = %+v", diff)
	}

	// 人类按 Ctrl+Z：同一个撤销栈，一次就撤回智能体的整批修改。
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	page, _ := c.Page()
	if _, ok := page.FindNode(newID); ok {
		t.Fatal("agent node survived the human undo")
	}

	// 撤销本身也是一次修订：从修订 1 读增量应当看见这次删除。
	afterUndo, err := cl.Diff(ctx, 1)
	if err != nil {
		t.Fatalf("diff after undo: %v", err)
	}
	if len(afterUndo.RemovedNodes) != 1 || afterUndo.RemovedNodes[0].ID != newID {
		t.Fatalf("diff after undo = %+v", afterUndo)
	}

	// 重做后智能体的东西又回来了，撤销栈与 diff 始终自洽。
	if _, err := c.Redo(); err != nil {
		t.Fatalf("redo: %v", err)
	}
	page, _ = c.Page()
	if _, ok := page.FindNode(newID); !ok {
		t.Fatal("redo did not restore the agent node")
	}
	again, err := cl.Diff(ctx, 2)
	if err != nil {
		t.Fatalf("diff after redo: %v", err)
	}
	if len(again.AddedNodes) != 1 || again.AddedNodes[0].ID != newID {
		t.Fatalf("diff after redo = %+v", again)
	}
}

// TestLiveBridgeWritesThroughSave 智能体可以要求 GUI 把当前文档落盘。
func TestLiveBridgeWritesThroughSave(t *testing.T) {
	c := NewDefaultController(storage.NewJSONFileStore())
	_, cl := startLiveBridge(t, c)
	ctx := context.Background()

	path := t.TempDir() + "/from-agent.wishframe.json"
	saved, err := cl.Save(ctx, path)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.Path != path {
		t.Fatalf("path = %q, want %q", saved.Path, path)
	}
	// 落盘后 GUI 的当前路径与脏标记同步更新。
	if c.Path() != path || c.Dirty() {
		t.Fatalf("controller path = %q dirty = %v", c.Path(), c.Dirty())
	}
	if _, err := storage.NewJSONFileStore().Load(path); err != nil {
		t.Fatalf("saved file does not reload: %v", err)
	}
}

// TestLiveBridgeUpdatesToolbarStatus 端到端：Bridge 的 HTTP 协程 → 主线程 → 工具栏。
func TestLiveBridgeUpdatesToolbarStatus(t *testing.T) {
	a := newTestApp(t)
	srv, err := bridge.Start(BridgeBackend{Controller: a.ctl}, t.TempDir())
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	defer func() { _ = srv.Close() }()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	srv.OnActivity(a.NoteBridgeActivity)
	a.SetBridge(srv.Addr())
	tt.Frame()
	if !tt.HasText("agent: live") {
		t.Fatalf("toolbar did not go live: %v", tt.Texts())
	}

	srv.OnActivity(a.NoteBridgeActivity)
	cl := bridge.NewClient(srv.Discovery())
	if _, err := cl.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	tt.Frame()

	info := a.BridgeState()
	if info.Requests != 1 {
		t.Fatalf("requests = %d, want 1", info.Requests)
	}
	if info.LastActivity.IsZero() || time.Since(info.LastActivity) > time.Minute {
		t.Fatalf("last activity = %v", info.LastActivity)
	}
	if !tt.HasText("次调用") {
		t.Fatalf("status bar did not show the counter: %v", tt.Texts())
	}
}
