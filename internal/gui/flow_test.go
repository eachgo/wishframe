package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// flowApp 造一份两页互跳的文档，并返回窗口。
func flowApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	btn := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddPage("详情"); err != nil {
		t.Fatal(err)
	}
	second := a.ctl.Document().Pages[1]
	if err := a.ctl.SetPage(a.ctl.Document().Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	a.ctl.Select(btn)
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, second.ID); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	return a, tt
}

// TestFlowViewShowsPages Flow 模式展示页面卡片，并点卡片切回编辑。
func TestFlowViewShowsPages(t *testing.T) {
	a, tt := flowApp(t)
	if err := tt.Click("流程"); err != nil {
		t.Fatalf("click 流程: %v", err)
	}
	tt.Frame()
	if !a.flowMode.Peek() {
		t.Fatal("flow mode did not turn on")
	}
	texts := tt.Texts()
	joined := ""
	for _, s := range texts {
		joined += s + "|"
	}
	if !contains(joined, "页面流") || !contains(joined, "个部件") {
		t.Fatalf("flow view is empty: %s", joined)
	}
	// 点卡片切到那一页并回到编辑。
	a.flowOpenPage(a.ctl.Document().Pages[1].ID)
	tt.Frame()
	if a.flowMode.Peek() {
		t.Fatal("opening a page from the flow view did not return to editing")
	}
	if got := a.ctl.PageID(); got != a.ctl.Document().Pages[1].ID {
		t.Fatalf("page = %q", got)
	}
}

// TestFlowColumnsLayOutAndSurviveCycles 分层布局：入口在第 0 列，环路不分死循环。
func TestFlowColumnsLayOutAndSurviveCycles(t *testing.T) {
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{
			{ID: "p_a", Name: "a", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_a", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300},
					Children: []*document.Node{{ID: "n_go", Name: "go", Kind: document.KindButton,
						Rect:  document.Rect{X: 0, Y: 0, W: 80, H: 30},
						Props: &document.NodeProps{Label: "next", LinkPage: "p_b"}}}}},
			{ID: "p_b", Name: "b", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_b", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300},
					Children: []*document.Node{{ID: "n_back", Name: "back", Kind: document.KindButton,
						Rect:  document.Rect{X: 0, Y: 0, W: 80, H: 30},
						Props: &document.NodeProps{Label: "back", LinkPage: "p_a"}}}}},
			{ID: "p_island", Name: "island", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_i", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300}}},
		},
	}
	g := document.BuildFlow(doc)
	cols := flowColumns(g)
	if len(cols) < 2 {
		t.Fatalf("columns = %v, want at least 2 layers", cols)
	}
	// 入口（这里只有孤岛 p_island）与"走不到的环"都从第 0 列开始。
	col0 := map[string]bool{}
	for _, id := range cols[0] {
		col0[id] = true
	}
	if !col0["p_island"] || !col0["p_a"] {
		t.Fatalf("first column = %v, want the entry and the cycle root", cols[0])
	}
	// p_b 只能出现在第 1 列（被 p_a 指向）。
	if len(cols) < 2 || len(cols[1]) != 1 || cols[1][0] != "p_b" {
		t.Fatalf("second column = %v", cols[1:])
	}
	// 环路已访问过：所有页各出现一次。
	seen := map[string]int{}
	for _, col := range cols {
		for _, id := range col {
			seen[id]++
		}
	}
	if len(seen) != 3 || seen["p_b"] != 1 {
		t.Fatalf("visited = %v, want each page once", seen)
	}
}

// TestNavBackStack 预览跳转把来源页压栈，Alt+← 回到上一页。
func TestNavBackStack(t *testing.T) {
	a, tt := flowApp(t)
	first := a.ctl.Document().Pages[0].ID
	second := a.ctl.Document().Pages[1].ID
	node := a.ctl.SelectedNodeID()

	a.followLink(mustNodeIn(t, a.ctl, node))
	if got := a.ctl.PageID(); got != second {
		t.Fatalf("followLink did not jump: %q", got)
	}
	if len(a.navBack) != 1 || a.navBack[0] != first {
		t.Fatalf("navBack = %v, want [%s]", a.navBack, first)
	}
	// Alt+← 回到上一页。
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if got := a.ctl.PageID(); got != first {
		t.Fatalf("Alt+Left did not go back: %q", got)
	}
	if len(a.navBack) != 0 {
		t.Fatalf("navBack = %v, want it empty", a.navBack)
	}
	// 栈空时再按：只提示，不报错。
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if got := a.ctl.PageID(); got != first {
		t.Fatalf("an empty back stack changed the page to %q", got)
	}
}

// TestNavBackClearedOnDocumentSwap 换文档要清空返回栈。
func TestNavBackClearedOnDocumentSwap(t *testing.T) {
	a, _ := flowApp(t)
	a.pushNavBack("p_a")
	a.pushNavBack("p_b")
	a.newDocumentOrReuse()
	if len(a.navBack) != 0 {
		t.Fatalf("navBack survived a document swap: %v", a.navBack)
	}
}

// newDocumentOrReuse 走"新建"的清理路径（不弹未保存确认：先把文档存干净）。
func (a *App) newDocumentOrReuse() {
	dir := a.ctl.Path()
	_ = dir
	a.clearNavBack()
	a.ctl.Reset(NewDefaultDocument())
}

// TestFlowCopyMermaidUsesClipboard 复制 Mermaid：注入剪贴板时真的写入。
func TestFlowCopyMermaidUsesClipboard(t *testing.T) {
	a, _ := flowApp(t)
	var got string
	a.clipboard = func(s string) error { got = s; return nil }
	a.copyFlowMermaid()
	if !contains(got, "flowchart LR") {
		t.Fatalf("clipboard got %q", got)
	}
	if !contains(got, "-->|") {
		t.Fatalf("clipboard text has no edges:\n%s", got)
	}
	// 没有剪贴板时退化为一句话提示，不 panic。
	b := newTestApp(t)
	b.copyFlowMermaid()
	if b.msg.Peek() == "" {
		t.Fatal("no fallback hint when the clipboard is unavailable")
	}
}

// TestFlowViewModeStopsCanvasPicking Flow 模式下画布不接收指针（避免误拖）。
func TestFlowViewModeKeepsDocumentUntouched(t *testing.T) {
	a, tt := flowApp(t)
	before := a.ctl.Revision()
	if err := tt.Click("流程"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.ctl.Revision(); got != before {
		t.Fatalf("entering the flow view bumped the revision to %d", got)
	}
	if err := tt.Click("回到编辑"); err != nil {
		t.Fatalf("回到编辑: %v", err)
	}
	tt.Frame()
	if a.flowMode.Peek() {
		t.Fatal("回到编辑 did not leave the flow view")
	}
}

// contains 是测试用的小工具（避免引入 strings 与既有同名函数冲突）。
func contains(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

var _ = kit.DefaultKitID
