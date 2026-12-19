package gui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// GUI 体检入口与问题面板（P-106）。
//
// 体检复用 document.CheckPages（与 wf check / wishframe_check / patch --check
// 同一套检测），因此"界面上看到的"与"智能体读到的"永远是同一份结论。
// 每条问题都能点：点击 = 切到那一页 + 选中那个部件 + 把画布移过去。

// runCheck 跑一次全文档体检并打开面板。
func (a *App) runCheck() {
	set, err := document.CheckPages(a.ctl.Document(), nil)
	if err != nil {
		a.notifyErr("体检失败：%s", humanError(err))
		return
	}
	a.checkSet.Set(&set)
	a.checkOpen.Set(true)
	if set.IsClean() {
		a.notifyOK("体检完成：没有发现问题")
		return
	}
	a.notify("体检完成：%d 个问题（%d error / %d warning）", set.Errors+set.Warnings, set.Errors, set.Warnings)
}

// checkCount 返回上次体检的问题总数（未体检时为 0）。
func (a *App) checkCount() int {
	set := a.checkSet.Get()
	if set == nil {
		return 0
	}
	return set.Errors + set.Warnings
}

// checkBadgeLabel 是工具栏"体检"按钮上的角标文案。
func (a *App) checkBadgeLabel() string {
	if n := a.checkCount(); n > 0 {
		return fmt.Sprintf("体检 %d", n)
	}
	return "体检"
}

// locateIssue 跳到一条问题对应的页面与部件。
func (a *App) locateIssue(issue document.Issue) {
	a.checkOpen.Set(false)
	if issue.PageID != "" && issue.PageID != a.ctl.PageID() {
		if err := a.ctl.SetPage(issue.PageID); err != nil {
			a.notifyErr("%s", humanError(err))
			return
		}
		a.fitNow()
	}
	if issue.NodeID != "" {
		a.ctl.Select(issue.NodeID)
		a.revealNode = issue.NodeID
		a.centerOnNode(issue.NodeID)
	}
	a.notify("已定位：「%s」%s", firstNonEmpty(issue.NodeName, issue.NodeID), issueMessageShort(issue))
}

// centerOnNode 把视图平移到该部件居中（保持当前缩放）。
//
// 只在部件确实不在可视区时才动：用户已经看得见的位置不该被"定位"打断。
func (a *App) centerOnNode(nodeID string) {
	if a.canvasW <= 0 || a.canvasH <= 0 {
		return
	}
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		return
	}
	rect, ok := snap.ComputedRects[nodeID]
	if !ok {
		return
	}
	vp := a.ctl.Viewport().Normalized()
	sx, sy := vp.CanvasToScreen(rect.X, rect.Y)
	ex, ey := vp.CanvasToScreen(rect.X+rect.W, rect.Y+rect.H)
	margin := 24.0
	if sx >= margin && sy >= margin && ex <= a.canvasW-margin && ey <= a.canvasH-margin {
		return // 已经在视野里
	}
	vp.PanX = (a.canvasW-rect.W*vp.Zoom)/2 - rect.X*vp.Zoom
	vp.PanY = (a.canvasH-rect.H*vp.Zoom)/2 - rect.Y*vp.Zoom
	a.ctl.SetViewport(vp.Normalized())
}

// issueMessageShort 是状态栏里的一句话摘要（消息本身可能很长）。
func issueMessageShort(issue document.Issue) string {
	msg := issue.Message
	if len([]rune(msg)) > 40 {
		msg = string([]rune(msg)[:40]) + "…"
	}
	return msg
}

// checkPanel 是体检结果对话框：按页分组，逐条可点。
func (a *App) checkPanel() {
	ui.Dialog(a.checkOpen, func(panel ui.Element) {
		panel.Label("体检报告").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(620)))
		ui.Text("体检报告").Style(dialogTitleSty)
		// 面板开着时点「重新体检」也要跟着刷新，所以内容放在 Dynamic 里。
		ui.Dynamic(func() {
			set := a.checkSet.Get()
			if set == nil || len(set.Pages) == 0 {
				ui.Text("还没有跑过体检。点「重新体检」检查当前文档的越界、重叠与文本溢出。").
					Style(descHintProse)
				return
			}
			ui.Text(fmt.Sprintf("修订 %d · %d 页 · %d 个问题（%d error / %d warning）",
				set.Revision, len(set.Pages), set.Errors+set.Warnings, set.Errors, set.Warnings)).
				Style(descHintProse)
			if set.IsClean() {
				ui.Text("没有发现问题：所有部件都在视口内，也没有相互压盖。").
					Style(s.Of(descProse, s.TextColor(s.Palette.Success)))
			}
			ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Height(320), s.MinHeight(120))).Children(func() {
				ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapField), s.Width(s.Fill))).Children(func() {
					for _, report := range set.Pages {
						a.checkPageGroup(report)
					}
				})
			})
		})
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			ui.PrimaryButton("重新体检").OnClick(a.runCheck)
			ui.Spacer()
			ui.Button("关闭").OnClick(func() { a.checkOpen.Set(false) })
		})
	})
}

// checkPageGroup 渲染一页的体检结果（干净的页面只占一行）。
func (a *App) checkPageGroup(report document.CheckReport) {
	ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
		header := fmt.Sprintf("%s（%g×%g）", report.PageName, report.Viewport.W, report.Viewport.H)
		if report.IsClean() {
			ui.Text(header + " · 通过").Style(descEyebrow)
			return
		}
		ui.Text(header).Style(descEyebrow)
		for _, issue := range report.Issues {
			a.checkIssueRow(report, issue)
		}
	})
}

// checkIssueRow 是一条可点的问题。
func (a *App) checkIssueRow(report document.CheckReport, issue document.Issue) {
	tint := s.Palette.Warning
	if issue.Severity == document.SeverityError {
		tint = s.Palette.Danger
	}
	ui.ButtonBase().
		Label(fmt.Sprintf("%s：%s", issueKindLabel(issue.Kind), issue.Message)).
		Tooltip("点击定位到这一处").
		Style(s.Of(
			s.Width(s.Fill), s.MinHeight(24), s.Padding(gapTight, gapField), s.Radius(4),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Cursor(s.CursorPointer),
		)).
		OnClick(func() { a.locateIssue(issue) }).
		Children(func() {
			ui.Text("●").Style(s.Of(s.FontSize(fontMicro), s.TextColor(tint)))
			ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0))).Children(func() {
				ui.Text(issue.Message).Style(s.Of(descBody, s.SingleLine(true)))
				ui.Text(fmt.Sprintf("%s · %s", issueKindLabel(issue.Kind), issue.NodeName)).
					Style(s.Of(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
			})
		})
}

// issueKindLabel 把诊断的英文 kind 换成菜单里看得懂的中文。
func issueKindLabel(kind string) string {
	switch kind {
	case document.IssueOverlaps:
		return "重叠"
	case document.IssueOutOfParent:
		return "超出父容器"
	case document.IssueOutOfViewport:
		return "超出视口"
	case document.IssueTextOverflow:
		return "文本溢出"
	case document.IssueCaptionCollision:
		return "压住标题"
	case document.IssueUnknownIcon:
		return "图标名未知"
	case document.IssueStaleStateRef:
		return "状态引用失效"
	}
	return kind
}
