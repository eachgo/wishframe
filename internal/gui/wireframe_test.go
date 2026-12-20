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

// allKindsPage 把 21 种控件铺成 3 列 7 行的网格，每种都有足够的绘制面积。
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

// TestDrawCanvasCoversAllKinds 确认 fixture 本身覆盖了全部 21 种控件。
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

// ── M4：新控件、异形占位符与按钮图文 ────────────────────────────────────────

// TestDrawCanvasNewKindsAndShapes 三个新控件、四种占位形状与四种按钮排布
// 都必须真的画出东西，而且不 panic。
func TestDrawCanvasNewKindsAndShapes(t *testing.T) {
	root := &document.Node{
		ID: "n_root", Name: "root", Kind: document.KindContainer,
		Rect: document.Rect{W: 1000, H: 700},
	}
	add := func(id string, kind document.NodeKind, rect document.Rect, props *document.NodeProps) {
		root.Children = append(root.Children, &document.Node{
			ID: id, Name: id, Kind: kind, Rect: rect, Props: props,
		})
	}
	// 三个新控件
	add("seg", document.KindSegmented, document.Rect{X: 20, Y: 20, W: 300, H: 36},
		&document.NodeProps{Items: []string{"Auto", "Manual", "Off"}, ActiveIndex: intPtr(1)})
	add("slider", document.KindSlider, document.Rect{X: 20, Y: 80, W: 300, H: 48},
		&document.NodeProps{Label: "Level", Min: 0, Max: 100, Value: 62})
	add("card", document.KindCard, document.Rect{X: 20, Y: 150, W: 300, H: 180},
		&document.NodeProps{Label: "Tank pressure"})
	// 四种占位形状
	shapes := []string{document.ShapeRect, document.ShapeCircle,
		document.ShapeCapsule, document.ShapeIrregular}
	for i, shape := range shapes {
		add("ph_"+shape, document.KindPlaceholder,
			document.Rect{X: 360 + float64(i%2)*320, Y: 20 + float64(i/2)*180, W: 280, H: 150},
			&document.NodeProps{Label: shape, Shape: shape})
	}
	// 四种按钮图文排布
	arranges := []string{document.ArrangeTextOnly, document.ArrangeIconOnly,
		document.ArrangeIconLeft, document.ArrangeIconTop}
	for i, arrange := range arranges {
		add("btn_"+arrange, document.KindButton,
			document.Rect{X: 20 + float64(i)*130, Y: 360, W: 120, H: 48},
			&document.NodeProps{Label: "Start", Icon: "play", Arrange: arrange})
	}

	page := &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 1000, H: 700}, Root: root,
	}
	st := RenderState{Page: page, Viewport: IdentityTransform(), GridSize: DefaultGridSize}
	img, box := renderCanvas(t, st)

	// 每个部件在自己的矩形里都必须留下墨迹。
	for _, n := range root.Children {
		r := ui.Rect{
			X: box.X + float32(n.Rect.X), Y: box.Y + float32(n.Rect.Y),
			W: float32(n.Rect.W), H: float32(n.Rect.H),
		}
		if ink := inkIn(img, r); ink < 12 {
			t.Errorf("%s (%s) drew %d ink pixels, want at least 12", n.Name, n.Kind, ink)
		}
	}
}

// TestDrawCanvasShapesDiffer 四种占位形状必须画出不同的像素，
// 否则"异形"就只是同一张占位图。
func TestDrawCanvasShapesDiffer(t *testing.T) {
	render := func(shape string) *image.RGBA {
		page := &document.Page{
			ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
			Root: &document.Node{
				ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 300},
				Children: []*document.Node{{
					ID: "ph", Name: "ph", Kind: document.KindPlaceholder,
					Rect:  document.Rect{X: 20, Y: 20, W: 200, H: 120},
					Props: &document.NodeProps{Label: "shape", Shape: shape},
				}},
			},
		}
		img, _ := renderCanvas(t, RenderState{Page: page, Viewport: IdentityTransform()})
		return img
	}
	base := render(document.ShapeRect)
	for _, shape := range []string{document.ShapeCircle, document.ShapeCapsule, document.ShapeIrregular} {
		if sameImage(base, render(shape)) {
			t.Fatalf("shape %q renders exactly like rect", shape)
		}
	}
}

// TestDrawCanvasHighlightsFollowComputedRect 变更高亮要贴在计算后的位置。
func TestDrawCanvasHighlightsFollowComputedRect(t *testing.T) {
	root := &document.Node{
		ID: "n_root", Name: "root", Kind: document.KindContainer,
		Rect:   document.Rect{W: 600, H: 300},
		Layout: &document.Layout{Mode: document.LayoutRow, Padding: 20, Gap: 10},
		Children: []*document.Node{{
			ID: "btn", Name: "btn", Kind: document.KindButton,
			Rect: document.Rect{X: 400, Y: 200, W: 100, H: 40},
		}},
	}
	page := &document.Page{ID: "p", Name: "p",
		Viewport: document.Viewport{W: 600, H: 300}, Root: root}
	st := RenderState{
		Page:          page,
		Viewport:      IdentityTransform(),
		Highlighted:   []string{"btn"},
		ComputedRects: document.ComputePageLayout(page),
	}
	img, box := renderCanvas(t, st)

	// 高亮框画在 (20,20) 而不是声明的 (400,200)。
	computed := ui.Rect{X: box.X + 20, Y: box.Y + 20, W: 100, H: 40}
	if ink := inkIn(img, ui.Rect{X: computed.X, Y: computed.Y - 1, W: computed.W, H: 3}); ink < 20 {
		t.Fatalf("highlight not drawn at the computed rect (%d ink)", ink)
	}
	declared := ui.Rect{X: box.X + 400, Y: box.Y + 200, W: 100, H: 40}
	if ink := inkIn(img, ui.Rect{X: declared.X, Y: declared.Y - 1, W: declared.W, H: 3}); ink != 0 {
		t.Fatalf("highlight still drawn at the declared rect (%d ink)", ink)
	}
}

// TestDrawCanvasClipCutsBleed layout.clip 必须真的把出血子节点裁在容器边界内。
func TestDrawCanvasClipCutsBleed(t *testing.T) {
	render := func(clip bool) *image.RGBA {
		panel := &document.Node{
			ID: "panel", Name: "panel", Kind: document.KindCard,
			Rect:   document.Rect{X: 50, Y: 50, W: 200, H: 150},
			Layout: &document.Layout{Mode: document.LayoutFree, Clip: clip},
			Children: []*document.Node{{
				ID: "bleed", Name: "bleed", Kind: document.KindPlaceholder,
				Rect: document.Rect{W: 100, H: 100},
				Placement: &document.PlacementSpec{
					Position: document.PlacementOverlay,
					Anchor:   document.AnchorCenterRight,
					WMode:    document.SizePercent, WPct: f64ptr(150),
					// 右移 100：宽度 150% 的右对齐块因此真的越过容器右缘。
					OffsetX: 100,
				},
			}},
		}
		page := &document.Page{
			ID: "p", Name: "p", Viewport: document.Viewport{W: 600, H: 400},
			Root: &document.Node{
				ID: "root", Name: "root", Kind: document.KindContainer,
				Rect:     document.Rect{W: 600, H: 400},
				Children: []*document.Node{panel},
			},
		}
		img, _ := renderCanvas(t, RenderState{
			Page:          page,
			Viewport:      IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		return img
	}

	// 子节点宽 300、右缘在 450，超出容器右缘（250）200px。
	outside := ui.Rect{X: 260, Y: 60, W: 180, H: 130}
	clipped := render(true)
	if ink := inkIn(clipped, outside); ink != 0 {
		t.Fatalf("clip did not cut the bleed: %d ink pixels outside the container", ink)
	}
	// 容器内部仍然有子节点的痕迹。
	if ink := inkIn(clipped, ui.Rect{X: 60, Y: 60, W: 180, H: 130}); ink < 20 {
		t.Fatalf("clipped child vanished inside the container (%d ink)", ink)
	}
	// 关掉 clip 时同样的像素必须出现，证明差异来自裁剪而不是别处没画。
	if ink := inkIn(render(false), outside); ink == 0 {
		t.Fatal("without clip the bleed should be visible outside the container")
	}
}

// TestDrawCanvasContainerNameHiddenWithChildren 纯布局容器有子节点时不再画内部名字；
// 空容器仍保留淡灰占位名（与 SVG 快照一致）。
func TestDrawCanvasContainerNameHiddenWithChildren(t *testing.T) {
	render := func(children []*document.Node) (*image.RGBA, ui.Rect) {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
			Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 300}, Children: children}}
		return renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
	}
	box := func(b ui.Rect, r document.Rect) ui.Rect {
		return ui.Rect{
			X: b.X + float32(r.X) + 3, Y: b.Y + float32(r.Y) + 1,
			W: float32(r.W) - 6, H: 11,
		}
	}

	rect := document.Rect{X: 20, Y: 20, W: 220, H: 120}
	emptyImg, b1 := render([]*document.Node{{ID: "box", Name: "named_box", Kind: document.KindContainer,
		Rect: rect}})
	filledImg, b2 := render([]*document.Node{{ID: "box", Name: "named_box", Kind: document.KindContainer,
		Rect: rect,
		Children: []*document.Node{{ID: "kid", Name: "kid", Kind: document.KindButton,
			Rect: document.Rect{X: 30, Y: 90, W: 100, H: 30}}}}})

	emptyInk := inkIn(emptyImg, box(b1, rect))
	filledInk := inkIn(filledImg, box(b2, rect))
	if emptyInk < 10 {
		t.Fatalf("empty container drew %d ink pixels in the name band, want the placeholder name", emptyInk)
	}
	if filledInk >= emptyInk {
		t.Fatalf("container with children still draws its name: %d vs %d ink", filledInk, emptyInk)
	}
}

// TestDrawCanvasTableMultiColumnCells 表格行用 "|" 分列绘制（无分隔符时保持单列）。
func TestDrawCanvasTableMultiColumnCells(t *testing.T) {
	renderTable := func(items []string) (*image.RGBA, ui.Rect) {
		r := document.Rect{X: 20, Y: 20, W: 330, H: 140}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
			Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 200},
				Children: []*document.Node{{ID: "tbl", Name: "tbl", Kind: document.KindTable,
					Rect: r,
					Props: &document.NodeProps{
						Columns: []string{"Version", "Status", "Owner"},
						Items:   items,
					}}}}}
		img, b := renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		return img, b
	}

	// 载荷刻意用 ASCII：CI 的 ubuntu runner 没有中日韩字体，中文会画成空
	// 墨迹，这条测试就会在"没有字"和"没有分列"之间分辨不出来。分列逻辑本身
	// 与字形无关，ASCII 足以证明它。
	piped, box1 := renderTable([]string{"v2.4.1|published|zhangsan"})
	single, box2 := renderTable([]string{"v2.4.1"})

	// 列宽 = 330/3 = 110；第二、三列的数据行区域。
	colRegion := func(b ui.Rect, col int) ui.Rect {
		return ui.Rect{
			X: b.X + 20 + float32(col)*110 + 6,
			Y: b.Y + 20 + 26 + 2, // 表头之下
			W: 110 - 12, H: 20,
		}
	}
	if ink := inkIn(piped, colRegion(box1, 1)); ink < 3 {
		t.Fatalf("second column cell drew %d ink pixels, want the piped cell", ink)
	}
	if ink := inkIn(piped, colRegion(box1, 2)); ink < 3 {
		t.Fatalf("third column cell drew %d ink pixels, want the piped cell", ink)
	}
	// 没有 "|" 的行不往第二、三列写字。
	if ink := inkIn(single, colRegion(box2, 1)); ink != 0 {
		t.Fatalf("single-column row leaked into column 2 (%d ink)", ink)
	}
}
