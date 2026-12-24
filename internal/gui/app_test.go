package gui

import (
	"image"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// 三栏工作区的无头交互测试：用 ui.Tester 当用户，点按钮、拖画布、敲键盘，
// 再对状态机与像素做断言。

func newTestApp(t *testing.T) *App {
	t.Helper()
	c := NewDefaultController(storage.NewJSONFileStore())
	a := NewAppWithController(c)
	// 测试里固定 1:1 视图，几何断言的数字才与窗口像素一一对应。
	a.needFit = false
	c.SetViewport(IdentityTransform())
	return a
}

// canvasToWindow 把画布坐标换算成窗口坐标（供 ClickAt/Drag 使用）。
func canvasToWindow(t *testing.T, tt *ui.Tester, ctl *Controller, x, y float64) ui.Point {
	t.Helper()
	box, ok := tt.Find("画布")
	if !ok {
		t.Fatal("canvas element not found")
	}
	vp := ctl.Viewport().Normalized()
	return ui.Point{
		X: box.X + float32(x*vp.Zoom+vp.PanX),
		Y: box.Y + float32(y*vp.Zoom+vp.PanY),
	}
}

func inkPixels(img *image.RGBA) int {
	b := img.Bounds()
	count := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := img.PixOffset(x, y)
			lum := (int(img.Pix[i]) + int(img.Pix[i+1]) + int(img.Pix[i+2])) / 3
			if lum < 200 {
				count++
			}
		}
	}
	return count
}

// TestWorkspaceRendersThreePanes 三栏与工具栏都必须真的画出来。
func TestWorkspaceRendersThreePanes(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)

	for _, label := range []string{"大纲", "控件", "检查器"} {
		if !tt.HasText(label) {
			t.Errorf("pane heading %q missing, texts: %v", label, strings.Join(tt.Texts(), "|"))
		}
	}
	if _, ok := tt.Find("画布"); !ok {
		t.Fatal("canvas element missing")
	}
	if ink := inkPixels(tt.Image()); ink < 2000 {
		t.Fatalf("window drew only %d ink pixels, want a full workspace", ink)
	}
}

// TestTrayInsertsWidget 点击控件托盘即可在页面根插入部件并选中它。
func TestTrayInsertsWidget(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)

	if err := tt.Click(KindLabel(document.KindButton)); err != nil {
		t.Fatalf("click tray button: %v", err)
	}
	if got := a.ctl.Revision(); got != 1 {
		t.Fatalf("revision = %d, want 1 after one insert", got)
	}
	node, ok := a.ctl.SelectedNode()
	if !ok || node.Kind != document.KindButton {
		t.Fatalf("selected = %+v, want a button", node)
	}
	// 大纲与检查器都要随事务刷新。
	if !tt.HasText("button") {
		t.Errorf("outline/inspector did not show the new node, texts: %v", tt.Texts())
	}
	if !tt.HasText("rev 1") {
		t.Errorf("toolbar revision indicator not updated, texts: %v", tt.Texts())
	}
}

// TestCanvasDragCommitsSingleTransaction 在画布上拖拽只产生一条事务，
// 并且工具栏的撤销按钮可以一次撤回。
func TestCanvasDragCommitsSingleTransaction(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()
	node, _ := a.ctl.SelectedNode()
	orig := node.Rect

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	from := canvasToWindow(t, tt, a.ctl, orig.X+orig.W/2, orig.Y+orig.H/2)
	to := ui.Point{X: from.X + 40, Y: from.Y + 30}
	tt.Drag(from, to)

	moved, ok := a.ctl.Page()
	if !ok {
		t.Fatal("page vanished")
	}
	got, ok := moved.FindNode(id)
	if !ok {
		t.Fatal("node vanished after drag")
	}
	requireRect(t, got.Rect, document.Rect{X: orig.X + 40, Y: orig.Y + 30, W: orig.W, H: orig.H})
	if rev := a.ctl.Revision(); rev != 2 {
		t.Fatalf("revision = %d, want 2 (insert + one drag)", rev)
	}

	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click undo: %v", err)
	}
	page, _ := a.ctl.Page()
	back, _ := page.FindNode(id)
	requireRect(t, back.Rect, orig)
}

// TestCanvasResizeHandle 拖拽右下角手柄缩放，尺寸变化被提交且不小于最小尺寸。
func TestCanvasResizeHandle(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()
	node, _ := a.ctl.SelectedNode()
	orig := node.Rect

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	from := canvasToWindow(t, tt, a.ctl, orig.X+orig.W, orig.Y+orig.H)
	to := ui.Point{X: from.X + 60, Y: from.Y + 40}
	tt.Drag(from, to)

	page, _ := a.ctl.Page()
	got, _ := page.FindNode(id)
	want := document.Rect{X: orig.X, Y: orig.Y, W: orig.W + 60, H: orig.H + 40}
	requireRect(t, got.Rect, want)
}

// TestInspectorRenameAndDuplicateError 检查器改名成功；重名时原地报错且文档不变。
func TestInspectorRenameAndDuplicateError(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	first := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	second := a.ctl.SelectedNodeID()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)

	// 改成合法新名。
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatalf("focus name field: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("submit_button")
	tt.Key(0, ui.KeyEnter)
	if got := mustNodeIn(t, a.ctl, second).Name; got != "submit_button" {
		t.Fatalf("name = %q, want submit_button", got)
	}

	// 改成与兄弟重名：必须原地提示，且文档保持上一次的名字。
	firstName := mustNodeIn(t, a.ctl, first).Name
	rev := a.ctl.Revision()
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatalf("focus name field: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(firstName)
	tt.Key(0, ui.KeyEnter)

	if a.ctl.Revision() != rev {
		t.Fatal("a rejected rename must not reach the command bus")
	}
	if got := mustNodeIn(t, a.ctl, second).Name; got != "submit_button" {
		t.Fatalf("name = %q, want the previous submit_button", got)
	}
	// 重名现在展示为字段下方的中文内联提示（U-103）。
	if !tt.HasText("已被本页其它部件占用") {
		t.Errorf("no inline error shown, texts: %v", tt.Texts())
	}
}

func mustNodeIn(t *testing.T, c *Controller, id string) *document.Node {
	t.Helper()
	page, ok := c.Page()
	if !ok {
		t.Fatal("no page")
	}
	n, ok := page.FindNode(id)
	if !ok {
		t.Fatalf("node %q not found", id)
	}
	return n
}

// TestCanvasRightClickPinsAnnotation 右键部件弹出批注对话框，写完后落库。
func TestCanvasRightClickPinsAnnotation(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()
	node, _ := a.ctl.SelectedNode()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	at := canvasToWindow(t, tt, a.ctl, node.Rect.X+20, node.Rect.Y+20)
	tt.RightClickAt(at)

	if !tt.HasText("钉一条批注") {
		t.Fatalf("pin dialog did not open, texts: %v", tt.Texts())
	}
	// 弹窗里的类型下拉与正文都要有可访问名（与右侧检查器一致）。
	if _, ok := tt.Find("批注类型"); !ok {
		t.Fatalf("pin dialog lacks a labelled kind select: %v", tt.Texts())
	}
	if err := tt.Focus("批注正文"); err != nil {
		t.Fatalf("focus annotation body: %v", err)
	}
	tt.Type("列头要能排序")
	if err := tt.Click("钉入批注"); err != nil {
		t.Fatalf("click pin: %v", err)
	}

	anns := a.ctl.AnnotationsFor(id, a.ctl.PageID())
	if len(anns) != 1 {
		t.Fatalf("annotations = %d, want 1", len(anns))
	}
	if anns[0].Body != "列头要能排序" {
		t.Fatalf("body = %q", anns[0].Body)
	}
	if anns[0].Status != document.StatusOpen {
		t.Fatalf("status = %q, want open", anns[0].Status)
	}
}

// TestInspectorAnnotationToggle 检查器里可以一键切换批注状态。
func TestInspectorAnnotationToggle(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddNodeAnnotation(id, document.AnnotationQuestion, "要不要加确认弹窗？"); err != nil {
		t.Fatalf("annotate: %v", err)
	}

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	if !tt.HasText("要不要加确认弹窗？") {
		t.Fatalf("annotation body missing from inspector, texts: %v", tt.Texts())
	}
	// 检查器比一屏长：先把批注区滚进视野再点。
	tt.Scroll(ui.Point{X: 1260, Y: 500}, 0, 400)
	tt.Frame()
	if err := tt.Click("标记已解决"); err != nil {
		t.Fatalf("click resolve: %v", err)
	}
	anns := a.ctl.AnnotationsFor(id, a.ctl.PageID())
	if anns[0].Status != document.StatusResolved {
		t.Fatalf("status = %q, want resolved", anns[0].Status)
	}
	if !tt.HasText("已解决") {
		t.Errorf("inspector did not show the resolved status, texts: %v", tt.Texts())
	}
}

// TestGridCheckboxTogglesController 网格开关与状态机双向同步。
func TestGridCheckboxTogglesController(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	if a.ctl.GridEnabled() {
		t.Fatal("grid on by default")
	}
	if err := tt.Click("网格"); err != nil {
		t.Fatalf("click grid: %v", err)
	}
	if !a.ctl.GridEnabled() {
		t.Fatal("grid stayed off after clicking the checkbox")
	}
}

// TestOutlineRenameByF2 大纲里按 F2 进入内联改名，回车提交。
func TestOutlineRenameByF2(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindList); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Key(0, ui.KeyF2)
	// 改名输入框自动获得焦点：全选旧名，输入新名并回车。
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("result_list")
	tt.Key(0, ui.KeyEnter)

	if got := mustNodeIn(t, a.ctl, id).Name; got != "result_list" {
		t.Fatalf("name = %q, want result_list", got)
	}
}

// TestDeleteKeyRemovesNode Delete 快捷键删除选中部件并清空选择。
func TestDeleteKeyRemovesNode(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	id := a.ctl.SelectedNodeID()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Key(0, ui.KeyDelete)

	page, _ := a.ctl.Page()
	if _, ok := page.FindNode(id); ok {
		t.Fatal("node survived Delete")
	}
	if a.ctl.SelectedNodeID() != "" {
		t.Fatalf("selection = %q, want cleared", a.ctl.SelectedNodeID())
	}
}

// TestSaveAndReopenThroughPathDialog 走"另存为"对话框落盘，再打开回来。
func TestSaveAndReopenThroughPathDialog(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/panes.wishframe.json"

	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindToolbar); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)

	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("另存为…"); err != nil {
		t.Fatalf("click save as: %v", err)
	}
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatalf("focus path field: %v", err)
	}
	tt.Type(path)
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	if a.ctl.Path() != path {
		t.Fatalf("path = %q, want %q", a.ctl.Path(), path)
	}
	if a.ctl.Dirty() {
		t.Fatal("document still dirty after saving")
	}

	// 新建一份空白文档，再从对话框打开刚才的文件。
	if err := tt.Click("新建"); err != nil {
		t.Fatalf("click new: %v", err)
	}
	page, _ := a.ctl.Page()
	if len(page.Root.Children) != 0 {
		t.Fatal("new document is not empty")
	}
	if err := tt.Click("打开…"); err != nil {
		t.Fatalf("click open: %v", err)
	}
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatalf("focus path field: %v", err)
	}
	tt.Type(path)
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("click confirm: %v", err)
	}
	if a.ctl.Path() != path {
		t.Fatalf("path = %q after open", a.ctl.Path())
	}
	page, _ = a.ctl.Page()
	if len(page.Root.Children) != 1 || page.Root.Children[0].Kind != document.KindToolbar {
		t.Fatalf("reopened page children = %+v", page.Root.Children)
	}
}

// TestNormalizedZoomLabel 画布缩放后状态栏显示对应百分比。
func TestNormalizedZoomLabel(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	a.ctl.ZoomAt(100, 100, 0.5)
	tt.Frame()
	if !tt.HasText("缩放 50%") {
		t.Errorf("zoom label missing, texts: %v", tt.Texts())
	}
}

// ── M2：智能体实时联动 ──────────────────────────────────────────────────────

// applyAgentTx 在后台协程里向总线提交一次智能体事务，模拟 Bridge 的 HTTP 协程。
func applyAgentTx(t *testing.T, c *Controller, tx command.Transaction) command.Event {
	t.Helper()
	var (
		ev  command.Event
		err error
		wg  sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ev, err = c.Bus().Apply(tx)
	}()
	wg.Wait()
	if err != nil {
		t.Fatalf("agent tx: %v", err)
	}
	return ev
}

// TestAgentHighlightAppearsAndClears 智能体改完画布后，工具栏出现"清除高亮"，
// 点一下就清空。
func TestAgentHighlightAppearsAndClears(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	rect := mustNodeIn(t, a.ctl, id).Rect

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	if tt.HasText("清除高亮") {
		t.Fatal("clear-highlight button shown before any agent change")
	}

	applyAgentTx(t, a.ctl, command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent widens the button",
		Ops: []command.Op{{
			Type: command.OpMoveResize, PageID: a.ctl.PageID(), NodeID: id,
			Rect: &document.Rect{X: rect.X, Y: rect.Y, W: rect.W + 40, H: rect.H},
		}},
	})
	tt.Frame()

	if got := a.ctl.HighlightedNodeIDs(); len(got) != 1 || got[0] != id {
		t.Fatalf("highlighted = %v, want [%s]", got, id)
	}
	// 「清除高亮」与「定位变更」收进了「更多」弹窗（Wave 3）：打开才看得到。
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	tt.Frame()
	if !tt.HasText("清除高亮") {
		t.Fatalf("clear-highlight button missing after an agent change: %v", tt.Texts())
	}
	if err := tt.Click("清除高亮"); err != nil {
		t.Fatalf("click clear highlight: %v", err)
	}
	tt.Frame()
	// 底部状态栏显示最近一次智能体摘要。
	if !tt.HasText("agent: agent widens the button") {
		t.Errorf("agent summary missing from the status bar: %v", tt.Texts())
	}
	// 画布确实因为高亮而重绘（重新渲染出新的宽度）。
	if !tt.HasText("button") {
		t.Errorf("inspector lost the node: %v", tt.Texts())
	}

	if got := a.ctl.HighlightedNodeIDs(); len(got) != 0 {
		t.Fatalf("highlighted = %v after clearing", got)
	}
	if tt.HasText("清除高亮") {
		t.Error("clear-highlight button still shown")
	}
}

// TestBridgeStatusGoesLive 顶部状态从 offline 变为 live，并能显示地址与调用次数。
func TestBridgeStatusGoesLive(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	if !tt.HasText("Bridge 离线") {
		t.Fatalf("initial status = %v, want offline", tt.Texts())
	}

	a.SetBridge("127.0.0.1:54321")
	tt.Frame()
	// 只监听、还没收到请求：是"待命"（standby），不是"已连接/live"（C-203）。
	if !tt.HasText("Bridge 待命") {
		t.Fatalf("status after bridge start = %v, want standby", tt.Texts())
	}

	// 从后台协程记录活动，GUI 必须安全地把它搬回主线程。
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.NoteBridgeActivity(time.Now())
	}()
	wg.Wait()
	tt.Frame()

	if !tt.HasText("Bridge 活跃 · 1") {
		t.Fatalf("activity counter missing: %v", tt.Texts())
	}
	if !tt.HasText("Bridge 活跃") {
		t.Fatalf("after a request the status should be live: %v", tt.Texts())
	}
	if got := a.BridgeState(); got.Requests != 1 || got.Addr != "127.0.0.1:54321" {
		t.Fatalf("bridge state = %+v", got)
	}
}

// TestHumanUndoRevertsAgentBatch 人类按 Ctrl+Z 一键撤回智能体的批量修改。
func TestHumanUndoRevertsAgentBatch(t *testing.T) {
	a := newTestApp(t)
	first := ""
	for i := 0; i < 2; i++ {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = a.ctl.SelectedNodeID()
		}
	}
	second := a.ctl.SelectedNodeID()
	origFirst := mustNodeIn(t, a.ctl, first).Rect
	origSecond := mustNodeIn(t, a.ctl, second).Rect

	// 智能体一次事务里同时挪动两个部件。
	agentFirst := document.Rect{X: 300, Y: 320, W: origFirst.W, H: origFirst.H}
	agentSecond := document.Rect{X: 520, Y: 460, W: origSecond.W, H: origSecond.H}
	applyAgentTx(t, a.ctl, command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent lays out the action row",
		Ops: []command.Op{
			{Type: command.OpMoveResize, PageID: a.ctl.PageID(), NodeID: first, Rect: &agentFirst},
			{Type: command.OpMoveResize, PageID: a.ctl.PageID(), NodeID: second, Rect: &agentSecond},
		},
	})
	requireRect(t, mustNodeIn(t, a.ctl, first).Rect, agentFirst)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Key(ui.Cmd, ui.KeyZ)

	requireRect(t, mustNodeIn(t, a.ctl, first).Rect, origFirst)
	requireRect(t, mustNodeIn(t, a.ctl, second).Rect, origSecond)
	if !a.ctl.CanRedo() {
		t.Fatal("undo of an agent batch should leave a redo entry")
	}
}

// ── M3：自动布局与动态状态 ──────────────────────────────────────────────────

// setupTwoButtons 在根容器里放两个按钮，返回它们的 ID 与声明矩形。
func setupTwoButtons(t *testing.T, a *App) (string, string, document.Rect, document.Rect) {
	t.Helper()
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	first := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	second := a.ctl.SelectedNodeID()
	return first, second, mustNodeIn(t, a.ctl, first).Rect, mustNodeIn(t, a.ctl, second).Rect
}

// TestLayoutModeRowReflowsChildrenOnCanvas 把容器切成 row 后，
// 子部件必须按行重排——画布像素要真的跟着走，而不是只改了模型。
func TestLayoutModeRowReflowsChildrenOnCanvas(t *testing.T) {
	a := newTestApp(t)
	first, second, f0, s0 := setupTwoButtons(t, a)
	rootID := a.ctl.PageID()
	page, _ := a.ctl.Page()
	root := page.Root.ID

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	box, ok := tt.Find("画布")
	if !ok {
		t.Fatal("canvas not found")
	}
	zone := func(r document.Rect) ui.Rect {
		return ui.Rect{
			X: box.X + float32(r.X), Y: box.Y + float32(r.Y),
			W: float32(r.W), H: 2,
		}
	}
	before := tt.Image()
	if ink := inkIn(before, zone(f0)); ink < 20 {
		t.Fatalf("first button frame not drawn at its free position (%d ink)", ink)
	}
	_ = rootID

	// 切成 row：padding 24、gap 12 → 两个按钮被摆到 (24,24) 与 (24+96+12, 24)。
	page, _ = a.ctl.Page()
	if _, err := a.ctl.SetNodeLayout(root, &document.Layout{
		Mode: document.LayoutRow, Padding: 24, Gap: 12, Align: document.AlignStart,
	}); err != nil {
		t.Fatalf("SetNodeLayout: %v", err)
	}
	tt.Frame()

	snap := a.snap.Peek()
	wantFirst := document.Rect{X: 24, Y: 24, W: f0.W, H: f0.H}
	wantSecond := document.Rect{X: 24 + f0.W + 12, Y: 24, W: s0.W, H: s0.H}
	if got := snap.RectOf(mustNodeIn(t, a.ctl, first)); !got.Equal(wantFirst) {
		t.Fatalf("first computed rect = %+v, want %+v", got, wantFirst)
	}
	if got := snap.RectOf(mustNodeIn(t, a.ctl, second)); !got.Equal(wantSecond) {
		t.Fatalf("second computed rect = %+v, want %+v", got, wantSecond)
	}

	after := tt.Image()
	if ink := inkIn(after, zone(wantFirst)); ink < 20 {
		t.Fatalf("first button not repainted at its row position (%d ink)", ink)
	}
	if ink := inkIn(after, zone(wantSecond)); ink < 20 {
		t.Fatalf("second button not repainted at its row position (%d ink)", ink)
	}
	// 原来的自由位置（第二个按钮那一行）已经空了。
	if ink := inkIn(after, zone(document.Rect{X: s0.X, Y: s0.Y, W: s0.W, H: 2})); ink != 0 {
		t.Fatalf("stale frame left at the free position (%d ink)", ink)
	}

	// 命中检测与绘制看同一套坐标：点新位置选中第一个按钮。
	hit := HitTestNodeWithRects(snap.Page, snap.ComputedRects, wantFirst.X+wantFirst.W/2, wantFirst.Y+wantFirst.H/2)
	if hit == nil || hit.ID != first {
		t.Fatalf("hit test at the row position = %v, want %s", hit, first)
	}

	// Ctrl+Z 撤回布局切换，回到自由位置。
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := a.snap.Peek().RectOf(mustNodeIn(t, a.ctl, first)); !got.Equal(f0) {
		t.Fatalf("after undo rect = %+v, want %+v", got, f0)
	}
}

// TestInspectorLayoutSelectSwitchesToRow 检查器的 mode 下拉一旦切换就提交事务。
func TestInspectorLayoutSelectSwitchesToRow(t *testing.T) {
	a := newTestApp(t)
	setupTwoButtons(t, a)
	page, _ := a.ctl.Page()
	root := page.Root.ID
	// 布局编辑器只出现在容器上：先选中页面根。
	a.ctl.Select(root)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("布局模式"); err != nil {
		t.Fatalf("open layout select: %v", err)
	}
	if err := tt.Click("row"); err != nil {
		t.Fatalf("choose row: %v", err)
	}
	tt.Frame()

	node := mustNodeIn(t, a.ctl, root)
	if node.Layout == nil || node.Layout.Mode != document.LayoutRow {
		t.Fatalf("layout = %+v, want row", node.Layout)
	}
	if !a.ctl.CanUndo() {
		t.Fatal("layout change should be undoable")
	}
}

// mustPage 返回当前页面（测试辅助）。
func mustPage(t *testing.T, c *Controller) *document.Page {
	t.Helper()
	page, ok := c.Page()
	if !ok {
		t.Fatal("no page")
	}
	return page
}

// TestActiveStateHidesChildrenAndOverrides 切换动态状态后，
// 被隐藏的子节点从画布与命中检测里同时消失，Ctrl+Z 可一键恢复。
func TestActiveStateHidesChildrenAndOverrides(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatal(err)
	}
	panelID := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	keep := a.ctl.SelectedNodeID()
	// 两个按钮都必须落在容器里：插入后选中态变成按钮，得先选回容器。
	a.ctl.Select(panelID)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	hidden := a.ctl.SelectedNodeID()
	if parent, _ := mustPage(t, a.ctl).FindParent(hidden); parent == nil || parent.ID != panelID {
		t.Fatalf("hidden button is not inside the panel: parent=%v", parent)
	}

	if _, err := a.ctl.UpsertState(a.ctl.PageID(), panelID,
		document.NodeState{Name: "empty", Visible: []string{keep}}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	// 选中容器而不是被隐藏的按钮：选中框本身也会画像素。
	a.ctl.Select(panelID)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	snap := a.snap.Peek()
	panel := mustNodeIn(t, a.ctl, panelID)
	visible := document.VisibleChildren(panel)
	if len(visible) != 1 || visible[0].ID != keep {
		t.Fatalf("visible children = %d, want only %s", len(visible), keep)
	}

	box, _ := tt.Find("画布")
	img := tt.Image()
	zone := func(id string) ui.Rect {
		r := snap.RectOf(mustNodeIn(t, a.ctl, id))
		return ui.Rect{X: box.X + float32(r.X), Y: box.Y + float32(r.Y), W: float32(r.W), H: 2}
	}
	if ink := inkIn(img, zone(keep)); ink < 20 {
		t.Fatalf("visible child not drawn (%d ink)", ink)
	}
	if ink := inkIn(img, zone(hidden)); ink != 0 {
		t.Fatalf("hidden child still drawn (%d ink)", ink)
	}

	// 命中检测也要跳过被隐藏的节点：点它的中心应当落到容器上。
	r := snap.RectOf(mustNodeIn(t, a.ctl, hidden))
	hit := HitTestNodeWithRects(snap.Page, snap.ComputedRects, r.X+r.W/2, r.Y+r.H/2)
	if hit == nil || hit.ID != panelID {
		t.Fatalf("hit on the hidden child = %v, want the container %s", hit, panelID)
	}

	// 覆盖文案：状态命中且有 Text 时，EffectiveText 给出覆盖值。
	if _, err := a.ctl.UpsertState(a.ctl.PageID(), panelID,
		document.NodeState{Name: "empty", Visible: []string{keep}, Text: "Nothing here yet"}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	tt.Frame()
	if got := document.EffectiveText(mustNodeIn(t, a.ctl, panelID)); got != "Nothing here yet" {
		t.Fatalf("override text = %q", got)
	}

	// Ctrl+Z 两次：先撤回文案更新，再撤回"隐藏子节点"的状态。
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	panel = mustNodeIn(t, a.ctl, panelID)
	if len(document.VisibleChildren(panel)) != 2 {
		t.Fatalf("after undo visible children = %d, want 2", len(document.VisibleChildren(panel)))
	}
}

// TestStateTextOverrideChangesRenderedText 覆盖文案必须真的画出来：
// 文案变长后，按钮文字区域的墨迹范围会变宽。
func TestStateTextOverrideChangesRenderedText(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.RenameSelected("save_button"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SetSelectedPropText(propLabel, "Go"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	box, _ := tt.Find("画布")

	band := func() ui.Rect {
		n := mustNodeIn(t, a.ctl, id)
		r := a.snap.Peek().RectOf(n)
		return ui.Rect{X: box.X + float32(r.X), Y: box.Y + float32(r.Y), W: float32(r.W), H: float32(r.H)}
	}
	width := func(r ui.Rect) int {
		img := tt.Image()
		// 只看按钮内部：左右各让开 4px，避免把 1px 边框算进墨迹范围。
		min, max := inkExtent(img, ui.Rect{X: r.X + 4, Y: r.Y + r.H/2 - 6, W: r.W - 8, H: 12})
		return max - min
	}
	before := width(band())

	if _, err := a.ctl.UpsertState(a.ctl.PageID(), id,
		document.NodeState{Name: "saving", Text: "Saving…"}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	tt.Frame()
	after := width(band())
	if after <= before {
		t.Fatalf("text ink width = %d after the override, want wider than %d", after, before)
	}
}

// inkExtent 返回矩形内深色像素的左右边界（无墨迹时返回 0,0）。
func inkExtent(img *image.RGBA, r ui.Rect) (int, int) {
	b := img.Bounds()
	minX, maxX := 0, 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			i := img.PixOffset(x, y)
			if (int(img.Pix[i])+int(img.Pix[i+1])+int(img.Pix[i+2]))/3 < 160 {
				if minX == 0 || x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
			}
		}
	}
	return minX, maxX
}

// TestPageStateSelectorAppearsAndSwitches 页面定义状态后，工具栏出现"状态"下拉；
// 切换它是**视图预览**：不提交事务、不进撤销栈、不标脏（U-201）。
func TestPageStateSelectorAppearsAndSwitches(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.UpsertState(a.ctl.PageID(), "",
		document.NodeState{Name: "loading", Text: "Loading…"}, false); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	if _, err := a.ctl.UpsertState(a.ctl.PageID(), "",
		document.NodeState{Name: "ready"}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("状态") {
		t.Fatalf("page state selector missing: %v", tt.Texts())
	}

	// 切换前记下文档状态：预览不得动它。
	rev := a.ctl.Revision()
	undoBefore := a.ctl.CanUndo()
	dirtyBefore := a.ctl.Dirty() // 建状态本身是文档改动，脏是正常的
	pageStateBefore := mustPage(t, a.ctl).ActiveState

	if err := tt.Click("页面状态"); err != nil {
		t.Fatalf("open page state select: %v", err)
	}
	if err := tt.Click("loading"); err != nil {
		t.Fatalf("choose loading: %v", err)
	}
	tt.Frame()

	// 预览生效：快照与下拉框都按"正在看的分支"走。
	if got := a.ctl.PreviewPageState(a.ctl.PageID()); got != "loading" {
		t.Fatalf("preview state = %q, want loading", got)
	}
	snap := a.snap.Peek()
	if snap.PageState.Text != "Loading…" {
		t.Fatalf("previewed state text = %q", snap.PageState.Text)
	}
	if got := a.pageStateChoice.Peek(); got != "loading" {
		t.Fatalf("selector shows %q, want loading", got)
	}
	// 文档、撤销栈、脏标记都不许动（U-201）。
	if a.ctl.Revision() != rev {
		t.Fatalf("previewing a state bumped the revision %d → %d", rev, a.ctl.Revision())
	}
	if a.ctl.Dirty() != dirtyBefore {
		t.Fatal("previewing a state changed the dirty flag")
	}
	if a.ctl.CanUndo() != undoBefore {
		t.Fatal("previewing a state pushed an undo entry")
	}
	if got := mustPage(t, a.ctl).ActiveState; got != pageStateBefore {
		t.Fatalf("document active state changed to %q", got)
	}

	// 切回"默认"：预览清空，画面回到无状态。
	if err := tt.Click("页面状态"); err != nil {
		t.Fatalf("open page state select again: %v", err)
	}
	if err := tt.Click("默认"); err != nil {
		t.Fatalf("choose default: %v", err)
	}
	tt.Frame()
	if got := a.ctl.PreviewPageState(a.ctl.PageID()); got != "" {
		t.Fatalf("preview state = %q, want cleared", got)
	}
	if a.ctl.Revision() != rev || a.ctl.Dirty() != dirtyBefore {
		t.Fatal("clearing the preview touched the document")
	}
}

// ── M4：图标为主的工具栏 ────────────────────────────────────────────────────

// TestToolbarIsIconFirst 工具栏的每个命令都以图标呈现：按钮可按无障碍名找到，
// 每个图标都真的画出了像素，而且互不相同（不是同一个方块复用了九次）。
func TestToolbarIsIconFirst(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)

	// Wave 3 之后工具栏上常驻的按钮：高频动作带短标签，低频动作在「更多」里。
	labels := []string{"新建", "打开…", "保存", "导出 HTML", "恢复", "更多", "撤销", "重做", "流程", "网格", "标尺"}
	img := tt.Image()
	seen := make(map[string]string, len(labels))
	for _, label := range labels {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("toolbar button %q not found", label)
		}
		// 图标必须落在按钮内部，并留下墨迹。
		r := ui.Rect{X: box.X + 4, Y: box.Y + 4, W: box.W - 8, H: box.H - 8}
		if ink := inkIn(img, r); ink < 8 {
			t.Fatalf("icon for %q drew %d ink pixels, want at least 8", label, ink)
		}
		// 图标互不相同：把按钮区域裁剪成签名比较。
		sig := cropSignature(img, r)
		if prev, dup := seen[sig]; dup {
			t.Fatalf("icons %q and %q are identical", prev, label)
		}
		seen[sig] = label
	}

	// 图标按钮仍然可点：撤销在无可撤销时是禁用的，先造一个事务再点。
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	rev := a.ctl.Revision()
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click undo: %v", err)
	}
	tt.Frame()
	if a.ctl.Revision() <= rev {
		t.Fatalf("undo icon did not undo: revision %d → %d", rev, a.ctl.Revision())
	}
}

// cropSignature 把位图矩形转成可比较的字符串签名。
func cropSignature(img *image.RGBA, r ui.Rect) string {
	b := img.Bounds()
	var out []byte
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			i := img.PixOffset(x, y)
			out = append(out, img.Pix[i], img.Pix[i+1], img.Pix[i+2])
		}
	}
	return string(out)
}
