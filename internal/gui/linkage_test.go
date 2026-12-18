package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// ── 画布 ↔ 大纲联动（N-101） ───────────────────────────────────────────────

// TestCanvasSelectionRevealsOutlineRow 画布上选中一个部件时，大纲把那一行滚进视野。
//
// 文档有三十多个部件、大纲一屏放不下：选中最后一个时它本来在视野之外，
// 联动之后必须出现并且落在树的可视范围内。
func TestCanvasSelectionRevealsOutlineRow(t *testing.T) {
	a := newTestApp(t)
	root := mustPage(t, a.ctl).Root.ID
	a.ctl.Select(root)
	for i := 0; i < 30; i++ {
		if _, err := a.ctl.AddWidget(document.KindText); err != nil {
			t.Fatal(err)
		}
	}
	ids := make([]string, 0, 30)
	for _, c := range mustPage(t, a.ctl).Root.Children {
		ids = append(ids, c.ID)
	}
	last := ids[len(ids)-1]
	lastName := mustNodeIn(t, a.ctl, last).Name

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	viewport, ok := tt.Find("大纲滚动区")
	if !ok || viewport.H <= 0 {
		t.Fatalf("outline scroll area missing: %+v", viewport)
	}
	// 先选中第一个部件并滚到最上面，让最后一行确实不在视野里。
	a.ctl.Select(ids[0])
	tt.Frame()
	a.outlineScroll.ScrollTo(0, 0)
	tt.Frame()
	if r, ok := tt.Find(lastName); ok && r.H > 0 &&
		r.Y >= viewport.Y && r.Y+r.H <= viewport.Y+viewport.H {
		t.Fatalf("the last row was already visible (%+v in %+v); test needs it off-screen", r, viewport)
	}

	// 模拟画布选中：控制器选中 → 快照变化 → 大纲联动。
	a.ctl.Select(last)
	tt.Frame()
	tt.Frame() // ScrollIntoView 在下一帧算好位置

	viewport, _ = tt.Find("大纲滚动区")
	row, ok := tt.Find(lastName)
	if !ok || row.H <= 0 {
		t.Fatalf("the selected row is not rendered: %+v", row)
	}
	if row.Y < viewport.Y || row.Y+row.H > viewport.Y+viewport.H {
		t.Fatalf("the selected row %+v is outside the outline viewport %+v", row, viewport)
	}
}

// TestOutlineSelectionDoesNotStealFocus 联动只是滚动，不抢键盘焦点。
func TestOutlineRevealKeepsFocus(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 焦点在检查器的名称框里。
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatal(err)
	}
	// 画布选中另一个部件（模拟点击画布）。
	first := mustPage(t, a.ctl).Root.Children[0].ID
	a.ctl.Select(first)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("部件名称") {
		t.Fatalf("the reveal stole the keyboard focus: %q", focusedName(tt))
	}
}
