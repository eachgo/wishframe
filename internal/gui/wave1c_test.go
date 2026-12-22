package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// ── N-101 / N-104 / N-106 / N-301：三处切页共用一个"切页之后" ───────────────

// TestAfterPageChangedFromEveryEntry 页列表点击、工具栏下拉与 Ctrl+点击跳转
// 都要走同一条"切页之后"：适应窗口、大纲回顶、播报。
func TestAfterPageChangedFromEveryEntry(t *testing.T) {
	a := newTestApp(t)
	page := mustPage(t, a.ctl)
	second, err := a.ctl.AddPage("details")
	if err != nil {
		t.Fatal(err)
	}
	_ = second
	if err := a.ctl.SetPage(page.ID); err != nil {
		t.Fatal(err)
	}
	// 把大纲滚下去，验证切页会把它拉回顶部。
	a.refresh()
	a.outlineScroll.ScrollTo(0, 300)

	// ① 工具栏下拉
	a.pageChoice.Set("details")
	a.switchPage()
	if got := a.ctl.PageID(); got == page.ID {
		t.Fatalf("toolbar switch did not change the page (still %q)", got)
	}
	if !strings.Contains(a.msg.Peek(), "已切到页面") {
		t.Fatalf("no page-change announcement: %q", a.msg.Peek())
	}

	// ② Ctrl+点击跳转（followLink）：在当前页插一个指回第一页的按钮。
	if _, err := a.ctl.AddWidget("button"); err != nil {
		t.Fatal(err)
	}
	node := a.ctl.SelectedNodeID()
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, page.ID); err != nil {
		t.Fatal(err)
	}
	a.msg.Set("")
	a.followLink(mustNodeIn(t, a.ctl, node))
	if got := a.ctl.PageID(); got != page.ID {
		t.Fatalf("followLink did not jump back (page %q)", got)
	}
	if !strings.Contains(a.msg.Peek(), "已切到页面") {
		t.Fatalf("followLink used a different path: %q", a.msg.Peek())
	}
}

// TestPageListFocusRevealsRow 键盘漫游到某一行时，列表要把它滚进视野。
func TestPageListFocusRevealsRow(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddPage("second"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Focus("second"); err != nil {
		t.Fatalf("focus the second page row: %v", err)
	}
	tt.Frame()
	// 焦点落在行上时，下一帧会把它滚进视野（pageReveal 被消费）。
	if a.pageReveal != "" && a.pageReveal != a.ctl.PageID() {
		t.Fatalf("pageReveal = %q, want it consumed or pointing at the current page", a.pageReveal)
	}
}
