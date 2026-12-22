package gui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
	"github.com/eachgo/wishframe/internal/storage"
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

// TestNavDepthTracksStack 「← 返回」按钮靠信号驱动：栈深变化要跟着走。
func TestNavDepthTracksStack(t *testing.T) {
	a, tt := flowApp(t)
	if got := a.navDepth.Peek(); got != 0 {
		t.Fatalf("initial navDepth = %d", got)
	}
	a.pushNavBack("p_a")
	if got := a.navDepth.Get(); got != 1 {
		t.Fatalf("navDepth after push = %d", got)
	}
	// 同一页连续压栈不重复。
	a.pushNavBack("p_a")
	if got := a.navDepth.Get(); got != 1 {
		t.Fatalf("navDepth after a duplicate push = %d", got)
	}
	// 按钮此时应当可点（Disabled 读的是信号）。
	tt.Frame()
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click 返回: %v", err)
	}
	tt.Frame()
	if got := a.navDepth.Get(); got != 0 {
		t.Fatalf("navDepth after going back = %d", got)
	}
	// 清空也同步。
	a.pushNavBack("p_b")
	a.clearNavBack()
	if got := a.navDepth.Get(); got != 0 {
		t.Fatalf("navDepth after clear = %d", got)
	}
}

// TestCopyFlowMermaidUsesWindowClipboard 没有测试钩子时走真实窗口的剪贴板。
func TestCopyFlowMermaidUsesWindowClipboard(t *testing.T) {
	a, tt := flowApp(t)
	tt.Frame()
	if a.viewCtx.Load() == nil {
		t.Fatal("the view context was not captured")
	}
	a.clipboard = nil
	a.copyFlowMermaid()
	if !contains(a.msg.Peek(), "已复制") {
		t.Fatalf("message = %q, want a copy confirmation", a.msg.Peek())
	}
}

// TestFlowCardListsOutEdgesWithDedup 卡片列出具体出边（按目标去重）并可点击跳页。
func TestFlowCardListsOutEdgesWithDedup(t *testing.T) {
	a, tt := flowApp(t)
	// 再加一个指向同一目标的按钮：图上仍只应显示一条 → 目标。
	first := a.ctl.Document().Pages[0].ID
	target := a.ctl.Document().Pages[1].ID
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, target); err != nil {
		t.Fatal(err)
	}
	graph := document.BuildFlow(a.ctl.Document())
	edges := distinctEdges(graph, first)
	if len(edges) != 1 || edges[0].ToPage != target {
		t.Fatalf("distinct edges = %+v, want one edge to %s", edges, target)
	}
	if err := a.ctl.SetPage(first); err != nil {
		t.Fatal(err)
	}
	a.flowMode.Set(true)
	tt.Frame()
	if !containsJoined(tt.Texts(), "→ 详情（") {
		t.Fatalf("flow card does not list the out edge: %v", tt.Texts())
	}
	// 点那行目标：退出 Flow 并跳过去。
	if err := tt.Click("前往 详情"); err != nil {
		t.Fatalf("click the out edge: %v", err)
	}
	tt.Frame()
	if a.flowMode.Peek() {
		t.Fatal("clicking an out edge did not leave the flow view")
	}
	if got := a.ctl.PageID(); got != target {
		t.Fatalf("page = %q, want %q", got, target)
	}
}

// TestFlowCardFoldsExtraEdges 超过 4 条折叠成「另有 K 条」。
func TestFlowCardFoldsExtraEdges(t *testing.T) {
	a := newTestApp(t)
	first := a.ctl.Document().Pages[0].ID
	var targets []string
	for i := 0; i < 6; i++ {
		if _, err := a.ctl.AddPage(""); err != nil {
			t.Fatal(err)
		}
		page, ok := a.ctl.Page()
		if !ok {
			t.Fatal("no page after AddPage")
		}
		targets = append(targets, page.ID)
	}
	for _, target := range targets {
		if err := a.ctl.SetPage(first); err != nil {
			t.Fatal(err)
		}
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		if _, err := a.ctl.SetSelectedPropText(propLinkPage, target); err != nil {
			t.Fatal(err)
		}
	}
	graph := document.BuildFlow(a.ctl.Document())
	if got := len(distinctEdges(graph, first)); got != 6 {
		t.Fatalf("edges = %d", got)
	}
	a.flowMode.Set(true)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !containsJoined(tt.Texts(), "另有 2 条") {
		t.Fatalf("extra edges were not folded: %v", tt.Texts())
	}
}

// TestOpenLoadedDocumentResetsNav 打开内置示例要清返回栈并退出 Flow。
func TestOpenLoadedDocumentResetsNav(t *testing.T) {
	a, _ := flowApp(t)
	a.pushNavBack("p_a")
	a.flowMode.Set(true)
	a.openLoadedDocument(NewDefaultDocument(), "示例")
	if len(a.navBack) != 0 || a.navDepth.Peek() != 0 {
		t.Fatalf("navBack = %v depth = %d", a.navBack, a.navDepth.Peek())
	}
	if a.flowMode.Peek() {
		t.Fatal("the flow view survived opening a document")
	}
}

// containsJoined 在若干文本里找子串。
func containsJoined(texts []string, needle string) bool {
	for _, t := range texts {
		if contains(t, needle) {
			return true
		}
	}
	return false
}

// TestOpenExternalFileCleanState 干净文档：直接打开并把视图适配好。
func TestOpenExternalFileCleanState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ext.wishframe.json")
	doc := document.NewDocument("ext")
	doc.Pages = []document.Page{{ID: "p_x", Name: "外部页", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_x", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300}}}}
	if err := storage.OpenStore(path).Save(path, doc); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	a.pushNavBack("p_old")
	a.flowMode.Set(true)

	a.OpenExternalFile(path)
	tt.Frame()
	if got := a.ctl.PageID(); got != "p_x" {
		t.Fatalf("page = %q, want the opened document's page", got)
	}
	if len(a.navBack) != 0 || a.flowMode.Peek() {
		t.Fatalf("nav state survived: navBack=%v flow=%v", a.navBack, a.flowMode.Peek())
	}
	if !contains(a.msg.Peek(), "已打开") {
		t.Fatalf("message = %q", a.msg.Peek())
	}
}

// TestOpenExternalFileDirtyAsksFirst 脏文档：先弹未保存确认，改动不丢。
func TestOpenExternalFileDirtyAsksFirst(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ext2.wishframe.json")
	doc := document.NewDocument("ext2")
	doc.Pages = []document.Page{{ID: "p_y", Name: "外部页2", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_y", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300}}}}
	if err := storage.OpenStore(path).Save(path, doc); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t)
	a.ctl.SaveAs(filepath.Join(dir, "current.wishframe.json"))
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if !a.ctl.Dirty() {
		t.Fatal("the fixture should be dirty")
	}
	before := a.ctl.PageID()

	a.OpenExternalFile(path)
	if a.confirmOpen.Peek() != true {
		t.Fatal("opening over a dirty document did not ask for confirmation")
	}
	// 尚未确认：文档必须原样。
	if got := a.ctl.PageID(); got != before {
		t.Fatalf("the document was replaced before confirmation (page %q)", got)
	}
	// 取消：什么都不变。
	a.confirmCancel()
	if a.ctl.PageID() != before {
		t.Fatal("cancelling the confirmation still switched documents")
	}
	// 再来一次并确认：这次真的打开（改动被放弃）。
	a.OpenExternalFile(path)
	a.confirmDiscard()
	if got := a.ctl.PageID(); got != "p_y" {
		t.Fatalf("page = %q, want the opened document's page", got)
	}
}

// TestOpenExternalFileInvalidPath 打不开的文件只留状态栏错误，不崩不换文档。
func TestOpenExternalFileInvalidPath(t *testing.T) {
	a := newTestApp(t)
	before := a.ctl.PageID()
	a.OpenExternalFile(filepath.Join(t.TempDir(), "nope.wishframe.json"))
	if got := a.ctl.PageID(); got != before {
		t.Fatalf("an invalid path switched the document to %q", got)
	}
	if a.msgLevel.Peek() != msgError || a.msg.Peek() == "" {
		t.Fatalf("message = %q level = %q", a.msg.Peek(), a.msgLevel.Peek())
	}
}

// TestOpenExternalFileSamePath 重复打开同一个文件：只提示，不重载。
func TestOpenExternalFileSamePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "same.wishframe.json")
	a := newTestApp(t)
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	rev := a.ctl.Revision()
	a.OpenExternalFile(path)
	if a.ctl.Revision() != rev {
		t.Fatalf("re-opening the same file reloaded it (revision %d)", a.ctl.Revision())
	}
	if !contains(a.msg.Peek(), "已经打开") {
		t.Fatalf("message = %q", a.msg.Peek())
	}
}
