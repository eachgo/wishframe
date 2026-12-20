package gui

import (
	"fmt"
	"math"
	"strconv"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/render"
)

// 线框配色。刻意只用灰阶层级 + 主题强调色：容器越深灰底越实，
// 文字始终取主题前景色保证对比度，不引入圆角、阴影、渐变等精细装饰。
var (
	wirePaper     = s.LightDark(s.RGB(255, 255, 255), s.RGB(27, 27, 29))
	wireBackdrop  = s.LightDark(s.RGB(0xe3, 0xe3, 0xe8), s.RGB(0x0d, 0x0d, 0x0f))
	wireFillSoft  = s.Palette.Text.Alpha(0.045)
	wireFill      = s.Palette.Text.Alpha(0.08)
	wireFillFirm  = s.Palette.Text.Alpha(0.14)
	wireInk       = s.Palette.Text.Alpha(0.55)
	wireInkStrong = s.Palette.Text.Alpha(0.85)
	wireText      = s.Palette.Text
	wireMuted     = s.Palette.TextMuted
	wireGuide     = s.Palette.Accent
	wireSelected  = s.Palette.Accent
	wireHighlight = s.Palette.Warning
	wireBadge     = s.Palette.Accent
	// 表格选中行：强调色的极淡底（浅色/深色都跟着主题走）。
	wireRowSelected = s.Palette.Accent.Alpha(0.14)
)

// 线框绘制常量（画布坐标，绘制时乘以缩放）。
const (
	wireTitleBar   = 28.0 // modal 标题栏高度
	wireTabHeight  = 26.0 // tabs 标签栏高度
	wireRowHeight  = 24.0 // 列表/表格/树的行高
	wireHeaderH    = 26.0 // 表格表头高度
	wireCheckBox   = 14.0 // 勾选框边长
	wireMinTextPx  = 4.5  // 缩得太小时干脆不画文字，避免糊成一团
	wireGridMinPx  = 4.0  // 网格线间距小于此屏幕像素时不再绘制
	wireBadgeSize  = 8.0  // 批注徽章半径（屏幕像素）
	wireHandleHalf = HandleSize / 2
)

// RenderState 是画布绘制所需的全部只读输入快照。
// App 每次重绘前从 Controller 取出，DrawCanvas 不会回头读状态机。
type RenderState struct {
	Page       *document.Page
	Viewport   ViewportTransform
	SelectedID string
	Draft      *DragDraft
	Guides     []Guide
	GridOn     bool
	GridSize   float64
	// GridExtend 为真时网格铺满整个画布（页面外更淡），默认行为。
	GridExtend bool
	// RulersOn 打开顶部/左侧标尺；指针位置用于在标尺上画位置指示线。
	RulersOn        bool
	PointerCanvasX  float64
	PointerCanvasY  float64
	PointerInCanvas bool
	// Highlighted 是需要在画布上打上变更高亮的部件 ID（M2 智能体变更）。
	Highlighted []string
	// OpenAnnotations 统计每个部件的未解决批注数，用于角标。
	OpenAnnotations map[string]int
	// PageAnnotations 是钉在页面坐标上的未解决批注数。
	PageAnnotations int
	// ComputedRects 是自动布局（row / column / grid）算出的实际矩形。
	// 缺失的节点回退到自身声明的 Rect。
	ComputedRects map[string]document.Rect
}

// RectOf 返回节点在画布上的实际矩形：优先使用自动布局的计算结果，
// 没有计算结果（自由布局）时回退到声明的 Rect。
func (st RenderState) RectOf(n *document.Node) document.Rect {
	if n == nil {
		return document.Rect{}
	}
	if r, ok := st.ComputedRects[n.ID]; ok {
		return r
	}
	return n.Rect
}

// DrawCanvas 把整页线框画进 box（屏幕 DIP）。
//
// 绘制顺序与命中检测严格一致：页面底板 → 网格 → 节点（深度优先、兄弟按声明
// 顺序，后者压在上面）→ 吸附参考线 → 变更高亮 → 选中框与 8 向手柄 → 批注角标。
func DrawCanvas(p *ui.Painter, box ui.Rect, st RenderState) {
	if p == nil || box.W <= 0 || box.H <= 0 {
		return
	}
	vp := st.Viewport.Normalized()
	z := float32(vp.Zoom)
	// 画布内容以元素自身左上角为原点，再叠加平移量。
	ox, oy := box.X, box.Y
	panX, panY := float32(vp.PanX), float32(vp.PanY)

	toScreen := func(r document.Rect) ui.Rect {
		return ui.Rect{
			X: ox + float32(r.X)*z + panX,
			Y: oy + float32(r.Y)*z + panY,
			W: float32(r.W) * z,
			H: float32(r.H) * z,
		}
	}

	p.Fill(box, wireBackdrop, 0)
	p.Clip(box, 0, func() {
		if st.Page == nil {
			// 没有页面时不要留一块纯白：给一句说明（N-204）。
			paintText(p, "当前没有页面", ui.Rect{X: box.X, Y: box.Y + box.H/2 - 14, W: box.W, H: 20},
				13, 1, s.Medium, wireMuted, true, false)
			paintText(p, "用「新建」创建一份 main_window 文档，或打开已有的原型文件。",
				ui.Rect{X: box.X, Y: box.Y + box.H/2 + 8, W: box.W, H: 18},
				12, 1, s.Regular, wireMuted, true, false)
			return
		}
		pageRect := toScreen(document.Rect{
			X: 0, Y: 0, W: st.Page.Viewport.W, H: st.Page.Viewport.H,
		})
		p.Fill(pageRect, wirePaper, 0)
		drawPageHeader(p, st, box, pageRect)
		if st.GridOn && st.GridSize > 0 {
			drawGrid(p, box, pageRect, float32(st.GridSize)*z, st.GridExtend)
		}
		p.Border(pageRect, wireInk, 1, 0)

		if st.Page.Root != nil {
			// 21 种控件的排版在 internal/render/scene.go：画布与 SVG 快照
			// 消费同一份 Scene，几何与文字不会再各画一套。
			scene := render.BuildPageScene(st.Page, render.BuildOptions{Rects: canvasRects(st)})
			paintScene(p, scene, toScreen, z)
			for _, b := range nodeBadges(st, scene, toScreen) {
				drawBadge(p, b)
			}
		}

		drawGuides(p, st.Guides, vp, ox, oy)
		drawHighlights(p, st, toScreen)

		if st.PageAnnotations > 0 {
			drawBadge(p, annotationBadge{
				x:     pageRect.X + pageRect.W - 4,
				y:     pageRect.Y + 4,
				count: st.PageAnnotations,
			})
		}

		if st.SelectedID != "" {
			if n, ok := st.Page.FindNode(st.SelectedID); ok {
				r := toScreen(st.RectOf(n))
				if st.Draft != nil && st.Draft.NodeID == n.ID {
					r = toScreen(st.Draft.Rect)
				}
				// 页面根就是这张纸：给它画框可以，但八个手柄既拖不动也没意义。
				drawSelection(p, r, st.Page.Root == nil || n.ID != st.Page.Root.ID)
			}
		}

		// 标尺最后画：它盖在内容之上，位置指示线才不会被部件挡住。
		drawRulers(p, box, st)
	})
}

// drawPageHeader 在页面纸张的左上角上方画当前页名称与尺寸（N-301）。
//
// 它跟着页面走、放在纸张上方的留白里：不压画布内容，放大后也贴着页面左缘，
// 一眼就知道在编辑哪一页。页面被拖到视口顶边、上方没有留白时就不画。
func drawPageHeader(p *ui.Painter, st RenderState, box, page ui.Rect) {
	if st.Page == nil {
		return
	}
	label := fmt.Sprintf("%s · %s × %s",
		st.Page.Name, shortSize(st.Page.Viewport.W), shortSize(st.Page.Viewport.H))
	chip := ui.Rect{X: page.X, Y: page.Y - 24, W: minf(300, box.W-20), H: 20}
	// 标尺打开时顶边被 20px 的标尺带占住：页眉要么让开、要么不画（不叠在刻度上）。
	top := box.Y + 2
	if st.RulersOn {
		top = box.Y + rulerSize + 2
	}
	if chip.Y < top || chip.X < box.X || chip.X+chip.W > box.X+box.W {
		return
	}
	p.Fill(chip, wirePaper, 4)
	p.Border(chip, wireInk, 1, 4)
	paintText(p, label, ui.Rect{X: chip.X + 8, Y: chip.Y, W: chip.W - 16, H: chip.H},
		11, 1, s.Medium, wireText, false, false)
}

// shortSize 把 1280 这样的尺寸写成整数，去掉无意义的小数位。
func shortSize(v float64) string {
	if v == math.Trunc(v) {
		return strconv.Itoa(int(v))
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

// drawGrid 画可选网格。
//
// 两种密度：页面内是常规网格（alpha 0.07），页面外的粘贴板区更淡（0.04）。
// 都以**页面原点 (0,0)** 为基准，因此页面内外同一条线的位置完全对得上——
// 这是"负坐标区也有空间参照"的关键。extend 为假时只画页面内部（旧行为）。
//
// 间距换算到屏幕后太密就整体跳过（wireGridMinPx），避免糊成一片纯灰。
func drawGrid(p *ui.Painter, box, page ui.Rect, step float32, extend bool) {
	if step < wireGridMinPx {
		return
	}
	inside := s.Palette.Text.Alpha(0.07)
	outside := s.Palette.Text.Alpha(0.04)
	// 从页面原点起、按屏幕步长向两侧铺：x = page.X + k*step。
	firstX := page.X - float32(math.Ceil(float64((page.X-box.X)/step)))*step
	firstY := page.Y - float32(math.Ceil(float64((page.Y-box.Y)/step)))*step

	for x := firstX; x < box.X+box.W; x += step {
		if x < box.X || x > box.X+box.W {
			continue
		}
		if extend {
			// 整列：页面段用常规色，页面上下两段用淡色。
			p.Line(x, box.Y, x, box.Y+box.H, 1, outside)
		}
		if x > page.X+0.5 && x < page.X+page.W-0.5 {
			p.Line(x, page.Y, x, page.Y+page.H, 1, inside)
		}
	}
	for y := firstY; y < box.Y+box.H; y += step {
		if y < box.Y || y > box.Y+box.H {
			continue
		}
		if extend {
			p.Line(box.X, y, box.X+box.W, y, 1, outside)
		}
		if y > page.Y+0.5 && y < page.Y+page.H-0.5 {
			p.Line(page.X, y, page.X+page.W, y, 1, inside)
		}
	}
}

// annotationBadge 是一个待绘制的批注角标。
type annotationBadge struct {
	x     float32
	y     float32
	count int
}

func drawBadge(p *ui.Painter, b annotationBadge) {
	r := ui.Rect{X: b.x - wireBadgeSize, Y: b.y - wireBadgeSize, W: wireBadgeSize * 2, H: wireBadgeSize * 2}
	p.Fill(r, wireBadge, wireBadgeSize)
	p.Border(r, wirePaper, 1, wireBadgeSize)
	label := strconv.Itoa(b.count)
	if b.count > 9 {
		label = "9+"
	}
	paintText(p, label, r, 10, 1, s.Bold, s.Palette.AccentText, true, false)
}

// canvasRects 把渲染状态的布局结果整理成 Scene 需要的矩形表。
//
// Scene 只认"节点 → 画布绝对坐标"，交互态（拖拽/缩放的草稿）是 GUI 的事：
// 这里用草稿矩形覆盖对应节点，Scene 不需要知道用户正拖着什么。
func canvasRects(st RenderState) map[string]document.Rect {
	if st.Page == nil || st.Page.Root == nil {
		return nil
	}
	out := make(map[string]document.Rect, 32)
	// 逐个节点取 st.RectOf：有布局结果用结果，没有就退回声明的 Rect。
	// 这样即使调用方没提供 ComputedRects（例如测试里的静态 RenderState），
	// 画布仍然按"声明的位置"画，而不是让 Scene 重新求解一次。
	document.WalkNodes(st.Page.Root, func(n *document.Node) bool {
		out[n.ID] = st.RectOf(n)
		return true
	})
	if st.Draft != nil && st.Draft.NodeID != "" {
		out[st.Draft.NodeID] = st.Draft.Rect
	}
	return out
}

// sceneColor 把 Scene 的语义色令牌映射到当前主题的线框色。
//
// 这是"深浅主题切换完全不变"的关键：Scene 只给语义（纸面/墨色/强调），
// 具体色值仍由 mygo 的主题决定，因此跟随系统外观的行为不受影响。
func sceneColor(t render.ColorToken) s.Color {
	switch t {
	case render.ColorPaper:
		return wirePaper
	case render.ColorBackdrop:
		return wireBackdrop
	case render.ColorFillSoft:
		return wireFillSoft
	case render.ColorFill:
		return wireFill
	case render.ColorFillFirm:
		return wireFillFirm
	case render.ColorInk:
		return wireInk
	case render.ColorInkStrong:
		return wireInkStrong
	case render.ColorText:
		return wireText
	case render.ColorMuted:
		return wireMuted
	case render.ColorAccent:
		return wireSelected
	case render.ColorBadge:
		return wireBadge
	case render.ColorRowStripe:
		return wireFillSoft
	case render.ColorRowSelected:
		return wireRowSelected
	case render.ColorWarn:
		return wireHighlight
	case render.ColorOnBadge:
		return s.Palette.AccentText
	}
	return s.Color{}
}

// sceneWeight 把数值字重映射到 mygo 的字重档位。
func sceneWeight(w int) s.Weight {
	switch {
	case w >= 700:
		return s.Bold
	case w >= 600:
		return s.Semibold
	case w >= 500:
		return s.Medium
	}
	return s.Regular
}

// paintScene 消费 Scene IR：所有几何在画布坐标里，这里只做缩放与平移换算。
//
// 21 种控件的排版在 internal/render/scene.go，画布与 SVG 快照共用，因此
// 这个函数只关心"怎么把图元画到 mygo 的 Painter 上"。
func paintScene(p *ui.Painter, scene *render.Scene, toScreen func(document.Rect) ui.Rect, zoom float32) {
	if scene == nil {
		return
	}
	paintOps(p, scene.Ops, toScreen, zoom)
}

func paintOps(p *ui.Painter, ops []render.DrawOp, toScreen func(document.Rect) ui.Rect, zoom float32) {
	// 点坐标也要走同一套换算：Scene 用画布坐标，后端才加缩放与平移。
	point := func(x, y float64) (float32, float32) {
		r := toScreen(document.Rect{X: x, Y: y})
		return r.X, r.Y
	}
	for i := 0; i < len(ops); i++ {
		op := ops[i]
		switch op.Kind {
		case render.OpBeginNode, render.OpEndNode:
			continue // 分组语义只有 SVG 需要
		case render.OpPushClip:
			// mygo 的 Clip 是作用域式的（回调），因此把配对区间递归下去。
			if j := matchingPop(ops, i); j > i {
				inner := ops[i+1 : j]
				p.Clip(toScreen(op.Rect), 0, func() { paintOps(p, inner, toScreen, zoom) })
				i = j
			}
		case render.OpRect:
			paintSceneRect(p, op, toScreen, zoom)
		case render.OpLine:
			x1, y1 := point(op.X1, op.Y1)
			x2, y2 := point(op.X2, op.Y2)
			p.Line(x1, y1, x2, y2, maxf(0.5, float32(op.StrokeWidth)*zoom), sceneColor(op.Stroke))
		case render.OpCircle:
			cx, cy := point(op.CX, op.CY)
			d := float32(op.R*2) * zoom
			cr := ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}
			if op.Fill != render.ColorNone {
				p.Fill(cr, sceneColor(op.Fill), d/2)
			}
			if op.Stroke != render.ColorNone && op.StrokeWidth > 0 {
				p.Border(cr, sceneColor(op.Stroke), maxf(0.5, float32(op.StrokeWidth)*zoom), d/2)
			}
		case render.OpPolygon:
			paintScenePolygon(p, op, point, zoom)
		case render.OpText:
			if px := float32(op.Size) * zoom; px >= wireMinTextPx {
				paintTextAligned(p, op.Text, toScreen(op.Rect), float32(op.Size), zoom,
					sceneWeight(op.Weight), sceneColor(op.Fill), sceneAlign(op.Align), false)
			}
		case render.OpIcon:
			paintSceneIcon(p, op, toScreen, zoom)
		}
	}
}

// matchingPop 返回与 ops[open] 配对的 OpPopClip 下标（没有则返回 open）。
func matchingPop(ops []render.DrawOp, open int) int {
	depth := 0
	for i := open; i < len(ops); i++ {
		switch ops[i].Kind {
		case render.OpPushClip:
			depth++
		case render.OpPopClip:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return open
}

func paintSceneRect(p *ui.Painter, op render.DrawOp, toScreen func(document.Rect) ui.Rect, zoom float32) {
	r := toScreen(op.Rect)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	radius := float32(op.Radius) * zoom
	if op.Fill != render.ColorNone {
		p.Fill(r, sceneColor(op.Fill), radius)
	}
	if op.Stroke != render.ColorNone && op.StrokeWidth > 0 {
		w := maxf(0.5, float32(op.StrokeWidth)*zoom)
		if op.Dashed {
			p.StrokeDashed(r, sceneColor(op.Stroke), radius, w)
			return
		}
		p.Border(r, sceneColor(op.Stroke), w, radius)
	}
}

func paintScenePolygon(p *ui.Painter, op render.DrawOp, point func(float64, float64) (float32, float32), zoom float32) {
	if len(op.Points) < 2 {
		return
	}
	var path ui.Path
	x, y := point(op.Points[0].X, op.Points[0].Y)
	path.MoveTo(x, y)
	for _, pt := range op.Points[1:] {
		px, py := point(pt.X, pt.Y)
		path.LineTo(px, py)
	}
	if op.Closed {
		path.Close()
	}
	if op.Fill != render.ColorNone && op.Closed {
		p.FillPath(&path, sceneColor(op.Fill))
	}
	if op.Stroke != render.ColorNone && op.StrokeWidth > 0 {
		p.StrokePath(&path, maxf(0.5, float32(op.StrokeWidth)*zoom), sceneColor(op.Stroke))
	}
}

// paintSceneIcon 画按钮图标。
//
// SVG 快照用 render.IconFragments 的矢量片段；这里把同一段片段包成完整
// <svg> 交给 mygo 解析并缓存，因此两个后端的图标形状完全一致。
// 片段无法解析时退回"图标框 + 斜线"的旧样式，不会画成空白。
func paintSceneIcon(p *ui.Painter, op render.DrawOp, toScreen func(document.Rect) ui.Rect, zoom float32) {
	box := toScreen(op.Rect)
	if box.W < 3 || box.H < 3 {
		return
	}
	if icon := sceneIcon(op.Icon); icon != nil {
		p.Icon(icon, box, sceneColor(op.Stroke))
		return
	}
	// 未知图标名：方框 + 斜线（与 SVG 的"前几个字符"意图一致：一眼看出不对）。
	p.Fill(box, wirePaper, 2)
	p.Border(box, wireInkStrong, 1, 2)
	lineStroke(p, box.X+box.W*0.22, box.Y+box.H*0.78, box.X+box.W*0.78, box.Y+box.H*0.22, 1.2, wireInkStrong)
}

// lineStroke 是只画一条斜线的便捷包装（内部走 Path，避免退化成 1px 边线）。
func lineStroke(p *ui.Painter, x0, y0, x1, y1, width float32, c s.Color) {
	strokeSeg(p, x0, y0, x1, y1, width, c)
}

// sceneIcon 解析并缓存图标片段（16×16 网格）。
func sceneIcon(name string) *ui.SVG {
	if name == "" {
		return nil
	}
	iconMu.Lock()
	defer iconMu.Unlock()
	if svg, ok := sceneIcons[name]; ok {
		return svg
	}
	frag, ok := render.IconFragments[name]
	if !ok {
		sceneIcons[name] = nil
		return nil
	}
	raw := `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" ` +
		`fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round">` +
		frag + `</svg>`
	svg := parseIconSafe(raw)
	sceneIcons[name] = svg
	return svg
}

// parseIconSafe 解析图标 SVG；解析失败返回 nil（不 panic，画布照常工作）。
func parseIconSafe(raw string) (svg *ui.SVG) {
	defer func() {
		if recover() != nil {
			svg = nil
		}
	}()
	return ui.MustParseSVG([]byte(raw))
}

// sceneIcons 是按图标名缓存的解析结果（含"确实没有这个图标"的 nil 记录）。
var (
	iconMu     sync.Mutex
	sceneIcons = map[string]*ui.SVG{}
)

// nodeBadges 按"每个部件的未解决批注数"生成画布角标（GUI 的计数规则，
// 与快照的 1-based 编号不同：画布上关心的是"这里有几条待看"）。
func nodeBadges(st RenderState, scene *render.Scene, toScreen func(document.Rect) ui.Rect) []annotationBadge {
	if len(st.OpenAnnotations) == 0 || scene == nil {
		return nil
	}
	var out []annotationBadge
	for _, op := range scene.Ops {
		if op.Kind != render.OpBeginNode {
			continue
		}
		count := st.OpenAnnotations[op.NodeID]
		if count <= 0 || op.NodeRect.W <= 0.5 {
			continue
		}
		r := toScreen(op.NodeRect)
		out = append(out, annotationBadge{x: r.X + r.W - 4, y: r.Y + 4, count: count})
	}
	return out
}

// ── 选中、手柄、参考线、高亮 ────────────────────────────────────────────────

func drawSelection(p *ui.Painter, r ui.Rect, handles bool) {
	p.Border(r, wireSelected, 1.5, 0)
	if !handles {
		return
	}
	half := float32(wireHandleHalf)
	for _, h := range AllHandles {
		cx, cy := screenHandleAnchor(r, h)
		sq := ui.Rect{X: cx - half, Y: cy - half, W: half * 2, H: half * 2}
		p.Fill(sq, wirePaper, 1)
		p.Border(sq, wireSelected, 1.5, 1)
	}
}

func screenHandleAnchor(r ui.Rect, h Handle) (float32, float32) {
	switch h {
	case HandleNW:
		return r.X, r.Y
	case HandleN:
		return r.X + r.W/2, r.Y
	case HandleNE:
		return r.X + r.W, r.Y
	case HandleE:
		return r.X + r.W, r.Y + r.H/2
	case HandleSE:
		return r.X + r.W, r.Y + r.H
	case HandleS:
		return r.X + r.W/2, r.Y + r.H
	case HandleSW:
		return r.X, r.Y + r.H
	case HandleW:
		return r.X, r.Y + r.H/2
	}
	return r.X + r.W/2, r.Y + r.H/2
}

func drawGuides(p *ui.Painter, guides []Guide, vp ViewportTransform, ox, oy float32) {
	z := float32(vp.Normalized().Zoom)
	px, py := ox+float32(vp.PanX), oy+float32(vp.PanY)
	for _, g := range guides {
		switch g.Orientation {
		case GuideVertical:
			x := float32(g.Position)*z + px
			y0 := float32(g.Start)*z + py
			y1 := float32(g.End)*z + py
			p.Line(x, y0, x, y1, 1, wireGuide)
			p.Line(x-3, y0, x+3, y0, 1, wireGuide)
			p.Line(x-3, y1, x+3, y1, 1, wireGuide)
		case GuideHorizontal:
			y := float32(g.Position)*z + py
			x0 := float32(g.Start)*z + px
			x1 := float32(g.End)*z + px
			p.Line(x0, y, x1, y, 1, wireGuide)
			p.Line(x0, y-3, x0, y+3, 1, wireGuide)
			p.Line(x1, y-3, x1, y+3, 1, wireGuide)
		}
	}
}

// drawHighlights 为智能体刚改动过的部件画一圈高亮轮廓与左上角叉标，
// 人类据此一眼看出"哪里被改了"。
func drawHighlights(p *ui.Painter, st RenderState, toScreen func(document.Rect) ui.Rect) {
	if len(st.Highlighted) == 0 || st.Page == nil {
		return
	}
	for _, id := range st.Highlighted {
		n, ok := st.Page.FindNode(id)
		if !ok {
			continue
		}
		// 高亮框必须贴在"实际落点"上，否则自动布局/百分比定位的部件会被框错位置。
		r := toScreen(st.RectOf(n))
		p.Border(r, wireHighlight, 2, 2)
		tag := ui.Rect{X: r.X, Y: r.Y, W: 8, H: 8}
		p.Fill(tag, wireHighlight, 0)
		strokeSeg(p, r.X+1, r.Y+1, r.X+7, r.Y+7, 1.5, wirePaper)
		strokeSeg(p, r.X+7, r.Y+1, r.X+1, r.Y+7, 1.5, wirePaper)
	}
}

// strokeSeg 画一条任意方向的线段。
//
// p.Line 只会填充轴对齐的矩形，斜线必须走 Path：直接对斜线调用 p.Line
// 会退化成一个 1px 的边线，看起来"什么都没画"。
func strokeSeg(p *ui.Painter, x0, y0, x1, y1, width float32, c s.Color) {
	var path ui.Path
	path.MoveTo(x0, y0).LineTo(x1, y1)
	p.StrokePath(&path, width, c)
}

// ── 文字工具 ────────────────────────────────────────────────────────────────

// paintText 在 r 内绘制一段文字。size 是画布字号，乘以 zoom 得到屏幕字号；
// 缩得太小时干脆不画，避免糊成一团。文字始终被裁剪在 r 之内。
// textAlign 是画布上的水平对齐（与 render.TextAlign 一一对应）。
type textAlign int

const (
	textLeft textAlign = iota
	textCenter
	textRight
)

// paintText 在矩形里画一行文字，按 align 水平对齐、垂直居中。
//
// alignCenter 是给"只有居中/左对齐"的旧调用点留的便捷写法（true 等于居中）。
func paintText(p *ui.Painter, text string, r ui.Rect, size, zoom float32, weight s.Weight, c s.Color, alignCenter, wrap bool) {
	align := textLeft
	if alignCenter {
		align = textCenter
	}
	paintTextAligned(p, text, r, size, zoom, weight, c, align, wrap)
}

// paintTextAligned 是带三档对齐的版本（Scene 的文字原语走这里）。
func paintTextAligned(p *ui.Painter, text string, r ui.Rect, size, zoom float32, weight s.Weight, c s.Color, align textAlign, wrap bool) {
	if text == "" || r.W < 2 || r.H < 2 {
		return
	}
	px := size * zoom
	if px < wireMinTextPx {
		return
	}
	width := float32(0)
	if wrap {
		width = r.W
	}
	p.Clip(r, 0, func() {
		layout := p.ShapeText(text, s.Of(s.FontSize(px), s.FontWeight(weight)), width)
		x := r.X
		switch align {
		case textCenter:
			x = r.X + maxf(0, (r.W-layout.Width)/2)
		case textRight:
			x = r.X + maxf(0, r.W-layout.Width)
		}
		y := r.Y + maxf(0, (r.H-layout.Height)/2)
		p.Text(layout, x, y, c)
	})
}

// sceneAlign 把 Scene 的对齐枚举映射到画布的对齐。
func sceneAlign(a render.TextAlign) textAlign {
	switch a {
	case render.AlignCenter:
		return textCenter
	case render.AlignRight:
		return textRight
	}
	return textLeft
}

// textWidth 估算文字排版宽度。
//
// 必须按 rune 分类：中文/全角字符的宽度约等于字号本身，拉丁字母约 0.55 倍。
// 早先统一按 0.57 倍估算，导致中文标签被硬切成半截（V-301）。
func textWidth(text string, size, zoom float32) float32 {
	var ems float32
	for _, r := range text {
		ems += runeEmWidth(r)
	}
	return ems * size * zoom
}

// runeEmWidth 是单个字符相对字号的宽度（em）。
func runeEmWidth(r rune) float32 {
	switch {
	case r == ' ':
		return 0.28
	case r == '\t':
		return 1.12
	case r < 0x1100: // ASCII、拉丁扩展、希腊、西里尔 → 半角
		return 0.55
	case r < 0x2e80: // 谚文字母/Jamo、组合符号等 → 介于两者之间
		return 0.75
	default: // CJK 统一表意文字、假名、全角标点 → 全角
		return 1.0
	}
}

func weightOf(bold bool) s.Weight {
	if bold {
		return s.Semibold
	}
	return s.Regular
}

func inset(r ui.Rect, dx, dy float32) ui.Rect {
	return ui.Rect{X: r.X + dx, Y: r.Y + dy, W: maxf(0, r.W-dx*2), H: maxf(0, r.H-dy*2)}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// ── 标尺 ────────────────────────────────────────────────────────────────────

// rulerSize 是标尺条的厚度（屏幕 DIP）：顶部与左侧各一条，左上角是交汇角块。
const rulerSize float32 = 20

// 标尺刻度文字的字号：刻度是画布上的"标定物"，不是 UI 文案，因此比
// 字号阶梯的微观档（10.5）再小一点，保证 20px 宽带里也放得下。
const (
	rulerLabelSize    = 10.0
	rulerLabelSizeMin = 9.0
)

// rulerStep 按缩放挑一个"干净"的主刻度步长（画布 px）。
//
// 目标是让主刻度的屏幕间距稳定在 50–120px：放得太密数字会打架，太疏又量不准。
// 步长只从 {10,20,50,100,200,500,1000,2000,5000} 里取，读数是整数。
func rulerStep(zoom float64) float64 {
	if zoom <= 0 {
		zoom = 1
	}
	for _, step := range []float64{10, 20, 50, 100, 200, 500, 1000, 2000, 5000} {
		if step*zoom >= 50 {
			return step
		}
	}
	return 5000
}

// rulerTick 是一个刻度：画布坐标、是否主刻度、标签。
type rulerTick struct {
	Canvas float64
	Major  bool
	Label  string
}

// rulerTicks 生成一个方向上的刻度（从负到正，覆盖 [from, to] 画布坐标区间）。
//
// 主刻度按 step；次刻度按 step/5（屏幕间距不足 8px 时省略）。刻度以页面原点
// 0 为基准，因此负数一侧的读数是 -200、-100 这样连续的值。
func rulerTicks(from, to, zoom, step float64) []rulerTick {
	if zoom <= 0 || step <= 0 || to < from {
		return nil
	}
	minor := step / 5
	minorOK := minor*zoom >= 8
	var out []rulerTick
	start := math.Floor(from/step) * step
	for v := start; v <= to+0.001; v += step {
		for k := 1; k < 5 && minorOK; k++ {
			m := v + float64(k)*minor
			if m < from || m > to {
				continue
			}
			out = append(out, rulerTick{Canvas: m})
		}
		if v < from-0.001 || v > to+0.001 {
			continue
		}
		out = append(out, rulerTick{Canvas: v, Major: true, Label: formatRuler(v)})
	}
	return out
}

// formatRuler 把刻度值写成标签（整数不带小数，负数保留符号）。
func formatRuler(v float64) string {
	if v == math.Trunc(v) {
		return strconv.Itoa(int(v))
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

// drawRulers 在画布顶边与左边画标尺（最顶层，盖住内容）。
//
// 刻度与页面原点对齐：页面左/上边界之外的读数是负数，这样"部件跑到页面外
// 多远"是能直接量出来的，而不是只能靠网格猜。原点与页面右/下边界用强调色，
// 其余用次要色。
func drawRulers(p *ui.Painter, box ui.Rect, st RenderState) {
	if !st.RulersOn || st.Page == nil || box.W <= rulerSize || box.H <= rulerSize {
		return
	}
	vp := st.Viewport.Normalized()
	z := vp.Zoom
	px, py := box.X+float32(vp.PanX), box.Y+float32(vp.PanY) // 画布 (0,0) 的屏幕位置
	step := rulerStep(z)

	band := wirePaper
	edge := wireInk
	tickInk := s.Palette.TextMuted
	tickStrong := s.Palette.Text
	accent := s.Palette.Accent

	// 背景：两条带 + 左上角角块，最后补一条分隔线把标尺和画布分开。
	top := ui.Rect{X: box.X, Y: box.Y, W: box.W, H: rulerSize}
	left := ui.Rect{X: box.X, Y: box.Y, W: rulerSize, H: box.H}
	p.Fill(top, band, 0)
	p.Fill(left, band, 0)
	p.Fill(ui.Rect{X: box.X, Y: box.Y, W: rulerSize, H: rulerSize}, band, 0)
	p.Line(box.X, box.Y+rulerSize, box.X+box.W, box.Y+rulerSize, 1, edge)
	p.Line(box.X+rulerSize, box.Y, box.X+rulerSize, box.Y+box.H, 1, edge)

	// 顶部刻度：屏幕 x 在 [box.X+rulerSize, box.X+box.W] 内。
	fromX := float64(box.X+rulerSize-px) / z
	toX := float64(box.X+box.W-px) / z
	for _, tk := range rulerTicks(fromX, toX, z, step) {
		x := px + float32(tk.Canvas)*float32(z)
		if x < box.X+rulerSize {
			continue
		}
		ink, h := tickInk, float32(4)
		if tk.Major {
			ink, h = tickStrong, float32(7)
		}
		if isRulerAnchor(tk.Canvas, st.Page.Viewport.W) {
			ink, h = accent, float32(8)
		}
		p.Line(x, box.Y+rulerSize-h, x, box.Y+rulerSize, 1, ink)
		if tk.Major && x+18 < box.X+box.W {
			paintText(p, tk.Label, ui.Rect{X: x + 2, Y: box.Y + 2, W: 44, H: rulerSize - 7},
				float32(rulerLabelSize), 1, s.Regular, tickInk, false, false)
		}
	}

	// 左侧刻度：屏幕 y 在 [box.Y+rulerSize, box.Y+box.H] 内。
	fromY := float64(box.Y+rulerSize-py) / z
	toY := float64(box.Y+box.H-py) / z
	for _, tk := range rulerTicks(fromY, toY, z, step) {
		y := py + float32(tk.Canvas)*float32(z)
		if y < box.Y+rulerSize {
			continue
		}
		ink, w := tickInk, float32(4)
		if tk.Major {
			ink, w = tickStrong, float32(7)
		}
		if isRulerAnchor(tk.Canvas, st.Page.Viewport.H) {
			ink, w = accent, float32(8)
		}
		p.Line(box.X+rulerSize-w, y, box.X+rulerSize, y, 1, ink)
		if tk.Major && y+40 < box.Y+box.H {
			// 竖排刻度：数字旋转 -90°（从下往上读），否则 20px 宽带放不下 "-200"。
			layout := p.ShapeText(tk.Label, s.Of(s.FontSize(float32(rulerLabelSizeMin))), 0)
			cx, cy := box.X+rulerSize/2, y+rulerSize/2
			p.Transform(ui.Rotation(-90).Around(cx, cy), func() {
				p.Text(layout, cx-layout.Width/2, cy-layout.Height/2, tickInk)
			})
		}
	}

	// 指针位置指示线：横竖各一条，只画在标尺带里，不压画布内容。
	if st.PointerInCanvas {
		ix := px + float32(st.PointerCanvasX)*float32(z)
		iy := py + float32(st.PointerCanvasY)*float32(z)
		if ix >= box.X+rulerSize && ix <= box.X+box.W {
			p.Line(ix, box.Y, ix, box.Y+rulerSize, 1, accent)
		}
		if iy >= box.Y+rulerSize && iy <= box.Y+box.H {
			p.Line(box.X, iy, box.X+rulerSize, iy, 1, accent)
		}
	}
}

// isRulerAnchor 报告这个刻度是不是"关键参照"：页面原点 0，或页面右/下边界。
func isRulerAnchor(canvas, size float64) bool {
	if math.Abs(canvas) < 0.001 {
		return true
	}
	return size > 0 && math.Abs(canvas-size) < 0.001
}
