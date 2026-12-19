package gui

import (
	"fmt"
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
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
			var badges []annotationBadge
			drawNode(p, st, st.Page.Root, toScreen, z, &badges)
			for _, b := range badges {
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

func drawNode(p *ui.Painter, st RenderState, n *document.Node, toScreen func(document.Rect) ui.Rect, zoom float32, badges *[]annotationBadge) {
	if n == nil {
		return
	}
	r := toScreen(st.RectOf(n))
	if st.Draft != nil && st.Draft.NodeID == n.ID {
		r = toScreen(st.Draft.Rect)
	}
	if r.W > 0.5 && r.H > 0.5 {
		drawKind(p, n, r, zoom, document.EffectiveText(n))
	}
	// 被当前动态状态隐藏的子节点不绘制：画布必须与状态一致。
	drawChildren := func() {
		for _, c := range document.VisibleChildren(n) {
			drawNode(p, st, c, toScreen, zoom, badges)
		}
	}
	// layout.clip：容器的子节点严格裁在自己的边界内，
	// 这样 w_pct > 100 的出血元素只会在明确允许出血的容器里溢出。
	if n.Layout != nil && n.Layout.Clip && r.W > 0.5 && r.H > 0.5 {
		p.Clip(r, 0, drawChildren)
	} else {
		drawChildren()
	}
	if count := st.OpenAnnotations[n.ID]; count > 0 && r.W > 0.5 {
		*badges = append(*badges, annotationBadge{x: r.X + r.W - 4, y: r.Y + 4, count: count})
	}
}

// drawKind 按语义控件类型绘制线框本体。重点在"一眼认出是什么"，
// 而不是复刻某个具体设计系统的外观。
func drawKind(p *ui.Painter, n *document.Node, r ui.Rect, zoom float32, override string) {
	props := n.Props
	if props == nil {
		props = &document.NodeProps{}
	}
	name := n.Name

	switch n.Kind {
	case document.KindContainer:
		p.Fill(r, wireFillSoft, 0)
		p.Border(r, wireInk, 1, 0)
		// 纯布局容器一旦有了子节点就不再在内部画名字：那 9px 小字会和真正的
		// 内容抢空间（在 800px 页面上尤其明显）。空容器仍留一个淡灰占位名，
		// 方便在画布上认出它；带标题带的控件（card / modal）照常画标题。
		if len(document.VisibleChildren(n)) == 0 {
			drawNameTag(p, name, r, zoom)
		}

	case document.KindSplitPane:
		p.Fill(r, wireFillSoft, 0)
		p.Border(r, wireInk, 1, 0)
		drawSplitPane(p, props, r)

	case document.KindTabs:
		drawTabs(p, props, name, r, zoom)

	case document.KindModal:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInkStrong, 2, 0)
		drawModal(p, props, name, r, zoom, override)

	case document.KindButton:
		fill, ink := wireFill, wireInkStrong
		if props.Disabled {
			fill = wireFillSoft
			ink = wireInk
			p.StrokeDashed(r, ink, 2, 1)
		} else {
			p.Border(r, ink, 1, 2)
		}
		p.Fill(r, fill, 2)
		drawButtonContent(p, props, r, zoom, firstNonEmpty(override, props.Label, name))

	case document.KindInput:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		paintText(p, firstNonEmpty(override, props.Placeholder, props.Text, props.Label), inset(r, 8*zoom, 2),
			12, zoom, s.Regular, wireMuted, false, false)

	case document.KindTextarea:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		paintText(p, firstNonEmpty(override, props.Placeholder, props.Text, props.Label), inset(r, 8*zoom, 5*zoom),
			12, zoom, s.Regular, wireMuted, false, true)
		// 右下角的缩放斜纹，暗示这是可拖拽的文本域。
		grip := float32(wireCheckBox) * zoom / 2
		for i := float32(0); i < 3; i++ {
			strokeSeg(p, r.X+r.W-grip*(i+1), r.Y+r.H-1.5, r.X+r.W-1.5, r.Y+r.H-grip*(i+1), 1, wireInk)
		}

	case document.KindCheckbox:
		box := float32(wireCheckBox) * zoom
		boxRect := ui.Rect{X: r.X, Y: r.Y + (r.H-box)/2, W: box, H: box}
		p.Fill(boxRect, wirePaper, 0)
		p.Border(boxRect, wireInkStrong, 1, 0)
		if props.Checked {
			var chk ui.Path
			chk.MoveTo(boxRect.X+box*0.18, boxRect.Y+box*0.55).
				LineTo(boxRect.X+box*0.42, boxRect.Y+box*0.80).
				LineTo(boxRect.X+box*0.85, boxRect.Y+box*0.20)
			p.StrokePath(&chk, maxf(1.5, 1.8*zoom), wireInkStrong)
		}
		labelRect := ui.Rect{X: r.X + box + 6*zoom, Y: r.Y, W: maxf(0, r.W-box-6*zoom), H: r.H}
		paintText(p, firstNonEmpty(override, props.Label, name), labelRect, 12, zoom, s.Regular, wireText, false, false)

	case document.KindToggle:
		trackH := minf(float32(20)*zoom, r.H)
		trackW := trackH * 1.75
		if trackW > r.W {
			trackW = r.W
		}
		track := ui.Rect{X: r.X, Y: r.Y + (r.H-trackH)/2, W: trackW, H: trackH}
		radius := track.H / 2
		trackFill := wireFill
		if props.Checked {
			trackFill = wireInkStrong
		}
		p.Fill(track, trackFill, radius)
		p.Border(track, wireInkStrong, 1, radius)
		knobD := maxf(1, track.H-4*zoom)
		knobX := track.X + 2*zoom
		if props.Checked {
			knobX = track.X + track.W - knobD - 2*zoom
		}
		knob := ui.Rect{X: knobX, Y: track.Y + 2*zoom, W: knobD, H: knobD}
		p.Fill(knob, wirePaper, knobD/2)
		p.Border(knob, wireInkStrong, 1, knobD/2)
		// 与勾选框一致：标签画在轨道右侧（V-302）。
		if label := firstNonEmpty(override, props.Label, name); label != "" {
			paintText(p, label, ui.Rect{X: track.X + track.W + 8*zoom, Y: r.Y,
				W: maxf(0, r.W-track.W-8*zoom), H: r.H},
				12, zoom, s.Regular, wireText, false, false)
		}

	case document.KindSelect:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		paintText(p, firstNonEmpty(override, props.Label, props.Placeholder), inset(r, 8*zoom, 2),
			12, zoom, s.Regular, wireText, false, false)
		cx := r.X + r.W - 14*zoom
		cy := r.Y + r.H/2
		strokeSeg(p, cx-4*zoom, cy-2*zoom, cx, cy+2*zoom, 1.4, wireInkStrong)
		strokeSeg(p, cx, cy+2*zoom, cx+4*zoom, cy-2*zoom, 1.4, wireInkStrong)

	case document.KindText:
		paintText(p, firstNonEmpty(override, props.Text, props.Label, name), r,
			float32(document.ResolvedFontSize(n.Kind, props)), zoom,
			textWeight(props), wireText, false, true)

	case document.KindToolbar:
		p.Fill(r, wireFill, 0)
		p.Border(r, wireInk, 1, 0)
		drawToolbar(p, props, r, zoom)

	case document.KindStatusbar:
		p.Fill(r, wireFill, 0)
		p.Border(r, wireInk, 1, 0)
		drawStatusbar(p, props, r, zoom)

	case document.KindBreadcrumb:
		drawBreadcrumb(p, props, r, zoom)

	case document.KindList:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		drawList(p, props, r, zoom)

	case document.KindTable:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		drawTable(p, props, r, zoom)

	case document.KindTree:
		p.Fill(r, wirePaper, 0)
		p.Border(r, wireInk, 1, 0)
		drawTree(p, props, r, zoom)

	case document.KindSegmented:
		drawSegmented(p, props, r, zoom, override)

	case document.KindSlider:
		drawSlider(p, props, r, zoom, override)

	case document.KindCard:
		drawCard(p, props, r, zoom, firstNonEmpty(override, props.Label, name))

	case document.KindPlaceholder:
		drawPlaceholder(p, props, r, zoom, firstNonEmpty(override, props.Label, name))
	}
}

// ── 各控件细节 ──────────────────────────────────────────────────────────────

func drawNameTag(p *ui.Painter, name string, r ui.Rect, zoom float32) {
	if name == "" || r.W < 40*zoom {
		return
	}
	tag := ui.Rect{X: r.X + 3*zoom, Y: r.Y + 1*zoom, W: maxf(0, r.W-6*zoom), H: 11 * zoom}
	paintText(p, name, tag, 9, zoom, s.Medium, wireMuted, false, false)
}

func drawSplitPane(p *ui.Painter, props *document.NodeProps, r ui.Rect) {
	ratio := props.Ratio
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.3
	}
	if props.Direction == "vertical" {
		y := r.Y + r.H*float32(ratio)
		p.Line(r.X, y, r.X+r.W, y, 1, wireInkStrong)
		drawDividerGrip(p, r.X+r.W/2, y, true)
		return
	}
	x := r.X + r.W*float32(ratio)
	p.Line(x, r.Y, x, r.Y+r.H, 1, wireInkStrong)
	drawDividerGrip(p, x, r.Y+r.H/2, false)
}

func drawDividerGrip(p *ui.Painter, x, y float32, horizontal bool) {
	grip := ui.Rect{X: x - 8, Y: y - 8, W: 16, H: 16}
	p.Fill(grip, wirePaper, 2)
	p.Border(grip, wireInkStrong, 1, 2)
	for i := float32(-1); i <= 1; i++ {
		if horizontal {
			p.Line(x-3, y+i*2.5, x+3, y+i*2.5, 1, wireInkStrong)
			continue
		}
		p.Line(x+i*2.5, y-3, x+i*2.5, y+3, 1, wireInkStrong)
	}
}

func drawTabs(p *ui.Painter, props *document.NodeProps, name string, r ui.Rect, zoom float32) {
	tabs := props.Items
	if len(tabs) == 0 {
		tabs = []string{firstNonEmpty(props.ActiveTab, "Tab 1"), "Tab 2"}
	}
	barH := minf(float32(wireTabHeight)*zoom, r.H)
	p.Fill(ui.Rect{X: r.X, Y: r.Y + barH, W: r.W, H: maxf(0, r.H-barH)}, wireFillSoft, 0)
	p.Border(r, wireInk, 1, 0)

	active := props.ActiveTab
	if active == "" {
		active = tabs[0]
	}
	x := r.X + 1
	drew := false
	for _, label := range tabs {
		w := textWidth(label, 11, zoom) + 20*zoom
		if x+w > r.X+r.W-1 {
			break
		}
		tabRect := ui.Rect{X: x, Y: r.Y + 1, W: w, H: maxf(0, barH-1)}
		on := label == active
		if on {
			p.Fill(tabRect, wirePaper, 0)
			p.Border(tabRect, wireInk, 1, 0)
			// 抹掉激活标签的下边框，让它与内容区连通。
			p.Line(tabRect.X+1, tabRect.Y+tabRect.H, tabRect.X+tabRect.W-1, tabRect.Y+tabRect.H, 1.5, wirePaper)
		} else {
			p.Fill(tabRect, wireFillSoft, 0)
			p.Line(tabRect.X+tabRect.W, tabRect.Y, tabRect.X+tabRect.W, tabRect.Y+tabRect.H, 1, wireInk)
		}
		paintText(p, label, tabRect, 11, zoom, weightOf(on), wireText, true, false)
		x += w
		drew = true
	}
	if !drew && name != "" {
		paintText(p, name, r, 11, zoom, s.Regular, wireMuted, true, false)
	}
}

func drawModal(p *ui.Painter, props *document.NodeProps, name string, r ui.Rect, zoom float32, override string) {
	barH := minf(float32(wireTitleBar)*zoom, r.H)
	bar := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	p.Fill(bar, wireFill, 0)
	p.Line(r.X, r.Y+barH, r.X+r.W, r.Y+barH, 1, wireInkStrong)
	title := firstNonEmpty(override, props.Label, name, "Dialog")
	titleWeight := s.Semibold
	if props.FontWeight != "" {
		titleWeight = weightOf(document.FontWeightValue(props.FontWeight) >= 600)
	}
	paintText(p, title, ui.Rect{X: bar.X + 10*zoom, Y: bar.Y, W: maxf(0, bar.W-40*zoom), H: barH},
		float32(document.ResolvedFontSize(document.KindModal, props)), zoom, titleWeight, wireText, false, false)
	// 右上角的关闭叉。
	cx := r.X + r.W - 14*zoom
	cy := r.Y + barH/2
	d := minf(4*zoom, barH/3)
	strokeSeg(p, cx-d, cy-d, cx+d, cy+d, 1.4, wireInkStrong)
	strokeSeg(p, cx+d, cy-d, cx-d, cy+d, 1.4, wireInkStrong)
}

func drawToolbar(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Action"}
	}
	x := r.X + 6*zoom
	h := maxf(10, r.H-10*zoom)
	y := r.Y + (r.H-h)/2
	for _, label := range items {
		w := textWidth(label, 11, zoom) + 14*zoom
		if x+w > r.X+r.W-4 {
			break
		}
		btn := ui.Rect{X: x, Y: y, W: w, H: h}
		p.Fill(btn, wirePaper, 2)
		p.Border(btn, wireInk, 1, 2)
		paintText(p, label, btn, 11, zoom, s.Regular, wireText, true, false)
		x += w + 6*zoom
	}
}

func drawStatusbar(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Ready"}
	}
	pad := 8 * zoom
	right := r.X + r.W - pad
	for i := len(items) - 1; i >= 1; i-- {
		w := textWidth(items[i], 10, zoom)
		if right-w < r.X+pad {
			break
		}
		paintText(p, items[i], ui.Rect{X: right - w, Y: r.Y, W: w, H: r.H}, 10, zoom, s.Regular, wireMuted, false, false)
		right -= w + 12*zoom
	}
	paintText(p, items[0], ui.Rect{X: r.X + pad, Y: r.Y, W: maxf(0, right-r.X-pad), H: r.H},
		10, zoom, s.Regular, wireText, false, false)
}

func drawBreadcrumb(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Home", "Section"}
	}
	x := r.X
	for i, item := range items {
		if i > 0 {
			paintText(p, "›", ui.Rect{X: x, Y: r.Y, W: 14 * zoom, H: r.H}, 11, zoom, s.Regular, wireMuted, true, false)
			x += 14 * zoom
		}
		// 每级前后各留 4px：0 padding 会把中文标签贴边硬切（V-301）。
		w := textWidth(item, 12, zoom) + 8*zoom
		if x+w > r.X+r.W {
			w = maxf(0, r.X+r.W-x)
		}
		if w <= 4*zoom {
			return
		}
		c := wireMuted
		if i == len(items)-1 {
			c = wireText
		}
		paintText(p, item, ui.Rect{X: x + 4*zoom, Y: r.Y, W: maxf(0, w-8*zoom), H: r.H},
			12, zoom, weightOf(i == len(items)-1), c, false, false)
		x += w + 4*zoom
	}
}

func drawList(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Item 1", "Item 2", "Item 3"}
	}
	rowH := maxf(10, float32(wireRowHeight)*zoom)
	y := r.Y
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		row := ui.Rect{X: r.X, Y: y, W: r.W, H: rowH}
		if i%2 == 1 {
			p.Fill(row, wireFillSoft, 0)
		}
		if i > 0 {
			p.Line(r.X, y, r.X+r.W, y, 1, wireFill)
		}
		paintText(p, item, ui.Rect{X: row.X + 8*zoom, Y: row.Y, W: maxf(0, row.W-16*zoom), H: row.H},
			11, zoom, s.Regular, wireText, false, false)
		y += rowH
	}
}

func drawTable(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	cols := props.Columns
	if len(cols) == 0 {
		cols = []string{"Column A", "Column B", "Column C"}
	}
	headerH := minf(float32(wireHeaderH)*zoom, r.H)
	header := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: headerH}
	p.Fill(header, wireFill, 0)
	p.Line(r.X, r.Y+headerH, r.X+r.W, r.Y+headerH, 1, wireInkStrong)

	// 列宽按 column_widths 权重分配（与快照、体检共用 document 的实现）。
	widths := document.TableColumnWidths(float64(r.W), len(cols), props.ColumnWidths)
	colX := func(i int) float32 {
		x := float64(r.X)
		for j := 0; j < i && j < len(widths); j++ {
			x += widths[j]
		}
		return float32(x)
	}
	for i, name := range cols {
		x := colX(i)
		colW := float32(widths[i])
		cell := ui.Rect{X: x, Y: header.Y, W: colW, H: headerH}
		paintText(p, name, inset(cell, 6*zoom, 0), 11, zoom, s.Semibold, wireText, false, false)
		if i > 0 {
			p.Line(x, header.Y, x, r.Y+r.H, 1, wireFill)
		}
		// 表头分隔线用更实的灰，让表头和数据区一眼分开。
		p.Line(x, header.Y, x, header.Y+headerH, 1, wireFillFirm)
	}

	// 数据行：props.Items 的每一项占一行。用 "|" 分隔单元格（"v2.4.1|已发布"），
	// 没有 "|" 时整行只画在第一列，保持旧的单列写法兼容。
	// 斑马纹（奇数行淡底）+ 选中行高亮，让表格在灰度线框里也有行序感。
	rowH := maxf(10, float32(wireRowHeight)*zoom)
	selected := document.TableSelectedRow(props, len(props.Items))
	y := r.Y + headerH
	for row, item := range props.Items {
		if y+rowH > r.Y+r.H {
			break
		}
		band := ui.Rect{X: r.X, Y: y, W: r.W, H: rowH}
		switch {
		case row == selected:
			p.Fill(band, wireRowSelected, 0)
		case row%2 == 1:
			p.Fill(band, wireFillSoft, 0)
		}
		p.Line(r.X, y, r.X+r.W, y, 1, wireFill)
		cells := document.TableRowCells(item, len(cols))
		for i, text := range cells {
			if i >= len(cols) {
				break
			}
			cell := ui.Rect{X: colX(i), Y: y, W: float32(widths[i]), H: rowH}
			weight := s.Regular
			if row == selected {
				weight = s.Semibold
			}
			paintText(p, text, inset(cell, 6*zoom, 0), 11, zoom, weight, wireText, false, false)
		}
		y += rowH
	}
	// 没有数据时只画网格线，保持"空表"的读法。
	for y+rowH <= r.Y+r.H {
		p.Line(r.X, y, r.X+r.W, y, 1, wireFill)
		y += rowH
	}
}

func drawTree(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Root", "Child", "Leaf"}
	}
	rowH := maxf(10, float32(wireRowHeight)*zoom)
	y := r.Y + 2*zoom
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		depth := i % 3 // 用 0/1/2 三档缩进展示层级与缩进导线
		indent := float32(depth) * 14 * zoom
		railX := r.X + 8*zoom + indent - 7*zoom
		if depth > 0 {
			p.Line(railX, y, railX, y+rowH, 1, wireFillFirm)
		}
		chevX := r.X + 8*zoom + indent
		chevY := y + rowH/2
		if depth < 2 {
			// 展开箭头是斜线：必须走 Path，p.Line 只画轴对齐线段。
			strokeSeg(p, chevX, chevY-2.5*zoom, chevX+4*zoom, chevY, 1.2, wireInkStrong)
			strokeSeg(p, chevX+4*zoom, chevY, chevX, chevY+2.5*zoom, 1.2, wireInkStrong)
		}
		paintText(p, item, ui.Rect{X: chevX + 10*zoom, Y: y, W: maxf(0, r.X+r.W-(chevX+10*zoom)-6*zoom), H: rowH},
			11, zoom, s.Regular, wireText, false, false)
		y += rowH
	}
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
func paintText(p *ui.Painter, text string, r ui.Rect, size, zoom float32, weight s.Weight, c s.Color, center, wrap bool) {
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
		if center {
			x = r.X + maxf(0, (r.W-layout.Width)/2)
		}
		y := r.Y + maxf(0, (r.H-layout.Height)/2)
		p.Text(layout, x, y, c)
	})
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

// ── M4 控件：按钮图文、分段、滑杆、卡片、异形占位符 ─────────────────────────

// drawButtonContent 按 props.Arrange 摆放图标与文案。
//
// 线框阶段不追求具体图形：图标统一画成带对角线的圆角方块（一眼是"图形占位"），
// 具体图标名留在 props.Icon 里，进入视觉阶段后替换即可。
// textWeight 是正文的字重：normal/缺省=Regular，medium=Medium(500)，bold=Bold(700)。
//
// 早先只看"是否 >= 600"，于是 medium 被压成 Regular——与 svg.go 的 500 不一致。
func textWeight(props *document.NodeProps) s.Weight {
	switch w := document.ResolvedFontWeight(props); {
	case w >= 700:
		return s.Bold
	case w >= 500:
		return s.Medium
	}
	return s.Regular
}

// buttonTextSize / buttonTextWeight 是按钮文案的字号与字重（可被 props 覆盖）。
func buttonTextSize(props *document.NodeProps) float32 {
	return float32(document.ResolvedFontSize(document.KindButton, props))
}

func buttonTextWeight(props *document.NodeProps) s.Weight {
	if props != nil && props.FontWeight != "" {
		return weightOf(document.FontWeightValue(props.FontWeight) >= 600)
	}
	return s.Medium
}

func drawButtonContent(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32, label string) {
	arrange := props.Arrange
	if arrange == "" {
		arrange = document.ArrangeTextOnly
	}
	pad := 6 * zoom
	inner := inset(r, pad, 3*zoom)
	iconSize := minf(minf(inner.H, inner.W), 16*zoom)
	if iconSize < 4 {
		iconSize = minf(inner.H, inner.W)
	}

	switch arrange {
	case document.ArrangeIconOnly:
		box := ui.Rect{
			X: inner.X + (inner.W-iconSize)/2, Y: inner.Y + (inner.H-iconSize)/2,
			W: iconSize, H: iconSize,
		}
		drawIconBox(p, box, zoom)
	case document.ArrangeIconLeft:
		box := ui.Rect{X: inner.X, Y: inner.Y + (inner.H-iconSize)/2, W: iconSize, H: iconSize}
		drawIconBox(p, box, zoom)
		text := ui.Rect{X: box.X + iconSize + 4*zoom, Y: inner.Y,
			W: maxf(0, inner.W-iconSize-4*zoom), H: inner.H}
		paintText(p, label, text, buttonTextSize(props), zoom, buttonTextWeight(props), wireText, false, false)
	case document.ArrangeIconTop:
		stack := iconSize + 3*zoom + 14*zoom
		top := inner.Y + (inner.H-stack)/2
		box := ui.Rect{X: inner.X + (inner.W-iconSize)/2, Y: top, W: iconSize, H: iconSize}
		drawIconBox(p, box, zoom)
		text := ui.Rect{X: inner.X, Y: box.Y + iconSize + 3*zoom, W: inner.W, H: 14 * zoom}
		paintText(p, label, text, maxf(9, buttonTextSize(props)-1), zoom, buttonTextWeight(props), wireText, true, false)
	default:
		paintText(p, label, inset(r, 6*zoom, 2), buttonTextSize(props), zoom, buttonTextWeight(props), wireText, true, false)
	}
}

// drawIconBox 画一个通用的图标占位：圆角方块 + 一条对角线。
func drawIconBox(p *ui.Painter, box ui.Rect, zoom float32) {
	if box.W < 3 || box.H < 3 {
		return
	}
	p.Fill(box, wirePaper, 2*zoom)
	p.Border(box, wireInkStrong, 1, 2*zoom)
	strokeSeg(p, box.X+box.W*0.22, box.Y+box.H*0.78,
		box.X+box.W*0.78, box.Y+box.H*0.22, 1.2, wireInkStrong)
}

// drawSegmented 画分段控件（档位条 / 模式切换）。
func drawSegmented(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"One", "Two"}
	}
	active := document.ActiveIndexOr(props, len(items), 0)
	radius := minf(6*zoom, minf(r.W, r.H)/2)
	p.Fill(r, wireFillSoft, radius)
	p.Border(r, wireInk, 1, radius)

	vertical := props.Direction == "vertical"
	n := float32(len(items))
	for i, item := range items {
		var seg ui.Rect
		if vertical {
			h := r.H / n
			seg = ui.Rect{X: r.X, Y: r.Y + h*float32(i), W: r.W, H: h}
		} else {
			w := r.W / n
			seg = ui.Rect{X: r.X + w*float32(i), Y: r.Y, W: w, H: r.H}
		}
		if i == active {
			p.Fill(seg, wirePaper, radius)
			p.Border(seg, wireInkStrong, 1, radius)
		} else if i > 0 {
			// 非激活段之间用一条细线分隔。
			if vertical {
				p.Line(seg.X+2, seg.Y, seg.X+seg.W-2, seg.Y, 1, wireFill)
			} else {
				p.Line(seg.X, seg.Y+2, seg.X, seg.Y+seg.H-2, 1, wireFill)
			}
		}
		text := item
		if i == active && override != "" {
			text = override
		}
		paintText(p, text, inset(seg, 4*zoom, 0), 11, zoom,
			weightOf(i == active), wireText, true, false)
	}
}

// drawSlider 画滑杆：轨道 + 已填部分 + 圆钮，可选标签与数值。
func drawSlider(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32, override string) {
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
	vertical := props.Direction == "vertical"
	labelH := float32(0)
	if label != "" && 11*zoom >= wireMinTextPx {
		labelH = 14 * zoom
		paintText(p, label, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: labelH},
			11, zoom, s.Regular, wireMuted, false, false)
	}

	if vertical {
		track := ui.Rect{
			X: r.X + (r.W-minf(6*zoom, r.W))/2,
			Y: r.Y + labelH + 4*zoom,
			W: minf(6*zoom, r.W),
			H: maxf(0, r.H-labelH-8*zoom),
		}
		radius := track.W / 2
		p.Fill(track, wireFill, radius)
		p.Border(track, wireInk, 1, radius)
		filled := ui.Rect{X: track.X, Y: track.Y + track.H*(1-float32(t)), W: track.W,
			H: track.H * float32(t)}
		p.Fill(filled, wireInkStrong, radius)
		knobD := minf(maxf(track.W+8*zoom, 12*zoom), maxf(r.W, 12*zoom))
		knobY := track.Y + track.H*(1-float32(t)) - knobD/2
		knob := ui.Rect{X: r.X + (r.W-knobD)/2, Y: knobY, W: knobD, H: knobD}
		p.Fill(knob, wirePaper, knobD/2)
		p.Border(knob, wireInkStrong, 1, knobD/2)
		return
	}

	track := ui.Rect{
		X: r.X + 2*zoom,
		Y: r.Y + labelH + (r.H-labelH)/2 - minf(3*zoom, 3),
		W: maxf(0, r.W-4*zoom),
		H: minf(6*zoom, maxf(2, r.H-labelH)),
	}
	radius := track.H / 2
	p.Fill(track, wireFill, radius)
	p.Border(track, wireInk, 1, radius)
	p.Fill(ui.Rect{X: track.X, Y: track.Y, W: track.W * float32(t), H: track.H},
		wireInkStrong, radius)
	knobD := minf(maxf(track.H+8*zoom, 12*zoom), maxf(r.H-labelH, 12*zoom))
	knob := ui.Rect{
		X: track.X + track.W*float32(t) - knobD/2,
		Y: track.Y + track.H/2 - knobD/2,
		W: knobD, H: knobD,
	}
	p.Fill(knob, wirePaper, knobD/2)
	p.Border(knob, wireInkStrong, 1, knobD/2)
}

// drawCard 画卡片：纸面 + 明确的边界 + 可选标题条。
func drawCard(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32, title string) {
	radius := minf(6*zoom, minf(r.W, r.H)/2)
	p.Fill(r, wirePaper, radius)
	p.Border(r, wireInkStrong, 1, radius)
	if title == "" {
		return
	}
	barH := minf(26*zoom, r.H*0.3)
	if barH < 8 {
		return
	}
	bar := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	p.Fill(bar, wireFillSoft, radius)
	p.Line(r.X+1, r.Y+barH, r.X+r.W-1, r.Y+barH, 1, wireInk)
	// 标题字号可调（props.font_size），未指定时 12px；粗度默认 SemiBold。
	titleWeight := s.Semibold
	if props.FontWeight != "" {
		titleWeight = weightOf(document.FontWeightValue(props.FontWeight) >= 600)
	}
	paintText(p, title, ui.Rect{X: bar.X + 8*zoom, Y: bar.Y, W: maxf(0, bar.W-16*zoom), H: barH},
		float32(document.ResolvedFontSize(document.KindCard, props)), zoom, titleWeight, wireText, false, false)
}

// drawPlaceholder 按 props.Shape 画四种占位轮廓。
func drawPlaceholder(p *ui.Painter, props *document.NodeProps, r ui.Rect, zoom float32, label string) {
	shape := props.Shape
	if shape == "" {
		shape = document.ShapeRect
	}
	chipH := minf(18*zoom, r.H)
	chip := ui.Rect{X: r.X + 4, Y: r.Y + r.H - chipH - 2, W: maxf(0, r.W-8), H: chipH}

	switch shape {
	case document.ShapeCircle:
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		radius := minf(r.W, r.H) / 2
		var ring ui.Path
		ring.Circle(cx, cy, radius)
		p.FillPath(&ring, wireFillSoft)
		p.StrokePath(&ring, 1, wireInk)
		// 十字定位线：经典"图片占位"记号。
		inner := radius * 0.72
		p.Line(cx-inner, cy, cx+inner, cy, 1, wireInk)
		p.Line(cx, cy-inner, cx, cy+inner, 1, wireInk)

	case document.ShapeCapsule:
		radius := minf(r.W, r.H) / 2
		p.Fill(r, wireFillSoft, radius)
		p.StrokeDashed(r, wireInk, radius, 1)
		strokeSeg(p, r.X+radius, r.Y+r.H/2, r.X+r.W-radius, r.Y+r.H/2, 1, wireInk)

	case document.ShapeIrregular:
		p.FillPath(irregularPath(r), wireFillSoft)
		p.StrokePath(irregularPath(r), 1, wireInk)

	default:
		p.Fill(r, wireFillSoft, 0)
		p.StrokeDashed(r, wireInk, 0, 1)
		strokeSeg(p, r.X, r.Y, r.X+r.W, r.Y+r.H, 1, wireInk)
		strokeSeg(p, r.X+r.W, r.Y, r.X, r.Y+r.H, 1, wireInk)
	}

	p.Fill(chip, wirePaper, 0)
	// 占位名跟随 font_size / font_weight（默认 12px、SemiBold 档），与 svg.go 对齐。
	paintText(p, label, chip,
		float32(document.ResolvedFontSize(document.KindPlaceholder, props)), zoom,
		weightOf(document.ResolvedFontWeight(props) >= 600), wireText, true, false)
	if props.Ref != "" {
		refH := minf(16*zoom, r.H)
		refChip := ui.Rect{X: r.X + 4, Y: r.Y + 2, W: maxf(0, r.W-8), H: refH}
		p.Fill(refChip, wirePaper, 0)
		paintText(p, "ref: "+props.Ref, refChip, 10, zoom, s.Regular, wireMuted, false, false)
	}
}

// irregularPath 生成一条闭合的波浪轮廓，用来表达"异形图/自绘图形"。
func irregularPath(r ui.Rect) *ui.Path {
	const steps = 24
	amp := minf(r.W, r.H) * 0.06
	path := &ui.Path{}
	for i := 0; i < steps; i++ {
		angle := 2 * math.Pi * float64(i) / steps
		// 先取椭圆上的点，再按正弦波纹把它往外推一点。
		ex := float64(r.W/2) * math.Cos(angle)
		ey := float64(r.H/2) * math.Sin(angle)
		wobble := 1 + 0.18*math.Sin(angle*3)
		x := r.X + r.W/2 + float32(ex*wobble+float64(amp)*math.Cos(angle*5)*0.5)
		y := r.Y + r.H/2 + float32(ey*wobble+float64(amp)*math.Sin(angle*5)*0.5)
		if i == 0 {
			path.MoveTo(x, y)
			continue
		}
		path.LineTo(x, y)
	}
	return path.Close()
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
