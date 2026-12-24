package gui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 页面流视图（Flow）：把整份原型的"页面怎么走"画成卡片 + 箭头。
//
// 数据全部来自 document.BuildFlow（从 props.link_page 纯推导），因此视图
// 与 `wf flow`、`wishframe_flow` 看到的是同一张图；这里只负责摆放与绘制。
// 它是**只读视图**：单击卡片切回编辑模式并选中那一页，除此之外不改文档。

// navBackLimit 是返回栈的上限：预览跳转的历史不需要很深，超了就丢最旧的。
const navBackLimit = 32

// pushNavBack 记下"从哪一页跳过来的"（连续同一页不重复压栈）。
func (a *App) pushNavBack(pageID string) {
	if pageID == "" {
		return
	}
	if n := len(a.navBack); n > 0 && a.navBack[n-1] == pageID {
		return
	}
	a.navBack = append(a.navBack, pageID)
	if len(a.navBack) > navBackLimit {
		a.navBack = a.navBack[len(a.navBack)-navBackLimit:]
	}
	a.syncNavDepth()
}

// syncNavDepth 把栈深写进信号（按钮的可用状态靠它）。
func (a *App) syncNavDepth() {
	if a.navDepth != nil {
		a.navDepth.Set(len(a.navBack))
	}
}

// navBackTo 返回上一页（栈空时什么也不做）。
func (a *App) navBackTo() {
	if len(a.navBack) == 0 {
		a.notify("没有可返回的页面（跳转返回栈是空的）")
		return
	}
	target := a.navBack[len(a.navBack)-1]
	a.navBack = a.navBack[:len(a.navBack)-1]
	a.syncNavDepth()
	page, ok := a.ctl.Document().FindPage(target)
	if !ok {
		a.notify("上一页已不存在（%s）", target)
		return
	}
	// 返回也走 Flow/编辑两种模式的共同路径：先退出 Flow 视图再切页。
	a.flowMode.Set(false)
	if err := a.ctl.SetPage(page.ID); err != nil {
		a.notifyErr("返回失败：%s", humanError(err))
		return
	}
	a.afterPageChanged(page.Name)
}

// clearNavBack 清空返回栈（换文档时调用）。
func (a *App) clearNavBack() {
	a.navBack = nil
	a.syncNavDepth()
}

// flowButton 是工具栏的「流程」开关：切换只读的页面流视图。
func (a *App) flowButton() {
	el := a.toolbarAction("流程", "页面流视图（看跳转关系，单击卡片回到编辑并打开该页）", "流程", iconFlow, func() {
		next := !a.flowMode.Peek()
		a.flowMode.Set(next)
		if next {
			a.notify("已切到页面流视图：单击卡片可跳到那一页，再点「流程」回到编辑")
			return
		}
		a.notify("已回到编辑视图")
	})
	el.Role(ui.RoleToggleButton)
	el.Checked(func() bool { return a.flowMode.Get() })
	el.Style(s.Of(
		s.Padding(gapTight, gapField), s.MinHeight(28), s.Radius(6), s.Gap(gapTight),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if a.flowMode.Get() {
				return s.Background(s.Palette.Selection)
			}
			return s.Background(s.Palette.Surface)
		})))
}

// navBackButton 是状态栏里的「返回」：返回栈非空时可用。
func (a *App) navBackButton() {
	ui.Button("← 返回").
		Style(compactButtonSty).
		Tooltip("回到上一页（Alt+←）。只在用跳转走过页之后可用").
		Disabled(func() bool { return a.navDepth.Get() == 0 }).
		OnClick(a.navBackTo)
}

// ── Flow 视图 ──────────────────────────────────────────────────────────────

// flowColumns 返回"按 BFS 深度分列"的页面 ID 网格。
//
// 分层规则：入口页（入度 0；没有入口就从首屏开始）在第 0 列，顺着出边走；
// 边走不到、且不是首屏的页面（孤儿）单独放到最后一列的末尾。环路靠 visited
// 集合截断，因此不会死循环。
func flowColumns(g document.FlowGraph) [][]string {
	byID := make(map[string]document.FlowPage, len(g.Pages))
	out := make(map[string][]string, len(g.Pages))
	for _, p := range g.Pages {
		byID[p.ID] = p
	}
	for _, e := range g.Edges {
		out[e.FromPage] = append(out[e.FromPage], e.ToPage)
	}
	starts := append([]string(nil), g.Entries...)
	if len(starts) == 0 {
		// 全是环（或没有入口）：从首屏开始走，仍然能把图摆出来。
		for _, p := range g.Pages {
			if p.IsFirst {
				starts = append(starts, p.ID)
				break
			}
		}
	}
	if len(starts) == 0 && len(g.Pages) > 0 {
		starts = append(starts, g.Pages[0].ID)
	}

	depth := make(map[string]int, len(g.Pages))
	visited := make(map[string]bool, len(g.Pages))

	// bfs 从一个根开始按出边铺层。returned 的页面不会再被当作新的根。
	bfs := func(root string) {
		if _, ok := byID[root]; !ok || visited[root] {
			return
		}
		depth[root] = 0
		visited[root] = true
		queue := []string{root}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, next := range out[cur] {
				if _, ok := byID[next]; !ok || visited[next] {
					continue
				}
				visited[next] = true
				depth[next] = depth[cur] + 1
				queue = append(queue, next)
			}
		}
	}

	for _, id := range starts {
		bfs(id)
	}
	// 入口走不到的部分（纯环、孤岛）各自作为新的一棵"树"从第 0 列开始：
	// 宁可把几组并列画在左边，也不要把它们全塞进最右一列看不懂。
	for _, p := range g.Pages {
		bfs(p.ID)
	}

	maxDepth := 0
	for _, p := range g.Pages {
		if d, ok := depth[p.ID]; ok && d > maxDepth {
			maxDepth = d
		}
	}
	cols := make([][]string, maxDepth+1)
	for _, p := range g.Pages {
		if d, ok := depth[p.ID]; ok {
			cols[d] = append(cols[d], p.ID)
		}
	}
	return cols
}

// flowView 是画布区在 Flow 模式下的内容。
func (a *App) flowView() {
	// 订阅文档快照：智能体经 Bridge 改了页面或跳转时，Flow 视图也要跟着刷新
	// （否则会停在"打开那一刻"的图上）。
	_ = a.snap.Get()
	graph := document.BuildFlow(a.ctl.Document())
	ui.Column().
		Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical),
			s.Padding(gapSection), s.Gap(gapField), s.Background(s.Palette.Background))).
		Label("页面流视图").
		Role(ui.RoleRegion).
		Children(func() {
			ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Align(s.Center),
				s.Gap(gapField), s.Width(s.Fill))).Children(func() {
				ui.Text(fmt.Sprintf("页面流 · %d 页 · %d 条跳转", len(graph.Pages), len(graph.Edges))).
					Style(descTitle)
				if len(graph.Broken) > 0 {
					ui.Text(fmt.Sprintf("%d 条跳转失效", len(graph.Broken))).
						Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Danger)))
				}
				if len(graph.Orphans) > 0 {
					ui.Text(fmt.Sprintf("%d 页没有入口", len(graph.Orphans))).
						Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Warning)))
				}
				ui.Spacer()
				ui.Button("复制 Mermaid").Style(compactButtonSty).
					Tooltip("把这张图复制成可粘贴的 Mermaid 文本").
					OnClick(func() { a.copyFlowMermaid() })
				ui.Button("回到编辑").Style(compactButtonSty).
					OnClick(func() { a.flowMode.Set(false) })
			})
			ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Grow(1))).Children(func() {
				cols := flowColumns(graph)
				// N-300：所有卡片是**一个** Tab 站点——Tab 进流程画布只占 1 站，
				// 组内用方向键在卡片间移动、Enter/Space 打开。早先 70 多张卡片
				// 各占一站，键盘用户要按七十多次才能离开这块。
				ui.Column().
					Style(s.Of(s.Direction(s.Vertical), s.Padding(gapTight))).
					Role(ui.RoleGroup).
					Label("页面流卡片").
					FocusGroup(ui.Horizontal | ui.Vertical).
					Children(func() {
						ui.Row().
							Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapSection*2), s.Align(s.Start))).
							Children(func() {
								for _, col := range cols {
									ui.Column().
										Style(s.Of(s.Direction(s.Vertical), s.Gap(gapField), s.Width(216))).
										Children(func() {
											for _, id := range col {
												a.flowCard(graph, id)
											}
										})
								}
							})
					})
			})
		})
}

// flowCard 是流程图里的一张页面卡片：名称、尺寸概况、进出的跳转数。
func (a *App) flowCard(graph document.FlowGraph, pageID string) {
	var page document.FlowPage
	for _, p := range graph.Pages {
		if p.ID == pageID {
			page = p
			break
		}
	}
	broken := 0
	for _, b := range graph.Broken {
		if b.FromPage == pageID {
			broken++
		}
	}
	// 边框色从主题里取：必须放进 s.Dynamic（视图里直接读主题只读一次，
	// 主题切换不会跟着变，mygo vet 也会指出来）。
	ui.Column().
		Style(s.Of(s.Width(s.Fill), s.Padding(gapField), s.Gap(gapTight),
			s.Radius(8), s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				return s.BorderColor(flowBorder(page, broken, s.Palette))
			}))).
		Label(fmt.Sprintf("页面 %s", page.Name)).
		Role(ui.RoleButton).
		Focusable().
		OnClick(func() { a.flowOpenPage(page.ID) }).
		Children(func() {
			ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(gapTight))).Children(func() {
				ui.Text(page.Name).Style(s.Of(descBody, s.SingleLine(true)))
				if page.IsFirst {
					ui.Text("首屏").Style(s.Of(s.FontSize(fontCaption), s.TextColor(AccentInk(s.Palette.Background))))
				}
			})
			meta := fmt.Sprintf("%d 个部件 · 入 %d / 出 %d", page.WidgetCount, page.InDegree, page.OutDegree)
			ui.Text(meta).Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
			// 具体出边：去重后最多显示 4 条，超出的折叠成一句话。每条都能点，
			// 比"出 3"这种数字有用得多——看图的人想知道的是"能去哪儿"。
			for i, edge := range distinctEdges(graph, page.ID) {
				if i >= 4 {
					break
				}
				target := edge.ToPage
				row := ui.ButtonBase().
					Label(fmt.Sprintf("前往 %s", edge.ToPageName)).
					Tooltip(fmt.Sprintf("跳到 %s（触发：%s）", edge.ToPageName, edge.Trigger)).
					Style(s.Of(s.Padding(gapTight, 0), s.MinHeight(24), s.Cursor(s.CursorPointer))).
					OnClick(func() { a.flowOpenPage(target) })
				row.Children(func() {
					ui.Text(fmt.Sprintf("→ %s（%s）", edge.ToPageName, edge.Trigger)).
						Style(s.Of(s.FontSize(fontCaption), s.TextColor(AccentInk(s.Palette.Background)), s.SingleLine(true)))
				})
			}
			if more := len(distinctEdges(graph, page.ID)) - 4; more > 0 {
				ui.Text(fmt.Sprintf("… 另有 %d 条", more)).
					Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
			}
			if broken > 0 {
				ui.Text(fmt.Sprintf("⚠ %d 条跳转失效", broken)).
					Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Danger), s.SingleLine(true)))
			}
		})
}

// distinctEdges 返回某页的出边，按目标页去重（保留第一次出现的触发文案）。
//
// 同一页里三个按钮都指向"详情"时，图上只需要一条"→ 详情"，否则卡片会被
// 重复行塞满。
func distinctEdges(graph document.FlowGraph, pageID string) []document.FlowEdge {
	seen := make(map[string]struct{}, 4)
	out := make([]document.FlowEdge, 0, 4)
	for _, e := range graph.Edges {
		if e.FromPage != pageID {
			continue
		}
		if _, dup := seen[e.ToPage]; dup {
			continue
		}
		seen[e.ToPage] = struct{}{}
		out = append(out, e)
	}
	return out
}

// flowBorder 给卡片挑边框色：断链 = 危险色，孤儿 = 警告色，其余常规。
//
// 颜色从调色板（s.Palette）里取，跟随主题，不需要自己读 Theme。
func flowBorder(page document.FlowPage, broken int, palette s.Colors) s.Color {
	if broken > 0 {
		return palette.Danger
	}
	if !page.IsFirst && page.InDegree == 0 {
		return palette.Warning
	}
	return palette.Border
}

// flowOpenPage 单击卡片：回到编辑模式并切到那一页。
func (a *App) flowOpenPage(pageID string) {
	page, ok := a.ctl.Document().FindPage(pageID)
	if !ok {
		a.notify("这一页已经不存在了")
		return
	}
	a.flowMode.Set(false)
	if err := a.ctl.SetPage(page.ID); err != nil {
		a.notifyErr("切页失败：%s", humanError(err))
		return
	}
	a.afterPageChanged(page.Name)
}

// copyFlowMermaid 把当前文档的流程图复制到剪贴板（不可用时退化为提示）。
func (a *App) copyFlowMermaid() {
	text := document.BuildFlow(a.ctl.Document()).Mermaid()
	// 1) 测试优先钩子；2) 真实窗口的剪贴板；3) 都没有才降级提示。
	if a.clipboard != nil {
		if err := a.clipboard(text); err != nil {
			a.notifyErr("复制失败：%s", humanError(err))
			return
		}
		a.notifyOK("已复制 Mermaid 流程图（%d 行）", strings.Count(text, "\n"))
		return
	}
	if ctx := a.viewCtx.Load(); ctx != nil {
		ctx.WriteClipboard(text)
		a.notifyOK("已复制 Mermaid 流程图（%d 行）", strings.Count(text, "\n"))
		return
	}
	// 视图还没建好（纯逻辑测试）：说明去哪儿拿全文。
	a.notify("剪贴板不可用；用 wf flow --mermaid 导出，或查看前几行：%s",
		firstLine(text))
}

// firstLine 取文本的第一行（提示用）。
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// flowLayoutGap 供测试断言"分层间距落在 4px 网格上"。
func flowLayoutGap() float64 { return float64(gapSection * 2) }
