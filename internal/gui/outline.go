package gui

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// outlinePane 是左侧栏：上半区语义节点大纲树，下半区 21 种控件托盘。
func (a *App) outlinePane() {
	ui.Column().
		Style(s.Of(paneSty, s.Width(paneLeftWidth), s.MinWidth(paneLeftWidth))).
		Role(ui.RoleRegion).
		Label(a11yOutline).
		Children(func() {
			ui.Text("大纲").Style(paneHeadSty)
			ui.Text("点击选中，双击或 F2 改名，Delete 删除").Style(paneMutedSty)
			ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Grow(3), s.MinHeight(80))).Children(func() {
				ui.Dynamic(func() { a.outlineRows(a.snap.Get()) })
			})

			ui.Divider()

			ui.Text("控件").Style(paneHeadSty)
			ui.Text("点击插入到选中容器（或页面根）").Style(paneMutedSty)
			ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Grow(2), s.MinHeight(120))).Children(func() {
				a.widgetTray()
			})
		})
}

// outlineRows 把当前页面的节点树摊平成带缩进的行，选中态与批注数同步显示。
func (a *App) outlineRows(snap *WorkspaceSnapshot) {
	if snap == nil || snap.Page == nil || snap.Page.Root == nil {
		ui.Text("（当前没有页面）").Style(paneMutedSty)
		return
	}
	// 在 Dynamic 的追踪作用域里用 Get 订阅改名状态，改名态切换才会重建这一栏。
	renaming := a.renaming.Get()
	ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(1), s.Width(s.Fill))).Children(func() {
		var walk func(n *document.Node, depth int)
		walk = func(n *document.Node, depth int) {
			if n == nil {
				return
			}
			a.outlineRow(n, depth, snap, renaming)
			for _, c := range n.Children {
				walk(c, depth+1)
			}
		}
		walk(snap.Page.Root, 0)
	})
}

func (a *App) outlineRow(n *document.Node, depth int, snap *WorkspaceSnapshot, renaming string) {
	indent := s.Padding(3, 4+float32(depth)*14)

	// 改名态：把这一行换成输入框，回车或失焦提交、Esc 放弃。
	if renaming == n.ID {
		ui.Column().Style(s.Of(sectionSty, s.Width(s.Fill))).Children(func() {
			ui.Row().Style(s.Of(rowSty, indent)).Children(func() {
				input := ui.TextInput(a.renameDraft)
				focusThen(input, a.renameDraft.Peek, func() { a.commitRename(n.ID) })
				input.
					OnSubmit(func() { a.commitRenameFrom(n.ID, true) }).
					OnKey(func(ev ui.KeyEvent) bool {
						if ev.Key == ui.KeyEscape {
							a.renaming.Set("")
							a.clearFieldError(errRename)
							a.focusPending = n.ID
							return true
						}
						return false
					}).
					Label("改名 输入").
					AutoFocus()
			})
			a.errorLine(errRename)
		})
		return
	}

	selected := snap.Selected == n.ID
	style := s.Of(outlineRowOK, indent)
	if selected {
		style = s.Of(style, s.Background(s.Palette.Selection), s.Radius(4))
	}
	row := ui.Row().
		Style(style).
		Role(ui.RoleTreeItem).
		Label(n.Name).
		RoleDescription(fmt.Sprintf("第 %d 层", depth+1)).
		AccessSelected(selected).
		Focusable().
		OnClick(func() { a.ctl.Select(n.ID) })
	// 键盘焦点在行上时，方向键换选中、F2/Enter 改名、Delete 删除。
	row.OnKey(func(ev ui.KeyEvent) bool { return a.onOutlineKey(ev, n.ID) })
	// 聚焦即选中：树形控件的方向键导航必须是"焦点与选中一起走"。
	row.OnFocus(func(focused bool) {
		if focused {
			a.ctl.Select(n.ID)
		}
	})
	if a.focusPending == n.ID {
		a.focusPending = ""
		row.AutoFocus()
	}
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			a.startRename(n.ID)
		}
	})
	row.Children(func() {
		ui.Text(kindGlyph(n.Kind)).Style(s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted)))
		ui.Text(n.Name).Style(s.Of(s.FontSize(12), s.FontWeight(weightOf(n.Kind == document.KindContainer))))
		if count := snap.OpenCounts[n.ID]; count > 0 {
			ui.Badge(strconv.Itoa(count))
		}
	})
}

// widgetTray 是 21 种语义控件的插入托盘，按类别每行三个。
func (a *App) widgetTray() {
	ui.Column().Style(sectionSty).Children(func() {
		kinds := document.AllNodeKinds
		for i := 0; i < len(kinds); i += 3 {
			ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(4))).Children(func() {
				for j := i; j < i+3 && j < len(kinds); j++ {
					kind := kinds[j]
					ui.Button(KindLabel(kind)).
						Style(s.Of(s.Grow(1), s.Padding(4, 4), s.FontSize(11))).
						OnClick(func() { a.addWidget(kind) })
				}
			})
		}
	})
}

func (a *App) addWidget(kind document.NodeKind) {
	if _, err := a.ctl.AddWidget(kind); err != nil {
		a.notify("插入失败：%s", humanError(err))
		return
	}
	a.notify("已插入 %s", kind.String())
}

// kindGlyph 返回控件在大纲行首的简短标识，让树一眼可扫描。
func kindGlyph(k document.NodeKind) string {
	switch k {
	case document.KindContainer:
		return "▢"
	case document.KindSplitPane:
		return "◫"
	case document.KindTabs:
		return "▤"
	case document.KindModal:
		return "▣"
	case document.KindCard:
		return "❏"
	case document.KindButton:
		return "▭"
	case document.KindInput:
		return "▬"
	case document.KindTextarea:
		return "▥"
	case document.KindCheckbox:
		return "☑"
	case document.KindToggle:
		return "◑"
	case document.KindSelect:
		return "▾"
	case document.KindSegmented:
		return "❚❚"
	case document.KindSlider:
		return "━"
	case document.KindText:
		return "T"
	case document.KindToolbar:
		return "≡"
	case document.KindStatusbar:
		return "▁"
	case document.KindBreadcrumb:
		return "›"
	case document.KindList:
		return "≣"
	case document.KindTable:
		return "▦"
	case document.KindTree:
		return "⋮"
	case document.KindPlaceholder:
		return "◇"
	}
	return "•"
}
