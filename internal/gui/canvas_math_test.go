package gui

import (
	"math"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

func nearly(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func requireRect(t *testing.T, got, want document.Rect) {
	t.Helper()
	if !nearly(got.X, want.X) || !nearly(got.Y, want.Y) || !nearly(got.W, want.W) || !nearly(got.H, want.H) {
		t.Fatalf("rect = %+v, want %+v", got, want)
	}
}

func TestViewportTransformRoundTrip(t *testing.T) {
	v := ViewportTransform{Zoom: 2, PanX: 30, PanY: -20}

	sx, sy := v.CanvasToScreen(100, 50)
	if !nearly(sx, 230) || !nearly(sy, 80) {
		t.Fatalf("CanvasToScreen = (%g,%g), want (230,80)", sx, sy)
	}
	cx, cy := v.ScreenToCanvas(sx, sy)
	if !nearly(cx, 100) || !nearly(cy, 50) {
		t.Fatalf("ScreenToCanvas = (%g,%g), want (100,50)", cx, cy)
	}

	requireRect(t, v.ScreenToCanvasRect(document.Rect{X: 230, Y: 80, W: 20, H: 40}),
		document.Rect{X: 100, Y: 50, W: 10, H: 20})
	requireRect(t, v.CanvasToScreenRect(document.Rect{X: 100, Y: 50, W: 10, H: 20}),
		document.Rect{X: 230, Y: 80, W: 20, H: 40})
}

func TestViewportZeroZoomActsAsIdentity(t *testing.T) {
	var v ViewportTransform // 零值：Zoom == 0
	x, y := v.ScreenToCanvas(12, 34)
	if !nearly(x, 12) || !nearly(y, 34) {
		t.Fatalf("zero-value transform = (%g,%g), want identity", x, y)
	}
}

func TestViewportZoomAtKeepsAnchorFixed(t *testing.T) {
	v := ViewportTransform{Zoom: 1, PanX: 10, PanY: 10}
	ax, ay := 400.0, 300.0
	cx, cy := v.ScreenToCanvas(ax, ay)

	v.ZoomAt(ax, ay, 2)
	if !nearly(v.Zoom, 2) {
		t.Fatalf("zoom = %g, want 2", v.Zoom)
	}
	nx, ny := v.CanvasToScreen(cx, cy)
	if !nearly(nx, ax) || !nearly(ny, ay) {
		t.Fatalf("anchor moved to (%g,%g), want (%g,%g)", nx, ny, ax, ay)
	}
}

func TestViewportZoomClamped(t *testing.T) {
	v := ViewportTransform{Zoom: 1}
	v.ZoomAt(0, 0, 1e6)
	if v.Zoom > MaxZoom {
		t.Fatalf("zoom %g exceeds MaxZoom %g", v.Zoom, MaxZoom)
	}
	v.ZoomAt(0, 0, 1e-9)
	if v.Zoom < MinZoom {
		t.Fatalf("zoom %g below MinZoom %g", v.Zoom, MinZoom)
	}
}

func TestViewportPanAndReset(t *testing.T) {
	v := IdentityTransform()
	v.PanBy(-40, 25)
	if !nearly(v.PanX, -40) || !nearly(v.PanY, 25) {
		t.Fatalf("pan = (%g,%g)", v.PanX, v.PanY)
	}
	v.Reset()
	if !nearly(v.Zoom, 1) || !nearly(v.PanX, 0) || !nearly(v.PanY, 0) {
		t.Fatalf("reset = %+v", v)
	}
}

// hitTestFixture 构造一棵用于命中优先级测试的树：
//
//	root 0,0,100,100
//	├── a 10,10,60,60      (先绘制，在下面)
//	│   └── c 20,20,40,40  (深一层)
//	└── b 40,40,40,40      (后绘制，压在上面)
func hitTestFixture() *document.Page {
	return &document.Page{
		ID:       "p",
		Name:     "p",
		Viewport: document.Viewport{W: 100, H: 100},
		Root: &document.Node{
			ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{X: 0, Y: 0, W: 100, H: 100},
			Children: []*document.Node{
				{
					ID: "a", Name: "a", Kind: document.KindContainer,
					Rect: document.Rect{X: 10, Y: 10, W: 60, H: 60},
					Children: []*document.Node{{
						ID: "c", Name: "c", Kind: document.KindButton,
						Rect: document.Rect{X: 20, Y: 20, W: 40, H: 40},
					}},
				},
				{
					ID: "b", Name: "b", Kind: document.KindList,
					Rect: document.Rect{X: 40, Y: 40, W: 40, H: 40},
				},
			},
		},
	}
}

func TestHitTestNodePrefersLaterSibling(t *testing.T) {
	page := hitTestFixture()
	// (45,45) 同时落在 c（20..60）、a、b（40..80）与 root 内。
	// b 是后绘制的兄弟节点，压在最上面，因此选中 b 而不是更深的 c。
	if got := HitTestNode(page, 45, 45); got == nil || got.ID != "b" {
		t.Fatalf("hit = %v, want b (later sibling wins)", got)
	}
}

func TestHitTestNodePrefersDepth(t *testing.T) {
	page := hitTestFixture()
	// (25,25) 只落在 c 与 a 内，c 是 a 的子节点 → 命中 c。
	if got := HitTestNode(page, 25, 25); got == nil || got.ID != "c" {
		t.Fatalf("hit = %v, want c", got)
	}
}

func TestHitTestNodeFallsBackToContainer(t *testing.T) {
	page := hitTestFixture()
	// (15,65) 在 a 内但在 c 之外 → 回退到容器 a。
	if got := HitTestNode(page, 15, 65); got == nil || got.ID != "a" {
		t.Fatalf("hit = %v, want a", got)
	}
	// (5,5) 只落在 root 内 → 回退到页面根。
	if got := HitTestNode(page, 5, 5); got == nil || got.ID != "root" {
		t.Fatalf("hit = %v, want root", got)
	}
}

func TestHitTestNodeMissesOutside(t *testing.T) {
	page := hitTestFixture()
	if got := HitTestNode(page, 200, 200); got != nil {
		t.Fatalf("hit = %v, want nil", got)
	}
	if got := HitTestNode(nil, 1, 1); got != nil {
		t.Fatalf("nil page hit = %v, want nil", got)
	}
}

func TestHitTestHandleAllDirections(t *testing.T) {
	rect := document.Rect{X: 100, Y: 100, W: 200, H: 100}
	for _, h := range AllHandles {
		x, y := HandleAnchor(rect, h)
		if got := HitTestHandle(rect, x, y, 1); got != h {
			t.Fatalf("handle at anchor of %s = %s", h, got)
		}
	}
	if got := HitTestHandle(rect, 200, 150, 1); got != HandleNone {
		t.Fatalf("center hit = %s, want none", got)
	}
	if got := HitTestHandle(rect, 0, 0, 1); got != HandleNone {
		t.Fatalf("far hit = %s, want none", got)
	}
}

func TestHitTestHandleToleranceFollowsZoom(t *testing.T) {
	rect := document.Rect{X: 100, Y: 100, W: 200, H: 100}
	// 手柄在屏幕上是固定 HandleSize DIP，因此画布上的半宽 = HandleSize/zoom/2，
	// 缩放越大，画布坐标里的命中范围越小。
	half := func(zoom float64) float64 { return HandleSize / zoom / 2 }

	if got := HitTestHandle(rect, 100+half(1)-0.1, 100, 1); got != HandleNW {
		t.Fatalf("zoom 1 inside box missed: %s", got)
	}
	if got := HitTestHandle(rect, 100+half(1)+0.1, 100, 1); got != HandleNone {
		t.Fatalf("zoom 1 outside box hit: %s", got)
	}
	if got := HitTestHandle(rect, 100+half(4)-0.1, 100, 4); got != HandleNW {
		t.Fatalf("zoom 4 inside box missed: %s", got)
	}
	if got := HitTestHandle(rect, 100+half(4)+0.1, 100, 4); got != HandleNone {
		t.Fatalf("zoom 4 outside box hit: %s", got)
	}
}

func TestApplyResizeAllDirections(t *testing.T) {
	orig := document.Rect{X: 100, Y: 100, W: 200, H: 100}
	cases := map[Handle]document.Rect{
		HandleNW: {X: 110, Y: 110, W: 190, H: 90},
		HandleN:  {X: 100, Y: 110, W: 200, H: 90},
		HandleNE: {X: 100, Y: 110, W: 210, H: 90},
		HandleE:  {X: 100, Y: 100, W: 210, H: 100},
		HandleSE: {X: 100, Y: 100, W: 210, H: 110},
		HandleS:  {X: 100, Y: 100, W: 200, H: 110},
		HandleSW: {X: 110, Y: 100, W: 190, H: 110},
		HandleW:  {X: 110, Y: 100, W: 190, H: 100},
	}
	for h, want := range cases {
		requireRect(t, ApplyResize(orig, h, 10, 10), want)
		t.Logf("%s ok", h)
	}
	requireRect(t, ApplyResize(orig, HandleNone, 10, 10), orig)
}

func TestApplyResizeClampsToMinSize(t *testing.T) {
	orig := document.Rect{X: 100, Y: 100, W: 96, H: 32}

	// 左边缘向右拖过头：右边缘钉住，宽度夹到 MinNodeWidth。
	got := ApplyResize(orig, HandleW, 500, 0)
	requireRect(t, got, document.Rect{X: orig.X + orig.W - MinNodeWidth, Y: 100, W: MinNodeWidth, H: 32})

	// 右边缘向左拖过头：左边缘钉住。
	got = ApplyResize(orig, HandleE, -500, 0)
	requireRect(t, got, document.Rect{X: 100, Y: 100, W: MinNodeWidth, H: 32})

	// 上边缘向下拖过头。
	got = ApplyResize(orig, HandleN, 0, 500)
	requireRect(t, got, document.Rect{X: 100, Y: orig.Y + orig.H - MinNodeHeight, W: 96, H: MinNodeHeight})

	// 下边缘向上拖过头。
	got = ApplyResize(orig, HandleS, 0, -500)
	requireRect(t, got, document.Rect{X: 100, Y: 100, W: 96, H: MinNodeHeight})

	// 左上角同时夹紧两条边。
	got = ApplyResize(orig, HandleNW, 500, 500)
	requireRect(t, got, document.Rect{
		X: orig.X + orig.W - MinNodeWidth,
		Y: orig.Y + orig.H - MinNodeHeight,
		W: MinNodeWidth,
		H: MinNodeHeight,
	})
}

// ── 吸附 ────────────────────────────────────────────────────────────────────

func node(id string, x, y, w, h float64) *document.Node {
	return &document.Node{ID: id, Name: id, Kind: document.KindContainer,
		Rect: document.Rect{X: x, Y: y, W: w, H: h}}
}

func guideAt(guides []Guide, orient GuideOrientation, pos float64) bool {
	for _, g := range guides {
		if g.Orientation == orient && nearly(g.Position, pos) {
			return true
		}
	}
	return false
}

func TestComputeSnapToSiblingEdges(t *testing.T) {
	sib := node("sib", 100, 300, 100, 60)
	vp := document.Viewport{W: 1280, H: 800}

	// 左边缘差 3 像素就要吸到兄弟的左边缘。
	draft := document.Rect{X: 97, Y: 60, W: 50, H: 30}
	got, guides := ComputeSnap("moving", draft, []*document.Node{sib}, vp, 0, 6)
	if !nearly(got.X, 100) {
		t.Fatalf("snapped X = %g, want 100", got.X)
	}
	if !guideAt(guides, GuideVertical, 100) {
		t.Fatalf("missing vertical guide at 100: %+v", guides)
	}

	// 右边缘吸到兄弟的右边缘。
	draft = document.Rect{X: 147, Y: 60, W: 50, H: 30}
	got, _ = ComputeSnap("moving", draft, []*document.Node{sib}, vp, 0, 6)
	if !nearly(got.X, 150) {
		t.Fatalf("snapped right edge -> X = %g, want 150", got.X)
	}

	// 中线互吸：移动宽 50，中线差 2。
	draft = document.Rect{X: 123, Y: 60, W: 50, H: 30} // 中线 148
	got, guides = ComputeSnap("moving", draft, []*document.Node{sib}, vp, 0, 6)
	if !nearly(got.X, 125) {
		t.Fatalf("center snap X = %g, want 125", got.X)
	}
	if !guideAt(guides, GuideVertical, 150) {
		t.Fatalf("missing center guide at 150: %+v", guides)
	}
}

func TestComputeSnapToViewport(t *testing.T) {
	vp := document.Viewport{W: 1280, H: 800}
	draft := document.Rect{X: 3, Y: 396, W: 200, H: 40}
	got, guides := ComputeSnap("moving", draft, nil, vp, 0, 6)
	if !nearly(got.X, 0) {
		t.Fatalf("viewport left snap X = %g, want 0", got.X)
	}
	// 竖直中线：矩形中线 3+100=103 不接近 640，左侧 3 已吸到 0，
	// 因此只检查水平中线 400。
	_ = guides
	draft = document.Rect{X: 200, Y: 396, W: 200, H: 40}
	got, guides = ComputeSnap("moving", draft, nil, vp, 0, 6)
	if !nearly(got.Y, 400) {
		t.Fatalf("viewport center snap Y = %g, want 400", got.Y)
	}
	if !guideAt(guides, GuideHorizontal, 400) {
		t.Fatalf("missing horizontal guide at 400: %+v", guides)
	}
}

func TestComputeSnapToGrid(t *testing.T) {
	vp := document.Viewport{W: 1280, H: 800}
	draft := document.Rect{X: 99, Y: 205, W: 40, H: 30}
	got, guides := ComputeSnap("moving", draft, nil, vp, 8, 6)
	if !nearly(got.X, 96) {
		t.Fatalf("grid snap X = %g, want 96", got.X)
	}
	if !nearly(got.Y, 208) {
		t.Fatalf("grid snap Y = %g, want 208", got.Y)
	}
	if len(guides) != 0 {
		t.Fatalf("grid snap should not emit guides, got %+v", guides)
	}
}

func TestComputeSnapIgnoresSelfAndThresholdZero(t *testing.T) {
	self := node("self", 100, 300, 100, 60)
	vp := document.Viewport{W: 1280, H: 800}
	draft := document.Rect{X: 97, Y: 60, W: 50, H: 30}

	// 只把自己当兄弟 → 不应吸到自己身上。
	got, guides := ComputeSnap("self", draft, []*document.Node{self}, vp, 0, 6)
	if !nearly(got.X, 97) || len(guides) != 0 {
		t.Fatalf("self snap = %+v guides %+v, want untouched", got, guides)
	}

	// 阈值为 0 时不吸附。
	got, _ = ComputeSnap("moving", draft, []*document.Node{self}, vp, 0, 0)
	if !nearly(got.X, 97) {
		t.Fatalf("zero threshold moved rect to %g", got.X)
	}
}

func TestComputeResizeSnapOnlyMovesDraggedEdge(t *testing.T) {
	sib := node("sib", 400, 300, 100, 60)
	vp := document.Viewport{W: 1280, H: 800}
	draft := document.Rect{X: 100, Y: 60, W: 297, H: 30} // 右边缘 397，差 3

	got, guides := ComputeResizeSnap("moving", draft, HandleE, []*document.Node{sib}, vp, 0, 6)
	if !nearly(got.X, 100) {
		t.Fatalf("left edge moved to %g, want 100", got.X)
	}
	if !nearly(got.W, 300) {
		t.Fatalf("width = %g, want 300", got.W)
	}
	if !guideAt(guides, GuideVertical, 400) {
		t.Fatalf("missing guide at 400: %+v", guides)
	}

	// 拖左边缘时右边缘不动。
	draft = document.Rect{X: 403, Y: 60, W: 197, H: 30}
	got, _ = ComputeResizeSnap("moving", draft, HandleW, []*document.Node{sib}, vp, 0, 6)
	if !nearly(got.X, 400) || !nearly(got.W+got.X, 600) {
		t.Fatalf("west resize = %+v, want X=400 right=600", got)
	}
}

func TestFitTransformCentersPage(t *testing.T) {
	page := &document.Page{Viewport: document.Viewport{W: 1280, H: 800}}
	// 850x820 的画布放 1280x800 的页面：宽度是瓶颈，留 36 的边距。
	got := FitTransform(page, 850, 820, 36)
	wantZoom := (850.0 - 72) / 1280
	if !nearly(got.Zoom, wantZoom) {
		t.Fatalf("zoom = %g, want %g", got.Zoom, wantZoom)
	}
	if !nearly(got.PanX, (850-1280*wantZoom)/2) {
		t.Fatalf("panX = %g, want centered", got.PanX)
	}
	if !nearly(got.PanY, (820-800*wantZoom)/2) {
		t.Fatalf("panY = %g, want centered", got.PanY)
	}

	// 大画布放小页面时最多 100%，不放大。
	big := FitTransform(page, 4000, 4000, 36)
	if !nearly(big.Zoom, 1) {
		t.Fatalf("zoom = %g, want 1 (never magnify)", big.Zoom)
	}
	if !nearly(big.PanX, (4000-1280)/2.0) {
		t.Fatalf("panX = %g, want centered", big.PanX)
	}

	// 非法输入退回 1:1。
	if !nearly(FitTransform(nil, 100, 100, 0).Zoom, 1) {
		t.Fatal("nil page should give identity")
	}
}
