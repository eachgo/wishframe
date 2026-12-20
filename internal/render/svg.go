// Package render 把一页原型渲染成自包含的 SVG 线框快照，并提供与后端无关的
// 绘制列表（Scene IR，见 scene.go）。
//
// 纯 Go 标准库实现，不 import mygo：`wf snapshot`、无头 CLI 与 MCP 都能出图。
// 21 种控件的**排版**只在 scene.go 写一次，本文件只负责把 DrawOp 序列化成
// SVG；GUI 画布（internal/gui/wireframe.go）消费同一份 Scene，因此两者不会
// 再出现"同一个部件画在两个地方、长得不一样"。
package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// 线框配色（浅色纸面，便于直接打开肉眼验收）。ColorToken → 色值的映射在
// ColorHex 里，本文件只保留常量本身。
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
		writeText(&b, DrawOp{
			Text: header, Size: 11, Weight: 500, Fill: ColorText,
			Rect: document.Rect{X: m + 8, Y: m - 24, W: math.Min(300, w-m*2) - 16, H: 20},
		})
	}

	// 页面内容整体平移 m：Scene 用画布绝对坐标，平移只在这一层发生。
	b.WriteString(`<g transform="translate(` + num(m) + `,` + num(m) + `)">` + "\n")
	scene := BuildPageScene(page, BuildOptions{
		IncludePageBg:   true,
		Annotations:     anns,
		ShowAnnotations: opts.Annotations,
	})
	writeScene(&b, scene)
	if opts.Annotations {
		writeBadges(&b, scene, page, anns)
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

func emptySVG() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="120" viewBox="0 0 320 120">` +
		`<rect width="320" height="120" fill="` + colPaper + `"/>` +
		`<text x="160" y="64" text-anchor="middle" font-size="13" fill="` + colMuted + `">当前没有页面</text></svg>` + "\n"
}

// writeScene 把绘制列表序列化成 SVG 片段。
//
// OpBeginNode / OpEndNode 输出 <g> 分组，保留 id / data-node-id / data-kind
// 这几个既有属性（外部脚本与测试都按它们定位）。
func writeScene(b *strings.Builder, s *Scene) {
	var clipStack []string
	for _, op := range s.Ops {
		switch op.Kind {
		case OpBeginNode:
			fmt.Fprintf(b, `<g id="%s" data-node-id="%s" data-kind="%s">`+"\n",
				safeID(op.NodeID), esc(op.NodeID), esc(string(op.NodeKind)))
		case OpEndNode:
			b.WriteString("</g>\n")
		case OpPushClip:
			// 节点 ID 在文档内唯一，因此 clip_<id> 也是一份稳定的外部契约。
			id := "clip_" + safeID(op.NodeID)
			fmt.Fprintf(b, `<clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`+"\n",
				id, num(op.Rect.X), num(op.Rect.Y), num(op.Rect.W), num(op.Rect.H))
			fmt.Fprintf(b, `<g clip-path="url(#%s)">`+"\n", id)
			clipStack = append(clipStack, id)
		case OpPopClip:
			if len(clipStack) > 0 {
				clipStack = clipStack[:len(clipStack)-1]
			}
			b.WriteString("</g>\n")
		case OpRect:
			writeRect(b, op)
		case OpLine:
			writeLine(b, op)
		case OpCircle:
			// 用 ellipse 而不是 circle：占位符的圆形轮廓与既有快照一致，
			// 也让"圆形占位符"在 SVG 里一眼可辨。
			fmt.Fprintf(b, `<ellipse cx="%s" cy="%s" rx="%s" ry="%s"%s/>`+"\n",
				num(op.CX), num(op.CY), num(op.R), num(op.R),
				styleAttrs(op.Fill, op.Stroke, op.StrokeWidth, 0, false))
		case OpPolygon:
			writePolygon(b, op)
		case OpText:
			writeText(b, op)
		case OpIcon:
			writeIcon(b, op)
		}
	}
}

func writeRect(b *strings.Builder, op DrawOp) {
	r := op.Rect
	if r.W <= 0 || r.H <= 0 {
		return
	}
	fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s"%s/>`+"\n",
		num(r.X), num(r.Y), num(r.W), num(r.H),
		styleAttrs(op.Fill, op.Stroke, op.StrokeWidth, op.Radius, op.Dashed))
}

func writeLine(b *strings.Builder, op DrawOp) {
	fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s"%s/>`+"\n",
		num(op.X1), num(op.Y1), num(op.X2), num(op.Y2),
		styleAttrs(ColorNone, op.Stroke, op.StrokeWidth, 0, op.Dashed))
}

func writePolygon(b *strings.Builder, op DrawOp) {
	if len(op.Points) < 2 {
		return
	}
	parts := make([]string, 0, len(op.Points))
	for _, p := range op.Points {
		parts = append(parts, num(p.X)+","+num(p.Y))
	}
	tag := "polygon"
	if !op.Closed {
		tag = "polyline"
	}
	fmt.Fprintf(b, `<%s points="%s"%s/>`+"\n", tag, strings.Join(parts, " "),
		styleAttrs(op.Fill, op.Stroke, op.StrokeWidth, 0, false))
}

func writeText(b *strings.Builder, op DrawOp) {
	if op.Text == "" || op.Size <= 0 {
		return
	}
	r := op.Rect
	// SVG 的基线：垂直居中取 y + h/2 + 0.35*size（与 Scene 的行高约定一致）。
	baseline := r.Y + r.H/2 + op.Size*0.35
	anchor, tx := "start", r.X
	switch op.Align {
	case AlignCenter:
		anchor = "middle"
		tx = r.X + r.W/2
	case AlignRight:
		anchor = "end"
		tx = r.X + r.W
	}
	fill := ColorHex(op.Fill)
	if fill == "" {
		fill = colText
	}
	fmt.Fprintf(b, `<text x="%s" y="%s" font-size="%s" font-weight="%d" fill="%s" text-anchor="%s">%s</text>`+"\n",
		num(tx), num(baseline), num(op.Size), op.Weight, fill, anchor, esc(op.Text))
}

func writeIcon(b *strings.Builder, op DrawOp) {
	box := op.Rect
	if frag, ok := IconFragments[op.Icon]; ok {
		scale := math.Min(box.W, box.H) / iconGrid
		if scale <= 0 {
			return
		}
		// 整组缩放后描边会被放大，这里按 1/scale 抵消，视觉上始终约 1.4px。
		stroke := ColorHex(op.Stroke)
		if stroke == "" {
			stroke = colInkStrong
		}
		fmt.Fprintf(b, `<g transform="translate(%s,%s) scale(%s)" fill="none" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round">%s</g>`+"\n",
			num(box.X), num(box.Y), num(scale), stroke, num(1.4/scale), frag)
		return
	}
	// 未知图标名：画方框 + 简短文字，避免"空框看不出是图标名写错了"。
	writeRect(b, DrawOp{Rect: box, Fill: ColorPaper, Stroke: ColorInkStrong, StrokeWidth: 1, Radius: 2})
	label := iconGlyphs(op.Icon)
	if label == "" {
		label = "?"
	}
	writeText(b, DrawOp{Text: label, Size: math.Max(6, math.Min(box.W, box.H)*0.5),
		Weight: 500, Fill: ColorMuted, Align: AlignCenter, Rect: box})
}

// styleAttrs 是 <rect>/<line>/<polygon> 共用的 fill/stroke 属性。
func styleAttrs(fill, stroke ColorToken, strokeW, radius float64, dashed bool) string {
	var b strings.Builder
	if radius > 0 {
		fmt.Fprintf(&b, ` rx="%s"`, num(radius))
	}
	if hex := ColorHex(fill); hex != "" {
		fmt.Fprintf(&b, ` fill="%s"`, hex)
	} else {
		b.WriteString(` fill="none"`)
	}
	if hex := ColorHex(stroke); hex != "" && strokeW > 0 {
		fmt.Fprintf(&b, ` stroke="%s" stroke-width="%s"`, hex, num(strokeW))
		if dashed {
			b.WriteString(` stroke-dasharray="4 3"`)
		}
	}
	return b.String()
}

// ── 批注角标（快照专属：按批注列表顺序编号） ───────────────────────────────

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

// writeBadges 在节点右上角画批注序号角标，再画页面级批注。
//
// 复用 PageSVG 已经构建好的 Scene 取节点矩形，不在这里重建一次排版：
// 两次 BuildPageScene 的结果虽然相同，但会让"排版只有一处"这条约束在
// 调用图里破功，也白白多做一遍遍历。
func writeBadges(b *strings.Builder, scene *Scene, page *document.Page, anns []document.Annotation) {
	seq, pageSeq := annotationSequence(anns, page.ID)
	if len(seq) == 0 && len(pageSeq) == 0 {
		return
	}
	for _, op := range scene.Ops {
		if op.Kind != OpBeginNode {
			continue
		}
		nums := seq[op.NodeID]
		if len(nums) == 0 || op.NodeRect.W <= 0.5 {
			continue
		}
		// 一个部件挂多条批注：一圈一条，从右上角往左错开。
		for i, n := range nums {
			x, y := clampBadge(op.NodeRect.X+op.NodeRect.W-4-float64(i)*(badgeR*2+2), op.NodeRect.Y+4, page.Viewport)
			drawBadge(b, x, y, n)
		}
	}
	// 页面级批注从视口右上角往左排，不与第一个部件的徽标重叠。
	for i, n := range pageSeq {
		x, y := clampBadge(page.Viewport.W-4-float64(i)*(badgeR*2+2), 4, page.Viewport)
		drawBadge(b, x, y, n)
	}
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
	writeRect(b, DrawOp{Rect: r, Fill: ColorBadge, Stroke: ColorPaper, StrokeWidth: 1, Radius: badgeR})
	label := strconv.Itoa(count)
	if count > 9 {
		label = "9+"
	}
	writeText(b, DrawOp{Text: label, Rect: r, Size: 10, Weight: 700, Fill: ColorOnBadge, Align: AlignCenter})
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

// safeID 把节点 ID 变成可放进 id 属性的安全字符集。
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
