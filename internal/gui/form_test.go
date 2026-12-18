package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// Wave 2-A：失焦提交、内联报错、工具栏稳定。

// blurAway 把键盘焦点移到下一个可聚焦元素，从而触发失焦提交。
// 用 Tab 而不是点画布：点画布空白处会把选中部件清掉。
func blurAway(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
}

// focusBlur 模拟"点进输入框再点走"。
func focusBlur(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Focus(label); err != nil {
		t.Fatalf("focus %q: %v", label, err)
	}
	tt.Frame()
	blurAway(t, tt)
}

// TestGuardBlurCommitsName 名称框失焦即提交，并且能撤销。
func TestGuardBlurCommitsName(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Focus("部件名称"); err != nil {
		t.Fatalf("focus name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("cta_primary")
	focusBlur(t, tt, "部件名称")

	if got := mustNodeIn(t, a.ctl, id).Name; got != "cta_primary" {
		t.Fatalf("name = %q, want the blurred draft to be committed", got)
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Name; got == "cta_primary" {
		t.Fatal("the blur commit is not undoable")
	}
}

// TestGuardBlurWithoutChangeAddsNoUndo 失焦但值没变时不得产生事务。
func TestGuardBlurWithoutChangeAddsNoUndo(t *testing.T) {
	a := newTestApp(t)
	// 面板根是容器：名称、几何、布局四件套都在同一块检查器里。
	a.ctl.Select(mustPage(t, a.ctl).Root.ID)
	rev := a.ctl.Revision()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 名称、几何、布局、属性各走一次"聚焦→失焦"，值都没改。
	for _, label := range []string{"部件名称", "x 输入", "y 输入", "w 输入", "h 输入", "gap 输入", "padding 输入"} {
		focusBlur(t, tt, label)
	}
	if a.ctl.Revision() != rev {
		t.Fatalf("blur without changes bumped the revision %d → %d", rev, a.ctl.Revision())
	}
}

// TestGuardInvalidNumberShowsInlineError 非法数字：不提交、字段旁显示中文错误，
// 改成合法值后错误自动消失（U-103 / U-106）。
func TestGuardInvalidNumberShowsInlineError(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	before := mustNodeIn(t, a.ctl, id).Rect
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Focus("w 输入"); err != nil {
		t.Fatalf("focus w: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("abc")
	focusBlur(t, tt, "w 输入")

	if !tt.HasText("请输入数字") {
		t.Fatalf("no inline error: %v", tt.Texts())
	}
	if got := mustNodeIn(t, a.ctl, id).Rect; !got.Equal(before) {
		t.Fatalf("geometry changed to %+v despite an invalid input", got)
	}
	// 草稿保留，用户可以接着改。
	if got := a.geoDrafts[2].Peek(); got != "abc" {
		t.Fatalf("draft = %q, want the user's text kept", got)
	}

	// 改成合法值并失焦：错误消失、几何落地。
	if err := tt.Focus("w 输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("160")
	focusBlur(t, tt, "w 输入")
	if tt.HasText("请输入数字") {
		t.Fatalf("stale inline error: %v", tt.Texts())
	}
	if got := mustNodeIn(t, a.ctl, id).Rect.W; !nearly(got, 160) {
		t.Fatalf("width = %g, want 160", got)
	}
}

// TestGuardLayoutNumberInlineError gap 输入非法时给内联提示，且不提交。
func TestGuardLayoutNumberInlineError(t *testing.T) {
	a := newTestApp(t)
	root := mustPage(t, a.ctl).Root.ID
	a.ctl.Select(root)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	rev := a.ctl.Revision()

	if err := tt.Focus("gap 输入"); err != nil {
		t.Fatalf("focus gap: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("NaN")
	focusBlur(t, tt, "gap 输入")

	if !tt.HasText("有限的数值") {
		t.Fatalf("no inline error for NaN: %v", tt.Texts())
	}
	if a.ctl.Revision() != rev {
		t.Fatal("an invalid gap must not commit")
	}
}

// TestGuardInlineErrorClearsOnSelectionChange 切换选中部件时清空上一条报错。
func TestGuardInlineErrorClearsOnSelectionChange(t *testing.T) {
	a := newTestApp(t)
	first := func() string {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		return a.ctl.SelectedNodeID()
	}()
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	second := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	a.ctl.Select(first)
	tt.Frame()
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	a.nameDraft.Set(mustNodeIn(t, a.ctl, second).Name) // 与另一个部件重名
	focusBlur(t, tt, "部件名称")
	if !tt.HasText("已被本页其它部件占用") {
		t.Fatalf("no inline error: %v", tt.Texts())
	}

	a.ctl.Select(second)
	tt.Frame()
	if tt.HasText("已被本页其它部件占用") {
		t.Fatalf("stale inline error survived a selection change: %v", tt.Texts())
	}
}

// TestGuardToolbarStateSelectStable 有无页面状态时，工具栏右侧控件位置不变（C-105）。
func TestGuardToolbarStateSelectStable(t *testing.T) {
	a := newTestApp(t)
	doc := a.ctl.Document()
	doc.Pages = append(doc.Pages, document.Page{
		ID: "p_states", Name: "with_states",
		Viewport:    document.Viewport{W: 1280, H: 800},
		States:      []document.NodeState{{Name: "default"}, {Name: "loading"}},
		ActiveState: "default",
		Root: &document.Node{
			ID: "n_s", Name: "s_root", Kind: document.KindContainer,
			Rect: document.Rect{W: 1280, H: 800},
		},
	})
	a.ctl.Reset(doc)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 第一页没有状态。
	if a.ctl.PageID() != "p_main" {
		t.Fatalf("page = %q", a.ctl.PageID())
	}
	undo1, ok := tt.Find("撤销")
	if !ok {
		t.Fatal("undo button missing")
	}
	// C-301：没有自定义状态时不挂禁用下拉，而是一个能点的入口。
	state1, ok := tt.Find("＋ 页面状态")
	if !ok {
		t.Fatalf("page state entry missing without states: %v", tt.Texts())
	}

	// 切到有状态的页面。
	a.pageChoice.Set("with_states")
	a.switchPage()
	tt.Frame()
	if a.ctl.PageID() != "p_states" {
		t.Fatalf("page = %q", a.ctl.PageID())
	}
	undo2, _ := tt.Find("撤销")
	state2, _ := tt.Find("页面状态")

	if !nearly(float64(undo1.X), float64(undo2.X)) {
		t.Fatalf("undo button moved: %g → %g", undo1.X, undo2.X)
	}
	// 两种形态（按钮 / 下拉）占位一致：不横向跳动（C-105）。
	if !nearly(float64(state1.X), float64(state2.X)) || !nearly(float64(state1.W), float64(state2.W)) {
		t.Fatalf("state control moved/resized between forms: %+v → %+v", state1, state2)
	}
}

// TestGuardPrefillSelectAll 聚焦路径框与大纲改名框时预填内容被全选（C-102）。
func TestGuardPrefillSelectAll(t *testing.T) {
	a := newTestApp(t)
	a.pathDraft.Set("testdata/sample.wishframe.json")
	a.openPathDialog(pathModeOpen)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Focus("文件路径"); err != nil {
		t.Fatalf("focus path input: %v", err)
	}
	tt.Frame()
	// 直接输入应当整体替换预填内容。
	tt.Type("x.wishframe.json")
	tt.Frame()
	if got := a.pathDraft.Peek(); got != "x.wishframe.json" {
		t.Fatalf("path draft = %q, want the prefill replaced", got)
	}
}
