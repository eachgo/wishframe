package document

import "testing"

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
