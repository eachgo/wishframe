package gui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// canvasPane 是中央画布：一块自绘的 Box，Draw 画线框，OnPointer 做直接操纵。
//
// 交互分工（与 spec §5.2 一致）：
//   - 左键：命中手柄 → 缩放；命中部件 → 选中并开始拖动；
//   - 空格 + 左键 / 中键：平移；
//   - 右键：选中部件并弹出"钉批注"；
//   - 滚轮：以指针为锚点缩放；
//   - 拖拽与缩放过程中只更新本地预览框，松手提交唯一一条事务。
func (a *App) canvasPane() {
	box := ui.Box().
		Style(s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0))).
		Role(ui.RoleRegion).
		Label(a11yCanvas).
		RoleDescription("线框画布：方向键微调选中部件（Shift 十像素），空格或中键平移").
		Focusable()
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		// 记下真实画布尺寸：首帧与"适应窗口"都依赖它。
		a.canvasW, a.canvasH = float64(r.W), float64(r.H)
		st := a.renderState()
		if a.needFit && r.W > 1 && r.H > 1 {
			st.Viewport = FitTransform(st.Page, float64(r.W), float64(r.H), FitPadding)
			a.needFit = false
			a.fitPending = st.Viewport
		}
		DrawCanvas(p, r, st)
	})
	box.OnPointer(a.onCanvasPointer)
	box.OnScroll(a.onCanvasScroll)
	box.OnKey(a.onCanvasKey)
	box.OnPinch(func(pn ui.Pinch) {
		if pn.Scale > 0 && pn.Scale != 1 {
			a.ctl.ZoomAt(float64(pn.X), float64(pn.Y), float64(pn.Scale))
		}
	})
	box.Ref(&a.canvas)

	// Draw 不订阅信号：状态一变就让画布重绘一次。
	ui.Effect(func() {
		a.snap.Get()
		box.Repaint()
	})

	// 首帧只为这次绘制临时算了一个自适应缩放；把它正式写进状态机，
	// 之后的指针坐标换算才与所见一致。帧循环在待办全部清空后自行停止。
	ui.OnFrame(func(ui.Frame) bool {
		if vp := a.fitPending; vp.Zoom > 0 {
			a.fitPending = ViewportTransform{}
			a.ctl.SetViewport(vp)
		}
		if a.needFit && a.canvasW > 1 && a.canvasH > 1 {
			a.needFit = false
			a.ctl.FitToPage(a.canvasW, a.canvasH)
		}
		a.fitTries++
		pending := a.needFit || a.fitPending.Zoom > 0
		if !pending && a.canvasW > 1 {
			return false
		}
		return a.fitTries < 8
	})
}

func (a *App) renderState() RenderState {
	snap := a.snap.Peek()
	if snap == nil {
		return RenderState{}
	}
	return snap.RenderState()
}

// canvasPoint 把元素内的指针坐标换算为画布坐标。
func (a *App) canvasPoint(x, y float64) (float64, float64) {
	snap := a.snap.Peek()
	if snap == nil {
		return 0, 0
	}
	return snap.VP.ScreenToCanvas(x, y)
}

func (a *App) onCanvasPointer(ev ui.PointerEvent) {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		return
	}
	z := snap.VP.Normalized().Zoom
	cx, cy := a.canvasPoint(float64(ev.X), float64(ev.Y))

	switch ev.Kind {
	case ui.PointerPress:
		spaceHeld := ui.Current().KeyDown(ui.KeySpace)
		if ev.Button == 2 || (ev.Button == 0 && spaceHeld) {
			a.panning = true
			a.lastX, a.lastY = float64(ev.X), float64(ev.Y)
			return
		}
		if ev.Button == 1 {
			if node := HitTestNodeWithRects(snap.Page, snap.ComputedRects, cx, cy); node != nil {
				a.openPinDialog(node.ID)
			}
			return
		}
		if ev.Button != 0 {
			return
		}
		// 手柄优先：选中框下的角点/边点比部件本体更容易点中。
		// 选中框画在"实际落点"上，命中判断也用同一个矩形。
		if n := snap.SelectedNode; n != nil {
			shown := snap.RectOf(n)
			if h := HitTestHandle(shown, cx, cy, z); h != HandleNone {
				if err := a.ctl.BeginResizeAt(n.ID, h, cx, cy, shown); err != nil {
					a.notify("开始缩放失败：%s", humanError(err))
				}
				return
			}
		}
		node := HitTestNodeWithRects(snap.Page, snap.ComputedRects, cx, cy)
		if node == nil {
			a.ctl.Select("")
			return
		}
		a.ctl.Select(node.ID)
		if err := a.ctl.BeginDrag(node.ID, cx, cy); err != nil {
			// 自动布局下位置由容器决定：告诉人类该动容器而不是子节点。
			if err == ErrAutoLayout {
				a.notify("该部件由容器的自动布局排布，改容器布局或在检查器里调尺寸")
			} else {
				a.notify("开始拖动失败：%s", humanError(err))
			}
		}

	case ui.PointerMove:
		if a.panning {
			a.ctl.PanBy(float64(ev.X)-a.lastX, float64(ev.Y)-a.lastY)
			a.lastX, a.lastY = float64(ev.X), float64(ev.Y)
			return
		}
		draft, dragging := a.ctl.Dragging()
		if !dragging {
			return
		}
		var err error
		switch draft.Mode {
		case DragMove:
			err = a.ctl.UpdateDrag(cx, cy)
		case DragResize:
			err = a.ctl.UpdateResize(cx, cy)
		}
		if err != nil {
			a.notify("%s", humanError(err))
		}

	case ui.PointerRelease:
		a.panning = false
		draft, dragging := a.ctl.Dragging()
		if !dragging {
			return
		}
		var err error
		switch draft.Mode {
		case DragMove:
			_, err = a.ctl.CommitDrag()
		case DragResize:
			_, err = a.ctl.CommitResize()
		}
		if err != nil && err != ErrNoChange {
			a.notify("%s", humanError(err))
		}

	case ui.PointerCancel:
		a.panning = false
		a.ctl.CancelDrag()
	}
}

// onCanvasScroll 用滚轮以指针为锚点缩放；触控板捏合走 OnPinch。
func (a *App) onCanvasScroll(ev ui.ScrollEvent) bool {
	_, dy := ev.Distance()
	if dy == 0 {
		return false
	}
	factor := math.Pow(1.01, -float64(dy))
	a.ctl.ZoomAt(float64(ev.X), float64(ev.Y), factor)
	return true
}

// selectedNodeOrNil 返回当前选中部件（可能为 nil）。
func (a *App) selectedNodeOrNil() *document.Node {
	snap := a.snap.Peek()
	if snap == nil {
		return nil
	}
	return snap.SelectedNode
}

// 画布键盘微调的步长（像素）。
const (
	nudgeStep      = 1.0
	nudgeStepShift = 10.0
)

// onCanvasKey 处理画布的键盘操作：方向键微调选中部件（Shift 十倍步长）。
//
// 走 UpdateSelectedGeometry → 命令总线，因此每一次微调都是一个可撤销事务。
func (a *App) onCanvasKey(ev ui.KeyEvent) bool {
	var dx, dy float64
	switch ev.Key {
	case ui.KeyLeft:
		dx = -1
	case ui.KeyRight:
		dx = 1
	case ui.KeyUp:
		dy = -1
	case ui.KeyDown:
		dy = 1
	default:
		return false
	}
	step := nudgeStep
	if ev.Mods&ui.Shift != 0 {
		step = nudgeStepShift
	}
	a.nudgeSelected(dx*step, dy*step)
	return true
}

// nudgeSelected 把选中部件按像素偏移移动一格。
func (a *App) nudgeSelected(dx, dy float64) {
	node := a.selectedNodeOrNil()
	if node == nil {
		a.notify("先选中一个部件，再用方向键微调")
		return
	}
	rect := node.Rect
	rect.X += dx
	rect.Y += dy
	if _, err := a.ctl.UpdateSelectedGeometry(rect); err != nil {
		if err == ErrNoChange {
			return
		}
		a.notify("移动失败：%s", humanError(err))
	}
}
