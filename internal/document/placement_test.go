package document

import (
	"encoding/json"
	"strings"
	"testing"
)

// PlacementSpec / Layout v2 / 新控件 的 schema 测试。

func f64(v float64) *float64 { return &v }

// docWith 构造一份合法文档，把 node 挂到页面根下。
func docWith(node *Node) *Document {
	doc := NewDocument("placement")
	root := &Node{
		ID: "n_root", Name: "root", Kind: KindContainer,
		Rect: Rect{W: 800, H: 600},
	}
	if node != nil {
		root.Children = []*Node{node}
	}
	doc.Pages = []Page{{
		ID: "p", Name: "p", Viewport: Viewport{W: 800, H: 600},
		Root: root,
	}}
	return doc
}

func leaf(id string, kind NodeKind) *Node {
	return &Node{ID: id, Name: id, Kind: kind, Rect: Rect{W: 100, H: 40}}
}

func TestNewKindsAreValid(t *testing.T) {
	for _, k := range []NodeKind{KindSegmented, KindSlider, KindCard} {
		if !k.Valid() {
			t.Fatalf("kind %q should be valid", k)
		}
	}
	if got := len(AllNodeKinds); got != 21 {
		t.Fatalf("AllNodeKinds = %d, want 21", got)
	}
}

func TestLayoutV2Validation(t *testing.T) {
	base := func(l *Layout) error {
		n := leaf("n_a", KindContainer)
		n.Layout = l
		return docWith(n).Validate()
	}

	for _, justify := range []string{"", JustifyStart, JustifyCenter, JustifyEnd, JustifySpaceBetween, JustifySpaceEvenly} {
		if err := base(&Layout{Mode: LayoutRow, Justify: justify}); err != nil {
			t.Fatalf("justify %q: %v", justify, err)
		}
	}
	if err := base(&Layout{Mode: LayoutRow, Justify: "space-around"}); err == nil {
		t.Fatal("unknown justify must fail")
	}
	for _, align := range []string{"", AlignStart, AlignCenter, AlignEnd, AlignStretch} {
		if err := base(&Layout{Mode: LayoutRow, Align: align}); err != nil {
			t.Fatalf("align %q: %v", align, err)
		}
	}
	if err := base(&Layout{Mode: LayoutRow, Align: "baseline"}); err == nil {
		t.Fatal("unknown align must fail")
	}
	if err := base(&Layout{Mode: LayoutRow, Gap: -1}); err == nil {
		t.Fatal("negative gap must fail")
	}
	if err := base(&Layout{Mode: LayoutRow, Padding: -1}); err == nil {
		t.Fatal("negative padding must fail")
	}
	// Clip 只是布尔，任何模式都允许。
	if err := base(&Layout{Mode: LayoutFree, Clip: true}); err != nil {
		t.Fatalf("clip: %v", err)
	}
}

func TestNodePropsValidation(t *testing.T) {
	cases := []struct {
		name string
		kind NodeKind
		prop *NodeProps
		ok   bool
	}{
		{"shape rect", KindPlaceholder, &NodeProps{Shape: ShapeRect}, true},
		{"shape circle", KindPlaceholder, &NodeProps{Shape: ShapeCircle}, true},
		{"shape capsule", KindPlaceholder, &NodeProps{Shape: ShapeCapsule}, true},
		{"shape irregular", KindPlaceholder, &NodeProps{Shape: ShapeIrregular}, true},
		{"shape empty", KindPlaceholder, &NodeProps{}, true},
		{"shape bogus", KindPlaceholder, &NodeProps{Shape: "star"}, false},
		{"arrange text_only", KindButton, &NodeProps{Arrange: ArrangeTextOnly}, true},
		{"arrange icon_only", KindButton, &NodeProps{Arrange: ArrangeIconOnly}, true},
		{"arrange icon_left", KindButton, &NodeProps{Arrange: ArrangeIconLeft}, true},
		{"arrange icon_top", KindButton, &NodeProps{Arrange: ArrangeIconTop}, true},
		{"arrange bogus", KindButton, &NodeProps{Arrange: "icon_right"}, false},
		{"direction horizontal", KindSegmented, &NodeProps{Direction: "horizontal"}, true},
		{"direction vertical", KindSegmented, &NodeProps{Direction: "vertical"}, true},
		{"direction bogus", KindSegmented, &NodeProps{Direction: "diagonal"}, false},
		{"negative active_index", KindSegmented, &NodeProps{ActiveIndex: intPtrDoc(-1)}, false},
		{"slider ok", KindSlider, &NodeProps{Min: 0, Max: 100, Value: 40}, true},
		{"slider min above max", KindSlider, &NodeProps{Min: 200, Max: 100}, false},
		{"slider negative value", KindSlider, &NodeProps{Min: -50, Max: 50, Value: -20}, true},
	}
	for _, tc := range cases {
		n := leaf("n_a", tc.kind)
		n.Props = tc.prop
		err := docWith(n).Validate()
		if tc.ok && err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Fatalf("%s: expected an error", tc.name)
		}
	}
}

func TestPlacementValidation(t *testing.T) {
	base := func(pl *PlacementSpec) error {
		n := leaf("n_a", KindPlaceholder)
		n.Placement = pl
		return docWith(n).Validate()
	}

	ok := []*PlacementSpec{
		nil,
		{},
		{Position: PlacementFlow},
		{Position: PlacementOverlay},
		{WMode: SizeFill, Weight: 2},
		{WMode: SizePercent, WPct: f64(80), HMode: SizePercent, HPct: f64(120)},
		{Anchor: AnchorBottomCenter, OffsetY: -24},
		{Anchor: AnchorCenterRight, WPct: f64(140), HPct: f64(120), OffsetX: 20},
		{XPct: f64(50), YPct: f64(10), OffsetX: -5, OffsetY: -5},
		{MinW: 40, MaxW: 300, MinH: 20, MaxH: 200},
		{Weight: 0}, // 0 合法，按 1 处理
	}
	for i, pl := range ok {
		if err := base(pl); err != nil {
			t.Fatalf("case %d (%+v): %v", i, pl, err)
		}
	}

	bad := []*PlacementSpec{
		{Position: "float"},
		{WMode: "auto"},
		{HMode: "grow"},
		{Anchor: "middle"},
		{Weight: -1},
		{MinW: -1},
		{MinH: -1},
		{MaxW: -1},
		{MaxH: -1},
		{MinW: 200, MaxW: 100},
		{MinH: 200, MaxH: 100},
		{WPct: f64(-1)},
		{HPct: f64(-1)},
		{XPct: f64(-1)},
		{YPct: f64(-1)},
	}
	for i, pl := range bad {
		if err := base(pl); err == nil {
			t.Fatalf("bad case %d (%+v): expected an error", i, pl)
		}
	}
}

func TestPlacementCloneIsDeep(t *testing.T) {
	n := leaf("n_a", KindPlaceholder)
	n.Placement = &PlacementSpec{
		Position: PlacementOverlay,
		WMode:    SizePercent, WPct: f64(80),
		HMode: SizePercent, HPct: f64(90),
		Anchor: AnchorCenter, XPct: f64(10), YPct: f64(20),
		OffsetX: 3, OffsetY: -4, Weight: 2, MinW: 10, MaxW: 500,
	}
	clone := n.Clone()
	if clone.Placement == nil {
		t.Fatal("clone dropped the placement")
	}
	if *clone.Placement.WPct != 80 || *clone.Placement.XPct != 10 {
		t.Fatalf("clone values = %+v", clone.Placement)
	}
	// 指针必须是新的：改副本不能影响原件。
	if clone.Placement.WPct == n.Placement.WPct {
		t.Fatal("WPct pointer is shared with the original")
	}
	*clone.Placement.WPct = 5
	*clone.Placement.HPct = 5
	*clone.Placement.XPct = 5
	*clone.Placement.YPct = 5
	if *n.Placement.WPct != 80 || *n.Placement.HPct != 90 ||
		*n.Placement.XPct != 10 || *n.Placement.YPct != 20 {
		t.Fatalf("original mutated through the clone: %+v", n.Placement)
	}

	// nil 安全。
	if (*Node)(nil).Clone() != nil {
		t.Fatal("nil node clone")
	}
	var nilPlacement *PlacementSpec
	if nilPlacement.Clone() != nil {
		t.Fatal("nil placement clone")
	}
}

func TestPlacementJSONRoundTrip(t *testing.T) {
	n := leaf("n_a", KindSegmented)
	n.Props = &NodeProps{Items: []string{"A", "B"}, ActiveIndex: intPtrDoc(1), Direction: "horizontal"}
	n.Placement = &PlacementSpec{
		Position: PlacementOverlay, Anchor: AnchorBottomCenter,
		OffsetY: -16, Weight: 3, XPct: f64(50),
	}
	data := mustTestJSON(t, n)
	back := &Node{}
	if err := json.Unmarshal(data, back); err != nil {
		t.Fatal(err)
	}
	if back.Placement == nil || back.Placement.Anchor != AnchorBottomCenter ||
		back.Placement.OffsetY != -16 || *back.Placement.XPct != 50 ||
		back.Props.ActiveIndex == nil || *back.Props.ActiveIndex != 1 {
		t.Fatalf("round trip = %+v / %+v", back.Placement, back.Props)
	}
	// 未设置的 placement 不出现在 JSON 里（omitempty）。
	if plain := mustTestJSON(t, leaf("n_b", KindText)); strings.Contains(string(plain), "placement") {
		t.Fatalf("empty placement should be omitted: %s", plain)
	}
}

func mustTestJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEffectiveWeight(t *testing.T) {
	if got := (*PlacementSpec)(nil).EffectiveWeight(); got != 1 {
		t.Fatalf("nil weight = %g", got)
	}
	if got := (&PlacementSpec{}).EffectiveWeight(); got != 1 {
		t.Fatalf("zero weight = %g", got)
	}
	if got := (&PlacementSpec{Weight: -3}).EffectiveWeight(); got != 1 {
		t.Fatalf("negative weight = %g", got)
	}
	if got := (&PlacementSpec{Weight: 2.5}).EffectiveWeight(); got != 2.5 {
		t.Fatalf("weight = %g", got)
	}
	if !(&PlacementSpec{Position: PlacementOverlay}).IsOverlay() {
		t.Fatal("overlay should report overlay")
	}
	if (&PlacementSpec{}).IsOverlay() || (*PlacementSpec)(nil).IsOverlay() {
		t.Fatal("flow placement is not an overlay")
	}
}
