package gui

import (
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
			// 页面区在最上面（N-102）：页面是比节点更高一层的结构。
			ui.Dynamic(func() {
				// 在 Dynamic 里读两个信号：切页与进入/退出改名都会重建这块。
				renaming := a.pageRenaming.Get()
				if snap := a.snap.Get(); snap != nil {
					a.pageBar(snap, renaming)
				}
			})
			ui.Divider()
			ui.Text("大纲").Style(paneHeadSty)
			ui.Text("点击选中，双击或 F2 改名，Delete 删除").Style(descHint)
			ui.ScrollView().
				Style(s.Of(s.Width(s.Fill), s.Grow(3), s.MinHeight(80))).
				Label("大纲滚动区").
				Ref(&a.outlineScroll).
				Children(func() {
					ui.Dynamic(func() { a.outlineRows(a.snap.Get()) })
				})

			ui.Divider()

			a.widgetPicker()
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
	// FocusGroup（U-303 的 Tab 顺序）：整棵大纲是**一个** Tab 站点，进去以后
	// 用方向键在行间移动（行自己已经处理 Up/Down/Home/End，因此仍然按树走）。
	ui.Column().
		// V-304：滚动容器内留出 4px 内边距，可聚焦行的焦点环不会被裁掉。
		Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill), s.Padding(gapTight))).
		Role(ui.RoleTree).
		Label("语义节点").
		FocusGroup(ui.Vertical).
		Children(func() {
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
	// 缩进按 4px 网格走：每层 16px，行首 4px（P-204）。
	indent := s.Padding(gapTight, gapTight+float32(depth)*16)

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
	style := s.Of(outlineRowOK, indent, s.Hover(s.Background(s.Palette.SurfaceHover)))
	if selected {
		style = s.Of(style, s.Background(s.Palette.Selection), s.Radius(4))
	}
	// 层级给真实值（U-301 / C-118）：之前只有一句"第 N 层"的 role
	// description，读屏软件拿不到树的 aria-level，只能念那句话。
	//
	// 有子节点的行再标 Expanded(true)——它确实一直展开着（这一栏没有折叠）。
	// 刻意**不**标 Expandable：mygo v1.0.0-beta.13 没有给自定义元素设置该
	// 状态的公开 API，而且这一栏目前不能折叠，声称"可展开"会让读屏软件
	// 提示一个不存在的展开操作（宁可少说，也不说错）。
	children := document.VisibleChildren(n)
	row := ui.Row().
		Style(style).
		Role(ui.RoleTreeItem).
		Label(n.Name).
		Level(depth + 1).
		Expanded(len(children) > 0).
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
	// N-101：画布选中一个部件时把这一行滚进大纲视野。元素还没排布时
	// ScrollIntoView 会等下一帧算好位置再滚，正好合"选中后被看见"的时机。
	// （"自动展开父级"由这一栏始终展开整棵树满足——这里没有折叠态。）
	if a.revealNode == n.ID {
		a.revealNode = ""
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
	}
	// 行首图标：未选中用次要前景色，选中随行文字一起提亮。
	iconTint := s.Palette.TextMuted
	if selected {
		iconTint = s.Palette.Text
	}
	row.Children(func() {
		ui.Icon(KindIcon(n.Kind)).
			Style(s.Of(s.Width(14), s.Height(14), s.TextColor(iconTint)))
		// 名字单行 + 省略号：长名折成两三行会把行高撑爆，整棵树对不齐（N-206）。
		ui.Text(n.Name).
			Style(s.Of(descBody, s.SingleLine(true), s.LineHeight(lineBody),
				s.FontWeight(weightOf(n.Kind == document.KindContainer)))).
			Tooltip(n.Name)
		if count := snap.OpenCounts[n.ID]; count > 0 {
			ui.Badge(strconv.Itoa(count))
		}
	})
}

// widgetTray 是 21 种语义控件的插入托盘，按类别每行三个。
//
// 托盘是**一个** Tab 站点（FocusGroup）：Tab 进来后用方向键在控件间漫游，
// 回车插入。之前 21 个格子各占一个 Tab 站点，键盘用户要按二十多次才能
// 走到检查器（U-303）。
func (a *App) widgetTray() {
	// 内边距留出焦点环的空间（V-304）：可聚焦格子在滚动容器边缘时，环会被
	// 父容器裁掉半圈。gapTight=4px 刚好够 2px 环 + 2px 偏移。
	ui.Column().
		Style(s.Of(sectionSty, s.Padding(gapTight))).
		FocusGroup(ui.Horizontal | ui.Vertical).
		Children(func() {
			kinds := document.AllNodeKinds
			for i := 0; i < len(kinds); i += 3 {
				ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight))).Children(func() {
					for j := i; j < i+3 && j < len(kinds); j++ {
						a.trayButton(kinds[j])
					}
				})
			}
		})
}

// trayButton 是控件托盘里的一格：矢量图标 + 中文名，点击插入。
//
// 三列排布下每格等宽（Grow + MinWidth(0)），图标固定 15px，文字用 11px；
// 中文名最多三个字，实测不会换行截断。无障碍名仍是 KindLabel，按名查找不受影响。
func (a *App) trayButton(kind document.NodeKind) {
	label := KindLabel(kind)
	el := ui.ButtonBase().
		Label(label).
		Tooltip("插入 " + label).
		Style(s.Of(
			s.Grow(1), s.MinWidth(0),
			s.Padding(gapTight), s.MinHeight(24), s.Radius(5), s.Gap(gapTight),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			s.Cursor(s.CursorPointer),
		)).
		OnClick(func() { a.addWidget(kind) })
	el.Children(func() {
		ui.Icon(KindIcon(kind)).Style(s.Of(s.Width(15), s.Height(15)))
		ui.Text(label).Style(s.Of(s.FontSize(fontCaption)))
	})
}

func (a *App) addWidget(kind document.NodeKind) {
	// 预览分支里插入会造出"看不见的节点"：正在看的那个状态可能把新节点
	// 排除在外。先退回默认视图，再插（U-202）。
	if name := a.ctl.PreviewPageState(a.ctl.PageID()); name != "" {
		if err := a.ctl.SetPreviewPageState(a.ctl.PageID(), ""); err == nil {
			a.notify("已退出「%s」预览，新部件插在默认视图里", name)
		}
	}
	if _, err := a.ctl.AddWidget(kind); err != nil {
		a.notifyErr("插入失败：%s", humanError(err))
		return
	}
	// 说清楚插到了哪儿（C-109）：选了容器就报容器名，否则就是页面根。
	place := "页面根"
	if page, ok := a.ctl.Page(); ok {
		if node, ok := page.FindNode(a.ctl.SelectedNodeID()); ok {
			if parent, ok := page.FindParent(node.ID); ok && parent != nil && parent.ID != page.Root.ID {
				place = "「" + parent.Name + "」"
			}
		}
	}
	a.notifyOK("已在%s中插入 %s", place, KindLabel(kind))
}
