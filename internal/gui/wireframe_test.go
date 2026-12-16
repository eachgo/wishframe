package gui

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 画布的无头渲染测试。用 mygo 自带的 ui.Tester 把 DrawCanvas 真画一遍，
// 再对像素做断言——"画出来了"这件事必须能被证明，而不是靠肉眼。

const (
	testCanvasLabel = "wishframe-canvas"
	testWinW        = 1280
	testWinH        = 800
)

// allKindsPage 把 18 种控件铺成 3x6 的网格，每种都有足够的绘制面积。
func allKindsPage() *document.Page {
	root := &document.Node{
		ID:       "n_0001",
		Name:     "window_root",
		Kind:     document.KindContainer,
		Rect:     document.Rect{X: 0, Y: 0, W: 1200, H: 700},
		Layout:   &document.Layout{Mode: document.LayoutColumn},
		Children: nil,
	}
	for i, kind := range document.AllNodeKinds {
		col := i % 3
		row := i / 3
		props := defaultProps(kind)
		if kind == document.KindCheckbox {
			props.Checked = true
		}
		root.Children = append(root.Children, &document.Node{
			ID:    document.NodeIDPrefix + string(rune('a'+i)),
			Name:  "kind_" + kind.String(),
			Kind:  kind,
			Rect:  document.Rect{X: 20 + float64(col)*390, Y: 16 + float64(row)*112, W: 350, H: 96},
			Props: props,
		})
	}
	return &document.Page{
		ID:       "p_main",
		Name:     "main_window",
		Viewport: document.Viewport{W: 1200, H: 700},
		Root:     root,
	}
}

func testRenderState() RenderState {
	return RenderState{
		Page:     allKindsPage(),
		Viewport: ViewportTransform{Zoom: 0.95},
		GridSize: DefaultGridSize,
	}
}

// renderCanvas 在无头窗口里画一遍，返回整窗位图与画布元素的左上角。
func renderCanvas(t *testing.T, st RenderState) (*image.RGBA, ui.Rect) {
	t.Helper()
	view := func() {
		ui.Box().
			Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).
			Label(testCanvasLabel).
			Draw(func(p *ui.Painter, r ui.Rect) {
				DrawCanvas(p, r, st)
			})
	}
	tt := ui.NewTester(view, testWinW, testWinH)
	box, ok := tt.Find(testCanvasLabel)
	if !ok {
		t.Fatalf("canvas element %q not found", testCanvasLabel)
	}
	return tt.Image(), box
}

// inkIn 返回位图矩形内"深色像素"的数量：线框的边框与文字都远深于纸面。
func inkIn(img *image.RGBA, r ui.Rect) int {
	b := img.Bounds()
	x0 := int(r.X)
	y0 := int(r.Y)
	x1 := int(r.X + r.W)
	y1 := int(r.Y + r.H)
	count := 0
	for y := y0; y < y1; y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for x := x0; x < x1; x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			i := img.PixOffset(x, y)
			lum := (int(img.Pix[i]) + int(img.Pix[i+1]) + int(img.Pix[i+2])) / 3
			if lum < 200 {
				count++
			}
		}
	}
	return count
}

func sameImage(a, b *image.RGBA) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	return string(a.Pix) == string(b.Pix)
}

// TestDrawCanvasRendersEveryKind 逐个控件检查绘制痕迹：
// 每种 kind 在自己的矩形内都必须留下可见线条或文字。
func TestDrawCanvasRendersEveryKind(t *testing.T) {
	st := testRenderState()
	img, box := renderCanvas(t, st)

	vp := st.Viewport.Normalized()
	for _, n := range st.Page.Root.Children {
		screen := ui.Rect{
			X: box.X + float32(n.Rect.X*vp.Zoom+vp.PanX),
			Y: box.Y + float32(n.Rect.Y*vp.Zoom+vp.PanY),
			W: float32(n.Rect.W * vp.Zoom),
			H: float32(n.Rect.H * vp.Zoom),
		}
		if ink := inkIn(img, screen); ink < 20 {
			t.Errorf("kind %s drew %d ink pixels in %+v, want at least 20", n.Kind, ink, screen)
		}
	}
}

// TestDrawCanvasCoversAllKinds 确认 fixture 本身覆盖了全部 18 种控件。
func TestDrawCanvasCoversAllKinds(t *testing.T) {
	page := allKindsPage()
	if len(page.Root.Children) != len(document.AllNodeKinds) {
		t.Fatalf("fixture has %d nodes, want %d", len(page.Root.Children), len(document.AllNodeKinds))
	}
	seen := make(map[document.NodeKind]bool)
	for _, n := range page.Root.Children {
		seen[n.Kind] = true
	}
	for _, k := range document.AllNodeKinds {
		if !seen[k] {
			t.Errorf("kind %s missing from the render fixture", k)
		}
	}
}

// TestDrawCanvasDrawsSelectionHandles 选中态必须带来可见差异，
// 且 8 个手柄都落在选中矩形的边界上。
func TestDrawCanvasDrawsSelectionHandles(t *testing.T) {
	base := testRenderState()
	imgBase, _ := renderCanvas(t, base)

	sel := testRenderState()
	sel.SelectedID = sel.Page.Root.Children[4].ID // 一个 button
	imgSel, box := renderCanvas(t, sel)

	if sameImage(imgBase, imgSel) {
		t.Fatal("selection changed nothing on the canvas")
	}

	vp := sel.Viewport.Normalized()
	n := sel.Page.Root.Children[4]
	r := ui.Rect{
		X: box.X + float32(n.Rect.X*vp.Zoom+vp.PanX),
		Y: box.Y + float32(n.Rect.Y*vp.Zoom+vp.PanY),
		W: float32(n.Rect.W * vp.Zoom),
		H: float32(n.Rect.H * vp.Zoom),
	}
	for _, h := range AllHandles {
		cx, cy := screenHandleAnchor(r, h)
		// 手柄是 8x8 的方块：底色是纸面，边线是强调色，因此必须能在
		// 整个方块范围内找到深色像素（只看正中心会落在纸面填充上）。
		box := ui.Rect{X: cx - float32(wireHandleHalf), Y: cy - float32(wireHandleHalf),
			W: float32(wireHandleHalf) * 2, H: float32(wireHandleHalf) * 2}
		if ink := inkIn(imgSel, box); ink < 4 {
			t.Errorf("handle %s drew %d ink pixels around (%.0f,%.0f)", h, ink, cx, cy)
		}
	}
}

// TestDrawCanvasDraftOverridesNodeRect 拖拽预览必须画在草稿矩形上，
// 而不是原始位置。
func TestDrawCanvasDraftOverridesNodeRect(t *testing.T) {
	st := testRenderState()
	node := st.Page.Root.Children[0]
	moved := document.Rect{X: node.Rect.X + 200, Y: node.Rect.Y + 220, W: node.Rect.W, H: node.Rect.H}
	st.SelectedID = node.ID
	st.Draft = &DragDraft{Mode: DragMove, NodeID: node.ID, Orig: node.Rect, Rect: moved}

	img, box := renderCanvas(t, st)
	vp := st.Viewport.Normalized()
	screen := ui.Rect{
		X: box.X + float32(moved.X*vp.Zoom+vp.PanX),
		Y: box.Y + float32(moved.Y*vp.Zoom+vp.PanY),
		W: float32(moved.W * vp.Zoom),
		H: float32(moved.H * vp.Zoom),
	}
	// 预览矩形中央是该控件的边框区域，必须与"什么都没有"不同。
	if ink := inkIn(img, ui.Rect{X: screen.X, Y: screen.Y, W: screen.W, H: 3}); ink < 20 {
		t.Fatalf("draft rect top border drew %d ink pixels, want a visible frame", ink)
	}
}

// TestDrawCanvasGuidesGridAndHighlights 参考线、网格与变更高亮各自可见。
func TestDrawCanvasGuidesGridAndHighlights(t *testing.T) {
	base, _ := renderCanvas(t, testRenderState())

	grid := testRenderState()
	grid.GridOn = true
	imgGrid, _ := renderCanvas(t, grid)
	if sameImage(base, imgGrid) {
		t.Error("grid drew nothing")
	}

	guides := testRenderState()
	guides.Guides = []Guide{
		{Orientation: GuideVertical, Position: 200, Start: 40, End: 620},
		{Orientation: GuideHorizontal, Position: 300, Start: 40, End: 1100},
	}
	imgGuides, _ := renderCanvas(t, guides)
	if sameImage(base, imgGuides) {
		t.Error("snap guides drew nothing")
	}

	hl := testRenderState()
	hl.Highlighted = []string{hl.Page.Root.Children[1].ID}
	imgHL, _ := renderCanvas(t, hl)
	if sameImage(base, imgHL) {
		t.Error("agent highlight drew nothing")
	}
}

// TestDrawCanvasAnnotationBadges 未解决批注在部件右上角显示数字角标。
func TestDrawCanvasAnnotationBadges(t *testing.T) {
	base, _ := renderCanvas(t, testRenderState())

	badge := testRenderState()
	badge.OpenAnnotations = map[string]int{badge.Page.Root.Children[2].ID: 3}
	imgBadge, box := renderCanvas(t, badge)
	if sameImage(base, imgBadge) {
		t.Fatal("annotation badge drew nothing")
	}

	vp := badge.Viewport.Normalized()
	n := badge.Page.Root.Children[2]
	r := ui.Rect{
		X: box.X + float32(n.Rect.X*vp.Zoom+vp.PanX),
		Y: box.Y + float32(n.Rect.Y*vp.Zoom+vp.PanY),
		W: float32(n.Rect.W * vp.Zoom),
		H: float32(n.Rect.H * vp.Zoom),
	}
	corner := ui.Rect{X: r.X + r.W - 16, Y: r.Y, W: 16, H: 16}
	if ink := inkIn(imgBadge, corner); ink < 10 {
		t.Fatalf("badge corner drew %d ink pixels, want a visible pin", ink)
	}

	pageBadge := testRenderState()
	pageBadge.PageAnnotations = 2
	imgPage, _ := renderCanvas(t, pageBadge)
	if sameImage(base, imgPage) {
		t.Error("page level annotation badge drew nothing")
	}
}

// TestDrawCanvasEmptyState 没有页面时不得 panic。
func TestDrawCanvasEmptyState(t *testing.T) {
	img, _ := renderCanvas(t, RenderState{})
	if img == nil {
		t.Fatal("nil image")
	}
}

// TestDrawCanvasThemeDark 深色主题下同样要画得出东西（配色是 LightDark 对）。
func TestDrawCanvasThemeDark(t *testing.T) {
	st := testRenderState()
	view := func() {
		ui.Box().
			Style(s.Of(s.Width(s.Fill), s.Height(s.Fill))).
			Label(testCanvasLabel).
			Draw(func(p *ui.Painter, r ui.Rect) { DrawCanvas(p, r, st) })
	}
	tt := ui.NewTesterWith(view, testWinW, testWinH, ui.TesterOptions{Dark: true})
	img := tt.Image()

	// 深色主题下"有内容"的判据反过来：找比背景更亮的像素。
	b := img.Bounds()
	bright := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := img.PixOffset(x, y)
			lum := (int(img.Pix[i]) + int(img.Pix[i+1]) + int(img.Pix[i+2])) / 3
			if lum > 120 {
				bright++
			}
		}
	}
	if bright < 1000 {
		t.Fatalf("dark theme drew only %d bright pixels, want a visible wireframe", bright)
	}
}
