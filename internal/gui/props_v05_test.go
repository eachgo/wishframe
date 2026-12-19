package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// TestPropTextValueReadsV05Props 四个 v0.5 属性都要能从文档回读到检查器（B-03）。
//
// 早先 PropTextValue 少了这四条分支：refresh() 每次都会把输入框清空，
// 于是"刚填的列宽/选中行/字号"在下一帧消失。
func TestPropTextValueReadsV05Props(t *testing.T) {
	row := 2
	idx := 1
	node := &document.Node{ID: "n", Name: "n", Kind: document.KindSegmented,
		Props: &document.NodeProps{
			FontSize:     document.FontSizeXL,
			FontWeight:   document.FontWeightBold,
			ColumnWidths: []float64{3, 1.5, 0.5},
			SelectedRow:  &row,
			ActiveIndex:  &idx,
			Items:        []string{"A", "B"},
			Direction:    "horizontal",
		}}
	cases := map[string]string{
		propFontSize:     "xl",
		propFontWeight:   "bold",
		propColumnWidths: "3, 1.5, 0.5",
		propSelectedRow:  "2",
		propActiveIndex:  "1",
	}
	for field, want := range cases {
		if got := PropTextValue(node, field); got != want {
			t.Fatalf("PropTextValue(%q) = %q, want %q", field, got, want)
		}
	}
	// 未设置的可空字段回读成空串（输入框显示占位而不是 0）。
	if got := PropTextValue(&document.Node{Props: &document.NodeProps{}}, propSelectedRow); got != "" {
		t.Fatalf("unset selected_row = %q", got)
	}
	if got := PropTextValue(&document.Node{Props: &document.NodeProps{}}, propActiveIndex); got != "" {
		t.Fatalf("unset active_index = %q", got)
	}
}

// TestRefreshKeepsV05Drafts 改完 v0.5 属性后 refresh 不会把检查器清空。
func TestRefreshKeepsV05Drafts(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SetSelectedPropText(propColumnWidths, "2,1"); err != nil {
		t.Fatalf("set column widths: %v", err)
	}
	if _, err := a.ctl.SetSelectedPropNumber(propSelectedRow, 1); err != nil {
		t.Fatalf("set selected row: %v", err)
	}
	a.refresh()
	if got := a.propDrafts[propColumnWidths].Peek(); got != "2, 1" {
		t.Fatalf("column_widths draft = %q after refresh", got)
	}
	if got := a.propDrafts[propSelectedRow].Peek(); got != "1" {
		t.Fatalf("selected_row draft = %q after refresh", got)
	}

	// 字号/字重同理。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SetSelectedPropText(propFontSize, document.FontSizeLG); err != nil {
		t.Fatalf("set font size: %v", err)
	}
	a.refresh()
	if got := a.propDrafts[propFontSize].Peek(); got != document.FontSizeLG {
		t.Fatalf("font_size draft = %q after refresh", got)
	}
	if _, err := a.ctl.SetSelectedPropText(propFontWeight, document.FontWeightBold); err != nil {
		t.Fatalf("set font weight: %v", err)
	}
	a.refresh()
	if got := a.propDrafts[propFontWeight].Peek(); got != document.FontWeightBold {
		t.Fatalf("font_weight draft = %q after refresh", got)
	}
}

// TestGridColumnsEditable 检查器能改 grid 的列数，且只改列数也算变更（B-03）。
func TestGridColumnsEditable(t *testing.T) {
	a := newTestApp(t)
	root := mustPage(t, a.ctl).Root.ID
	a.ctl.Select(root)
	if _, err := a.ctl.SetNodeLayout(root, &document.Layout{Mode: document.LayoutGrid, Columns: 2, Gap: 8}); err != nil {
		t.Fatalf("set grid layout: %v", err)
	}
	a.refresh()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("columns（仅 grid：固定列数，0 = 自动）") {
		t.Fatalf("the inspector lacks the columns field: %v", tt.Texts())
	}
	if got := a.layoutColumns.Peek(); got != "2" {
		t.Fatalf("columns draft = %q, want 2", got)
	}

	// 只改列数：必须真的写进文档（sameLayout 曾漏比较 Columns）。
	if _, err := a.ctl.SetNodeLayout(root, &document.Layout{Mode: document.LayoutGrid, Columns: 3, Gap: 8}); err != nil {
		t.Fatalf("changing only columns: %v", err)
	}
	layout := mustPage(t, a.ctl).Root.Layout
	if layout == nil || layout.Columns != 3 {
		t.Fatalf("columns = %+v, want 3", layout)
	}

	// 通过检查器提交：改列数同样落地。
	a.layoutMode.Set(string(document.LayoutGrid))
	a.layoutColumns.Set("4")
	a.layoutGap.Set("8")
	a.layoutPadding.Set("0")
	a.commitLayout()
	if got := mustPage(t, a.ctl).Root.Layout; got == nil || got.Columns != 4 {
		t.Fatalf("committed layout = %+v, want columns 4", got)
	}
	// 负数被拒。
	a.layoutColumns.Set("-1")
	a.commitLayout()
	if got := a.fieldError(errLayout); got == "" {
		t.Fatal("a negative column count was accepted silently")
	}
}

// TestSameLayoutComparesColumns 只改列数时 sameLayout 不能判成"没变"。
func TestSameLayoutComparesColumns(t *testing.T) {
	a := &document.Layout{Mode: document.LayoutGrid, Columns: 2}
	b := &document.Layout{Mode: document.LayoutGrid, Columns: 3}
	if sameLayout(a, b) {
		t.Fatal("sameLayout ignored Columns")
	}
	c := &document.Layout{Mode: document.LayoutGrid, Columns: 2}
	if !sameLayout(a, c) {
		t.Fatal("sameLayout reported a change where there is none")
	}
}

// TestDisplayTextFieldCoversV05Kinds 状态覆盖下，这些控件也能定位到文案字段（B-03）。
func TestDisplayTextFieldCoversV05Kinds(t *testing.T) {
	cases := map[document.NodeKind]string{
		document.KindCheckbox:  propLabel,
		document.KindToggle:    propLabel,
		document.KindSelect:    propLabel,
		document.KindSlider:    propLabel,
		document.KindSegmented: propItems,
		document.KindText:      propText,
	}
	for kind, want := range cases {
		if got := displayTextField(kind); got != want {
			t.Fatalf("displayTextField(%s) = %q, want %q", kind, got, want)
		}
	}

	// 状态覆盖文案时，勾选框的 label 字段给出提示。
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindCheckbox); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.SetSelectedPropText(propLabel, "记住我"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.UpsertState(a.ctl.PageID(), id,
		document.NodeState{Name: "loading", Text: "正在保存…"}, true); err != nil {
		t.Fatalf("state: %v", err)
	}
	node := mustNodeIn(t, a.ctl, id)
	hint := a.propHint(node, propLabel)
	if hint == "" || !containsText(hint, "覆盖") {
		t.Fatalf("no override hint for a checkbox label: %q", hint)
	}
	// 提交写进状态（而不是那个画布上看不到的基础字段）。
	if !a.commitTextToActiveState(node, propLabel, "已记住") {
		t.Fatal("commitTextToActiveState declined a label override")
	}
	states, _ := a.ctl.NodeStates(a.ctl.PageID(), id)
	if len(states) != 1 || states[0].Text != "已记住" {
		t.Fatalf("state = %+v", states)
	}

	// items 不是单个文案：不该被塞进覆盖文案。
	seg := &document.Node{ID: "s", Kind: document.KindSegmented,
		Props:  &document.NodeProps{Items: []string{"A", "B"}},
		States: []document.NodeState{{Name: "x", Text: "覆盖"}}, ActiveState: "x"}
	if a.commitTextToActiveState(seg, propItems, "A, B, C") {
		t.Fatal("an items list was written into a single caption override")
	}
}

// containsText 是 strings.Contains 的小包装（避免再加 import）。
func containsText(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

// indexOf 是最小实现的子串查找。
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestUpdateGeometryDoesNotClamp 检查器设几何不再静默夹紧到 24×20（B-03）。
func TestUpdateGeometryDoesNotClamp(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()

	// 比画布下限（24×20）还小的显式几何：原样落地，不被改写。
	tiny := document.Rect{X: 40, Y: 40, W: 10, H: 8}
	if _, err := a.ctl.UpdateSelectedGeometry(tiny); err != nil {
		t.Fatalf("set tiny geometry: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Rect; !got.Equal(tiny) {
		t.Fatalf("geometry = %+v, want the declared %+v (no silent clamp)", got, tiny)
	}

	// 检查器输入同样大小的值时给出内联报错，而不是改写后再画出来。
	a.geoDrafts[0].Set("40")
	a.geoDrafts[1].Set("40")
	a.geoDrafts[2].Set("10")
	a.geoDrafts[3].Set("8")
	a.commitGeometry()
	if got := mustNodeIn(t, a.ctl, id).Rect; !got.Equal(tiny) {
		t.Fatalf("the inspector still clamped: %+v", got)
	}
	if a.fieldError(errW) == "" {
		t.Fatal("the inspector did not report the too-small width")
	}

	// 拖手柄仍然夹到最小交互尺寸（这条路径不该被改掉）。
	if err := a.ctl.BeginResizeAt(id, HandleE, tiny.X+tiny.W, tiny.Y+4, tiny); err != nil {
		t.Fatalf("begin resize: %v", err)
	}
	if err := a.ctl.UpdateResize(tiny.X-100, tiny.Y+4); err != nil {
		t.Fatalf("update resize: %v", err)
	}
	if _, err := a.ctl.CommitResize(); err != nil && err != ErrNoChange {
		t.Fatalf("commit resize: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Rect.W; got < MinNodeWidth {
		t.Fatalf("the drag path lost its minimum size: %g", got)
	}
}
