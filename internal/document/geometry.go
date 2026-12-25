package document

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// sprintf 是 fmt.Sprintf 的短名字（这一文件里用了很多次）。
func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// 页面几何体检（纯 Go，零 GUI 依赖）。
//
// 复用 ComputePageLayout 的页面绝对坐标，找出四类常见问题：
// 兄弟重叠、子节点溢出父容器、节点超出视口、以及按中英文字宽估算的文本溢出。
// GUI 与 CLI（`wf check`）看的是同一份结果。

// 诊断的严重级别。
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// 诊断类别。
const (
	IssueOverlaps      = "overlaps"
	IssueOutOfParent   = "out_of_parent"
	IssueOutOfViewport = "out_of_viewport"
	IssueTextOverflow  = "text_overflow"
	// IssueCaptionCollision 表示容器内部的标题带被直接子节点压住。
	IssueCaptionCollision = "caption_collision"
	// IssueUnknownIcon 表示 props.icon 写了内置清单之外的名字：渲染层会降级成
	// 前几个字符，但多半是拼写错了，提示一下比让人对着缩写文字猜要快。
	IssueUnknownIcon = "unknown_icon"
	// IssueStaleStateRef 表示 visible/hidden 里引用了已经不存在的子节点 ID
	// （删节点或重挂载之后留下的悬空引用）。
	IssueStaleStateRef = "stale_state_ref"
	// IssueBrokenLink 表示 props.link_page 指向了一个不存在的页面 ID
	// （页面被删掉、改名换了 ID，或者干脆是手写的错 ID）。
	IssueBrokenLink = "broken_link"
)

// 标题带的固定高度（与渲染层一致）。
const (
	captionBarCard  = 26.0
	captionBarModal = 28.0
	// captionMinBar 是绘制标题带的最小高度：比它更矮就不画，也就不会有碰撞。
	captionMinBar = 8.0
	// captionTextBar 是**装得下一行标题**的最小带高：标题字 13px，上下各留
	// 2px 余量。低于它就不能画分隔线——那会把标题字拦腰切断（V-205）。
	captionTextBar = 18.0
)

// CaptionHeight 返回容器内部标题带的高度（0 表示没有标题带）。
//
// card 用 props.label（缺省用节点名）当标题，高度 min(26, 0.3*h)；
// modal 一定有标题栏，高度 min(28, h)。其它 kind 不画标题带。
// 渲染层（GUI 线框与 SVG 快照）用同一函数决定画不画、画多高，检查层用它在
// 几何上判断"标题带有没有被孩子压住"。
func CaptionHeight(n *Node) float64 {
	if n == nil {
		return 0
	}
	h := n.Rect.H
	switch n.Kind {
	case KindCard:
		if captionTitle(n) == "" {
			return 0
		}
		bar := math.Min(captionBarCard, h*0.3)
		if bar < captionMinBar {
			return 0
		}
		// 0.3*h 常常只有 8–17px：画出来是"一条分隔线穿在标题字中间"。
		// 这种情况宁可不画标题带（返回 0，渲染层改成无分隔线的内嵌标题），
		// 也不要切字——渲染与体检读的是同一个值，两边因此一致。
		if bar < captionTextBar {
			return 0
		}
		// 极矮但已经够 18px 的卡片：带高最多占 60%，正文还得留得下。
		if limit := h * 0.6; bar > limit {
			bar = limit
		}
		return bar
	case KindModal:
		bar := math.Min(captionBarModal, h)
		if bar <= 0 {
			return 0
		}
		return bar
	}
	return 0
}

// captionTitle 返回标题带上要写的文字（空表示不画标题带）。
func captionTitle(n *Node) string {
	if n == nil {
		return ""
	}
	props := n.Props
	if props == nil {
		props = &NodeProps{}
	}
	override := EffectiveText(n)
	switch n.Kind {
	case KindCard:
		return firstNonEmptyStr(override, props.Label, n.Name)
	case KindModal:
		return firstNonEmptyStr(override, props.Label, n.Name, "Dialog")
	}
	return ""
}

// OverlapPair 是一对重叠的兄弟节点。Area 是重叠面积（平方像素）。
type OverlapPair struct {
	A    string  `json:"a"`
	B    string  `json:"b"`
	Area float64 `json:"area"`
}

// Issue 是一条体检诊断。所有类别共用这一种结构，便于消费方按 severity 过滤。
type Issue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	NodeID   string `json:"node_id"`
	PageID   string `json:"page_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	// Message 是一句可读的中文说明。
	Message string `json:"message"`
	// 以下字段按类别填充。
	Area     float64  `json:"area,omitempty"`     // overlaps
	Overflow float64  `json:"overflow,omitempty"` // out_of_parent / out_of_viewport（像素）
	Pair     string   `json:"pair,omitempty"`     // overlaps 的另一个节点 ID
	Rect     *Rect    `json:"rect,omitempty"`     // 出问题的绝对矩形
	Bounds   *Rect    `json:"bounds,omitempty"`   // 被越出的父/视口矩形
	Detail   string   `json:"detail,omitempty"`   // text_overflow 的补充
	Extra    []string `json:"extra,omitempty"`
}

// CheckReport 是一次体检的结果。
type CheckReport struct {
	Revision int64    `json:"revision"`
	PageID   string   `json:"page_id"`
	PageName string   `json:"page_name"`
	Viewport Viewport `json:"viewport"`
	Issues   []Issue  `json:"issues"`
	// Counts 按类别汇总，方便一眼看出哪类最多。
	Counts map[string]int `json:"counts"`
	// Errors / Warnings / Infos 是分级别总数；三者相加等于 Issues 的行数，
	// 因此"几个问题"与"列几行"永远一致。
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Infos    int `json:"infos,omitempty"`
}

// Total 返回这份报告的问题行数（各严重级别之和）。
func (r CheckReport) Total() int { return r.Errors + r.Warnings + r.Infos }

// IsClean 报告体检没有发现问题。
func (r CheckReport) IsClean() bool { return len(r.Issues) == 0 }

// CheckPage 对单页做几何与文本体检。
//
// 页面根自身不参与"溢出父容器"与"兄弟重叠"（它没有父/兄弟），
// 但会参与"超出视口"（视口比根容器小的时候）。
// CheckPage 对单页做体检。它不知道文档里还有哪些页面，因此不校验
// props.link_page 指向的页面是否存在——需要那条诊断请用 CheckPages
// （或 CheckPageKnown 并传入全部页面 ID）。
func CheckPage(page *Page) CheckReport {
	return checkPage(page, nil)
}

// CheckPageKnown 与 CheckPage 相同，但知道整份文档的页面 ID 集合，
// 因此能报 broken_link。knownPageIDs 为 nil 时跳过这项检查。
func CheckPageKnown(page *Page, knownPageIDs []string) CheckReport {
	var known map[string]struct{}
	if knownPageIDs != nil {
		known = make(map[string]struct{}, len(knownPageIDs))
		for _, id := range knownPageIDs {
			known[id] = struct{}{}
		}
	}
	return checkPage(page, known)
}

func checkPage(page *Page, knownPages map[string]struct{}) CheckReport {
	report := CheckReport{
		Issues: []Issue{},
		Counts: map[string]int{},
	}
	if page == nil || page.Root == nil {
		return report
	}
	report.PageID = page.ID
	report.PageName = page.Name
	report.Viewport = page.Viewport

	rects := ComputePageLayout(page)
	abs := func(n *Node) Rect {
		if r, ok := rects[n.ID]; ok {
			return r
		}
		return n.Rect
	}

	viewport := Rect{X: 0, Y: 0, W: page.Viewport.W, H: page.Viewport.H}
	add := func(issue Issue) {
		report.Issues = append(report.Issues, issue)
		report.Counts[issue.Kind]++
		switch issue.Severity {
		case SeverityError:
			report.Errors++
		case SeverityWarning:
			report.Warnings++
		case SeverityInfo:
			// info 也是"一行结果"，只是不严重：计数必须和列表行数对得上，
			// 否则会出现"2 个问题却列 3 行"（V-302）。
			report.Infos++
		}
	}

	var walk func(n *Node, parent *Node)
	walk = func(n *Node, parent *Node) {
		if n == nil {
			return
		}
		r := abs(n)

		// out_of_viewport：任何节点超出页面视口。
		if over := rectOverflow(r, viewport); over > 0 {
			bounds := viewport
			rr := r
			add(Issue{
				Kind: IssueOutOfViewport, Severity: SeverityWarning,
				NodeID: n.ID, PageID: page.ID, NodeName: n.Name,
				Message:  sprintf("「%s」超出页面视口 %.0f 像素", n.Name, over),
				Overflow: over, Rect: &rr, Bounds: &bounds,
			})
		}

		// out_of_parent：子节点超出父容器（页面根不参与）。
		if parent != nil {
			if over := rectOverflow(r, abs(parent)); over > 0 {
				bounds := abs(parent)
				rr := r
				add(Issue{
					Kind: IssueOutOfParent, Severity: SeverityWarning,
					NodeID: n.ID, PageID: page.ID, NodeName: n.Name,
					Message:  sprintf("「%s」超出父容器「%s」%.0f 像素", n.Name, parent.Name, over),
					Overflow: over, Rect: &rr, Bounds: &bounds, Pair: parent.ID,
				})
			}
		}

		// caption_collision：容器内部的标题带有没有被直接子节点压住。
		for _, issue := range checkCaptionCollision(n, abs) {
			issue.PageID = page.ID
			add(issue)
		}

		// stale_state_ref：动态状态里的 visible/hidden 引用了不存在的直接子节点。
		for _, issue := range checkStateRefs(n) {
			issue.PageID = page.ID
			add(issue)
		}

		// unknown_icon：图标名不在内置清单里（渲染层会降级成缩写文字）。
		if issue, ok := checkIconName(n); ok {
			issue.PageID = page.ID
			add(issue)
		}

		// broken_link：props.link_page 指向不存在的页面。
		if issue, ok := checkPageLink(n, knownPages); ok {
			issue.PageID = page.ID
			add(issue)
		}

		// text_overflow：按真实字宽估算文字是否会被裁剪或高度不够。
		for _, issue := range checkTextOverflow(n, r) {
			issue.PageID = page.ID
			add(issue)
		}

		// overlaps：同级兄弟之间的重叠（排除 overlay 与浮动定位）。
		children := VisibleChildren(n)
		flow := make([]*Node, 0, len(children))
		freeParent := n.Layout == nil || n.Layout.Mode == LayoutFree
		for _, c := range children {
			if isFloating(c, freeParent) {
				continue
			}
			flow = append(flow, c)
		}
		for i := 0; i < len(flow); i++ {
			for j := i + 1; j < len(flow); j++ {
				area := rectOverlapArea(abs(flow[i]), abs(flow[j]))
				if area <= 0.5 {
					continue
				}
				a, b := abs(flow[i]), abs(flow[j])
				_ = a
				_ = b
				add(Issue{
					Kind: IssueOverlaps, Severity: SeverityWarning,
					NodeID: flow[i].ID, PageID: page.ID, NodeName: flow[i].Name,
					Message: sprintf("「%s」与「%s」重叠 %.0f 平方像素", flow[i].Name, flow[j].Name, area),
					Area:    area, Pair: flow[j].ID,
				})
			}
		}

		for _, c := range children {
			walk(c, n)
		}
	}
	// P1-2：从"应用了页面级 active_state"的根出发——被当前状态隐藏的变体
	// 子节点不参与当前态的 overlaps（它们看不见，重叠只是状态定义的常态）。
	walk(EffectivePageRoot(page), nil)
	return report
}

// checkCaptionCollision 检查容器内部的标题带是否被直接子节点压住。
//
// 只有"真的会画标题带"的容器（见 CaptionHeight）参与检查：标题带是容器顶部
// 的一条矩形，任何直接子节点的绝对矩形与它相交都算碰撞，并给出需要多少顶部
// 留白才能让出标题带。
func checkCaptionCollision(n *Node, abs func(*Node) Rect) []Issue {
	bar := CaptionHeight(n)
	if bar <= 0 {
		return nil
	}
	parent := abs(n)
	band := Rect{X: parent.X, Y: parent.Y, W: parent.W, H: bar}
	var out []Issue
	for _, c := range VisibleChildren(n) {
		cr := abs(c)
		area := rectOverlapArea(cr, band)
		if area <= 0.5 {
			continue
		}
		// 需要多少顶部留白：子节点压进标题带的深度。
		intrusion := math.Min(cr.Y+cr.H, band.Y+band.H) - max64(cr.Y, band.Y)
		need := math.Max(0, math.Ceil(intrusion))
		rr := cr
		bb := band
		detail := sprintf("caption_height=%.0f intrusion=%.0f needed_top_padding=%.0f",
			bar, intrusion, need)
		out = append(out, Issue{
			Kind: IssueCaptionCollision, Severity: SeverityWarning,
			NodeID: c.ID, NodeName: c.Name,
			Message: sprintf("「%s」压住了「%s」的标题带（需 %.0f px 顶部留白）",
				c.Name, n.Name, need),
			Overflow: intrusion, Area: area, Pair: n.ID,
			Rect: &rr, Bounds: &bb, Detail: detail,
		})
	}
	return out
}

func max64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// isFloating 报告节点是否脱离流式布局（overlay，或自由布局下按百分比/锚点定位）。
//
// 在 row/column/grid 里只有 overlay 才算浮动：带 w_pct 的流式子节点仍然占位。
// 在 free 容器里，任何带 Placement 的节点都是相对父矩形定位的（见 layoutPlaced），
// 因此压在一起是刻意的叠放，不算"意外重叠"。
func isFloating(n *Node, freeParent bool) bool {
	if n == nil || n.Placement == nil {
		return false
	}
	if n.Placement.Position == PlacementOverlay {
		return true
	}
	if !freeParent {
		return false
	}
	p := n.Placement
	return p.Anchor != "" || p.XPct != nil || p.YPct != nil ||
		p.WPct != nil || p.HPct != nil ||
		p.WMode != "" || p.HMode != ""
}

// rectOverlapArea 返回两个矩形的交集面积。
func rectOverlapArea(a, b Rect) float64 {
	w := math.Min(a.X+a.W, b.X+b.W) - math.Max(a.X, b.X)
	h := math.Min(a.Y+a.H, b.Y+b.H) - math.Max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// rectOverflow 返回 a 超出 b 的总像素（四条边超出量之和；完全在内为 0）。
func rectOverflow(a, b Rect) float64 {
	var over float64
	if a.X < b.X {
		over += b.X - a.X
	}
	if a.Y < b.Y {
		over += b.Y - a.Y
	}
	if right := a.X + a.W; right > b.X+b.W {
		over += right - (b.X + b.W)
	}
	if bottom := a.Y + a.H; bottom > b.Y+b.H {
		over += bottom - (b.Y + b.H)
	}
	return over
}

// ── 文本溢出估算 ────────────────────────────────────────────────────────────

// RuneEmWidth 是单个字符相对字号的宽度（em）：CJK 与全角 1.0，拉丁 0.55。
// 与 GUI 的 textWidth 用同一套口径，CLI 的体检结果因此与画布所见一致。
func RuneEmWidth(r rune) float64 {
	switch {
	case r == ' ':
		return 0.28
	case r == '\t':
		return 1.12
	case r < 0x1100:
		// 拉丁字符按三档估宽（V-206）：一律 0.55em 会让 "WWWWWWWWWW"
		// 在窄框里被静默切断而 text_overflow 报 0，也会让 "iiiiii" 撑爆框。
		switch {
		case r == 'W' || r == 'M' || r == '@' || r == '%' || r == 'w' || r == 'm':
			return 0.90
		case r == 'i' || r == 'l' || r == 'I' || r == '1' || r == 't' || r == 'f' ||
			r == 'j' || r == '.' || r == ',' || r == '\'' || r == '|' || r == '!':
			return 0.32
		case r >= 'A' && r <= 'Z':
			return 0.68
		case r >= '0' && r <= '9':
			return 0.56
		}
		return 0.55
	case r < 0x2e80:
		return 0.75
	default:
		return 1.0
	}
}

// TextEmWidth 返回一段文字的总宽度（em）。
func TextEmWidth(s string) float64 {
	var ems float64
	for _, r := range s {
		ems += RuneEmWidth(r)
	}
	return ems
}

// TextWidthPx 返回一段文字在给定字号下的估算宽度（像素）。
func TextWidthPx(s string, size float64) float64 {
	return TextEmWidth(s) * size
}

// TextLines 已移到 wrap.go：它现在直接数 WrapLines 的结果，
// 与快照渲染共用同一套折行（含中英混排的词块换行）。

// checkStateRefs 报告动态状态里指向"已经不存在的直接子节点"的引用。
//
// 删除节点、reparent 之后，state.visible / state.hidden 里可能留下悬空 ID：
// 渲染层只会静默忽略它，于是"这个状态看起来少了一个部件"却查不出原因。
func checkStateRefs(n *Node) []Issue {
	if n == nil || len(n.States) == 0 {
		return nil
	}
	ids := make(map[string]struct{}, len(n.Children))
	for _, c := range n.Children {
		ids[c.ID] = struct{}{}
	}
	var out []Issue
	check := func(stateName, field string, refs []string) {
		for _, ref := range refs {
			if _, ok := ids[ref]; ok {
				continue
			}
			rr := n.Rect
			out = append(out, Issue{
				Kind: IssueStaleStateRef, Severity: SeverityWarning,
				NodeID: n.ID, NodeName: n.Name,
				Message: sprintf("状态「%s」的 %s 引用了已不存在的子节点「%s」", stateName, field, ref),
				Detail:  sprintf("state=%q field=%s ref=%q", stateName, field, ref),
				Rect:    &rr,
			})
		}
	}
	for _, st := range n.States {
		check(st.Name, "visible", st.Visible)
		check(st.Name, "hidden", st.Hidden)
	}
	return out
}

// checkIconName 报告写在 props.icon 里的未知图标名。
//
// 只有真的画图标的控件才有这个字段（button 这类），其余控件即便带了 icon
// 也不渲染，就不必打扰。渲染层对未知名字画前 2–3 个字符——那是降级，不是
// 正确结果，因此这里给一条 warning，让智能体把名字改对。
func checkIconName(n *Node) (Issue, bool) {
	if n == nil || n.Props == nil {
		return Issue{}, false
	}
	icon := strings.TrimSpace(n.Props.Icon)
	if icon == "" || IsBuiltinIcon(icon) {
		return Issue{}, false
	}
	rr := n.Rect
	return Issue{
		Kind: IssueUnknownIcon, Severity: SeverityWarning,
		NodeID: n.ID, NodeName: n.Name,
		Message: sprintf("图标名「%s」不在内置清单里，画布会显示成缩写文字", icon),
		Detail:  sprintf("icon=%q known=%s", icon, strings.Join(BuiltinIcons, ",")),
		Rect:    &rr,
	}, true
}

// pageIDSet 收集文档里全部页面 ID，供 broken_link 校验使用。
func pageIDSet(doc *Document) map[string]struct{} {
	out := make(map[string]struct{}, len(doc.Pages))
	for i := range doc.Pages {
		out[doc.Pages[i].ID] = struct{}{}
	}
	return out
}

// checkPageLink 报告 props.link_page 指向不存在的页面。
//
// knownPages 为 nil 表示调用方不知道文档里有哪些页面（直接调 CheckPage 的
// 路径），此时一律不报——宁可少一条告警，也不要因为拿不到上下文就误报
// 每一个跳转都是坏的。
func checkPageLink(n *Node, knownPages map[string]struct{}) (Issue, bool) {
	if n == nil || n.Props == nil || knownPages == nil {
		return Issue{}, false
	}
	link := strings.TrimSpace(n.Props.LinkPage)
	if link == "" {
		return Issue{}, false
	}
	if _, ok := knownPages[link]; ok {
		return Issue{}, false
	}
	rr := n.Rect
	return Issue{
		Kind: IssueBrokenLink, Severity: SeverityWarning,
		NodeID: n.ID, NodeName: n.Name,
		Message: sprintf("跳转目标页面「%s」不存在，点击不会跳转", link),
		Detail:  sprintf("link_page=%q", link),
		Rect:    &rr,
	}, true
}

// checkTextOverflow 按控件类型估算文字是否会被裁剪或高度不够。
func checkTextOverflow(n *Node, r Rect) []Issue {
	props := n.Props
	if props == nil {
		props = &NodeProps{}
	}
	override := EffectiveText(n)
	var out []Issue
	add := func(severity, message, detail string) {
		rr := r
		out = append(out, Issue{
			Kind: IssueTextOverflow, Severity: severity,
			NodeID: n.ID, NodeName: n.Name, Message: message, Detail: detail, Rect: &rr,
		})
	}

	// 单行文字：估算宽度超过可用宽度就算"会被裁剪"。
	single := func(text string, size, padX float64, what string) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		avail := r.W - padX*2
		if avail <= 0 {
			return
		}
		w := TextWidthPx(text, size)
		if w > avail+0.5 {
			add(SeverityWarning,
				sprintf("%s「%s」预计被裁剪（需要 %.0f px，可用 %.0f px）", what, n.Name, w, avail),
				sprintf("text=%q size=%.0f width=%.0f avail=%.0f", text, size, w, avail))
		}
	}

	switch n.Kind {
	case KindText:
		text := firstNonEmptyStr(override, props.Text, props.Label, n.Name)
		avail := r.W
		if avail <= 0 {
			return nil
		}
		// 字号来自 font_size 档位（省略即 13px，与 v0.4 一致）。
		size := ResolvedFontSize(n.Kind, props)
		lines := TextLines(text, size, avail)
		need := linesHeight(lines, size)
		if need > r.H+0.5 {
			add(SeverityWarning,
				sprintf("文本「%s」需要 %d 行（约 %.0f px），容器只有 %.0f px", n.Name, lines, need, r.H),
				sprintf("text=%q size=%.0f lines=%d need=%.0f height=%.0f", text, size, lines, need, r.H))
		}

	case KindButton:
		// icon_only 的按钮不画文案，量它的文字宽度只会误报。
		if props.Arrange == ArrangeIconOnly {
			return out
		}
		single(firstNonEmptyStr(override, props.Label, n.Name),
			ResolvedFontSize(n.Kind, props), 6, "按钮文案")

	case KindInput, KindSelect:
		single(firstNonEmptyStr(override, props.Placeholder, props.Text, props.Label), 12, 8, "输入框文案")

	case KindTextarea:
		text := firstNonEmptyStr(override, props.Placeholder, props.Text, props.Label)
		avail := r.W - 16
		if avail <= 0 {
			return nil
		}
		size := ResolvedFontSize(n.Kind, props)
		lines := TextLines(text, size, avail)
		need := linesHeight(lines, size)
		if need > r.H-10+0.5 {
			add(SeverityWarning,
				sprintf("文本域「%s」需要 %d 行（约 %.0f px），容器只有 %.0f px", n.Name, lines, need, r.H-10),
				sprintf("text=%q size=%.0f lines=%d need=%.0f height=%.0f", text, size, lines, need, r.H-10))
		}

	case KindSegmented:
		items := props.Items
		if len(items) == 0 {
			return nil
		}
		vertical := props.Direction == "vertical"
		if vertical {
			cellH := r.H / float64(len(items))
			for _, item := range items {
				if w := TextWidthPx(item, 11); w > r.W-8+0.5 {
					add(SeverityWarning, sprintf("分段项「%s」在竖排时被裁剪", item),
						sprintf("text=%q width=%.0f avail=%.0f", item, w, r.W-8))
				}
			}
			if cellH < 11*1.2 {
				add(SeverityWarning, sprintf("分段「%s」竖向高度不足（每项 %.0f px）", n.Name, cellH),
					sprintf("cell_height=%.0f", cellH))
			}
			return out
		}
		cellW := r.W / float64(len(items))
		for _, item := range items {
			if w := TextWidthPx(item, 11); w > cellW-8+0.5 {
				add(SeverityWarning, sprintf("分段项「%s」在均分宽度下被裁剪", item),
					sprintf("text=%q width=%.0f avail=%.0f", item, w, cellW-8))
			}
		}

	case KindToolbar:
		items := props.Items
		if len(items) == 0 {
			return nil
		}
		x := 6.0
		for _, label := range items {
			w := TextWidthPx(label, 11) + 14
			if x+w > r.W-4+0.5 {
				add(SeverityInfo, sprintf("工具栏「%s」的按钮「%s」放不下", n.Name, label),
					sprintf("items=%d width=%.0f avail=%.0f", len(items), x+w, r.W-4))
				break
			}
			x += w + 6
		}

	case KindBreadcrumb:
		items := props.Items
		if len(items) == 0 {
			return nil
		}
		total := 0.0
		for i, item := range items {
			if i > 0 {
				total += 14
			}
			total += TextWidthPx(item, 12) + 12
		}
		if total > r.W+0.5 {
			add(SeverityWarning, sprintf("面包屑「%s」共 %d 级放不下（需要 %.0f px，可用 %.0f px）", n.Name, len(items), total, r.W),
				sprintf("width=%.0f avail=%.0f", total, r.W))
		}

	case KindTable:
		cols := props.Columns
		if len(cols) == 0 {
			cols = []string{"Column A", "Column B", "Column C"}
		}
		// 列宽按 column_widths 权重分配（省略时等宽），逐格检查用**这一列**的宽度。
		widths := TableColumnWidths(r.W, len(cols), props.ColumnWidths)
		for i, col := range cols {
			avail := widths[i] - 12
			if w := TextWidthPx(col, 11); w > avail+0.5 {
				add(SeverityWarning, sprintf("表头「%s」在列宽下被裁剪", col),
					sprintf("col=%d text=%q width=%.0f avail=%.0f", i+1, col, w, avail))
			}
		}
		// 数据行：高度不足时会被截掉行。
		rowH := 24.0
		headerH := math.Min(26, r.H)
		availRows := int(math.Floor((r.H - headerH) / rowH))
		if len(props.Items) > availRows {
			add(SeverityWarning, sprintf("表格「%s」有 %d 行数据，只能显示 %d 行", n.Name, len(props.Items), availRows),
				sprintf("items=%d visible=%d", len(props.Items), availRows))
		}
		// 单元格：items 的每一行先用 "|" 拆成单元格，再**逐格**与该列的可用宽度比。
		// 早先直接拿"整行（含 |）"和"首列宽度"比，五列的表必然每行都误报一次。
		for rowIndex, item := range props.Items {
			for colIndex, cell := range TableRowCells(item, len(cols)) {
				cell = strings.TrimSpace(cell)
				if cell == "" {
					continue
				}
				avail := widths[colIndex] - 12
				if w := TextWidthPx(cell, 11); w > avail+0.5 {
					add(SeverityWarning,
						sprintf("表格「%s」第 %d 行第 %d 列（%s）的「%s」在列宽下被裁剪",
							n.Name, rowIndex+1, colIndex+1, cols[colIndex], cell),
						sprintf("row=%d col=%d header=%q text=%q width=%.0f avail=%.0f",
							rowIndex+1, colIndex+1, cols[colIndex], cell, w, avail))
					break
				}
			}
		}

	case KindList:
		rowH := 24.0
		availRows := int(math.Floor(r.H / rowH))
		if len(props.Items) > availRows {
			add(SeverityWarning, sprintf("列表「%s」有 %d 项，只能显示 %d 项", n.Name, len(props.Items), availRows),
				sprintf("items=%d visible=%d", len(props.Items), availRows))
		}
		for _, item := range props.Items {
			if w := TextWidthPx(item, 11); w > r.W-16+0.5 {
				add(SeverityWarning, sprintf("列表项「%s」被裁剪", item),
					sprintf("text=%q width=%.0f avail=%.0f", item, w, r.W-16))
				break
			}
		}

	case KindTree:
		rowH := 24.0
		availRows := int(math.Floor(r.H / rowH))
		if len(props.Items) > availRows {
			add(SeverityWarning, sprintf("树形「%s」有 %d 项，只能显示 %d 项", n.Name, len(props.Items), availRows),
				sprintf("items=%d visible=%d", len(props.Items), availRows))
		}

	case KindCheckbox, KindToggle:
		// 标签在勾选框/轨道右侧：勾选框占 14 + 6，开关占 1.75 倍高度 + 8。
		pad := 20.0
		if n.Kind == KindToggle {
			pad = math.Min(20, r.H)*1.75 + 8
		}
		single(firstNonEmptyStr(override, props.Label, n.Name), 12, pad, "标签")
	}
	return out
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// CheckSet 是多页体检的结果：逐页报告 + 汇总计数。
type CheckSet struct {
	Revision int64         `json:"revision"`
	Pages    []CheckReport `json:"pages"`
	Errors   int           `json:"errors"`
	Warnings int           `json:"warnings"`
	Infos    int           `json:"infos,omitempty"`
}

// Total 返回整个集合的问题行数（各严重级别之和）。
func (s CheckSet) Total() int { return s.Errors + s.Warnings + s.Infos }

// IsClean 报告所有页面都没有问题（info 也算"有结果"，否则面板会出现
// "没有发现问题"下面却列着一行）。
func (s CheckSet) IsClean() bool { return s.Total() == 0 }

// UnmarshalJSON 同时接受两种返回形态：按页分组的 CheckSet（{"pages":[…]}"）
// 与单页 CheckReport（顶层就是 issues/counts 的那一版）。
//
// 为什么要在解码层兼容：doc.check 的形状取决于**服务端**的判断（有没有指定
// 单页、bridge 版本、是否多页文档），而客户端往往按自己的请求参数去挑结构。
// 两者一旦错位，解出来的是一份"字段全是 null"的集合——看不出报错，却把问题
// 藏了起来（退出码还照样是 0）。这里把单页报告包成只有一页的集合，任何调用
// 方都能拿到完整数据。
func (s *CheckSet) UnmarshalJSON(data []byte) error {
	var probe struct {
		Pages json.RawMessage `json:"pages"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if probe.Pages != nil {
		type plain CheckSet
		var out plain
		if err := json.Unmarshal(data, &out); err != nil {
			return err
		}
		*s = CheckSet(out)
		if s.Pages == nil {
			s.Pages = []CheckReport{}
		}
		return nil
	}

	// 没有 pages：按单页报告解，再包成一页的集合。
	var report CheckReport
	if err := json.Unmarshal(data, &report); err != nil {
		return err
	}
	*s = CheckSet{Revision: report.Revision, Pages: []CheckReport{report},
		Errors: report.Errors, Warnings: report.Warnings}
	return nil
}

// CheckPages 对若干页面做体检。ids 为空时检查全部页面（按文档顺序）。
// 未知页面名会返回错误，便于调用方区分"没检查"和"检查干净"。
func CheckPages(doc *Document, ids []string) (CheckSet, error) {
	out := CheckSet{Pages: []CheckReport{}}
	if doc == nil {
		return out, ErrNilDocument
	}
	out.Revision = doc.Revision

	pages := make([]*Page, 0, len(doc.Pages))
	if len(ids) == 0 {
		for i := range doc.Pages {
			pages = append(pages, &doc.Pages[i])
		}
	} else {
		seen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			page, ok := doc.FindPage(id)
			if !ok {
				return out, errUnknownPage(id)
			}
			if _, dup := seen[page.ID]; dup {
				continue
			}
			seen[page.ID] = struct{}{}
			pages = append(pages, page)
		}
	}

	known := pageIDSet(doc)
	for _, page := range pages {
		report := checkPage(page, known)
		report.Revision = doc.Revision
		out.Pages = append(out.Pages, report)
		out.Errors += report.Errors
		out.Warnings += report.Warnings
		out.Infos += report.Infos
	}
	return out, nil
}

// CheckPagesUnknown 与 CheckPages 相同，但会跳过不存在的页面 ID。
//
// 预检（tx.preview）里事务刚创建/删除页面，调用方给的页面清单可能与最终文档
// 不完全一致；这时"跳过"比"报错"更有用，报告里剩下的页面仍然准确。
func CheckPagesUnknown(doc *Document, ids []string) CheckSet {
	out := CheckSet{Pages: []CheckReport{}}
	if doc == nil {
		return out
	}
	out.Revision = doc.Revision
	pages := make([]*Page, 0, len(doc.Pages))
	if len(ids) == 0 {
		for i := range doc.Pages {
			pages = append(pages, &doc.Pages[i])
		}
	} else {
		seen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			page, ok := doc.FindPage(id)
			if !ok {
				continue
			}
			if _, dup := seen[page.ID]; dup {
				continue
			}
			seen[page.ID] = struct{}{}
			pages = append(pages, page)
		}
	}
	known := pageIDSet(doc)
	for _, page := range pages {
		report := checkPage(page, known)
		report.Revision = doc.Revision
		out.Pages = append(out.Pages, report)
		out.Errors += report.Errors
		out.Warnings += report.Warnings
		out.Infos += report.Infos
	}
	return out
}

// errUnknownPage 用与命令层一致的说法报未知页面。
func errUnknownPage(id string) error {
	return fmt.Errorf("unknown page %q", id)
}
