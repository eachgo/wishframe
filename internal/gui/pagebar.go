package gui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 页面列表与页面级操作（N-102 / P-106 / C-301）。
//
// 页面是文档结构的一部分，所以"新建 / 改名 / 删除"全部走 Controller →
// command.Bus 的事务：可撤销、Bridge 可见、与 CLI 的 page 命令语义一致。

// pageBar 是左侧栏顶部的页面区：列页面 + 三个操作按钮。
func (a *App) pageBar(snap *WorkspaceSnapshot, renaming string) {
	pages := a.ctl.Pages()
	ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
		ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill))).Children(func() {
			ui.Text("页面").Style(paneHeadSty)
			ui.Spacer()
			ui.Text(fmt.Sprintf("%d 页", len(pages))).Style(paneMutedSty)
		})
		ui.ScrollView().
			Style(s.Of(s.Width(s.Fill), s.Height(96), s.MinHeight(64))).
			Label("页面列表滚动区").
			Ref(&a.pageScroll).
			Children(func() {
				if len(pages) == 0 {
					// N-209：零页文档要说清楚"这里什么都没有"，而不是留一行旧页名。
					ui.Text("（当前没有页面）").Style(paneMutedSty)
					return
				}
				// 页面行组成一个 Tab 站点，组内上下键漫游。
				ui.Column().
					Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill), s.Padding(gapTight))).
					Role(ui.RoleListBox).
					Label("页面列表").
					FocusGroup(ui.Vertical).
					Children(func() {
						for i, p := range pages {
							a.pageRow(p, renaming)
							// N-101：页数超过可视高度时，当前页/被聚焦的页必须
							// 滚进视口——否则 10 页文档里"选中了第 9 页"是隐形的。
							if p.Current {
								a.ensurePageVisible(i, len(pages))
							}
							if a.pageReveal == p.ID {
								a.pageReveal = ""
								a.scrollPageIntoView(i)
							}
						}
					})
			})
		// 三个操作按钮一个 Tab 站点（组内左右键漫游），名字带"页面"前缀，
		// 避免与工具栏的"新建"重名。
		ui.Row().
			Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight), s.Width(s.Fill))).
			Role(ui.RoleGroup).
			Label("页面操作").
			FocusGroup(ui.Horizontal).
			Children(func() {
				ui.Button("新建页面").Style(compactButtonSty).
					Tooltip("新建一页并切换过去（可 Ctrl+Z 撤销）").
					OnClick(a.newPage)
				ui.Button("重命名页面").Style(compactButtonSty).
					Tooltip("重命名当前页（F2 亦可）").
					Disabled(func() bool {
						snap := a.snap.Get()
						return snap == nil || snap.Page == nil
					}).
					OnClick(a.renameCurrentPage)
				ui.Button("删除页面").Style(compactButtonSty).
					Tooltip("删除当前页（至少保留一页）").
					Disabled(func() bool {
						snap := a.snap.Get()
						return snap == nil || snap.Page == nil || len(snap.Doc.Pages) <= 1
					}).
					OnClick(a.deleteCurrentPage)
			})
	})
}

// pageRow 是页面列表里的一行：点一下切页，双击或 F2 改名。
func (a *App) pageRow(p PageInfo, renaming string) {
	// 改名态：整行换成输入框。
	if renaming == p.ID {
		ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
			input := ui.TextInput(a.pageDraft)
			focusThen(input, a.pageDraft.Peek, func() { a.commitPageRename(p.ID) })
			input.
				OnSubmit(func() { a.commitPageRename(p.ID) }).
				OnKey(func(ev ui.KeyEvent) bool {
					if ev.Key != ui.KeyEscape {
						return false
					}
					a.pageRenaming.Set("")
					a.clearFieldError(errPage)
					return true
				}).
				Label("页面名 输入").
				AutoFocus()
			a.errorLine(errPage)
		})
		return
	}

	style := s.Of(outlineRowOK, s.Width(s.Fill))
	if p.Current {
		style = s.Of(style, s.Background(s.Palette.Selection), s.Radius(4))
	}
	row := ui.Row().
		Style(style).
		Role(ui.RoleOption).
		Label(p.Name).
		Tooltip(p.Name).
		AccessSelected(p.Current).
		Focusable().
		OnClick(func() {
			if err := a.ctl.SetPage(p.ID); err != nil {
				a.notifyErr("%s", humanError(err))
				return
			}
			a.afterPageChanged(p.Name)
		})
	row.OnFocus(func(focused bool) {
		// 方向键漫游时把当前行滚进视野（N-104），否则键盘走出可见区就"看不见
		// 自己在哪一页"。重绘一次，下一帧的 pageRow 会替它滚。
		if focused {
			a.pageReveal = p.ID
			a.requestRefresh()
		}
	})
	row.OnKey(func(ev ui.KeyEvent) bool {
		switch ev.Key {
		case ui.KeyEnter:
			// 漫游到哪一页就切到哪一页：Enter 是"确认进入"。
			if err := a.ctl.SetPage(p.ID); err != nil {
				a.notifyErr("%s", humanError(err))
				return true
			}
			a.afterPageChanged(p.Name)
			return true
		case ui.KeyF2:
			a.startPageRename(p.ID)
			return true
		case ui.KeyDelete, ui.KeyBackspace:
			a.deletePage(p.ID)
			return true
		}
		return false
	})
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			a.startPageRename(p.ID)
		}
	})
	row.Children(func() {
		ui.Icon(iconKindContainer).Style(s.Of(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted)))
		ui.Text(shortPageName(p.Name)).Style(s.Of(descBody, s.SingleLine(true)))
		if p.Stateful {
			ui.Text("状态").Style(s.Of(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted)))
		}
		ui.Spacer()
		// 选中行铺了 Selection 底色：次要文字必须换成正文色，否则对比度掉到
		// 3:1 以下（V-110）。未选中的行仍用 muted。
		metaTint := s.Palette.TextMuted
		if p.Current {
			metaTint = s.Palette.Text
		}
		ui.Text(fmt.Sprintf("%g×%g", p.Width, p.Height)).Style(s.Of(s.FontSize(fontMicro), s.TextColor(metaTint)))
	})
}

// pageRowH 是页面行的高度估算（padding 4×2 + 13px 文字 + 行距），
// 用来把"第 N 页"换算成滚动偏移。
const pageRowH = 28.0

// pageListViewH 是页面列表滚动容器的固定高度（与 pageBar 里的 Style 一致）。
const pageListViewH = 96.0

// ensurePageVisible 让当前页只在**换页**时滚一次：否则每次 refresh 都会把
// 用户手动滚动的位置拽回去。
func (a *App) ensurePageVisible(index, total int) {
	if a.lastScrolledPage == a.ctl.PageID() {
		return
	}
	a.lastScrolledPage = a.ctl.PageID()
	a.scrollPageIntoView(index)
}

// scrollPageIntoView 把第 index 页滚进页面列表的视口（N-101）。
func (a *App) scrollPageIntoView(index int) {
	if index < 0 {
		index = 0
	}
	target := float64(index) * pageRowH
	if target+pageRowH > pageListViewH {
		target = target + pageRowH - pageListViewH
	}
	if target < 0 {
		target = 0
	}
	a.pageScrollY = target
	if a.pageScroll.Valid() {
		a.pageScroll.ScrollTo(0, float32(target))
	}
}

// ── 页面操作 ────────────────────────────────────────────────────────────────

// newPage 新建一页（默认名 page_N）并立刻进入改名态。
func (a *App) newPage() {
	ev, err := a.ctl.AddPage("")
	if err != nil {
		a.notifyErr("新建页面失败：%s", humanError(err))
		return
	}
	_ = ev
	a.fitNow()
	a.notifyOK("已新建页面，可按 Ctrl+Z 撤销")
	// 新页多半要换名字：直接把光标放进页面名输入框。用控制器里的当前页
	// （快照要等下一帧刷新才跟上）。
	a.startPageRename(a.ctl.PageID())
}

// renameCurrentPage 给当前页改名（工具栏/按钮入口）。
func (a *App) renameCurrentPage() {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		a.notify("先选择一页再改名")
		return
	}
	a.startPageRename(snap.Page.ID)
}

// deleteCurrentPage 删除当前页。
func (a *App) deleteCurrentPage() {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		a.notify("没有可删除的页面")
		return
	}
	a.deletePage(snap.Page.ID)
}

// deletePage 删除指定页面：事务生效后切到相邻页。
func (a *App) deletePage(pageID string) {
	doc := a.ctl.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return
	}
	name := page.Name
	if _, err := a.ctl.DeletePage(pageID); err != nil {
		a.notifyErr("删除页面失败：%s", humanError(err))
		return
	}
	a.fitNow()
	a.notifyOK("已删除页面「%s」，可按 Ctrl+Z 撤销", name)
}

// startPageRename 进入页面改名态。
func (a *App) startPageRename(pageID string) {
	doc := a.ctl.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return
	}
	a.pageRenaming.Set(pageID)
	a.pageDraft.Set(page.Name)
	a.clearFieldError(errPage)
}

// commitPageRename 提交页面改名。
func (a *App) commitPageRename(pageID string) {
	if a.pageRenaming.Peek() == "" {
		return
	}
	name := strings.TrimSpace(a.pageDraft.Peek())
	if name == "" {
		a.setFieldError(errPage, "页面名不能为空")
		return
	}
	if _, err := a.ctl.RenamePage(pageID, name); err != nil {
		if err == ErrNoChange {
			a.pageRenaming.Set("")
			a.clearFieldError(errPage)
			return
		}
		a.setFieldError(errPage, humanError(err))
		return
	}
	a.clearFieldError(errPage)
	a.pageRenaming.Set("")
	if snap := a.snap.Peek(); snap != nil && snap.Page != nil {
		a.pageChoice.Set(snap.Page.Name)
	}
	a.notifyOK("页面已改名为「%s」", name)
}

// ── 页面状态入口（C-301） ───────────────────────────────────────────────────

// pageStateButton 是"没有自定义状态"时替代下拉框的入口：一个能点的按钮，
// 而不是一个永远禁用的控件。
func (a *App) pageStateButton() {
	// 宽度写死成和下拉框一样（pageStateWidth = 140），两种形态占位一致（C-105）。
	// 高度与工具栏其它控件对齐（28）：它和下拉框是同一条横线上的两个形态，
	// 一个 26 一个 28 就会看出来（V-117）。
	ui.Button("＋ 页面状态").
		Style(s.Of(compactButtonSty, s.Width(s.Fill), s.MinWidth(0), s.Height(28),
			s.MinHeight(28), s.MaxHeight(28), s.Overflow(s.Clip))).
		Tooltip("为当前页新建一个动态状态（之后可在下拉框里切换预览）").
		Disabled(func() bool {
			snap := a.snap.Get()
			return snap == nil || snap.Page == nil
		}).
		OnClick(func() {
			a.pageStateName.Set("")
			a.pageStateText.Set("")
			a.pageStateVis.Set("")
			a.pageStateErr.Set("")
			a.pageStateOpen.Set(true)
		})
}

// commitPageState 新建一个页面级状态并切到预览。
//
// 校验失败一律留在弹窗内就地报错（P-101 / C-104）：不清空任何输入字段，
// 弹窗也不关——把错误甩到遮罩下面的状态栏、还把用户刚打的字清掉，是
// 上一版最糟的体验。
func (a *App) commitPageState() {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		a.pageStateErr.Set("没有可用的页面")
		return
	}
	name := strings.TrimSpace(a.pageStateName.Peek())
	if name == "" {
		a.pageStateErr.Set("请填写状态名")
		return
	}
	visible, unknown := a.resolvePageVisibleIDs(a.pageStateVis.Peek())
	if len(unknown) > 0 {
		// P-102：未知名称不能静默丢弃——用户拼错了却以为生效了。
		a.pageStateErr.Set("这些可见子节点找不到：" + strings.Join(unknown, "、"))
		return
	}
	a.pageStateErr.Set("")
	state := document.NodeState{
		Name:    name,
		Text:    strings.TrimSpace(a.pageStateText.Peek()),
		Visible: visible,
	}
	if _, err := a.ctl.UpsertState(snap.PageID, "", state, false); err != nil {
		a.pageStateErr.Set(humanError(err))
		return
	}
	a.pageStateOpen.Set(false)
	if err := a.ctl.SetPreviewPageState(snap.PageID, name); err != nil && err != ErrNoChange {
		a.pageStateErr.Set("切换状态失败：" + humanError(err))
		return
	}
	a.notifyOK("已新建页面状态「%s」并切换到该预览", name)
}

// resolvePageVisibleIDs 把"名称或 ID，逗号分隔"解析成根容器的子节点 ID，
// 同时返回**没能匹配的输入项**（P-102：未知名称要报出来，不能静默丢）。
func (a *App) resolvePageVisibleIDs(text string) (ids []string, unknown []string) {
	page, ok := a.ctl.Page()
	if !ok || page.Root == nil {
		return nil, nil
	}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if node, ok := page.FindNode(part); ok {
			ids = append(ids, node.ID)
			continue
		}
		if node, ok := page.FindNodeByName(part); ok {
			ids = append(ids, node.ID)
			continue
		}
		unknown = append(unknown, part)
	}
	return ids, unknown
}

// pageStateDialog 是"新建页面状态"的入口（C-301）：没有自定义状态时，
// 工具栏给的是这个可操作的按钮，而不是一个永久禁用的下拉框。
func (a *App) pageStateDialog() {
	ui.Dialog(a.pageStateOpen, func(panel ui.Element) {
		panel.Label("新建页面状态").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(480)))
		ui.Text("新建页面状态").Style(dialogTitleSty)
		ui.Text("页面状态描述同一块区域在不同分支下长什么样：可见子节点留空表示全部可见，覆盖文案留空表示沿用默认。").
			Style(descHintProse)
		a.field("状态名 name", func() ui.Element {
			in := ui.TextInput(a.pageStateName).
				Placeholder("例如 empty / loading / error").
				Label("状态名称").
				Style(s.Of(s.Width(s.Fill)))
			in.OnChange(func() { a.pageStateErr.Set("") })
			return in
		})
		a.field("覆盖文案 text（留空则沿用默认）", func() ui.Element {
			return ui.TextInput(a.pageStateText).Label("状态文案").Style(s.Of(s.Width(s.Fill)))
		})
		a.field("可见子节点 visible（名称或 ID，逗号分隔；留空=全部）", func() ui.Element {
			in := ui.TextInput(a.pageStateVis).Label("状态可见子节点").Style(s.Of(s.Width(s.Fill)))
			in.OnChange(func() { a.pageStateErr.Set("") })
			return in
		})
		// 弹窗内就地错误（P-101 / P-102 / C-104）：高对比度、紧贴输入框下方，
		// 改输入就清掉。
		ui.Row().
			Style(s.Of(rowSty, s.Align(s.Start), s.Width(s.Fill))).
			Hidden(func() bool { return a.pageStateErr.Get() == "" }).
			Children(func() {
				ui.Icon(iconError).Style(inlineIconStyle)
				ui.Text(func() string { return a.pageStateErr.Get() }).
					Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
			})
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			ui.PrimaryButton("创建并预览").OnClick(a.commitPageState)
			ui.Spacer()
			ui.Button("取消").OnClick(func() { a.pageStateOpen.Set(false) })
		})
	})
}
