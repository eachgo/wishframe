package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// TestColumnAlignDocumentLayer document 层：字段往返、校验、merge。
func TestColumnAlignDocumentLayer(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()

	if _, err := a.ctl.SetSelectedPropText(propColumnAlign, "left, right, center"); err != nil {
		t.Fatalf("set column_align: %v", err)
	}
	props := mustNodeIn(t, a.ctl, id).Props
	if len(props.ColumnAlign) != 3 || props.ColumnAlign[1] != "right" {
		t.Fatalf("column_align = %v", props.ColumnAlign)
	}
	// 回读给检查器（PropTextValue）。
	if got := PropTextValue(mustNodeIn(t, a.ctl, id), propColumnAlign); got != "left, right, center" {
		t.Fatalf("PropTextValue = %q", got)
	}
	// 非法值被拒，文档不变。
	if _, err := a.ctl.SetSelectedPropText(propColumnAlign, "left, middle"); err == nil {
		t.Fatal("an invalid column_align value was accepted")
	}
	if got := mustNodeIn(t, a.ctl, id).Props.ColumnAlign; len(got) != 3 {
		t.Fatalf("column_align changed after a rejected value: %v", got)
	}
	// 撤销回到未设置。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.ColumnAlign; len(got) != 0 {
		t.Fatalf("undo did not clear column_align: %v", got)
	}
}

// TestColumnAlignInspectorField 检查器里能看到并编辑该字段。
func TestColumnAlignInspectorField(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("列对齐 column_align（left/center/right，逗号分隔）") {
		t.Fatalf("the inspector lacks the column_align field")
	}
	// 走一遍"失焦提交"的路径。
	if err := tt.Focus("列对齐 column_align（left/center/right，逗号分隔） 输入"); err != nil {
		t.Fatalf("focus column_align: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("right")
	blurAway(t, tt)
	if got := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID()).Props.ColumnAlign; len(got) != 1 || got[0] != "right" {
		t.Fatalf("column_align = %v", got)
	}
}

// TestAllSceneIconsParseInCanvas 28 枚图标都能被画布后端解析（sceneIcon 不 panic）。
func TestAllSceneIconsParseInCanvas(t *testing.T) {
	for _, name := range document.BuiltinIcons {
		if sceneIcon(name) == nil {
			t.Fatalf("icon %q failed to parse in the canvas backend", name)
		}
	}
	// 未知名字返回 nil（调用方退回方框），不 panic。
	if sceneIcon("definitely-not-an-icon") != nil {
		t.Fatal("an unknown icon parsed as something")
	}
	if sceneIcon("") != nil {
		t.Fatal("an empty icon name should be nil")
	}
}

// TestColumnAlignRendersOnCanvas 画布上右对齐的列真的靠右画。
func TestColumnAlignRendersOnCanvas(t *testing.T) {
	r := document.Rect{X: 20, Y: 20, W: 330, H: 120}
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 200},
			Children: []*document.Node{{ID: "tbl", Name: "tbl", Kind: document.KindTable,
				Rect: r,
				Props: &document.NodeProps{Columns: []string{"N"},
					ColumnAlign: []string{"right"}, Items: []string{"1234"}}}}}}
	img, box := renderCanvas(t, RenderState{
		Page: page, Viewport: IdentityTransform(),
		ComputedRects: document.ComputePageLayout(page),
	})
	// 第一列宽 330：右对齐的数字应落在列的右半边。
	// 避开行首那条 1px 分隔线（它横跨整行，两侧都有墨迹）。
	left := ui.Rect{X: box.X + 20 + 6, Y: box.Y + 20 + 26 + 4, W: 130, H: 16}
	right := ui.Rect{X: box.X + 20 + 210, Y: box.Y + 20 + 26 + 4, W: 110, H: 16}
	if inkIn(img, left) != 0 {
		t.Fatalf("the cell text is still left-aligned (%d ink in the left half)", inkIn(img, left))
	}
	if inkIn(img, right) == 0 {
		t.Fatal("no ink in the right half: the cell was not right-aligned")
	}
}
