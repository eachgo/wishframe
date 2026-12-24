package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// ── 页面管理（N-102 / P-106 / C-301） ──────────────────────────────────────

// TestPageBarCreatesRenamesDeletes 页面列表能建、能改名、能删，且全部走事务。
func TestPageBarCreatesRenamesDeletes(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("页面列表") {
		t.Fatalf("page list missing: %v", tt.Texts())
	}
	rev0 := a.ctl.Revision()

	// 新建：落在文档里、切过去、可撤销。
	if err := tt.Click("新建页面"); err != nil {
		t.Fatalf("new page: %v", err)
	}
	tt.Frame()
	doc := a.ctl.Document()
	if len(doc.Pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(doc.Pages))
	}
	if a.ctl.Revision() == rev0 {
		t.Fatal("creating a page produced no transaction")
	}
	newID := a.ctl.PageID()
	if newID == "p_main" {
		t.Fatalf("the new page is not current: %q", newID)
	}
	// 页名默认是 page_N，并且自动进入改名态。
	if a.pageRenaming.Peek() != newID {
		t.Fatalf("rename state = %q, want the new page", a.pageRenaming.Peek())
	}

	// 改名：输入框已经在页面上，直接改。
	if err := tt.Focus("页面名 输入"); err != nil {
		t.Fatalf("focus page name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("settings_dialog")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	page, ok := a.ctl.Document().FindPage(newID)
	if !ok || page.Name != "settings_dialog" {
		t.Fatalf("page name = %q, want settings_dialog", page.Name)
	}
	if got := a.pageChoice.Peek(); got != "settings_dialog" {
		t.Fatalf("toolbar page choice = %q", got)
	}

	// 撤销改名：页面名回到 page_N。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo rename: %v", err)
	}
	tt.Frame()
	if page, _ := a.ctl.Document().FindPage(newID); page.Name == "settings_dialog" {
		t.Fatal("page rename is not undoable")
	}

	// 删除：回到第一页，可撤销。
	if err := tt.Click("删除页面"); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	tt.Frame()
	if len(a.ctl.Document().Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(a.ctl.Document().Pages))
	}
	if a.ctl.PageID() != "p_main" {
		t.Fatalf("current page = %q, want the remaining one", a.ctl.PageID())
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo delete: %v", err)
	}
	if len(a.ctl.Document().Pages) != 2 {
		t.Fatalf("undo delete restored %d pages, want 2", len(a.ctl.Document().Pages))
	}
}

// TestPageBarCannotDeleteLastPage 只剩一页时删除按钮禁用，命令层也会拒绝。
func TestPageBarCannotDeleteLastPage(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if _, ok := tt.Find("删除页面"); !ok {
		t.Fatal("delete button missing")
	}
	// 单页时按钮禁用：点击不产生事务。
	rev := a.ctl.Revision()
	_ = tt.Click("删除页面")
	if a.ctl.Revision() != rev {
		t.Fatal("deleting the last page changed the document")
	}
	if _, err := a.ctl.DeletePage("p_main"); err == nil {
		t.Fatal("the controller should refuse to delete the last page")
	}
}

// TestPageBarSurvivesZeroPages 零页文档（pages: []）：列表与工具栏都不残留旧页名（N-209）。
func TestPageBarSurvivesZeroPages(t *testing.T) {
	a := newTestApp(t)
	doc := a.ctl.Document()
	doc.Pages = nil
	a.ctl.Reset(doc)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if got := a.pageChoice.Peek(); got != "" {
		t.Fatalf("toolbar page choice = %q, want cleared", got)
	}
	if !tt.HasText("（当前没有页面）") {
		t.Fatalf("no empty-page notice: %v", tt.Texts())
	}
	// 画布与大纲也一致地"没有页面"。
	if snap := a.snap.Peek(); snap.Page != nil {
		t.Fatalf("snapshot still has a page: %+v", snap.Page)
	}
	if !tt.HasText("（当前没有页面）") {
		t.Fatal("outline does not report the missing page")
	}
}

// TestPageStateEntryWhenNoStates 没有自定义状态时给可点入口，而不是禁用下拉（C-301）。
func TestPageStateEntryWhenNoStates(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if _, ok := tt.Find("页面状态"); ok {
		t.Fatal("a disabled state select is still shown without states")
	}
	if err := tt.Click("＋ 页面状态"); err != nil {
		t.Fatalf("state entry: %v", err)
	}
	tt.Frame()
	if !tt.HasText("新建页面状态") {
		t.Fatalf("state dialog did not open: %v", tt.Texts())
	}

	// 填名字创建：状态落到页面上，并切到该预览。
	if err := tt.Focus("状态名称"); err != nil {
		t.Fatalf("focus state name: %v", err)
	}
	tt.Type("empty")
	if err := tt.Click("创建并预览"); err != nil {
		t.Fatalf("create state: %v", err)
	}
	tt.Frame()

	page := mustPage(t, a.ctl)
	if len(page.States) != 1 || page.States[0].Name != "empty" {
		t.Fatalf("page states = %+v", page.States)
	}
	if got := a.ctl.PreviewPageState(page.ID); got != "empty" {
		t.Fatalf("preview = %q, want empty", got)
	}
	// 有了状态：下拉框出现，按钮消失。
	if _, ok := tt.Find("页面状态"); !ok {
		t.Fatalf("state select missing after creating a state: %v", tt.Texts())
	}
	if _, ok := tt.Find("＋ 页面状态"); ok {
		t.Fatal("the create entry is still shown while states exist")
	}
}

// ── 体检入口与问题面板（P-106） ────────────────────────────────────────────

// TestCheckPanelRunsAndLocates 体检面板列出问题，点击能选中对应页面与节点。
func TestCheckPanelRunsAndLocates(t *testing.T) {
	a := newTestApp(t)
	// 造一个越界节点：它在视口外，必然被体检抓到。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	rect := document.Rect{X: 2000, Y: 1500, W: 80, H: 20}
	if _, err := a.ctl.UpdateSelectedGeometry(rect); err != nil {
		t.Fatalf("move off canvas: %v", err)
	}

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("体检"); err != nil {
		t.Fatalf("check button: %v", err)
	}
	tt.Frame()
	if !tt.HasText("体检报告") {
		t.Fatalf("check panel did not open: %v", tt.Texts())
	}
	set := a.checkSet.Peek()
	if set == nil || set.IsClean() {
		t.Fatalf("the off-canvas node was not reported: %+v", set)
	}
	// 有一条越界问题落在我们刚挪出去的节点上。
	var found *document.Issue
	for _, report := range set.Pages {
		for i := range report.Issues {
			if report.Issues[i].NodeID == id {
				found = &report.Issues[i]
			}
		}
	}
	if found == nil {
		t.Fatalf("no issue for node %q: %+v", id, set.Pages)
	}

	// 切走选区与页面，再用问题条目点回来。
	a.ctl.Select(mustPage(t, a.ctl).Root.ID)
	tt.Frame()
	if a.ctl.SelectedNodeID() == id {
		t.Fatal("selection did not move away")
	}

	label := checkIssueLabel(*found)
	if err := tt.Click(label); err != nil {
		t.Fatalf("click issue %q: %v", label, err)
	}
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != id {
		t.Fatalf("selection = %q, want the issue's node", got)
	}
	if a.checkOpen.Peek() {
		t.Fatal("the panel should close after locating an issue")
	}
}

// checkIssueLabel 复现面板里那条问题的无障碍名（按钮按它查找）。
func checkIssueLabel(issue document.Issue) string {
	return issueKindLabel(issue.Kind) + "：" + issue.Message
}

// TestCheckPanelClean 干净文档：面板说明"没有发现问题"。
func TestCheckPanelClean(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("体检"); err != nil {
		t.Fatalf("check button: %v", err)
	}
	tt.Frame()
	if set := a.checkSet.Peek(); set == nil || !set.IsClean() {
		t.Fatalf("a fresh document should pass: %+v", set)
	}
	if !tt.HasText("没有发现问题") {
		t.Fatalf("clean result not explained: %v", tt.Texts())
	}
	if got := a.checkBadgeLabel(); got != "体检" {
		t.Fatalf("badge = %q, want plain label", got)
	}
	if !strings.Contains(a.msg.Peek(), "没有发现问题") {
		t.Fatalf("no status message: %q", a.msg.Peek())
	}
}
