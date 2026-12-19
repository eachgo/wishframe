package gui

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// ── 标尺步进与刻度（纯函数） ───────────────────────────────────────────────

// TestRulerStepKeepsScreenSpacing 步长让主刻度的屏幕间距落在 50–120px。
func TestRulerStepKeepsScreenSpacing(t *testing.T) {
	for _, zoom := range []float64{0.1, 0.25, 0.4, 0.5, 0.75, 1, 1.5, 2, 3, 4, 8} {
		step := rulerStep(zoom)
		px := step * zoom
		if px < 50 || px > 120 {
			t.Fatalf("zoom %g → step %g (%g px), want 50–120px on screen", zoom, step, px)
		}
		// 只从干净步长里取。
		switch step {
		case 10, 20, 50, 100, 200, 500, 1000, 2000, 5000:
		default:
			t.Fatalf("zoom %g → step %g, want a clean step", zoom, step)
		}
	}
	// 极端缩放也不返回 0（否则会死循环）。
	if got := rulerStep(0); got <= 0 {
		t.Fatalf("rulerStep(0) = %g", got)
	}
	if got := rulerStep(-1); got <= 0 {
		t.Fatalf("rulerStep(-1) = %g", got)
	}
}

// TestRulerTicksCoverNegatives 刻度以页面原点为基准，负数一侧连续。
func TestRulerTicksCoverNegatives(t *testing.T) {
	// 缩放 1、步长 100：从 -250 到 250 应含 -200/-100/0/100/200。
	ticks := rulerTicks(-250, 250, 1, 100)
	var majors []float64
	for _, tk := range ticks {
		if tk.Major {
			majors = append(majors, tk.Canvas)
		}
	}
	want := []float64{-200, -100, 0, 100, 200}
	if len(majors) != len(want) {
		t.Fatalf("majors = %v, want %v", majors, want)
	}
	for i := range want {
		if majors[i] != want[i] {
			t.Fatalf("majors = %v, want %v", majors, want)
		}
	}
	// 负刻度带负号标签。
	for _, tk := range ticks {
		if tk.Major && tk.Canvas == -200 && tk.Label != "-200" {
			t.Fatalf("label for -200 = %q", tk.Label)
		}
		if tk.Major && tk.Canvas == 0 && tk.Label != "0" {
			t.Fatalf("label for 0 = %q", tk.Label)
		}
	}
	// 次刻度（step/5）存在且都在区间内。
	minor := 0
	for _, tk := range ticks {
		if !tk.Major {
			minor++
			if tk.Canvas < -250 || tk.Canvas > 250 {
				t.Fatalf("minor tick outside the range: %g", tk.Canvas)
			}
		}
	}
	if minor == 0 {
		t.Fatal("no minor ticks at zoom 1")
	}
}

// TestRulerTicksDropMinorsWhenDense 缩放很小、次刻度太密时只留主刻度。
func TestRulerTicksDropMinorsWhenDense(t *testing.T) {
	// step=100、zoom=0.1：次刻度 20*0.1 = 2px < 8px，应全部省略。
	ticks := rulerTicks(-500, 500, 0.1, 100)
	for _, tk := range ticks {
		if !tk.Major {
			t.Fatalf("a minor tick survived at 2px spacing: %+v", tk)
		}
	}
	if len(ticks) == 0 {
		t.Fatal("no major ticks at all")
	}
	// 空区间 / 非法参数不返回刻度。
	if got := rulerTicks(10, -10, 1, 100); len(got) != 0 {
		t.Fatalf("reversed range = %v", got)
	}
	if got := rulerTicks(-10, 10, 0, 100); len(got) != 0 {
		t.Fatalf("zero zoom = %v", got)
	}
}

// TestRulerAnchorMarksOriginAndFarEdge 原点与页面右/下边界算"关键参照"。
func TestRulerAnchorMarksOriginAndFarEdge(t *testing.T) {
	if !isRulerAnchor(0, 1280) || !isRulerAnchor(1280, 1280) {
		t.Fatal("origin and the far edge should be anchors")
	}
	if isRulerAnchor(100, 1280) || isRulerAnchor(-100, 1280) {
		t.Fatal("an ordinary tick is not an anchor")
	}
}

// ── 标尺绘制与布局 ─────────────────────────────────────────────────────────

// TestRulersDrawTicksAndPointer 打开标尺后：带内出现刻度与位置指示线。
func TestRulersDrawTicksAndPointer(t *testing.T) {
	page := allKindsPage()
	base := RenderState{Page: page, Viewport: ViewportTransform{Zoom: 1, PanX: 300, PanY: 200}}

	off, boxOff := renderCanvas(t, base)
	on := base
	on.RulersOn = true
	onR, boxOn := renderCanvas(t, on)

	// 顶部 20px 带被标尺占住：墨迹显著增加。
	topOff := inkIn(off, ui.Rect{X: boxOff.X, Y: boxOff.Y, W: boxOff.W, H: 20})
	topOn := inkIn(onR, ui.Rect{X: boxOn.X, Y: boxOn.Y, W: boxOn.W, H: 20})
	if topOn <= topOff {
		t.Fatalf("no ruler band drawn: %d vs %d ink pixels", topOn, topOff)
	}
	// 左侧带同样有内容。
	leftOff := inkIn(off, ui.Rect{X: boxOff.X, Y: boxOff.Y, W: 20, H: boxOff.H})
	leftOn := inkIn(onR, ui.Rect{X: boxOn.X, Y: boxOn.Y, W: 20, H: boxOn.H})
	if leftOn <= leftOff {
		t.Fatalf("no vertical ruler: %d vs %d", leftOn, leftOff)
	}

	// 指针指示线：加上位置后顶部带的指定列出现强调色像素。
	withPointer := on
	withPointer.PointerInCanvas = true
	// 选一个既不是主刻度也不是次刻度的位置（步长 100、次刻度 20）。
	withPointer.PointerCanvasX = 123
	withPointer.PointerCanvasY = 97
	ptrImg, boxPtr := renderCanvas(t, withPointer)
	col := ui.Rect{X: boxPtr.X + 300 + 123, Y: boxPtr.Y, W: 1, H: 20}
	withLine := inkIn(ptrImg, col)
	withoutLine := inkIn(onR, ui.Rect{X: boxOn.X + 300 + 123, Y: boxOn.Y, W: 1, H: 20})
	if withLine <= withoutLine {
		t.Fatalf("no pointer indicator: %d ink pixels vs %d without a pointer", withLine, withoutLine)
	}
	// 横向指示线同样出现在左侧带里。
	row := ui.Rect{X: boxPtr.X, Y: boxPtr.Y + 200 + 97, W: 20, H: 1}
	if inkIn(ptrImg, row) == 0 {
		t.Fatal("the horizontal pointer indicator is missing")
	}
}

// TestRulersKeepPageClearOfTheBand 适应窗口时页面顶/左边不会被标尺盖住。
func TestRulersKeepPageClearOfTheBand(t *testing.T) {
	c := NewDefaultController(nil)
	vp := FitTransform(mustPage(t, c), 900, 600, FitPadding)
	if FitPadding <= float64(rulerSize) {
		t.Fatalf("FitPadding %g must exceed the %g px ruler band", FitPadding, rulerSize)
	}
	if vp.PanX < float64(rulerSize) || vp.PanY < float64(rulerSize) {
		t.Fatalf("fit puts the page at (%g, %g), under the %g px ruler", vp.PanX, vp.PanY, rulerSize)
	}
}

// ── 全视口网格 ─────────────────────────────────────────────────────────────

// TestGridExtendsBeyondPage 延伸网格在页面外画线，关闭后只画页面内。
func TestGridExtendsBeyondPage(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 200, H: 150},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 200, H: 150}}}
	base := RenderState{
		Page: page, Viewport: ViewportTransform{Zoom: 1, PanX: 250, PanY: 200},
		GridOn: true, GridSize: 20,
	}
	extended := base
	extended.GridExtend = true
	inside := base
	inside.GridExtend = false

	imgExt, boxExt := renderCanvas(t, extended)
	imgIn, boxIn := renderCanvas(t, inside)

	// 页面外、画布内的一块区域：延伸网格画了淡线（与底色不同），不延伸时是纯底色。
	outside := ui.Rect{X: boxExt.X + 40, Y: boxExt.Y + 40, W: 160, H: 120}
	extLines := nonBackdrop(imgExt, outside)
	inLines := nonBackdrop(imgIn, ui.Rect{X: boxIn.X + 40, Y: boxIn.Y + 40, W: 160, H: 120})
	if extLines == 0 {
		t.Fatal("the extended grid drew nothing outside the page")
	}
	if inLines != 0 {
		t.Fatalf("the page-only grid drew %d lines outside the page", inLines)
	}
	// 页面内部两种模式都有网格（这一层更明显，用普通墨迹阈值即可）。
	insidePage := ui.Rect{X: boxExt.X + 250, Y: boxExt.Y + 200, W: 200, H: 150}
	if nonBackdrop(imgExt, insidePage) == 0 ||
		nonBackdrop(imgIn, ui.Rect{X: boxIn.X + 250, Y: boxIn.Y + 200, W: 200, H: 150}) == 0 {
		t.Fatal("the page area lost its grid")
	}
}

// TestGridHidesWhenTooDense 太小缩放下网格整体消失（wireGridMinPx）。
func TestGridHidesWhenTooDense(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300}}}
	// 10px 网格 × 0.2 缩放 = 2px < wireGridMinPx。
	st := RenderState{
		Page: page, Viewport: ViewportTransform{Zoom: 0.2, PanX: 20, PanY: 20},
		GridOn: true, GridSize: 10, GridExtend: true,
	}
	img, box := renderCanvas(t, st)
	// 远离页面的粘贴板区：只有底色，没有网格线。
	region := ui.Rect{X: box.X + 200, Y: box.Y + 200, W: 120, H: 120}
	if n := nonBackdrop(img, region); n != 0 {
		t.Fatalf("the grid was drawn at 2px spacing (%d pixels differ from the backdrop)", n)
	}
	// 同一区域在合理缩放下是有网格的（证明探针本身有效）。
	st.Viewport = ViewportTransform{Zoom: 1, PanX: 20, PanY: 20}
	img, box = renderCanvas(t, st)
	region = ui.Rect{X: box.X + 200, Y: box.Y + 200, W: 120, H: 120}
	if n := nonBackdrop(img, region); n == 0 {
		t.Fatal("the probe cannot see grid lines at all")
	}
}

// ── 光标状态 ───────────────────────────────────────────────────────────────

// TestCanvasCursorStates 三种状态映射到三种光标。
func TestCanvasCursorStates(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	ctx := a.viewCtx.Load()
	if ctx == nil {
		t.Fatal("no view context captured")
	}

	// 默认：箭头。
	a.hoverHandle.Set(int(HandleNone))
	a.panning = false
	if got := a.canvasCursor(ctx); got != s.CursorDefault {
		t.Fatalf("idle cursor = %v", got)
	}
	// 平移中：抓握。
	a.panning = true
	if got := a.canvasCursor(ctx); got != s.CursorGrabbing {
		t.Fatalf("panning cursor = %v", got)
	}
	// 按住空格（未按下鼠标）：手掌。
	tt.KeyPress(0, ui.KeySpace)
	tt.Frame()
	a.panning = false
	if got := a.canvasCursor(ctx); got != s.CursorGrab {
		t.Fatalf("space-held cursor = %v", got)
	}
	// 松开空格：恢复。
	tt.KeyRelease(0, ui.KeySpace)
	tt.Frame()
	if got := a.canvasCursor(ctx); got == s.CursorGrab {
		t.Fatal("the grab cursor survived releasing space")
	}
}

// TestHandleCursorMapping 8 向手柄映射到对应方向的光标。
func TestHandleCursorMapping(t *testing.T) {
	cases := []struct {
		h    Handle
		want string
	}{
		{HandleN, "ns"}, {HandleS, "ns"}, {HandleE, "ew"}, {HandleW, "ew"},
		{HandleNW, "nwse"}, {HandleSE, "nwse"}, {HandleNE, "nesw"}, {HandleSW, "nesw"},
		{HandleNone, "default"},
	}
	for _, tc := range cases {
		got := handleCursor(tc.h)
		name := cursorName(got)
		if name != tc.want {
			t.Fatalf("handle %v → %q, want %q", tc.h, name, tc.want)
		}
	}
}

// TestHoverHandleFollowsPointer 指针停到选中框的手柄上时记录该手柄。
func TestHoverHandleFollowsPointer(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 手柄在选中框的右下角：把指针移到那里（暂不按键的移动走 hover 通道）。
	snap := a.snap.Peek()
	r := snap.RectOf(mustNodeIn(t, a.ctl, id))
	to := canvasToWindow(t, tt, a.ctl, r.X+r.W, r.Y+r.H)
	tt.MoveTo(to)
	tt.Frame()
	if got := Handle(a.hoverHandle.Peek()); got == HandleNone {
		t.Fatalf("no handle hovered at the bottom-right corner (%+v)", to)
	}
	// 移到页面中央的空白处：不再是手柄。
	center := canvasToWindow(t, tt, a.ctl, 900, 700)
	tt.MoveTo(center)
	tt.Frame()
	if got := Handle(a.hoverHandle.Peek()); got != HandleNone {
		t.Fatalf("a handle is still hovered at the page centre: %v", got)
	}
}

// ── 小工具 ─────────────────────────────────────────────────────────────────

// cursorName 把光标枚举写成人可读的名字，便于断言。
func cursorName(c s.CursorShape) string {
	switch c {
	case s.CursorResizeNS:
		return "ns"
	case s.CursorResizeEW:
		return "ew"
	case s.CursorResizeNWSE:
		return "nwse"
	case s.CursorResizeNESW:
		return "nesw"
	case s.CursorGrab:
		return "grab"
	case s.CursorGrabbing:
		return "grabbing"
	}
	if c == s.CursorDefault {
		return "default"
	}
	return "other"
}

// nonBackdrop 统计区域里"不是画布底色"的像素数。
//
// 延伸网格用的是 4% alpha 的淡色，远高于 inkIn 的 200 亮度阈值，所以这里
// 直接和底色（wireBackdrop）比差值。
func nonBackdrop(img *image.RGBA, r ui.Rect) int {
	b := img.Bounds()
	ref := img.RGBAAt(b.Min.X+1, b.Min.Y+1)
	count := 0
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			if img.RGBAAt(x, y) != ref {
				count++
			}
		}
	}
	return count
}
