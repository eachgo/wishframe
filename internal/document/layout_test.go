package document

import (
	"math"
	"reflect"
	"testing"
)

// 布局求解器的测试：只依赖文档模型，不涉及 GUI。

// layoutFixture 构造一棵混合布局的树：
//
//	root (1280x800, free)
//	├── row  (0,0,600x120, row, pad 10, gap 8, align start)
//	│   ├── a (100x40)  声明在 (999,999)，应被重排到 (10,10)
//	│   ├── b (200x40)
//	│   └── c (50x40)
//	└── col  (0,200,400x300, column, pad 6, gap 4, align stretch)
//	    ├── d (100x50) → stretch 到 388 宽
//	    └── e (100x80)
func layoutFixture() *Page {
	return &Page{
		ID: "p", Name: "p", Viewport: Viewport{W: 1280, H: 800},
		Root: &Node{
			ID: "root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 1280, H: 800},
			Children: []*Node{
				{
					ID: "row", Name: "row", Kind: KindContainer,
					Rect:   Rect{X: 0, Y: 0, W: 600, H: 120},
					Layout: &Layout{Mode: LayoutRow, Padding: 10, Gap: 8, Align: AlignStart},
					Children: []*Node{
						{ID: "a", Name: "a", Kind: KindButton, Rect: Rect{X: 999, Y: 999, W: 100, H: 40}},
						{ID: "b", Name: "b", Kind: KindButton, Rect: Rect{W: 200, H: 40}},
						{ID: "c", Name: "c", Kind: KindButton, Rect: Rect{W: 50, H: 40}},
					},
				},
				{
					ID: "col", Name: "col", Kind: KindContainer,
					Rect:   Rect{X: 0, Y: 200, W: 400, H: 300},
					Layout: &Layout{Mode: LayoutColumn, Padding: 6, Gap: 4, Align: AlignStretch},
					Children: []*Node{
						{ID: "d", Name: "d", Kind: KindInput, Rect: Rect{W: 100, H: 50}},
						{ID: "e", Name: "e", Kind: KindInput, Rect: Rect{W: 100, H: 80}},
					},
				},
			},
		},
	}
}

func rectOf(t *testing.T, m map[string]Rect, id string) Rect {
	t.Helper()
	r, ok := m[id]
	if !ok {
		t.Fatalf("layout has no rect for %q (have %d entries)", id, len(m))
	}
	return r
}

func TestComputePageLayoutRow(t *testing.T) {
	page := layoutFixture()
	got := ComputePageLayout(page)

	if len(got) != 8 {
		t.Fatalf("layout covers %d nodes, want 8", len(got))
	}
	// 容器自身的 Rect 不动。
	if r := rectOf(t, got, "row"); !r.Equal(page.Root.Children[0].Rect) {
		t.Fatalf("row rect = %+v, want unchanged", r)
	}
	// 子项从 padding 处开始，按 gap 递增。
	if r := rectOf(t, got, "a"); !r.Equal(Rect{X: 10, Y: 10, W: 100, H: 40}) {
		t.Fatalf("a = %+v", r)
	}
	if r := rectOf(t, got, "b"); !r.Equal(Rect{X: 118, Y: 10, W: 200, H: 40}) {
		t.Fatalf("b = %+v", r)
	}
	if r := rectOf(t, got, "c"); !r.Equal(Rect{X: 326, Y: 10, W: 50, H: 40}) {
		t.Fatalf("c = %+v", r)
	}
}

func TestComputePageLayoutColumnStretch(t *testing.T) {
	page := layoutFixture()
	got := ComputePageLayout(page)

	// column：y 递增，stretch 让子项铺满可用宽度 400-12=388。
	if r := rectOf(t, got, "d"); !r.Equal(Rect{X: 6, Y: 206, W: 388, H: 50}) {
		t.Fatalf("d = %+v", r)
	}
	if r := rectOf(t, got, "e"); !r.Equal(Rect{X: 6, Y: 260, W: 388, H: 80}) {
		t.Fatalf("e = %+v", r)
	}
}

func TestComputePageLayoutDoesNotMutateAST(t *testing.T) {
	page := layoutFixture()
	before := page.Root.Clone()
	ComputePageLayout(page)
	after := page.Root.Clone()

	var walk func(a, b *Node)
	walk = func(a, b *Node) {
		if !a.Rect.Equal(b.Rect) {
			t.Fatalf("node %q rect changed: %+v → %+v", a.ID, a.Rect, b.Rect)
		}
		for i := range a.Children {
			walk(a.Children[i], b.Children[i])
		}
	}
	walk(before, after)
}

func TestLayoutAlignVariants(t *testing.T) {
	base := func(align string) *Node {
		return &Node{
			ID: "row", Name: "row", Kind: KindContainer,
			Rect:   Rect{W: 400, H: 100},
			Layout: &Layout{Mode: LayoutRow, Padding: 10, Align: align},
			Children: []*Node{
				{ID: "x", Name: "x", Kind: KindButton, Rect: Rect{W: 100, H: 40}},
			},
		}
	}
	cases := []struct {
		align string
		want  Rect
	}{
		{AlignStart, Rect{X: 10, Y: 10, W: 100, H: 40}},
		{"", Rect{X: 10, Y: 10, W: 100, H: 40}},
		{"bogus", Rect{X: 10, Y: 10, W: 100, H: 40}},
		{AlignCenter, Rect{X: 10, Y: 10 + (80-40)/2.0, W: 100, H: 40}},
		{AlignEnd, Rect{X: 10, Y: 10 + 80 - 40, W: 100, H: 40}},
		{AlignStretch, Rect{X: 10, Y: 10, W: 100, H: 80}},
	}
	for _, tc := range cases {
		got := ComputeNodeLayout(base(tc.align))
		if r := rectOf(t, got, "x"); !r.Equal(tc.want) {
			t.Fatalf("align %q: x = %+v, want %+v", tc.align, r, tc.want)
		}
	}
}

func TestLayoutGridWraps(t *testing.T) {
	// 可用宽度 440（460-2*10），cellW 100，gap 10 → 每行 4 个。
	node := &Node{
		ID: "grid", Name: "grid", Kind: KindContainer,
		Rect:   Rect{W: 460, H: 400},
		Layout: &Layout{Mode: LayoutGrid, Padding: 10, Gap: 10},
		Children: []*Node{
			{ID: "g0", Rect: Rect{W: 100, H: 40}},
			{ID: "g1", Rect: Rect{W: 100, H: 40}},
			{ID: "g2", Rect: Rect{W: 100, H: 40}},
			{ID: "g3", Rect: Rect{W: 100, H: 40}},
			{ID: "g4", Rect: Rect{W: 100, H: 40}},
		},
	}
	got := ComputeNodeLayout(node)
	if r := rectOf(t, got, "g0"); !r.Equal(Rect{X: 10, Y: 10, W: 100, H: 40}) {
		t.Fatalf("g0 = %+v", r)
	}
	if r := rectOf(t, got, "g3"); !r.Equal(Rect{X: 10 + 3*110, Y: 10, W: 100, H: 40}) {
		t.Fatalf("g3 = %+v (should stay on the first row)", r)
	}
	if r := rectOf(t, got, "g4"); !r.Equal(Rect{X: 10, Y: 60, W: 100, H: 40}) {
		t.Fatalf("g4 = %+v (should wrap to a second row)", r)
	}
}

func TestLayoutGridFallsBackToEvenColumns(t *testing.T) {
	// 子项没有宽度（0）：退化为均分列宽。
	node := &Node{
		ID: "grid", Name: "grid", Kind: KindContainer,
		Rect:   Rect{W: 320, H: 200},
		Layout: &Layout{Mode: LayoutGrid, Gap: 8},
		Children: []*Node{
			{ID: "t0", Rect: Rect{H: 40}},
			{ID: "t1", Rect: Rect{H: 40}},
			{ID: "t2", Rect: Rect{H: 40}},
			{ID: "t3", Rect: Rect{H: 40}},
		},
	}
	got := ComputeNodeLayout(node)
	r0 := rectOf(t, got, "t0")
	if r0.W <= 0 || r0.X != 0 || r0.Y != 0 {
		t.Fatalf("t0 = %+v", r0)
	}
	// 2x2：4 个子项的平方根 → 2 列。
	if r := rectOf(t, got, "t2"); r.Y != r0.Y+r0.H+8 {
		t.Fatalf("t2 = %+v, want it on the second row", r)
	}
}

func TestLayoutSkipsHiddenChildren(t *testing.T) {
	page := layoutFixture()
	row := page.Root.Children[0]
	// 只让 b 可见：row 里应当只有 b 参与排布。
	row.ActiveState = "only_b"
	row.States = []NodeState{{Name: "only_b", Visible: []string{"b"}}}

	got := ComputePageLayout(page)
	if _, ok := got["a"]; ok {
		t.Fatal("hidden child a still has a computed rect")
	}
	if _, ok := got["c"]; ok {
		t.Fatal("hidden child c still has a computed rect")
	}
	if r := rectOf(t, got, "b"); !r.Equal(Rect{X: 10, Y: 10, W: 200, H: 40}) {
		t.Fatalf("b = %+v, want it first in the row", r)
	}
}

func TestLayoutNestedAutoContainers(t *testing.T) {
	// 外层 column（stretch）里的内层 row：内层按外层算出的宽度重排自己的子项。
	inner := &Node{
		ID: "inner", Name: "inner", Kind: KindContainer,
		Rect:   Rect{X: 500, Y: 500, W: 10, H: 40},
		Layout: &Layout{Mode: LayoutRow, Padding: 5, Gap: 5},
		Children: []*Node{
			{ID: "i0", Rect: Rect{W: 50, H: 30}},
			{ID: "i1", Rect: Rect{W: 50, H: 30}},
		},
	}
	outer := &Node{
		ID: "outer", Name: "outer", Kind: KindContainer,
		Rect:   Rect{W: 200, H: 100},
		Layout: &Layout{Mode: LayoutColumn, Padding: 10, Align: AlignStretch},
		Children: []*Node{
			inner,
		},
	}
	got := ComputeNodeLayout(outer)
	if r := rectOf(t, got, "inner"); !r.Equal(Rect{X: 10, Y: 10, W: 180, H: 40}) {
		t.Fatalf("inner = %+v", r)
	}
	if r := rectOf(t, got, "i0"); !r.Equal(Rect{X: 15, Y: 15, W: 50, H: 30}) {
		t.Fatalf("i0 = %+v", r)
	}
	if r := rectOf(t, got, "i1"); !r.Equal(Rect{X: 70, Y: 15, W: 50, H: 30}) {
		t.Fatalf("i1 = %+v", r)
	}
}

func TestComputePageLayoutEmpty(t *testing.T) {
	if got := ComputePageLayout(nil); len(got) != 0 {
		t.Fatalf("nil page gave %d rects", len(got))
	}
	if got := ComputePageLayout(&Page{}); len(got) != 0 {
		t.Fatalf("page without root gave %d rects", len(got))
	}
	if got := ComputeNodeLayout(nil); len(got) != 0 {
		t.Fatalf("nil node gave %d rects", len(got))
	}
}

func TestUsesAutoLayout(t *testing.T) {
	free := &Node{Layout: &Layout{Mode: LayoutFree}}
	if UsesAutoLayout(free) || UsesAutoLayout(&Node{}) {
		t.Fatal("free or nil layout must not count as auto layout")
	}
	for _, m := range []LayoutMode{LayoutRow, LayoutColumn, LayoutGrid} {
		if !UsesAutoLayout(&Node{Layout: &Layout{Mode: m}}) {
			t.Fatalf("%s should count as auto layout", m)
		}
	}
}

// ── Layout v2：fill / percent / justify / 锚点 / 叠层 ────────────────────────

func almost(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func requireRectNear(t *testing.T, got, want Rect) {
	t.Helper()
	if !almost(got.X, want.X) || !almost(got.Y, want.Y) ||
		!almost(got.W, want.W) || !almost(got.H, want.H) {
		t.Fatalf("rect = %+v, want %+v", got, want)
	}
}

// fillNode 返回一个带 fill/percent 尺寸的子节点。
func fillNode(id string, w, h float64, pl *PlacementSpec) *Node {
	return &Node{ID: id, Name: id, Kind: KindCard, Rect: Rect{W: w, H: h}, Placement: pl}
}

func TestLayoutRowFillAndWeights(t *testing.T) {
	// 内容区宽 = 600-20 = 580；固定项 100+50，gap 3*8=24，剩余 406 按权重 2:1 分。
	row := &Node{
		ID: "row", Name: "row", Kind: KindContainer,
		Rect:   Rect{W: 600, H: 120},
		Layout: &Layout{Mode: LayoutRow, Padding: 10, Gap: 8},
		Children: []*Node{
			fillNode("a", 100, 40, nil),
			fillNode("b", 10, 40, &PlacementSpec{WMode: SizeFill, Weight: 2}),
			fillNode("c", 10, 40, &PlacementSpec{WMode: SizeFill, Weight: 1}),
			fillNode("d", 50, 40, nil),
		},
	}
	got := ComputeNodeLayout(row)
	// fill 的份额四舍五入到 0.5px：406*2/3 = 270.67 → 270.5；406/3 = 135.33 → 135.5。
	requireRectNear(t, rectOf(t, got, "a"), Rect{X: 10, Y: 10, W: 100, H: 40})
	requireRectNear(t, rectOf(t, got, "b"), Rect{X: 118, Y: 10, W: 270.5, H: 40})
	requireRectNear(t, rectOf(t, got, "c"), Rect{X: 396.5, Y: 10, W: 135.5, H: 40})
	requireRectNear(t, rectOf(t, got, "d"), Rect{X: 540, Y: 10, W: 50, H: 40})
	// 最后一个子项正好贴住内容区右边界。
	last := rectOf(t, got, "d")
	if !almost(last.X+last.W, 590) {
		t.Fatalf("row does not fill the content box: right edge = %g, want 590", last.X+last.W)
	}
}

func TestLayoutFillClampsToMax(t *testing.T) {
	row := &Node{
		ID: "row", Name: "row", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 100},
		Layout: &Layout{Mode: LayoutRow},
		Children: []*Node{
			fillNode("a", 10, 40, &PlacementSpec{WMode: SizeFill, MaxW: 120}),
		},
	}
	got := ComputeNodeLayout(row)
	requireRectNear(t, rectOf(t, got, "a"), Rect{X: 0, Y: 0, W: 120, H: 40})
}

func TestLayoutPercentSizes(t *testing.T) {
	// 内容区 580x80：percent 相对内容区。
	row := &Node{
		ID: "row", Name: "row", Kind: KindContainer,
		Rect:   Rect{W: 600, H: 100},
		Layout: &Layout{Mode: LayoutRow, Padding: 10},
		Children: []*Node{
			fillNode("a", 10, 10, &PlacementSpec{WMode: SizePercent, WPct: f64(50),
				HMode: SizePercent, HPct: f64(50)}),
		},
	}
	got := ComputeNodeLayout(row)
	requireRectNear(t, rectOf(t, got, "a"), Rect{X: 10, Y: 10, W: 290, H: 40})
}

func TestLayoutJustifyModes(t *testing.T) {
	build := func(justify string) *Node {
		return &Node{
			ID: "row", Name: "row", Kind: KindContainer,
			Rect:   Rect{W: 500, H: 100},
			Layout: &Layout{Mode: LayoutRow, Justify: justify},
			Children: []*Node{
				fillNode("a", 100, 40, nil),
			},
		}
	}
	cases := []struct {
		justify string
		wantX   float64
	}{
		{"", 0},
		{JustifyStart, 0},
		{JustifyCenter, 200},
		{JustifyEnd, 400},
		// 只剩一个子项时 space-* 退化为 start。
		{JustifySpaceBetween, 0},
		{JustifySpaceEvenly, 400.0 / 2}, // free/(n+1) = 400/2
	}
	for _, tc := range cases {
		got := ComputeNodeLayout(build(tc.justify))
		if r := rectOf(t, got, "a"); !almost(r.X, tc.wantX) {
			t.Fatalf("justify %q: x = %g, want %g", tc.justify, r.X, tc.wantX)
		}
	}

	// 两个子项：space-between 均分剩余，space-evenly 前后也留空。
	two := func(justify string) Rect {
		row := &Node{
			ID: "row", Name: "row", Kind: KindContainer,
			Rect:   Rect{W: 500, H: 100},
			Layout: &Layout{Mode: LayoutRow, Justify: justify},
			Children: []*Node{
				fillNode("a", 100, 40, nil),
				fillNode("b", 100, 40, nil),
			},
		}
		return rectOf(t, ComputeNodeLayout(row), "b")
	}
	// free = 500-200 = 300
	if r := two(JustifySpaceBetween); !almost(r.X, 100+300) {
		t.Fatalf("space-between b.x = %g, want 400", r.X)
	}
	// space-evenly：前后与中间各留 100（free/(n+1)），b 从 300 起。
	if r := two(JustifySpaceEvenly); !almost(r.X, 300) {
		t.Fatalf("space-evenly b.x = %g, want 300", r.X)
	}
}

func TestLayoutAlignStretch(t *testing.T) {
	row := &Node{
		ID: "row", Name: "row", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 100},
		Layout: &Layout{Mode: LayoutRow, Padding: 10, Align: AlignStretch},
		Children: []*Node{
			fillNode("a", 50, 40, nil),
		},
	}
	requireRectNear(t, rectOf(t, ComputeNodeLayout(row), "a"),
		Rect{X: 10, Y: 10, W: 50, H: 80})
}

func TestLayoutOverlayDockDoesNotTakeFlowSpace(t *testing.T) {
	col := &Node{
		ID: "col", Name: "col", Kind: KindContainer,
		Rect:   Rect{X: 0, Y: 0, W: 400, H: 300},
		Layout: &Layout{Mode: LayoutColumn, Padding: 10, Gap: 10},
		Children: []*Node{
			fillNode("a", 380, 50, nil),
			{ID: "dock", Name: "dock", Kind: KindCard, Rect: Rect{W: 200, H: 40},
				Placement: &PlacementSpec{
					Position: PlacementOverlay,
					Anchor:   AnchorBottomCenter,
					OffsetY:  -16,
				}},
			fillNode("b", 380, 50, nil),
		},
	}
	got := ComputeNodeLayout(col)
	// 流式子节点只看到 a 和 b，间距只有一个 gap。
	requireRectNear(t, rectOf(t, got, "a"), Rect{X: 10, Y: 10, W: 380, H: 50})
	requireRectNear(t, rectOf(t, got, "b"), Rect{X: 10, Y: 70, W: 380, H: 50})
	// Dock：底部居中，再上移 16（负偏移）。
	requireRectNear(t, rectOf(t, got, "dock"),
		Rect{X: 100, Y: 300 - 40 - 16, W: 200, H: 40})
}

func TestLayoutOverlayBleedRight(t *testing.T) {
	// 右侧出血：百分比超过 100，锚点 center-right，再向右推 20。
	parent := &Node{
		ID: "panel", Name: "panel", Kind: KindCard,
		Rect: Rect{X: 0, Y: 0, W: 400, H: 300},
		Children: []*Node{
			{ID: "bleed", Name: "bleed", Kind: KindPlaceholder,
				Rect: Rect{W: 10, H: 10},
				Placement: &PlacementSpec{
					Position: PlacementOverlay,
					Anchor:   AnchorCenterRight,
					WMode:    SizePercent, WPct: f64(140),
					HMode: SizePercent, HPct: f64(120),
					OffsetX: 20,
				}},
		},
	}
	got := ComputeNodeLayout(parent)
	// w = 560, h = 360；右侧对齐后向左生长到 -160，再 +20。
	requireRectNear(t, rectOf(t, got, "bleed"), Rect{X: -140, Y: -30, W: 560, H: 360})
}

func TestLayoutPercentPositionAndNested(t *testing.T) {
	// 外层 free：面板按百分比定位；面板内部再按百分比给自己的子节点。
	panel := &Node{
		ID: "panel", Name: "panel", Kind: KindCard,
		Rect:   Rect{W: 10, H: 10},
		Layout: &Layout{Mode: LayoutColumn},
		Placement: &PlacementSpec{
			WMode: SizePercent, WPct: f64(50),
			HMode: SizePercent, HPct: f64(50),
			XPct: f64(10), YPct: f64(20),
		},
		Children: []*Node{
			fillNode("inner", 10, 10, &PlacementSpec{WMode: SizePercent, WPct: f64(50)}),
		},
	}
	root := &Node{
		ID: "root", Name: "root", Kind: KindContainer,
		Rect:     Rect{X: 0, Y: 0, W: 400, H: 300},
		Children: []*Node{panel},
	}
	got := ComputeNodeLayout(root)
	// 面板：宽 200、高 150，左上角 (40, 60)。
	panelRect := rectOf(t, got, "panel")
	requireRectNear(t, panelRect, Rect{X: 40, Y: 60, W: 200, H: 150})
	// 内层百分比相对面板的计算宽度：100。
	if r := rectOf(t, got, "inner"); !almost(r.W, 100) {
		t.Fatalf("nested percent width = %g, want 100", r.W)
	}
}

func TestLayoutFreeKeepsDeclaredRects(t *testing.T) {
	// 回归：没有任何 Placement 的 free 子树必须逐像素保持原样。
	root := &Node{
		ID: "root", Name: "root", Kind: KindContainer,
		Rect: Rect{W: 800, H: 600},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindButton, Rect: Rect{X: 13, Y: 17, W: 96, H: 32}},
			{ID: "b", Name: "b", Kind: KindCard, Rect: Rect{X: 200, Y: 300, W: 240, H: 160},
				Children: []*Node{
					{ID: "b1", Name: "b1", Kind: KindText, Rect: Rect{X: 210, Y: 310, W: 100, H: 20}},
				}},
		},
	}
	got := ComputeNodeLayout(root)
	requireRectNear(t, rectOf(t, got, "a"), Rect{X: 13, Y: 17, W: 96, H: 32})
	requireRectNear(t, rectOf(t, got, "b1"), Rect{X: 210, Y: 310, W: 100, H: 20})
}

func TestLayoutPlacementDoesNotMutateAST(t *testing.T) {
	page := layoutFixture()
	row := page.Root.Children[0]
	row.Layout = &Layout{Mode: LayoutRow, Padding: 10, Gap: 8,
		Justify: JustifySpaceBetween, Align: AlignStretch, Clip: true}
	row.Children[0].Placement = &PlacementSpec{WMode: SizeFill, Weight: 2, MinW: 20}
	row.Children[1].Placement = &PlacementSpec{WMode: SizePercent, WPct: f64(30)}
	row.Children[2].Placement = &PlacementSpec{Position: PlacementOverlay,
		Anchor: AnchorBottomRight, OffsetX: -8, OffsetY: -8}

	before := page.Root.Clone()
	ComputePageLayout(page)

	var walk func(a, b *Node)
	walk = func(a, b *Node) {
		if !a.Rect.Equal(b.Rect) {
			t.Fatalf("node %q rect changed: %+v → %+v", a.ID, a.Rect, b.Rect)
		}
		if !reflect.DeepEqual(a.Placement, b.Placement) {
			t.Fatalf("node %q placement mutated: %+v → %+v", a.ID, a.Placement, b.Placement)
		}
		for i := range a.Children {
			walk(a.Children[i], b.Children[i])
		}
	}
	walk(before, page.Root)
}

func TestLayoutOverlayIgnoredAtPageRoot(t *testing.T) {
	// 页面根节点没有父容器：它自己的 Placement 不参与计算。
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 800, H: 600},
		Root: &Node{ID: "root", Name: "root", Kind: KindContainer,
			Rect:      Rect{W: 800, H: 600},
			Placement: &PlacementSpec{Position: PlacementOverlay, WMode: SizePercent, WPct: f64(10)},
		}}
	got := ComputePageLayout(page)
	requireRectNear(t, rectOf(t, got, "root"), Rect{W: 800, H: 600})
}

func TestLayoutGridFillCells(t *testing.T) {
	grid := &Node{
		ID: "grid", Name: "grid", Kind: KindContainer,
		Rect:   Rect{W: 220, H: 200},
		Layout: &Layout{Mode: LayoutGrid, Gap: 10},
		Children: []*Node{
			fillNode("g0", 100, 40, &PlacementSpec{WMode: SizeFill, HMode: SizeFill}),
			fillNode("g1", 100, 40, &PlacementSpec{WMode: SizePercent, WPct: f64(50)}),
			fillNode("g2", 100, 40, nil),
		},
	}
	got := ComputeNodeLayout(grid)
	// 内容宽 220，cellW=100，gap=10 → 每行 2 个。
	requireRectNear(t, rectOf(t, got, "g0"), Rect{X: 0, Y: 0, W: 100, H: 40})
	requireRectNear(t, rectOf(t, got, "g1"), Rect{X: 110, Y: 0, W: 50, H: 40})
	requireRectNear(t, rectOf(t, got, "g2"), Rect{X: 0, Y: 50, W: 100, H: 40})
}

// TestLayoutFillRoundsToHalfPixel fill 份额四舍五入到 0.5px，消除浮点噪声。
func TestLayoutFillRoundsToHalfPixel(t *testing.T) {
	row := &Node{
		ID: "row", Name: "row", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 60},
		Layout: &Layout{Mode: LayoutRow},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindCard, Rect: Rect{W: 10, H: 40},
				Placement: &PlacementSpec{WMode: SizeFill}},
			{ID: "b", Name: "b", Kind: KindCard, Rect: Rect{W: 10, H: 40},
				Placement: &PlacementSpec{WMode: SizeFill}},
			{ID: "c", Name: "c", Kind: KindCard, Rect: Rect{W: 10, H: 40},
				Placement: &PlacementSpec{WMode: SizeFill}},
		},
	}
	got := ComputeNodeLayout(row)
	// 400/3 = 133.333… → 每份 133.5（0.5 的整数倍）。
	for _, id := range []string{"a", "b", "c"} {
		w := rectOf(t, got, id).W
		if math.Abs(w*2-math.Round(w*2)) > 1e-9 {
			t.Fatalf("%s width = %v, want a multiple of 0.5", id, w)
		}
	}
	// 坐标同样落在 0.5 网格上。
	if x := rectOf(t, got, "c").X; math.Abs(x*2-math.Round(x*2)) > 1e-9 {
		t.Fatalf("c.x = %v, want a multiple of 0.5", x)
	}
}

// TestLayoutGridHonorsColumns 显式 columns 覆盖"按首个子项宽度推算"。
func TestLayoutGridHonorsColumns(t *testing.T) {
	grid := &Node{
		ID: "grid", Name: "grid", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 200},
		Layout: &Layout{Mode: LayoutGrid, Gap: 10, Columns: 2},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindCard, Rect: Rect{W: 100, H: 40}},
			{ID: "b", Name: "b", Kind: KindCard, Rect: Rect{W: 100, H: 40}},
			{ID: "c", Name: "c", Kind: KindCard, Rect: Rect{W: 100, H: 40}},
		},
	}
	got := ComputeNodeLayout(grid)
	// 两列：cellW = (400-10)/2 = 195；子项自身声明了 100 宽，保留宽度但按 195 的列距排布。
	if r := rectOf(t, got, "a"); !almost(r.X, 0) || !almost(r.W, 100) {
		t.Fatalf("a = %+v, want x 0 and its declared width", r)
	}
	if r := rectOf(t, got, "b"); !almost(r.X, 205) {
		t.Fatalf("b.x = %v, want 205 (second column)", r.X)
	}
	// 第三个换到第二行。
	if r := rectOf(t, got, "c"); !almost(r.X, 0) || r.Y <= rectOf(t, got, "a").Y {
		t.Fatalf("c = %+v, want it wrapped to the second row", r)
	}

	// columns = 0 保持旧的自动推算（首子项 100 宽 + gap 10 → 3 列）。
	grid.Layout.Columns = 0
	got = ComputeNodeLayout(grid)
	if r := rectOf(t, got, "c"); !almost(r.Y, 0) {
		t.Fatalf("auto columns put c at y=%v, want the first row", r.Y)
	}
}
