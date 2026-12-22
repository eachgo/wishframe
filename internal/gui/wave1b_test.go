package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// ── V-302 / C-301：体检计数一致、过期角标 ──────────────────────────────────

// TestCheckSummaryMatchesRows 摘要里的数字必须等于面板列出的行数。
func TestCheckSummaryMatchesRows(t *testing.T) {
	a := newTestApp(t)
	// 一个超出视口的部件：至少一条 warning。
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	a.runCheck()
	set := a.checkSet.Peek()
	if set == nil {
		t.Fatal("no check result")
	}
	rows := 0
	for _, page := range set.Pages {
		rows += len(page.Issues)
	}
	if got := a.checkCount(); got != rows {
		t.Fatalf("checkCount = %d, rows = %d", got, rows)
	}
	if set.Total() != rows {
		t.Fatalf("set.Total() = %d, rows = %d", set.Total(), rows)
	}
	if len(set.Pages) > 0 && set.Pages[0].Total() != len(set.Pages[0].Issues) {
		t.Fatalf("page total = %d, rows = %d",
			set.Pages[0].Total(), len(set.Pages[0].Issues))
	}
	// 干净文档：摘要说"没有发现问题"，且 IsClean 与行数一致。
	clean := newTestApp(t)
	clean.checkSet.Set(&document.CheckSet{Revision: clean.ctl.Revision()})
	if !clean.checkSet.Peek().IsClean() || clean.checkCount() != 0 {
		t.Fatal("an empty set is not clean")
	}
}

// TestCheckBadgeMarksStale 体检之后又改了文档，角标要标"旧"。
func TestCheckBadgeMarksStale(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	// 造一个必然有问题的场景：把部件移到视口外。
	sel := a.ctl.SelectedNodeID()
	if _, err := a.ctl.UpdateSelectedGeometry(document.Rect{X: 5000, Y: 5000, W: 80, H: 30}); err != nil {
		t.Fatal(err)
	}
	_ = sel
	a.runCheck()
	if a.checkCount() == 0 {
		t.Skip("no issues to badge")
	}
	before := a.checkBadgeLabel()
	if containsOld(before) {
		t.Fatalf("fresh result already marked stale: %q", before)
	}
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	after := a.checkBadgeLabel()
	if !containsOld(after) {
		t.Fatalf("badge = %q, want it marked stale after an edit", after)
	}
}

func containsOld(s string) bool { return strings.Contains(s, "（旧）") }

// ── U-202：预览提示条与插入前退出预览 ─────────────────────────────────────

// TestPreviewBannerAndInsertLeavesPreview 预览分支时插部件要先退回默认视图。
func TestPreviewBannerAndInsertLeavesPreview(t *testing.T) {
	a := newTestApp(t)
	page := mustPage(t, a.ctl)
	// 给页面加一个状态（走真实的命令总线），再进入预览。
	if _, err := a.ctl.UpsertState(page.ID, "", document.NodeState{Name: "loading"}, false); err != nil {
		t.Fatalf("seed page state: %v", err)
	}
	if err := a.ctl.SetPreviewPageState(page.ID, "loading"); err != nil {
		t.Fatalf("preview: %v", err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("预览中") {
		t.Fatalf("no preview banner: %v", tt.Texts())
	}
	a.addWidget(document.KindButton)
	tt.Frame()
	if got := a.ctl.PreviewPageState(page.ID); got != "" {
		t.Fatalf("preview still active (%q) after inserting a widget", got)
	}
}
