package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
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
	if ping.Revision != 0 || ping.PID <= 0 {
		t.Fatalf("ping = %+v", ping)
	}
	if ping.FilePath != c.Path() {
		t.Fatalf("ping.file_path = %q, want %q", ping.FilePath, c.Path())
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

	// GUI 已经打开了一个文件：doc.save 不带 path 写回它，并同步脏标记。
	path := t.TempDir() + "/from-agent.wishframe.json"
	if err := c.SaveAs(path); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	if _, err := c.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if !c.Dirty() {
		t.Fatal("an edit should make the controller dirty")
	}
	saved, err := cl.Save(ctx, "")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.Path != path {
		t.Fatalf("path = %q, want %q", saved.Path, path)
	}
	if c.Path() != path || c.Dirty() {
		t.Fatalf("controller path = %q dirty = %v", c.Path(), c.Dirty())
	}
	if _, err := storage.NewJSONFileStore().Load(path); err != nil {
		t.Fatalf("saved file does not reload: %v", err)
	}
}

// TestLiveBridgeSaveRefusesBlankSessionPath Live 会话还没有文件时，带 path 的
// doc.save 必须被拒（-32602）：否则一个空白文档就能让 GUI 走 SaveAs 写任意文件。
func TestLiveBridgeSaveRefusesBlankSessionPath(t *testing.T) {
	c := NewDefaultController(storage.NewJSONFileStore())
	_, cl := startLiveBridge(t, c)
	ctx := context.Background()

	target := filepath.Join(t.TempDir(), "hijack.wishframe.json")
	_, err := cl.Save(ctx, target)
	var rpcErr *bridge.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != bridge.CodeInvalidParams {
		t.Fatalf("save to another path = %v, want -32602", err)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Fatalf("a file was created at %q", target)
	}
	if c.Path() != "" {
		t.Fatalf("controller path changed to %q", c.Path())
	}
	// 不带 path 的保存仍然只是"没有文件路径"的普通错误，不是把它写到哪去了。
	if _, err := cl.Save(ctx, ""); err == nil {
		t.Fatal("saving a blank session with no path succeeded")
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

	// 只注册一次活动钩子，避免同一次请求被计两次。
	srv.OnActivity(a.NoteBridgeActivity)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	a.SetBridge(srv.Addr())
	tt.Frame()
	// 刚启动还没请求：待命（C-203）。
	if !tt.HasText("Bridge 待命") {
		t.Fatalf("toolbar did not show standby: %v", tt.Texts())
	}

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
	if !tt.HasText("Bridge 活跃 · 1") {
		t.Fatalf("status bar did not show the counter: %v", tt.Texts())
	}
	if !tt.HasText("Bridge 活跃") {
		t.Fatalf("after a request the toolbar should be live: %v", tt.Texts())
	}
}

// TestLiveBridgeConcurrentOpenAndReset 是并发回归测试：
// Bridge 的 HTTP 协程持续读文档、提交事务，同时主协程反复 Open / Reset 换掉
// 底层总线。这两种操作必须互不撕裂（无数据竞争、无 panic、无死锁）。
//
// 关注点只有一个：`-race` 干净。并发换文档期间某些事务落空是允许的
// （用户正在切换文档），但不能出现状态错乱或崩溃。
func TestLiveBridgeConcurrentOpenAndReset(t *testing.T) {
	dir := t.TempDir()
	onDisk := filepath.Join(dir, "swap.wishframe.json")
	if err := storage.NewJSONFileStore().Save(onDisk, NewDefaultDocument()); err != nil {
		t.Fatalf("seed document: %v", err)
	}

	c := NewDefaultController(storage.NewJSONFileStore())
	_, cl := startLiveBridge(t, c)
	ctx := context.Background()

	// 后台：持续读文档并提交事务。
	const readers = 4
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var ops atomic.Int64
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := cl.Summary(ctx); err != nil {
					t.Errorf("summary: %v", err)
					return
				}
				if _, err := cl.Tree(ctx, ""); err != nil {
					t.Errorf("tree: %v", err)
					return
				}
				// 默认文档的根节点 ID 固定，变换文档后依然存在；
				// 落空的事务（例如刚好撞上换文档）不算失败。
				_, _ = cl.Apply(ctx, "concurrent rename", []command.Op{{
					Type: command.OpRename, NodeID: "n_0001",
					Name: fmt.Sprintf("root_%d", i),
				}})
				ops.Add(1)
			}
		}(i)
	}

	// 主协程：反复换文档，并给后台一点时间与每次切换交错。
	for i := 0; i < 60; i++ {
		if i%2 == 0 {
			c.Reset(NewDefaultDocument())
		} else if err := c.Open(onDisk); err != nil {
			t.Fatalf("open: %v", err)
		}
		// 同时读写控制器自身状态，确保快照构建与换文档并发时也安全。
		_ = c.Document()
		_ = c.Revision()
		_, _ = c.Page()
		_ = c.HighlightedNodeIDs()
		time.Sleep(200 * time.Microsecond)
	}

	close(stop)
	wg.Wait()
	if ops.Load() == 0 {
		t.Fatal("no bridge transaction was attempted")
	}

	// 换文档之后控制器仍然自洽：总线上至少还有一条可撤销记录或没有，
	// 但文档必须能通过校验。
	if err := c.Document().Validate(); err != nil {
		t.Fatalf("document invalid after concurrent swaps: %v", err)
	}
}
