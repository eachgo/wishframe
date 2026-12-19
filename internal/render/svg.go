// Package render 把一页原型渲染成自包含的 SVG 线框快照。
//
// 纯 Go 标准库实现，不 import mygo：`wf snapshot`、无头 CLI 与 MCP 都能出图，
// 与 GUI 的 wireframe.go 保持同一套排版与语义（容器边框、分栏线、按钮图文、
// 表格行列、占位符形状、批注角标等）。坐标系复用 document.ComputePageLayout
// 的页面绝对坐标，因此自动布局、百分比与锚点定位的结果与画布一致。
package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// 线框配色（浅色纸面，便于直接打开肉眼验收）。
const (
	colPaper     = "#ffffff"
	colBackdrop  = "#e3e3e8"
	colText      = "#18181b"
	colMuted     = "#5b5b66"
	colInk       = "#7b7b86" // 0.55 灰
	colInkStrong = "#3f3f46"
	colFillSoft  = "#f5f5f7"
	colFill      = "#ececf0"
	colAccent    = "#2563eb"
	colBadge     = "#2563eb"
	// 表格行的视觉区分：斑马纹用极淡的纸灰，选中行用淡蓝（与强调色同相）。
	colRowStripe   = "#f7f7f9"
	colRowSelected = "#e8eefb"
	colWarn        = "#b45309"
	fontStack      = `"PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", "Helvetica Neue", Arial, sans-serif`
)

// 与 GUI 线框一致的排版常量（画布坐标）。
const (
	titleBarH  = 28.0
	tabH       = 26.0
	rowH       = 24.0
	tableHeadH = 26.0
	checkBox   = 14.0
	badgeR     = 8.0
)

// Options 是渲染选项。
type Options struct {
	// Annotations 为真时在部件右上角画未解决批注数角标。
	Annotations bool
	// ShowHeader 为真时在页面左上角上方画"页名 · 宽 × 高"。
	ShowHeader bool
	// Margin 是页面四周的留白（像素）。页眉需要它才有位置。
	Margin float64
}

// DefaultOptions 是推荐选项：带页眉、不带角标（角标由 --annotations 开启）。
func DefaultOptions() Options {
	return Options{ShowHeader: true, Margin: 32}
}

// PageSVG 把整页渲染成 SVG 文本。
func PageSVG(page *document.Page, anns []document.Annotation, opts Options) string {
	if page == nil || page.Root == nil {
		return emptySVG()
	}
	m := opts.Margin
	if m < 0 {
		m = 0
	}
	w := page.Viewport.W + m*2
	h := page.Viewport.H + m*2

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family='%s'>`,
		num(w), num(h), num(w), num(h), fontStack)
	b.WriteString("\n")
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%s" height="%s" fill="%s"/>`+"\n", num(w), num(h), colBackdrop)

	if opts.ShowHeader {
		header := fmt.Sprintf("%s · %s × %s", page.Name, num(page.Viewport.W), num(page.Viewport.H))
		fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="20" rx="4" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
			num(m), num(m-24), num(math.Min(300, w-m*2)), colPaper, colInk)
		textIn(&b, header, m+8, m-24, math.Min(300, w-m*2)-16, 20, 11, colText, 500, false)
	}

	b.WriteString(`<g transform="translate(` + num(m) + `,` + num(m) + `)">` + "\n")
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
		num(page.Viewport.W), num(page.Viewport.H), colPaper, colInk)

	rects := document.ComputePageLayout(page)
	// 徽标编号跟着**批注列表顺序**走：第 1 条批注画 1、第 2 条画 2……
	// 早先画的是"这个节点挂了几条"，于是每个只挂 1 条的部件全都显示 1，
	// 快照上根本分不清哪个圈对应列表里的哪一条。
	seq, pageSeq := annotationSequence(anns, page.ID)
	var badges []badge
	renderNode(&b, page.Root, rects, seq, opts.Annotations, &badges)
	for _, bd := range badges {
		x, y := clampBadge(bd.x, bd.y, page.Viewport)
		drawBadge(&b, x, y, bd.count)
	}
	if opts.Annotations {
		// 页面级批注从视口右上角往左排，不与第一个部件的徽标重叠。
		for i, num := range pageSeq {
			x, y := clampBadge(page.Viewport.W-4-float64(i)*(badgeR*2+2), 4, page.Viewport)
			drawBadge(&b, x, y, num)
		}
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

func emptySVG() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="120" viewBox="0 0 320 120">` +
		`<rect width="320" height="120" fill="` + colPaper + `"/>` +
		`<text x="160" y="64" text-anchor="middle" font-size="13" fill="` + colMuted + `">当前没有页面</text></svg>` + "\n"
}

// ── 节点遍历 ────────────────────────────────────────────────────────────────

type badge struct {
	x, y  float64
	count int
}

// annotationSequence 给每条未解决批注编一个 1-based 序号（按列表顺序），
// 并分别按"挂在哪"归类：
//
//	nodeSeq[节点 ID] = 该节点上那些批注的序号（可能有多条）
//	pageSeq         = 钉在整页上的批注序号
//
// 序号与 wishframe_annotations / wf annotations 返回的顺序一致（同一份
// 过滤后的列表），因此快照上的圈与文本列表可以逐条对上。
func annotationSequence(anns []document.Annotation, pageID string) (map[string][]int, []int) {
	nodeSeq := make(map[string][]int)
	var pageSeq []int
	next := 0
	for _, a := range anns {
		if a.Status != document.StatusOpen {
			continue
		}
		if a.Target.NodeID != "" {
			next++
			nodeSeq[a.Target.NodeID] = append(nodeSeq[a.Target.NodeID], next)
			continue
		}
		if a.Target.PageID == pageID {
			next++
			pageSeq = append(pageSeq, next)
		}
	}
	return nodeSeq, pageSeq
}

func renderNode(b *strings.Builder, n *document.Node, rects map[string]document.Rect, seq map[string][]int, withBadges bool, badges *[]badge) {
	if n == nil {
		return
	}
	r := n.Rect
	if c, ok := rects[n.ID]; ok {
		r = c
	}
	if r.W > 0.5 && r.H > 0.5 {
		drawKind(b, n, r)
	}
	children := document.VisibleChildren(n)
	// layout.clip：与画布一致，把子节点裁在容器边界内。
	if n.Layout != nil && n.Layout.Clip && r.W > 0.5 && r.H > 0.5 {
		fmt.Fprintf(b, `<g clip-path="url(#clip_%s)">`+"\n", safeID(n.ID))
		fmt.Fprintf(b, `<clipPath id="clip_%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`+"\n",
			safeID(n.ID), num(r.X), num(r.Y), num(r.W), num(r.H))
		for _, c := range children {
			renderNode(b, c, rects, seq, withBadges, badges)
		}
		b.WriteString("</g>\n")
	} else {
		for _, c := range children {
			renderNode(b, c, rects, seq, withBadges, badges)
		}
	}
	// 一个部件挂多条批注：一圈一条，从右上角往左错开，序号与批注列表一致。
	if nums := seq[n.ID]; withBadges && len(nums) > 0 && r.W > 0.5 {
		for i, num := range nums {
			*badges = append(*badges, badge{
				x:     r.X + r.W - 4 - float64(i)*(badgeR*2+2),
				y:     r.Y + 4,
				count: num,
			})
		}
	}
}

// ── 各控件绘制 ──────────────────────────────────────────────────────────────

func drawKind(b *strings.Builder, n *document.Node, r document.Rect) {
	props := n.Props
	if props == nil {
		props = &document.NodeProps{}
	}
	name := n.Name
	override := document.EffectiveText(n)

	switch n.Kind {
	case document.KindContainer:
		fillRect(b, r, colFillSoft, colInk, 1, 0)
		// 纯布局容器有子节点时不再画内部 9px 名字（与 GUI 线框一致）：
		// 那点小字只会和内容抢空间。空容器仍留淡灰占位名。
		if len(document.VisibleChildren(n)) == 0 {
			nameTag(b, name, r)
		}

	case document.KindSplitPane:
		fillRect(b, r, colFillSoft, colInk, 1, 0)
		drawSplitPane(b, props, r)

	case document.KindTabs:
		drawTabs(b, props, name, r)

	case document.KindModal:
		fillRect(b, r, colPaper, colInkStrong, 2, 0)
		drawModal(b, n, props, name, r, override)

	case document.KindButton:
		fill, ink := colFill, colInkStrong
		if props.Disabled {
			fill, ink = colFillSoft, colInk
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" stroke="%s" stroke-width="1" stroke-dasharray="4 3"/>`+"\n",
				num(r.X), num(r.Y), num(r.W), num(r.H), fill, ink)
		} else {
			fillRect(b, r, fill, ink, 1, 2)
		}
		drawButtonContent(b, props, r, firstNonEmpty(override, props.Label, name))

	case document.KindInput:
		fillRect(b, r, colPaper, colInk, 1, 0)
		textIn(b, firstNonEmpty(override, props.Placeholder, props.Text, props.Label), r.X+8, r.Y, r.W-16, r.H, 12, colMuted, 400, false)

	case document.KindTextarea:
		fillRect(b, r, colPaper, colInk, 1, 0)
		wrapTextIn(b, firstNonEmpty(override, props.Placeholder, props.Text, props.Label), r.X+8, r.Y+5, r.W-16, r.H-10, 12, colMuted)
		for i := 0; i < 3; i++ {
			g := checkBox / 2
			x1 := r.X + r.W - g*float64(i+1)
			y1 := r.Y + r.H - 1.5
			x2 := r.X + r.W - 1.5
			y2 := r.Y + r.H - g*float64(i+1)
			line(b, x1, y1, x2, y2, 1, colInk)
		}

	case document.KindCheckbox:
		box := math.Min(checkBox, r.H)
		br := document.Rect{X: r.X, Y: r.Y + (r.H-box)/2, W: box, H: box}
		fillRect(b, br, colPaper, colInkStrong, 1, 0)
		if props.Checked {
			fmt.Fprintf(b, `<polyline points="%s,%s %s,%s %s,%s" fill="none" stroke="%s" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`+"\n",
				num(br.X+box*0.18), num(br.Y+box*0.55), num(br.X+box*0.42), num(br.Y+box*0.80),
				num(br.X+box*0.85), num(br.Y+box*0.20), colInkStrong)
		}
		textIn(b, firstNonEmpty(override, props.Label, name), r.X+box+6, r.Y, r.W-box-6, r.H, 12, colText, 400, false)

	case document.KindToggle:
		th := math.Min(20, r.H)
		tw := math.Min(th*1.75, r.W)
		tr := document.Rect{X: r.X, Y: r.Y + (r.H-th)/2, W: tw, H: th}
		fill := colFill
		if props.Checked {
			fill = colInkStrong
		}
		fillRect(b, tr, fill, colInkStrong, 1, th/2)
		kd := math.Max(1, th-4)
		kx := tr.X + 2
		if props.Checked {
			kx = tr.X + tr.W - kd - 2
		}
		knob := document.Rect{X: kx, Y: tr.Y + 2, W: kd, H: kd}
		fillRect(b, knob, colPaper, colInkStrong, 1, kd/2)
		if label := firstNonEmpty(override, props.Label, name); label != "" {
			textIn(b, label, tr.X+tr.W+8, r.Y, r.W-tr.W-8, r.H, 12, colText, 400, false)
		}

	case document.KindSelect:
		fillRect(b, r, colPaper, colInk, 1, 0)
		textIn(b, firstNonEmpty(override, props.Label, props.Placeholder), r.X+8, r.Y, r.W-16, r.H, 12, colText, 400, false)
		cx, cy := r.X+r.W-14, r.Y+r.H/2
		line(b, cx-4, cy-2, cx, cy+2, 1.4, colInkStrong)
		line(b, cx, cy+2, cx+4, cy-2, 1.4, colInkStrong)

	case document.KindText:
		// 字号/字重来自 props.font_size / font_weight（省略即 13px 常规，与 v0.4 一致）。
		wrapTextWeighted(b, firstNonEmpty(override, props.Text, props.Label, name),
			r.X, r.Y, r.W, r.H,
			document.ResolvedFontSize(n.Kind, props), document.ResolvedFontWeight(props), colText)

	case document.KindToolbar:
		fillRect(b, r, colFill, colInk, 1, 0)
		drawToolbar(b, props, r)

	case document.KindStatusbar:
		fillRect(b, r, colFill, colInk, 1, 0)
		drawStatusbar(b, props, r)

	case document.KindBreadcrumb:
		drawBreadcrumb(b, props, r)

	case document.KindList:
		fillRect(b, r, colPaper, colInk, 1, 0)
		drawList(b, props, r)

	case document.KindTable:
		fillRect(b, r, colPaper, colInk, 1, 0)
		drawTable(b, props, r)

	case document.KindTree:
		fillRect(b, r, colPaper, colInk, 1, 0)
		drawTree(b, props, r)

	case document.KindSegmented:
		drawSegmented(b, props, r, override)

	case document.KindSlider:
		drawSlider(b, props, r, override)

	case document.KindCard:
		drawCard(b, n, r, firstNonEmpty(override, props.Label, name))

	case document.KindPlaceholder:
		drawPlaceholder(b, props, r, firstNonEmpty(override, props.Label, name))

	default:
		fillRect(b, r, colFillSoft, colInk, 1, 0)
		textIn(b, firstNonEmpty(override, props.Label, name), r.X+6, r.Y, r.W-12, r.H, 11, colMuted, 400, false)
	}
}

func nameTag(b *strings.Builder, name string, r document.Rect) {
	if name == "" || r.W < 40 {
		return
	}
	textIn(b, name, r.X+3, r.Y+1, r.W-6, 11, 9, colMuted, 400, false)
}

func drawSplitPane(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	ratio := props.Ratio
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.3
	}
	var x, y float64
	horizontal := false
	if props.Direction == "vertical" {
		y = r.Y + r.H*ratio
		x = r.X + r.W/2
		line(b, r.X, y, r.X+r.W, y, 1, colInkStrong)
		horizontal = true
	} else {
		x = r.X + r.W*ratio
		y = r.Y + r.H/2
		line(b, x, r.Y, x, r.Y+r.H, 1, colInkStrong)
	}
	grip := document.Rect{X: x - 8, Y: y - 8, W: 16, H: 16}
	fillRect(b, grip, colPaper, colInkStrong, 1, 2)
	for i := -1.0; i <= 1; i++ {
		if horizontal {
			line(b, x-3, y+i*2.5, x+3, y+i*2.5, 1, colInkStrong)
		} else {
			line(b, x+i*2.5, y-3, x+i*2.5, y+3, 1, colInkStrong)
		}
	}
}

func drawTabs(b *strings.Builder, props *document.NodeProps, name string, r document.Rect) {
	tabs := props.Items
	if len(tabs) == 0 {
		tabs = []string{firstNonEmpty(props.ActiveTab, "Tab 1"), "Tab 2"}
	}
	barH := math.Min(tabH, r.H)
	fillRect(b, document.Rect{X: r.X, Y: r.Y + barH, W: r.W, H: r.H - barH}, colFillSoft, colInk, 1, 0)
	active := props.ActiveTab
	if active == "" {
		active = tabs[0]
	}
	x := r.X + 1
	drew := false
	for _, label := range tabs {
		w := document.TextWidthPx(label, 11) + 20
		if x+w > r.X+r.W-1 {
			break
		}
		tabRect := document.Rect{X: x, Y: r.Y + 1, W: w, H: barH - 1}
		on := label == active
		if on {
			fillRect(b, tabRect, colPaper, colInk, 1, 0)
			line(b, tabRect.X+1, tabRect.Y+tabRect.H, tabRect.X+tabRect.W-1, tabRect.Y+tabRect.H, 1.5, colPaper)
		} else {
			fillRect(b, tabRect, colFillSoft, colInk, 0, 0)
			line(b, tabRect.X+tabRect.W, tabRect.Y, tabRect.X+tabRect.W, tabRect.Y+tabRect.H, 1, colInk)
		}
		weight := 400
		if on {
			weight = 600
		}
		textIn(b, label, tabRect.X, tabRect.Y, tabRect.W, tabRect.H, 11, colText, weight, true)
		x += w
		drew = true
	}
	if !drew && name != "" {
		textIn(b, name, r.X, r.Y, r.W, r.H, 11, colMuted, 400, true)
	}
}

func drawModal(b *strings.Builder, n *document.Node, props *document.NodeProps, name string, r document.Rect, override string) {
	barH := document.CaptionHeight(n)
	if barH <= 0 {
		barH = math.Min(titleBarH, r.H)
	}
	bar := document.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	fillRect(b, bar, colFill, "", 0, 0)
	line(b, r.X, r.Y+barH, r.X+r.W, r.Y+barH, 1, colInkStrong)
	title := firstNonEmpty(override, props.Label, name, "Dialog")
	// 弹窗标题的字号可调，但永远比正文粗：未指定字重时用 600。
	weight := 600
	if props.FontWeight != "" {
		weight = document.FontWeightValue(props.FontWeight)
	}
	textIn(b, title, bar.X+10, bar.Y, bar.W-40, barH,
		document.ResolvedFontSize(n.Kind, props), colText, weight, false)
	cx, cy := r.X+r.W-14, r.Y+barH/2
	d := math.Min(4, barH/3)
	line(b, cx-d, cy-d, cx+d, cy+d, 1.4, colInkStrong)
	line(b, cx+d, cy-d, cx-d, cy+d, 1.4, colInkStrong)
}

func drawButtonContent(b *strings.Builder, props *document.NodeProps, r document.Rect, label string) {
	arrange := props.Arrange
	if arrange == "" {
		arrange = document.ArrangeTextOnly
	}
	inner := document.Rect{X: r.X + 6, Y: r.Y + 3, W: r.W - 12, H: r.H - 6}
	iconSize := math.Min(math.Min(inner.H, inner.W), 16)
	if iconSize < 4 {
		iconSize = math.Min(inner.H, inner.W)
	}
	icon := func(box document.Rect) {
		drawButtonIcon(b, props.Icon, box)
	}
	switch arrange {
	case document.ArrangeIconOnly:
		icon(document.Rect{X: inner.X + (inner.W-iconSize)/2, Y: inner.Y + (inner.H-iconSize)/2, W: iconSize, H: iconSize})
	case document.ArrangeIconLeft:
		box := document.Rect{X: inner.X, Y: inner.Y + (inner.H-iconSize)/2, W: iconSize, H: iconSize}
		icon(box)
		textIn(b, label, box.X+iconSize+4, inner.Y, inner.W-iconSize-4, inner.H,
			document.ResolvedFontSize(document.KindButton, props),
			colText, buttonWeight(props), false)
	case document.ArrangeIconTop:
		stack := iconSize + 3 + 14
		top := inner.Y + (inner.H-stack)/2
		box := document.Rect{X: inner.X + (inner.W-iconSize)/2, Y: top, W: iconSize, H: iconSize}
		icon(box)
		textIn(b, label, inner.X, box.Y+iconSize+3, inner.W, 14,
			math.Max(9, document.ResolvedFontSize(document.KindButton, props)-1),
			colText, buttonWeight(props), true)
	default:
		textIn(b, label, r.X+6, r.Y, r.W-12, r.H,
			document.ResolvedFontSize(document.KindButton, props),
			colText, buttonWeight(props), true)
	}
}

// buttonWeight 是按钮文案的字重：默认 500（比正文略重），可由 font_weight 覆盖。
func buttonWeight(props *document.NodeProps) int {
	if props != nil && props.FontWeight != "" {
		return document.FontWeightValue(props.FontWeight)
	}
	return 500
}

func drawToolbar(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Action"}
	}
	x := r.X + 6
	h := math.Max(10, r.H-10)
	y := r.Y + (r.H-h)/2
	for _, label := range items {
		w := document.TextWidthPx(label, 11) + 14
		if x+w > r.X+r.W-4 {
			break
		}
		btn := document.Rect{X: x, Y: y, W: w, H: h}
		fillRect(b, btn, colPaper, colInk, 1, 2)
		textIn(b, label, btn.X, btn.Y, btn.W, btn.H, 11, colText, 400, true)
		x += w + 6
	}
}

func drawStatusbar(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Ready"}
	}
	right := r.X + r.W - 8
	for i := len(items) - 1; i >= 1; i-- {
		w := document.TextWidthPx(items[i], 10)
		if right-w < r.X+8 {
			break
		}
		textIn(b, items[i], right-w, r.Y, w, r.H, 10, colMuted, 400, false)
		right -= w + 12
	}
	textIn(b, items[0], r.X+8, r.Y, right-r.X-8, r.H, 10, colText, 400, false)
}

func drawBreadcrumb(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Home", "Section"}
	}
	x := r.X
	for i, item := range items {
		if i > 0 {
			textIn(b, "›", x, r.Y, 14, r.H, 11, colMuted, 400, true)
			x += 14
		}
		w := document.TextWidthPx(item, 12) + 12
		if x+w > r.X+r.W {
			w = r.X + r.W - x
		}
		if w <= 4 {
			return
		}
		c := colMuted
		weight := 400
		if i == len(items)-1 {
			c, weight = colText, 600
		}
		textIn(b, item, x+4, r.Y, w-8, r.H, 12, c, weight, false)
		x += w + 4
	}
}

func drawList(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Item 1", "Item 2", "Item 3"}
	}
	y := r.Y
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		if i%2 == 1 {
			fillRect(b, document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, colFillSoft, "", 0, 0)
		}
		if i > 0 {
			line(b, r.X, y, r.X+r.W, y, 1, colFill)
		}
		textIn(b, item, r.X+8, y, r.W-16, rowH, 11, colText, 400, false)
		y += rowH
	}
}

func drawTable(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	cols := props.Columns
	if len(cols) == 0 {
		cols = []string{"Column A", "Column B", "Column C"}
	}
	// 列宽按 column_widths 权重分配；省略/不合法时等宽（与体检同一套算法）。
	widths := document.TableColumnWidths(r.W, len(cols), props.ColumnWidths)
	headH := math.Min(tableHeadH, r.H)
	header := document.Rect{X: r.X, Y: r.Y, W: r.W, H: headH}
	fillRect(b, header, colFill, "", 0, 0)
	line(b, r.X, r.Y+headH, r.X+r.W, r.Y+headH, 1, colInkStrong)

	colX := func(i int) float64 {
		x := r.X
		for j := 0; j < i && j < len(widths); j++ {
			x += widths[j]
		}
		return x
	}
	for i, name := range cols {
		x := colX(i)
		w := widths[i]
		textIn(b, name, x+6, header.Y, w-12, headH, 11, colText, 600, false)
		if i > 0 {
			line(b, x, header.Y, x, r.Y+r.H, 1, colFill)
		}
		line(b, x, header.Y, x, header.Y+headH, 1, colFill)
	}

	selected := document.TableSelectedRow(props, len(props.Items))
	y := r.Y + headH
	for row, item := range props.Items {
		if y+rowH > r.Y+r.H {
			break
		}
		// 行视觉：选中行用高亮底纹，其余偶数行用极淡的斑马纹。
		switch {
		case row == selected:
			fillRect(b, document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, colRowSelected, "", 0, 0)
		case row%2 == 1:
			fillRect(b, document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, colRowStripe, "", 0, 0)
		}
		line(b, r.X, y, r.X+r.W, y, 1, colFill)
		// "|" 分隔单元格；没有分隔符时整行只画在第一列（旧写法兼容）。
		weight := 400
		if row == selected {
			weight = 600
		}
		for i, text := range document.TableRowCells(item, len(cols)) {
			textIn(b, text, colX(i)+6, y, widths[i]-12, rowH, 11, colText, weight, false)
		}
		y += rowH
	}
	for y+rowH <= r.Y+r.H {
		line(b, r.X, y, r.X+r.W, y, 1, colFill)
		y += rowH
	}
}

func drawTree(b *strings.Builder, props *document.NodeProps, r document.Rect) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Root", "Child", "Leaf"}
	}
	y := r.Y + 2
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		depth := float64(i % 3)
		indent := depth * 14
		if depth > 0 {
			line(b, r.X+8+indent-7, y, r.X+8+indent-7, y+rowH, 1, colFill)
		}
		cx, cy := r.X+8+indent, y+rowH/2
		if depth < 2 {
			line(b, cx, cy-2.5, cx+4, cy, 1.2, colInkStrong)
			line(b, cx+4, cy, cx, cy+2.5, 1.2, colInkStrong)
		}
		textIn(b, item, cx+10, y, r.X+r.W-(cx+10)-6, rowH, 11, colText, 400, false)
		y += rowH
	}
}

func drawSegmented(b *strings.Builder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"One", "Two"}
	}
	active := document.ActiveIndexOr(props, len(items), 0)
	radius := math.Min(6, math.Min(r.W, r.H)/2)
	fillRect(b, r, colFillSoft, colInk, 1, radius)
	n := float64(len(items))
	vertical := props.Direction == "vertical"
	for i, item := range items {
		var seg document.Rect
		if vertical {
			h := r.H / n
			seg = document.Rect{X: r.X, Y: r.Y + h*float64(i), W: r.W, H: h}
		} else {
			w := r.W / n
			seg = document.Rect{X: r.X + w*float64(i), Y: r.Y, W: w, H: r.H}
		}
		if i == active {
			fillRect(b, seg, colPaper, colInkStrong, 1, radius)
		} else if i > 0 {
			if vertical {
				line(b, seg.X+2, seg.Y, seg.X+seg.W-2, seg.Y, 1, colFill)
			} else {
				line(b, seg.X, seg.Y+2, seg.X, seg.Y+seg.H-2, 1, colFill)
			}
		}
		text := item
		if i == active && override != "" {
			text = override
		}
		weight := 400
		if i == active {
			weight = 600
		}
		textIn(b, text, seg.X+4, seg.Y, seg.W-8, seg.H, 11, colText, weight, true)
	}
}

func drawSlider(b *strings.Builder, props *document.NodeProps, r document.Rect, override string) {
	minV, maxV := props.Min, props.Max
	if maxV <= minV {
		maxV = minV + 100
	}
	t := (props.Value - minV) / (maxV - minV)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	label := firstNonEmpty(override, props.Label)
	labelH := 0.0
	if label != "" {
		labelH = 14
		textIn(b, label, r.X, r.Y, r.W, labelH, 11, colMuted, 400, false)
	}
	if props.Direction == "vertical" {
		tw := math.Min(6, r.W)
		track := document.Rect{X: r.X + (r.W-tw)/2, Y: r.Y + labelH + 4, W: tw, H: math.Max(0, r.H-labelH-8)}
		radius := track.W / 2
		fillRect(b, track, colFill, colInk, 1, radius)
		fillRect(b, document.Rect{X: track.X, Y: track.Y + track.H*(1-t), W: track.W, H: track.H * t}, colInkStrong, "", 0, radius)
		kd := math.Min(math.Max(track.W+8, 12), math.Max(r.W, 12))
		knob := document.Rect{X: r.X + (r.W-kd)/2, Y: track.Y + track.H*(1-t) - kd/2, W: kd, H: kd}
		fillRect(b, knob, colPaper, colInkStrong, 1, kd/2)
		return
	}
	th := math.Min(6, math.Max(2, r.H-labelH))
	track := document.Rect{X: r.X + 2, Y: r.Y + labelH + (r.H-labelH)/2 - math.Min(3, 3), W: r.W - 4, H: th}
	radius := track.H / 2
	fillRect(b, track, colFill, colInk, 1, radius)
	fillRect(b, document.Rect{X: track.X, Y: track.Y, W: track.W * t, H: track.H}, colInkStrong, "", 0, radius)
	kd := math.Min(math.Max(track.H+8, 12), math.Max(r.H-labelH, 12))
	knob := document.Rect{X: track.X + track.W*t - kd/2, Y: track.Y + track.H/2 - kd/2, W: kd, H: kd}
	fillRect(b, knob, colPaper, colInkStrong, 1, kd/2)
}

func drawCard(b *strings.Builder, n *document.Node, r document.Rect, title string) {
	radius := math.Min(6, math.Min(r.W, r.H)/2)
	fillRect(b, r, colPaper, colInkStrong, 1, radius)
	// 标题带高度与 GUI、与 wf check 的 caption_collision 共用同一个函数。
	barH := document.CaptionHeight(n)
	if barH <= 0 || title == "" {
		return
	}
	bar := document.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	fillRect(b, bar, colFillSoft, "", 0, radius)
	line(b, r.X+1, r.Y+barH, r.X+r.W-1, r.Y+barH, 1, colInk)
	weight := 600
	if n.Props != nil && n.Props.FontWeight != "" {
		weight = document.FontWeightValue(n.Props.FontWeight)
	}
	textIn(b, title, bar.X+8, bar.Y, bar.W-16, barH,
		document.ResolvedFontSize(n.Kind, n.Props), colText, weight, false)
}

func drawPlaceholder(b *strings.Builder, props *document.NodeProps, r document.Rect, label string) {
	shape := props.Shape
	if shape == "" {
		shape = document.ShapeRect
	}
	chipH := math.Min(18, r.H)
	chip := document.Rect{X: r.X + 4, Y: r.Y + r.H - chipH - 2, W: math.Max(0, r.W-8), H: chipH}
	switch shape {
	case document.ShapeCircle:
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := math.Min(r.W, r.H) / 2
		fmt.Fprintf(b, `<ellipse cx="%s" cy="%s" rx="%s" ry="%s" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
			num(cx), num(cy), num(rad), num(rad), colFillSoft, colInk)
		inner := rad * 0.72
		line(b, cx-inner, cy, cx+inner, cy, 1, colInk)
		line(b, cx, cy-inner, cx, cy+inner, 1, colInk)
	case document.ShapeCapsule:
		rad := math.Min(r.W, r.H) / 2
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s" stroke="%s" stroke-width="1" stroke-dasharray="4 3"/>`+"\n",
			num(r.X), num(r.Y), num(r.W), num(r.H), num(rad), colFillSoft, colInk)
		line(b, r.X+rad, r.Y+r.H/2, r.X+r.W-rad, r.Y+r.H/2, 1, colInk)
	case document.ShapeIrregular:
		fmt.Fprintf(b, `<polygon points="%s" fill="%s" stroke="%s" stroke-width="1"/>`+"\n",
			irregularPoints(r), colFillSoft, colInk)
	default:
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="1" stroke-dasharray="4 3"/>`+"\n",
			num(r.X), num(r.Y), num(r.W), num(r.H), colFillSoft, colInk)
		line(b, r.X, r.Y, r.X+r.W, r.Y+r.H, 1, colInk)
		line(b, r.X+r.W, r.Y, r.X, r.Y+r.H, 1, colInk)
	}
	fillRect(b, chip, colPaper, "", 0, 0)
	textIn(b, label, chip.X, chip.Y, chip.W, chip.H,
		math.Max(9, document.ResolvedFontSize(document.KindPlaceholder, props)-1),
		colText, 500, true)
	if props.Ref != "" {
		refH := math.Min(16, r.H)
		refChip := document.Rect{X: r.X + 4, Y: r.Y + 2, W: math.Max(0, r.W-8), H: refH}
		fillRect(b, refChip, colPaper, "", 0, 0)
		textIn(b, "ref: "+props.Ref, refChip.X, refChip.Y, refChip.W, refChip.H, 10, colMuted, 400, false)
	}
}

func irregularPoints(r document.Rect) string {
	const steps = 24
	amp := math.Min(r.W, r.H) * 0.06
	pts := make([]string, 0, steps)
	for i := 0; i < steps; i++ {
		angle := 2 * math.Pi * float64(i) / steps
		ex := r.W / 2 * math.Cos(angle)
		ey := r.H / 2 * math.Sin(angle)
		wobble := 1 + 0.18*math.Sin(angle*3)
		x := r.X + r.W/2 + ex*wobble + amp*math.Cos(angle*5)*0.5
		y := r.Y + r.H/2 + ey*wobble + amp*math.Sin(angle*5)*0.5
		pts = append(pts, num(x)+","+num(y))
	}
	return strings.Join(pts, " ")
}

// clampBadge 把徽标圆心夹在页面视口内，避免满宽节点右边缘的批注钉压到画布边框。
//
// 徽标圆心在 (x, y)，半径 badgeR；留 2px 余量让圆整个落在视口里。页面比徽标
// 还小时退化为居中，不至于把圆心算到负坐标去。
func clampBadge(x, y float64, vp document.Viewport) (float64, float64) {
	lo, hiX, hiY := badgeR+2, vp.W-badgeR-2, vp.H-badgeR-2
	if hiX < lo {
		x = vp.W / 2
	} else {
		x = math.Min(math.Max(x, lo), hiX)
	}
	if hiY < lo {
		y = vp.H / 2
	} else {
		y = math.Min(math.Max(y, lo), hiY)
	}
	return x, y
}

func drawBadge(b *strings.Builder, x, y float64, count int) {
	r := document.Rect{X: x - badgeR, Y: y - badgeR, W: badgeR * 2, H: badgeR * 2}
	fillRect(b, r, colBadge, colPaper, 1, badgeR)
	label := strconv.Itoa(count)
	if count > 9 {
		label = "9+"
	}
	textIn(b, label, r.X, r.Y, r.W, r.H, 10, "#ffffff", 700, true)
}

// ── 基础图元 ────────────────────────────────────────────────────────────────

func fillRect(b *strings.Builder, r document.Rect, fill, stroke string, strokeW, radius float64) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s"`,
		num(r.X), num(r.Y), num(r.W), num(r.H))
	if radius > 0 {
		fmt.Fprintf(b, ` rx="%s"`, num(radius))
	}
	if fill != "" {
		fmt.Fprintf(b, ` fill="%s"`, fill)
	} else {
		b.WriteString(` fill="none"`)
	}
	if stroke != "" && strokeW > 0 {
		fmt.Fprintf(b, ` stroke="%s" stroke-width="%s"`, stroke, num(strokeW))
	}
	b.WriteString("/>\n")
}

func line(b *strings.Builder, x1, y1, x2, y2, width float64, c string) {
	fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="%s" stroke-linecap="round"/>`+"\n",
		num(x1), num(y1), num(x2), num(y2), c, num(width))
}

// textIn 在矩形内画一行文字（居中或左对齐，放不下时加省略号）。
func textIn(b *strings.Builder, text string, x, y, w, h, size float64, c string, weight int, center bool) {
	if text == "" || w < 2 || h < 2 {
		return
	}
	fitted := fitText(text, size, w)
	if fitted == "" {
		return
	}
	// SVG 的基线：垂直居中取 y + h/2 + 0.35*size。
	baseline := y + h/2 + size*0.35
	anchor := "start"
	tx := x
	if center {
		anchor = "middle"
		tx = x + w/2
	}
	fmt.Fprintf(b, `<text x="%s" y="%s" font-size="%s" font-weight="%d" fill="%s" text-anchor="%s">%s</text>`+"\n",
		num(tx), num(baseline), num(size), weight, c, anchor, esc(fitted))
}

// wrapTextIn 在矩形内折行绘制多行文字（超出高度就裁掉多余行）。
func wrapTextIn(b *strings.Builder, text string, x, y, w, h, size float64, c string) {
	wrapTextWeighted(b, text, x, y, w, h, size, 400, c)
}

// wrapTextWeighted 是带字重的版本：字号档位与字重档位都由 props 决定。
func wrapTextWeighted(b *strings.Builder, text string, x, y, w, h, size float64, weight int, c string) {
	if text == "" || w < 4 || h < 4 {
		return
	}
	lines := wrapLines(text, size, w)
	lineH := size * document.LineHeightFactor
	maxLines := int(h / lineH)
	if maxLines < 1 {
		return
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		if len(lines) > 0 {
			lines[len(lines)-1] = ellipsize(lines[len(lines)-1], size, w)
		}
	}
	for i, ln := range lines {
		baseline := y + lineH*float64(i) + size
		fmt.Fprintf(b, `<text x="%s" y="%s" font-size="%s" font-weight="%d" fill="%s">%s</text>`+"\n",
			num(x), num(baseline), num(size), weight, c, esc(ln))
	}
}

// ── 文字度量与转义 ──────────────────────────────────────────────────────────

// fitText 按估算宽度把文字截成"…"结尾；放得下则原样返回。
func fitText(text string, size, maxW float64) string {
	if document.TextWidthPx(text, size) <= maxW {
		return text
	}
	return ellipsize(text, size, maxW)
}

func ellipsize(text string, size, maxW float64) string {
	if maxW <= 0 {
		return ""
	}
	const ell = "…"
	ellW := document.TextWidthPx(ell, size)
	if ellW > maxW {
		return ""
	}
	var out []rune
	w := 0.0
	for _, r := range text {
		rw := document.RuneEmWidth(r) * size
		if w+rw+ellW > maxW {
			break
		}
		out = append(out, r)
		w += rw
	}
	return string(out) + ell
}

// wrapLines 按估算宽度折行。
//
// 实现在 internal/document（WrapLines）：快照与体检必须用同一套折行，
// 否则同一段中英混排的文字会"画出来 3 行、体检算 2 行"。
func wrapLines(text string, size, maxW float64) []string {
	return document.WrapLines(text, size, maxW)
}

// esc 转义 XML 文本内容。
func esc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// safeID 把节点 ID 变成可放进 clipPath id 的安全字符集。
func safeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func num(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// drawButtonIcon 画按钮图标：内置矢量图标，未知名字画前 2–3 个字符。
func drawButtonIcon(b *strings.Builder, icon string, box document.Rect) {
	if box.W < 3 || box.H < 3 {
		return
	}
	if frag, ok := IconFragments[icon]; ok {
		scale := math.Min(box.W, box.H) / iconGrid
		if scale <= 0 {
			return
		}
		// 整组缩放后描边会被放大，这里按 1/scale 抵消，视觉上始终约 1.4px。
		fmt.Fprintf(b, `<g transform="translate(%s,%s) scale(%s)" fill="none" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round">%s</g>`+"\n",
			num(box.X), num(box.Y), num(scale), colInkStrong, num(1.4/scale), frag)
		return
	}
	// 未知图标名：画方框 + 简短文字，避免"空框看不出是图标名写错了"。
	fillRect(b, box, colPaper, colInkStrong, 1, 2)
	label := iconGlyphs(icon)
	if label == "" {
		label = "?"
	}
	textIn(b, label, box.X, box.Y, box.W, box.H, math.Max(6, math.Min(box.W, box.H)*0.5), colMuted, 500, true)
}
