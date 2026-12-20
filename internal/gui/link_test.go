package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// linkFixture 造两页：p_a 上有一个指向 p_b 的按钮。
func linkFixture(t *testing.T, link string) *App {
	t.Helper()
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	btn := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddPage("checkout"); err != nil {
		t.Fatal(err)
	}
	if err := a.ctl.SetPage(a.ctl.Document().Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	a.ctl.Select(btn)
	if link != "" {
		if _, err := a.ctl.SetSelectedPropText(propLinkPage, link); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// TestLinkPageInspector inspector 里能选跳转页、能一键跳过去。
func TestLinkPageInspector(t *testing.T) {
	a := linkFixture(t, "")
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("跳转页面 link_page") {
		t.Fatalf("no link_page field, texts: %s", strings.Join(tt.Texts(), "|"))
	}
	target := a.ctl.Document().Pages[1]
	// 走下拉：选中第二页（取值是 ID，标签是「标题 (ID)」）。
	if err := tt.Click("跳转页面 link_page"); err != nil {
		t.Fatalf("open link page select: %v", err)
	}
	if err := tt.Click(target.Name + " (" + target.ID + ")"); err != nil {
		t.Fatalf("choose %q: %v", target.Name, err)
	}
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID()).Props.LinkPage; got != target.ID {
		t.Fatalf("link_page = %q, want %q", got, target.ID)
	}
	// 跳转按钮切到目标页。
	if err := tt.Click("跳转"); err != nil {
		t.Fatalf("click jump: %v", err)
	}
	tt.Frame()
	if got := a.ctl.PageID(); got != target.ID {
		t.Fatalf("page = %q, want %q", got, target.ID)
	}
}

// TestLinkPageCtrlClick 画布上 Ctrl+点击带 link_page 的部件会切页并清空选中。
func TestLinkPageCtrlClick(t *testing.T) {
	a := linkFixture(t, "")
	target := a.ctl.Document().Pages[1]
	node := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID())
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, target.ID); err != nil {
		t.Fatal(err)
	}
	node = mustNodeIn(t, a.ctl, node.ID)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	cx := node.Rect.X + node.Rect.W/2
	cy := node.Rect.Y + node.Rect.H/2
	at := canvasToWindow(t, tt, a.ctl, cx, cy)
	tt.HoldModifiers(ui.Ctrl)
	tt.ClickAt(at)
	tt.HoldModifiers(0)
	tt.Frame()

	if got := a.ctl.PageID(); got != target.ID {
		t.Fatalf("page = %q, want the linked page %q", got, target.ID)
	}
	// 换页会清空选区；SetPage 的既有约定是没有记忆时选中该页的根。
	// 无论哪种，上一页那个按钮都不能还亮着。
	if got := a.ctl.SelectedNodeID(); got != "" && got != target.Root.ID {
		t.Fatalf("selection %q survived the jump", got)
	}
}

// TestLinkPageCtrlClickBrokenTarget 目标无效时只提示，不动页面也不崩。
func TestLinkPageCtrlClickBrokenTarget(t *testing.T) {
	// 真实场景：先链到 p_b，随后把 p_b 删掉，链接就悬空了。
	a := linkFixture(t, "")
	node := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID())
	gone := a.ctl.Document().Pages[1]
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.DeletePage(gone.ID); err != nil {
		t.Fatal(err)
	}
	start := a.ctl.PageID()

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	at := canvasToWindow(t, tt, a.ctl, node.Rect.X+node.Rect.W/2, node.Rect.Y+node.Rect.H/2)
	tt.HoldModifiers(ui.Ctrl)
	tt.ClickAt(at)
	tt.HoldModifiers(0)
	tt.Frame()
	if got := a.ctl.PageID(); got != start {
		t.Fatalf("a broken link switched the page to %q", got)
	}
	if !tt.HasText("不存在") {
		t.Fatalf("no gentle notice for the broken link, texts: %s", strings.Join(tt.Texts(), "|"))
	}
}

// TestLinkPageClearedByEmptyValue 选（无跳转）会清空字段。
func TestLinkPageClearedByEmptyValue(t *testing.T) {
	a := linkFixture(t, "")
	target := a.ctl.Document().Pages[1]
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, target.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, ""); err != nil {
		t.Fatal(err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.LinkPage; got != "" {
		t.Fatalf("link_page = %q after clearing", got)
	}
	// 未知页 ID 被拒。
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, "p_nope"); err == nil {
		t.Fatal("an unknown page id was accepted")
	}
}
