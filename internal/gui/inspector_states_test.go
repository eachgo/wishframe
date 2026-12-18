package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── V-306 / U-306 / C-117 / P-202：内联校验可读、可感知、不跳动 ──────────────

// TestInlineErrorIsAnnounced 校验失败不只画一行红字：控件本身要标记为 invalid，
// 错误消息进无障碍树，辅助技术也能读（V-306）。
func TestInlineErrorIsAnnounced(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	before, ok := tt.AccessNamed("w 输入")
	if !ok {
		t.Fatal("width field missing from the accessibility tree")
	}
	if before.Invalid {
		t.Fatal("a valid field is marked invalid")
	}

	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("abc")
	blurAway(t, tt)

	after, ok := tt.AccessNamed("w 输入")
	if !ok {
		t.Fatal("width field disappeared")
	}
	if !after.Invalid {
		t.Fatal("the field is not marked invalid after a bad value")
	}
	if !strings.Contains(after.Description, "请输入数字") {
		t.Fatalf("error not in the description: %q", after.Description)
	}
	if len(after.ErrorMessage) == 0 {
		t.Fatal("no aria-errormessage relation on the field")
	}

	// 改回合法值：invalid 立刻撤掉。
	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("160")
	blurAway(t, tt)
	fixed, _ := tt.AccessNamed("w 输入")
	if fixed.Invalid {
		t.Fatal("the field stays invalid after a valid value")
	}
	if strings.Contains(fixed.Description, "请输入数字") {
		t.Fatalf("stale error in the description: %q", fixed.Description)
	}
}

// TestInlineErrorDoesNotShiftLayout 错误出现/消失时，相邻字段与整列的位置不变
// （V-307 / U-306 / C-117 / P-202）。
func TestInlineErrorDoesNotShiftLayout(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	probe := func(t *testing.T) map[string]ui.Rect {
		t.Helper()
		out := make(map[string]ui.Rect, 4)
		for _, label := range []string{"y 输入", "h 输入", "类型 按钮（button）"} {
			if r, ok := tt.Find(label); ok {
				out[label] = r
			}
		}
		return out
	}
	clean := probe(t)
	if len(clean) < 2 {
		t.Fatalf("probe fields missing: %v", tt.Texts())
	}

	// 让 w 出错：错误出现在 w 自己的行内槽位里。
	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("abc")
	blurAway(t, tt)
	if !tt.HasText("请输入数字") {
		t.Fatalf("no inline error: %v", tt.Texts())
	}

	broken := probe(t)
	for label, before := range clean {
		after, ok := broken[label]
		if !ok {
			t.Fatalf("%q vanished when the error appeared", label)
		}
		if after.Y != before.Y {
			t.Fatalf("%q moved vertically: %g → %g (layout shifted when the error appeared)",
				label, before.Y, after.Y)
		}
	}

	// 错误消失后同样不动。
	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("200")
	blurAway(t, tt)
	recovered := probe(t)
	for label, before := range clean {
		if after := recovered[label]; after.Y != before.Y {
			t.Fatalf("%q moved after the error cleared: %g → %g", label, before.Y, after.Y)
		}
	}
}

// TestInlineErrorClearsAsSoonAsDraftIsValid 草稿一改回合法就撤掉陈旧红字，
// 不用等下一次失焦提交（P-103）。
func TestInlineErrorClearsAsSoonAsDraftIsValid(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("abc")
	blurAway(t, tt)
	if a.fieldError(errW) == "" {
		t.Fatal("no error recorded for the bad width")
	}

	// 重新聚焦并改成合法值——但**不**离开输入框。
	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("120")
	tt.Frame()
	if got := a.fieldError(errW); got != "" {
		t.Fatalf("stale inline error survived a valid draft: %q", got)
	}
	if tt.HasText("请输入数字") {
		t.Fatalf("stale error text still on screen: %v", tt.Texts())
	}
}

// ── C-111：两个"名称"要分得清 ──────────────────────────────────────────────

// TestInspectorDistinguishesNameAndDisplayText 图层名与显示文本是两个字段，
// 且图层名旁明说"画布显示的是显示文本"。
func TestInspectorDistinguishesNameAndDisplayText(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("图层名（大纲与智能体引用）") {
		t.Fatalf("the semantic name field is not labelled as a layer name: %v", tt.Texts())
	}
	if !tt.HasText("显示文本 label") {
		t.Fatalf("the display text field is not labelled: %v", tt.Texts())
	}
	if !tt.HasText("画布显示「显示文本 label」") {
		t.Fatalf("no hint explaining which field the canvas shows: %v", tt.Texts())
	}

	// 改图层名：画布上的文字不变（这正是提示要说明的事）。
	id := a.ctl.SelectedNodeID()
	label := mustNodeIn(t, a.ctl, id).Props.Label
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("cta_primary")
	blurAway(t, tt)
	node := mustNodeIn(t, a.ctl, id)
	if node.Name != "cta_primary" {
		t.Fatalf("layer name = %q", node.Name)
	}
	if node.Props.Label != label {
		t.Fatalf("display text changed by a layer rename: %q → %q", label, node.Props.Label)
	}
}

// ── U-203：状态覆盖文案时的 text 编辑 ─────────────────────────────────────

// TestEditingTextUnderStateWritesIntoState 状态用覆盖文案时，在检查器里改文案
// 会直接写进该状态（并给出提示），而不是改一个画布上看不到的基础字段。
func TestEditingTextUnderStateWritesIntoState(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	node := mustNodeIn(t, a.ctl, id)
	base := node.Props.Text

	if _, err := a.ctl.UpsertState(a.ctl.PageID(), id,
		document.NodeState{Name: "empty", Text: "暂无数据"}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("覆盖了文案，这里的修改会写进该状态") {
		t.Fatalf("no hint about the state override: %v", tt.Texts())
	}

	if err := tt.Focus("正文 text 输入"); err != nil {
		t.Fatalf("focus text field: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("还没有记录")
	blurAway(t, tt)

	// 状态被改写；基础 text 保持原样（否则画布仍显示旧覆盖文案）。
	states, active := a.ctl.NodeStates(a.ctl.PageID(), id)
	if active != "empty" {
		t.Fatalf("active state = %q", active)
	}
	if len(states) != 1 || states[0].Text != "还没有记录" {
		t.Fatalf("state text = %+v, want the new override", states)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.Text; got != base {
		t.Fatalf("base text changed to %q, want %q untouched", got, base)
	}
	// 画布（快照）应当立刻显示新文案。
	snap := a.snap.Peek()
	if got := document.EffectiveText(snap.SelectedNode); got != "还没有记录" {
		t.Fatalf("canvas text = %q, want the new state text", got)
	}
}

// ── U-201：状态切换是视图预览 ──────────────────────────────────────────────

// TestStatePreviewChangesCanvasNotDocument 预览一个状态只改画布，不动文档：
// 不进撤销栈、不标脏、存盘内容也不变。
func TestStatePreviewChangesCanvasNotDocument(t *testing.T) {
	a := newTestApp(t)
	// 两个子节点：预览状态只保留第一个。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	kept := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	root := mustPage(t, a.ctl).Root
	if len(root.Children) != 2 {
		t.Fatalf("root children = %d, want 2", len(root.Children))
	}

	// 页面级状态：Visible 列的是根容器的子节点 ID（语义就是"根上可见哪些"）。
	if _, err := a.ctl.UpsertState(a.ctl.PageID(), "",
		document.NodeState{Name: "clean", Visible: []string{kept}}, false); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	rev := a.ctl.Revision()
	dirty := a.ctl.Dirty()
	canUndo := a.ctl.CanUndo()

	if err := a.ctl.SetPreviewPageState(a.ctl.PageID(), "clean"); err != nil {
		t.Fatalf("preview: %v", err)
	}
	a.refresh()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 画布（快照）按预览走：隐藏了被排除的子节点。
	snap := a.snap.Peek()
	if got := len(document.VisibleChildren(snap.Page.Root)); got != 1 {
		t.Fatalf("previewed canvas shows %d children, want 1", got)
	}
	// 画布像素也对得上：预览前后同样区域的墨迹不同（一个部件被隐藏了）。
	withPreview, box := renderCanvas(t, a.renderState())
	if ink := inkIn(withPreview, box); ink < 10 {
		t.Fatalf("canvas drew %d ink pixels", ink)
	}

	// 文档本身没变。
	page := mustPage(t, a.ctl)
	if got := len(document.VisibleChildren(page.Root)); got != len(root.Children) {
		t.Fatalf("document children changed to %d", got)
	}
	if page.ActiveState != "" {
		t.Fatalf("document active state = %q, want untouched", page.ActiveState)
	}
	if a.ctl.Revision() != rev || a.ctl.CanUndo() != canUndo {
		t.Fatal("previewing pushed a transaction onto the undo stack")
	}
	if a.ctl.Dirty() != dirty {
		t.Fatal("previewing changed the dirty flag")
	}

	// 关掉预览：画布恢复成两个子节点。
	if err := a.ctl.SetPreviewPageState(a.ctl.PageID(), ""); err != nil {
		t.Fatalf("clear preview: %v", err)
	}
	a.refresh()
	if got := len(document.VisibleChildren(a.snap.Peek().Page.Root)); got != 2 {
		t.Fatalf("after clearing the preview the canvas shows %d children, want 2", got)
	}
	restored, box2 := renderCanvas(t, a.renderState())
	if inkIn(restored, box2) <= inkIn(withPreview, box) {
		t.Fatal("hiding a child did not change the canvas")
	}

	// 存盘内容里也不该出现预览状态。
	path := t.TempDir() + "/preview.wishframe.json"
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	saved, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if saved.Pages[0].ActiveState != "" {
		t.Fatalf("saved active state = %q, want empty", saved.Pages[0].ActiveState)
	}
}
