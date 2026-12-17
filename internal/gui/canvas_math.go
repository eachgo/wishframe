// Package gui 实现愿型（Wishframe）人类交互平面的核心。
//
// 本包分三层，逐层独立可测：
//   - canvas_math.go / snap.go：纯几何与吸附，不依赖 GUI 框架，无头 CI 可全量单测；
//   - state.go：Controller，把每一次人类操作封装成 command.Transaction 提交给
//     统一命令总线（人类 Ctrl+Z 因此可以撤回智能体的修改）；
//   - wireframe.go / app.go：mygo 线框渲染与三栏工作区（M1 Phase 2+）。
package gui

import (
	"math"

	"github.com/eachgo/wishframe/internal/document"
)

// 画布几何常量。最小尺寸用于缩放夹紧，避免部件被拖成不可点击的碎片。
const (
	// MinNodeWidth 与 MinNodeHeight 是缩放时允许的最小部件尺寸。
	MinNodeWidth  = 24.0
	MinNodeHeight = 20.0

	// HandleSize 是缩放手柄在屏幕上的边长（DIP），除以缩放比后换算为画布坐标。
	HandleSize = 8.0

	// MinZoom 与 MaxZoom 限制缩放范围。
	MinZoom = 0.1
	MaxZoom = 8.0
)

// ViewportTransform 是画布坐标系与屏幕坐标系之间的变换：
//
//	screen = canvas*Zoom + Pan
//
// Pan 以屏幕像素（DIP）为单位，因此平移手感不随缩放变化。
type ViewportTransform struct {
	Zoom float64 `json:"zoom"`
	PanX float64 `json:"pan_x"`
	PanY float64 `json:"pan_y"`
}

// IdentityTransform 返回 1:1 的初始视图变换。
func IdentityTransform() ViewportTransform {
	return ViewportTransform{Zoom: 1}
}

// Normalized 返回缩放被夹紧到 [MinZoom, MaxZoom] 的副本。
// 零值（Zoom == 0）视为 1，便于直接使用零值 ViewportTransform。
func (v ViewportTransform) Normalized() ViewportTransform {
	switch {
	case v.Zoom <= 0:
		v.Zoom = 1
	case v.Zoom < MinZoom:
		v.Zoom = MinZoom
	case v.Zoom > MaxZoom:
		v.Zoom = MaxZoom
	}
	return v
}

// ScreenToCanvas 把屏幕坐标（DIP）换算为画布坐标。
func (v ViewportTransform) ScreenToCanvas(x, y float64) (float64, float64) {
	n := v.Normalized()
	return (x - n.PanX) / n.Zoom, (y - n.PanY) / n.Zoom
}

// CanvasToScreen 把画布坐标换算为屏幕坐标（DIP）。
func (v ViewportTransform) CanvasToScreen(x, y float64) (float64, float64) {
	n := v.Normalized()
	return x*n.Zoom + n.PanX, y*n.Zoom + n.PanY
}

// ScreenToCanvasRect 把屏幕矩形换算为画布矩形。
func (v ViewportTransform) ScreenToCanvasRect(r document.Rect) document.Rect {
	x, y := v.ScreenToCanvas(r.X, r.Y)
	n := v.Normalized()
	return document.Rect{X: x, Y: y, W: r.W / n.Zoom, H: r.H / n.Zoom}
}

// CanvasToScreenRect 把画布矩形换算为屏幕矩形。
func (v ViewportTransform) CanvasToScreenRect(r document.Rect) document.Rect {
	x, y := v.CanvasToScreen(r.X, r.Y)
	n := v.Normalized()
	return document.Rect{X: x, Y: y, W: r.W * n.Zoom, H: r.H * n.Zoom}
}

// PanBy 按屏幕像素平移视图。
func (v *ViewportTransform) PanBy(dx, dy float64) {
	if v == nil {
		return
	}
	v.PanX += dx
	v.PanY += dy
}

// ZoomAt 以屏幕上的一点为锚点缩放：缩放前后该点下方的画布内容保持不动。
func (v *ViewportTransform) ZoomAt(screenX, screenY, factor float64) {
	if v == nil || factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return
	}
	cx, cy := v.ScreenToCanvas(screenX, screenY)
	next := v.Normalized()
	next.Zoom *= factor
	next = next.Normalized()
	next.PanX = screenX - cx*next.Zoom
	next.PanY = screenY - cy*next.Zoom
	*v = next
}

// SetZoom 以屏幕上的 anchor 为锚点把缩放设为 zoom。
func (v *ViewportTransform) SetZoom(zoom, screenX, screenY float64) {
	if v == nil || zoom <= 0 {
		return
	}
	v.ZoomAt(screenX, screenY, zoom/v.Normalized().Zoom)
}

// Reset 把视图恢复为 1:1 且无平移，画面左上角对齐画布原点。
func (v *ViewportTransform) Reset() {
	if v == nil {
		return
	}
	*v = IdentityTransform()
}

// FitTransform 计算"把整页放进 boxW×boxH 的视口"的视图变换：
// 等比缩放（最多 100%，避免小页面被放大到失去比例感）、居中并留出 pad 边距。
// 页面尺寸非法时返回 1:1。
func FitTransform(page *document.Page, boxW, boxH, pad float64) ViewportTransform {
	if page == nil || page.Viewport.W <= 0 || page.Viewport.H <= 0 || boxW <= 0 || boxH <= 0 {
		return IdentityTransform()
	}
	availW := boxW - pad*2
	availH := boxH - pad*2
	if availW <= 0 || availH <= 0 {
		availW, availH = boxW, boxH
	}
	zoom := RawFitZoom(page, boxW, boxH, pad)
	if zoom > 1 {
		zoom = 1
	}
	zoom = ViewportTransform{Zoom: zoom}.Normalized().Zoom
	return ViewportTransform{
		Zoom: zoom,
		PanX: (boxW - page.Viewport.W*zoom) / 2,
		PanY: (boxH - page.Viewport.H*zoom) / 2,
	}
}

// RawFitZoom 返回把整页放进 box 所需的原始缩放（未夹紧、也不封顶）。
// FitTransform 用它算 v、FitToPage 用它判断是否触到了 MinZoom 下限。
func RawFitZoom(page *document.Page, boxW, boxH, pad float64) float64 {
	if page == nil || page.Viewport.W <= 0 || page.Viewport.H <= 0 || boxW <= 0 || boxH <= 0 {
		return 1
	}
	availW := boxW - pad*2
	availH := boxH - pad*2
	if availW <= 0 || availH <= 0 {
		availW, availH = boxW, boxH
	}
	return math.Min(availW/page.Viewport.W, availH/page.Viewport.H)
}

// rectContains 报告画布坐标点是否落在矩形内（左闭右开，与命中堆叠一致）。
func rectContains(r document.Rect, x, y float64) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// rectEqual 以极小容差比较两个矩形，用于判断草稿是否真的发生了改动。
func rectEqual(a, b document.Rect) bool {
	const eps = 1e-9
	return math.Abs(a.X-b.X) < eps && math.Abs(a.Y-b.Y) < eps &&
		math.Abs(a.W-b.W) < eps && math.Abs(a.H-b.H) < eps
}

// HitTestNode 在页面上按画布坐标做命中检测，返回最上层的节点。
//
// 规则与绘制顺序一致：深度优先遍历，同一父节点下后绘制的子节点优先；
// 点在父容器内但没有任何子节点命中时回退到该容器，因此"点空白处选中区域"
// 符合直觉。被当前动态状态隐藏的子节点不参与命中；点在页面根之外返回 nil。
func HitTestNode(page *document.Page, x, y float64) *document.Node {
	return HitTestNodeWithRects(page, nil, x, y)
}

// HitTestNodeWithRects 与 HitTestNode 相同，但使用自动布局算出的矩形：
// rects 缺失的节点回退到自身声明的 Rect。画布与命中检测因此永远看同一套坐标。
func HitTestNodeWithRects(page *document.Page, rects map[string]document.Rect, x, y float64) *document.Node {
	if page == nil || page.Root == nil {
		return nil
	}
	return hitTestNode(page.Root, rects, x, y)
}

func hitTestNode(n *document.Node, rects map[string]document.Rect, x, y float64) *document.Node {
	if n == nil {
		return nil
	}
	r := n.Rect
	if computed, ok := rects[n.ID]; ok {
		r = computed
	}
	if !rectContains(r, x, y) {
		return nil
	}
	// 逆序：后绘制的子节点压在上面，优先命中。
	children := document.VisibleChildren(n)
	for i := len(children) - 1; i >= 0; i-- {
		if hit := hitTestNode(children[i], rects, x, y); hit != nil {
			return hit
		}
	}
	return n
}

// Handle 是 8 向缩放句柄的枚举。HandleNone 表示没有命中任何手柄（可平移或框选）。
type Handle int

const (
	HandleNone Handle = iota
	HandleNW
	HandleN
	HandleNE
	HandleE
	HandleSE
	HandleS
	HandleSW
	HandleW
)

// AllHandles 按角点优先的顺序列出 8 个手柄，供命中检测与绘制复用。
var AllHandles = []Handle{
	HandleNW, HandleNE, HandleSE, HandleSW,
	HandleN, HandleE, HandleS, HandleW,
}

// String 返回手柄的方位缩写。
func (h Handle) String() string {
	switch h {
	case HandleNW:
		return "nw"
	case HandleN:
		return "n"
	case HandleNE:
		return "ne"
	case HandleE:
		return "e"
	case HandleSE:
		return "se"
	case HandleS:
		return "s"
	case HandleSW:
		return "sw"
	case HandleW:
		return "w"
	}
	return "none"
}

// IsCorner 报告手柄是否为四角之一。
func (h Handle) IsCorner() bool {
	switch h {
	case HandleNW, HandleNE, HandleSE, HandleSW:
		return true
	}
	return false
}

// MovesLeft / MovesRight / MovesTop / MovesBottom 报告该手柄拖动的是哪条边。
func (h Handle) MovesLeft() bool   { return h == HandleNW || h == HandleW || h == HandleSW }
func (h Handle) MovesRight() bool  { return h == HandleNE || h == HandleE || h == HandleSE }
func (h Handle) MovesTop() bool    { return h == HandleNW || h == HandleN || h == HandleNE }
func (h Handle) MovesBottom() bool { return h == HandleSW || h == HandleS || h == HandleSE }

// HandleAnchor 返回手柄中心所在的画布坐标。
func HandleAnchor(rect document.Rect, h Handle) (x, y float64) {
	switch h {
	case HandleNW:
		return rect.X, rect.Y
	case HandleN:
		return rect.X + rect.W/2, rect.Y
	case HandleNE:
		return rect.X + rect.W, rect.Y
	case HandleE:
		return rect.X + rect.W, rect.Y + rect.H/2
	case HandleSE:
		return rect.X + rect.W, rect.Y + rect.H
	case HandleS:
		return rect.X + rect.W/2, rect.Y + rect.H
	case HandleSW:
		return rect.X, rect.Y + rect.H
	case HandleW:
		return rect.X, rect.Y + rect.H/2
	}
	return rect.X + rect.W/2, rect.Y + rect.H/2
}

// HandleRect 返回手柄在画布坐标系中的正方形区域。手柄的屏幕尺寸固定为
// HandleSize DIP，因此缩小时手柄在画布坐标里变大，永远点得到。
func HandleRect(rect document.Rect, h Handle, zoom float64) document.Rect {
	if h == HandleNone {
		return document.Rect{}
	}
	z := ViewportTransform{Zoom: zoom}.Normalized().Zoom
	half := HandleSize / z / 2
	cx, cy := HandleAnchor(rect, h)
	return document.Rect{X: cx - half, Y: cy - half, W: half * 2, H: half * 2}
}

// HitTestHandle 判断画布坐标点命中了 rect 的哪个缩放手柄。
// 四角优先于四边，避免小部件的角点被边手柄抢占。
func HitTestHandle(rect document.Rect, x, y, zoom float64) Handle {
	for _, h := range AllHandles {
		if rectContains(HandleRect(rect, h, zoom), x, y) {
			return h
		}
	}
	return HandleNone
}

// ApplyResize 按手柄与拖拽位移计算缩放后的矩形，并把宽高夹紧到
// MinNodeWidth × MinNodeHeight：被夹紧时对侧的边保持不动。
func ApplyResize(orig document.Rect, h Handle, dx, dy float64) document.Rect {
	if h == HandleNone {
		return orig
	}
	out := orig
	if h.MovesLeft() {
		out.X = orig.X + dx
		out.W = orig.W - dx
	}
	if h.MovesRight() {
		out.W = orig.W + dx
	}
	if h.MovesTop() {
		out.Y = orig.Y + dy
		out.H = orig.H - dy
	}
	if h.MovesBottom() {
		out.H = orig.H + dy
	}
	if out.W < MinNodeWidth {
		if h.MovesLeft() {
			// 左边缘被拖过了最小宽度：右边缘钉住，宽度夹紧。
			out.X = orig.X + orig.W - MinNodeWidth
		}
		out.W = MinNodeWidth
	}
	if out.H < MinNodeHeight {
		if h.MovesTop() {
			out.Y = orig.Y + orig.H - MinNodeHeight
		}
		out.H = MinNodeHeight
	}
	return out
}
