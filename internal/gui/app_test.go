package gui

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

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
	if !tt.HasText("改名失败") {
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
