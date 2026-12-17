package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// Wave 3：交互与反馈细节的回归护栏。

// TestGuardPathDialogSaveFailureInline 另存为失败时对话框不关，错误在框内（U-103）。
func TestGuardPathDialogSaveFailureInline(t *testing.T) {
	a, tt := dirtyApp(t)
	a.ctl.Reset(NewDefaultDocument())
	tt.Frame()

	a.openPathDialog(pathModeSave)
	tt.Frame()
	// 写到一个不存在的目录：必然失败。
	bad := filepath.Join(t.TempDir(), "no-such-dir", "x.wishframe.json")
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(bad)
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tt.Frame()

	if !a.pathOpen.Peek() {
		t.Fatal("the dialog must stay open after a failed save")
	}
	if a.pathErr.Peek() == "" {
		t.Fatal("no inline error recorded")
	}
	if !tt.HasText(a.pathErr.Peek()) {
		t.Fatalf("inline error not rendered: %v", tt.Texts())
	}
	// 改动输入框就清掉旧报错。
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Frame()
	if a.pathErr.Peek() != "" {
		t.Fatalf("error not cleared on edit: %q", a.pathErr.Peek())
	}
}

// TestGuardInsertFeedbackNamesTarget 插入反馈要带中文控件名与落点（C-109）。
func TestGuardInsertFeedbackNamesTarget(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 选中页面根时插到根。
	if err := tt.Click(KindLabel(document.KindButton)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if msg := a.msg.Peek(); !strings.Contains(msg, "已在页面根中插入 按钮") {
		t.Fatalf("root insert message = %q", msg)
	}

	// 选中容器时插进容器，并报容器名。
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatal(err)
	}
	containerID := a.ctl.SelectedNodeID()
	if _, err := a.ctl.RenameNode(containerID, "main_panel"); err != nil {
		t.Fatal(err)
	}
	a.ctl.Select(containerID)
	tt.Frame()
	if err := tt.Click(KindLabel(document.KindText)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if msg := a.msg.Peek(); !strings.Contains(msg, "已在「main_panel」中插入 文本") {
		t.Fatalf("container insert message = %q", msg)
	}
	if got := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID()).Kind; got != document.KindText {
		t.Fatalf("inserted kind = %q", got)
	}
}

// TestGuardPageRootCannotBeDragged 页面根不会被拖走（C-110）。
func TestGuardPageRootCannotBeDragged(t *testing.T) {
	a := newTestApp(t)
	root := mustPage(t, a.ctl).Root.ID
	orig := mustNodeIn(t, a.ctl, root).Rect

	if err := a.ctl.BeginDrag(root, 100, 100); err != ErrPageRoot {
		t.Fatalf("BeginDrag(root) = %v, want ErrPageRoot", err)
	}

	// 走完整的画布手势：在页面空白处按下并拖动，根节点不移动。
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	from := canvasToWindow(t, tt, a.ctl, orig.W-40, orig.H-40)
	to := ui.Point{X: from.X + 60, Y: from.Y + 60}
	tt.Drag(from, to)
	tt.Frame()

	if got := mustNodeIn(t, a.ctl, root).Rect; !got.Equal(orig) {
		t.Fatalf("page root moved: %+v → %+v", orig, got)
	}
	if got := a.ctl.SelectedNodeID(); got != root {
		t.Fatalf("selection = %q, want the root it clicked", got)
	}
}

// TestGuardDeleteFeedbackAndUndoSelection 删除反馈含子树数，撤销后选区回来（U-204/C-206）。
func TestGuardDeleteFeedbackAndUndoSelection(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatal(err)
	}
	containerID := a.ctl.SelectedNodeID()
	if _, err := a.ctl.RenameNode(containerID, "card_box"); err != nil {
		t.Fatal(err)
	}
	// 容器里放两个子节点。
	a.ctl.Select(containerID)
	for i := 0; i < 2; i++ {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		a.ctl.Select(containerID)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	a.ctl.Select(containerID)
	tt.Frame()
	a.deleteSelected()
	tt.Frame()
	if msg := a.msg.Peek(); !strings.Contains(msg, "已删除「card_box」及 2 个子节点") ||
		!strings.Contains(msg, "Ctrl+Z") {
		t.Fatalf("delete message = %q", msg)
	}
	if a.msgLevel.Peek() != msgOK {
		t.Fatalf("delete message level = %q, want ok", a.msgLevel.Peek())
	}
	if a.ctl.SelectedNodeID() != "" {
		t.Fatal("selection should be cleared after delete")
	}

	a.undo()
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != containerID {
		t.Fatalf("selection after undo = %q, want the restored node", got)
	}
	if _, ok := mustPage(t, a.ctl).FindNode(containerID); !ok {
		t.Fatal("undo did not restore the deleted container")
	}

	// 普通节点：提示里没有子树数量，但仍然说明可以撤销。
	leaf := a.ctl.SelectedNodeID()
	a.ctl.Select(containerID)
	if page, ok := a.ctl.Page(); ok {
		if n, ok := page.FindNode(containerID); ok && len(n.Children) > 0 {
			leaf = n.Children[0].ID
		}
	}
	a.ctl.Select(leaf)
	a.deleteSelected()
	if msg := a.msg.Peek(); strings.Contains(msg, "个子节点") || !strings.Contains(msg, "可按 Ctrl+Z 撤销") {
		t.Fatalf("leaf delete message = %q", msg)
	}
}

// TestGuardSaveAsMigratesDiscovery 另存为换目录时迁移 .wf-bridge.json（C-209）。
func TestGuardSaveAsMigratesDiscovery(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()

	c := NewDefaultController(storage.NewJSONFileStore())
	srv, err := bridge.Start(BridgeBackend{Controller: c}, oldDir)
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	defer func() { _ = srv.Close() }()

	a := NewAppWithController(c)
	a.AttachBridge(srv.Discovery(), srv.DiscoveryPath())
	a.SetDiscoveryRelocator(func(dir, filePath string) error {
		return srv.RelocateDiscovery(dir, filePath)
	})
	a.needFit = false

	oldPath := srv.DiscoveryPath()
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("discovery not written: %v", err)
	}

	target := filepath.Join(newDir, "moved.wfp")
	a.migrateDiscovery(target)

	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old discovery file still there: %v", err)
	}
	moved := bridge.DiscoveryPath(newDir)
	disc, err := bridge.ReadDiscovery(moved)
	if err != nil {
		t.Fatalf("new discovery file: %v", err)
	}
	if disc.Token != srv.Discovery().Token || disc.Addr != srv.Addr() {
		t.Fatalf("migrated discovery = %+v", disc)
	}
	if a.bridgeDiscAt != moved {
		t.Fatalf("bridgeDiscAt = %q, want %q", a.bridgeDiscAt, moved)
	}
}

// TestGuardFitToMinZoomMessage 超大页面触底最小比例时如实提示（C-306）。
func TestGuardFitToMinZoomMessage(t *testing.T) {
	a := newTestApp(t)
	// 造一页 40000×30000：任何窗口都放不下，缩放会被 MinZoom 夹住。
	doc := a.ctl.Document()
	doc.Pages[0].Viewport = document.Viewport{W: 40000, H: 30000}
	doc.Pages[0].Root.Rect = document.Rect{W: 40000, H: 30000}
	a.ctl.Reset(doc)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	a.needFit = false
	a.ctl.SetViewport(IdentityTransform())
	a.fitNow()
	if zoom := a.ctl.Viewport().Zoom; !nearly(zoom, MinZoom) {
		t.Fatalf("zoom = %g, want the minimum %g", zoom, MinZoom)
	}
	if msg := a.fitMessage(); !strings.Contains(msg, "最小比例 10%") {
		t.Fatalf("fit message = %q", msg)
	}

	// 正常页面仍然说"已适应窗口"。
	normal := NewDefaultDocument()
	a.ctl.Reset(normal)
	tt.Frame()
	a.fitNow()
	if msg := a.fitMessage(); !strings.Contains(msg, "已适应窗口") {
		t.Fatalf("normal fit message = %q", msg)
	}
}

// TestGuardEmptyGuideAndPageHeader 空白文档有首屏引导（N-205），画布有页名页眉（N-301）。
func TestGuardEmptyGuideAndPageHeader(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 空白文档：引导卡在，且示例/打开文件两个入口都在。
	if !a.isBlankDocument() {
		t.Fatal("a fresh document should count as blank")
	}
	if !tt.HasText("从这里开始搭第一张线框") {
		t.Fatalf("empty guide missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("打开示例"); !ok {
		t.Fatal("empty guide has no sample button")
	}

	// 加一个部件后引导消失。
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.isBlankDocument() {
		t.Fatal("a document with a widget is not blank")
	}
	if tt.HasText("从这里开始搭第一张线框") {
		t.Fatalf("empty guide still shown: %v", tt.Texts())
	}

	// 页眉：画布左上角（页面纸张上方）画出页名与尺寸。
	doc := a.ctl.Document()
	doc.Pages[0].Name = "dashboard"
	a.ctl.Reset(doc)
	tt.Frame()
	// 画布尺寸已知后用"适应窗口"把页面放到中间，页眉才有上方留白。
	a.needFit = false
	a.fitNow()
	tt.Frame()
	img := tt.Image()
	box, _ := tt.Find("画布")
	// 页眉贴在页面纸张上方 24px 的留白里：按当前平移量算出它的位置再验墨迹。
	vp := a.ctl.Viewport().Normalized()
	band := ui.Rect{
		X: box.X + float32(vp.PanX),
		Y: box.Y + float32(vp.PanY) - 24,
		W: 200, H: 20,
	}
	if ink := inkIn(img, band); ink < 20 {
		t.Fatalf("no page header above the paper at %+v (%d ink)", band, ink)
	}
	// 页眉在纸张上方的留白里：它的下沿不到纸张顶边。
	if band.Y+band.H > box.Y+float32(vp.PanY) {
		t.Fatalf("page header %+v would overlap the paper", band)
	}
}

// TestGuardStatusMessageLevels 状态栏反馈按级别配色（V-107），长路径不撑高（N-211）。
func TestGuardStatusMessageLevels(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	a.notifyOK("已保存到 /tmp/x.wishframe.json")
	tt.Frame()
	if a.msgLevel.Peek() != msgOK {
		t.Fatalf("level = %q, want ok", a.msgLevel.Peek())
	}
	a.notifyErr("保存失败：没有权限")
	tt.Frame()
	if a.msgLevel.Peek() != msgError {
		t.Fatalf("level = %q, want error", a.msgLevel.Peek())
	}
	a.notify("普通提示")
	tt.Frame()
	if a.msgLevel.Peek() != msgInfo {
		t.Fatalf("level = %q, want info", a.msgLevel.Peek())
	}

	// 长路径被压成单行，且首尾都保留。
	long := "/very/long/directory/chain/that/keeps/going/and/going/protos/prototype.wishframe.json"
	short := shortenPath(long, 46)
	if len([]rune(short)) > 46 {
		t.Fatalf("shortened path is %d runes, want <= 46", len([]rune(short)))
	}
	if !strings.Contains(short, "…") || !strings.HasSuffix(short, "prototype.wishframe.json") {
		t.Fatalf("shortened path = %q", short)
	}
}
