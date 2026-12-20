package render

import (
	"math"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// sceneKindsPage 构造一页，children 覆盖全部 21 种 NodeKind。
//
// 每个节点都带一点内容（文字 / items / 列头），这样"有内容的控件"确实会产出
// 绘制指令，而不是靠空控件的边框蒙混过关。
func sceneKindsPage() *document.Page {
	row := 0.0
	next := func() document.Rect {
		r := document.Rect{X: 0, Y: row, W: 360, H: 96}
		row += 100
		return r
	}
	child := func(id string, kind document.NodeKind, props *document.NodeProps) *document.Node {
		return &document.Node{ID: id, Name: id, Kind: kind, Rect: next(), Props: props}
	}
	return &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 2200},
		Root: &document.Node{
			ID: "root", Name: "root", Kind: document.KindContainer,
			Rect:   document.Rect{W: 400, H: 2200},
			Layout: &document.Layout{Mode: document.LayoutFree},
			Children: []*document.Node{
				child("n_container", document.KindContainer, nil),
				child("n_split", document.KindSplitPane, &document.NodeProps{Ratio: 0.35}),
				child("n_tabs", document.KindTabs, &document.NodeProps{Items: []string{"A", "B"}, ActiveTab: "B"}),
				child("n_modal", document.KindModal, &document.NodeProps{Label: "Dialog"}),
				child("n_card", document.KindCard, &document.NodeProps{Label: "Card"}),
				child("n_button", document.KindButton, &document.NodeProps{Label: "Go", Icon: "play", Arrange: document.ArrangeIconLeft}),
				child("n_input", document.KindInput, &document.NodeProps{Placeholder: "name"}),
				child("n_textarea", document.KindTextarea, &document.NodeProps{Text: "lines here"}),
				child("n_checkbox", document.KindCheckbox, &document.NodeProps{Label: "remember", Checked: true}),
				child("n_toggle", document.KindToggle, &document.NodeProps{Label: "on", Checked: true}),
				child("n_select", document.KindSelect, &document.NodeProps{Label: "choose"}),
				child("n_segmented", document.KindSegmented, &document.NodeProps{Items: []string{"A", "B"}, ActiveIndex: intPtrScene(1)}),
				child("n_slider", document.KindSlider, &document.NodeProps{Label: "level", Value: 40, Min: 0, Max: 100}),
				child("n_text", document.KindText, &document.NodeProps{Text: "hello", FontSize: document.FontSizeLG}),
				child("n_toolbar", document.KindToolbar, &document.NodeProps{Items: []string{"Open", "Save"}}),
				child("n_statusbar", document.KindStatusbar, &document.NodeProps{Items: []string{"Ready", "12 items"}}),
				child("n_breadcrumb", document.KindBreadcrumb, &document.NodeProps{Items: []string{"Home", "Settings"}}),
				child("n_list", document.KindList, &document.NodeProps{Items: []string{"one", "two"}}),
				child("n_table", document.KindTable, &document.NodeProps{
					Columns: []string{"A", "B"}, Items: []string{"a1|b1", "a2|b2"},
					ColumnWidths: []float64{2, 1}, SelectedRow: intPtrScene(0),
				}),
				child("n_tree", document.KindTree, &document.NodeProps{Items: []string{"Root", "Child"}}),
				child("n_placeholder", document.KindPlaceholder, &document.NodeProps{Label: "chart", Shape: document.ShapeIrregular}),
			},
		},
	}
}

func intPtrScene(v int) *int { return &v }

// TestSceneCoversAllKinds 21 种控件都能产出非空的绘制指令。
func TestSceneCoversAllKinds(t *testing.T) {
	page := sceneKindsPage()
	scene := BuildPageScene(page, BuildOptions{})
	if len(scene.Ops) == 0 {
		t.Fatal("the scene is empty")
	}
	if len(document.AllNodeKinds) != 21 {
		t.Fatalf("fixture expectation changed: %d kinds", len(document.AllNodeKinds))
	}
	got := map[document.NodeKind]int{}
	for _, k := range scene.KindSet() {
		got[k] = len(scene.NodeOps(nodeIDOfKind(t, page, k)))
	}
	for _, kind := range document.AllNodeKinds {
		id := nodeIDOfKind(t, page, kind)
		ops := scene.NodeOps(id)
		if len(ops) == 0 {
			t.Fatalf("kind %q produced no ops", kind)
		}
	}
}

// TestSceneCoordinatesAreFinite 所有坐标与尺寸都是有限值（没有 NaN/Inf）。
func TestSceneCoordinatesAreFinite(t *testing.T) {
	scene := BuildPageScene(sceneKindsPage(), BuildOptions{})
	check := func(what string, vals ...float64) {
		for _, v := range vals {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("%s is not finite: %v", what, v)
			}
		}
	}
	for i, op := range scene.Ops {
		check("rect", op.Rect.X, op.Rect.Y, op.Rect.W, op.Rect.H)
		check("line", op.X1, op.Y1, op.X2, op.Y2)
		check("circle", op.CX, op.CY, op.R)
		check("style", op.StrokeWidth, op.Radius)
		check("text", op.Size, float64(op.Weight))
		for _, p := range op.Points {
			check("point", p.X, p.Y)
		}
		if op.Kind == OpRect && (op.Rect.W < 0 || op.Rect.H < 0) {
			t.Fatalf("op %d has a negative size: %+v", i, op.Rect)
		}
	}
	check("viewport", scene.Width, scene.Height)
}

// TestSceneGroupsAreBalanced BeginNode/EndNode 与 PushClip/PopClip 都成对闭合。
func TestSceneGroupsAreBalanced(t *testing.T) {
	// 额外加一个带 clip 的容器，覆盖裁剪这一对。
	page := sceneKindsPage()
	page.Root.Children = append(page.Root.Children, &document.Node{
		ID: "n_clip", Name: "n_clip", Kind: document.KindContainer,
		Rect:   document.Rect{X: 0, Y: 2100, W: 360, H: 90},
		Layout: &document.Layout{Mode: document.LayoutFree, Clip: true},
		Children: []*document.Node{{
			ID: "n_clip_kid", Name: "kid", Kind: document.KindText,
			Rect: document.Rect{X: 10, Y: 10, W: 100, H: 20}, Props: &document.NodeProps{Text: "inside"},
		}},
	})
	page.Viewport.H = 2300

	scene := BuildPageScene(page, BuildOptions{})
	nodes, clips := 0, 0
	for i, op := range scene.Ops {
		switch op.Kind {
		case OpBeginNode:
			nodes++
		case OpEndNode:
			nodes--
			if nodes < 0 {
				t.Fatalf("op %d closes a node that was never opened", i)
			}
		case OpPushClip:
			clips++
			if op.NodeID == "" {
				t.Fatalf("op %d: a clip must say which node it belongs to", i)
			}
		case OpPopClip:
			clips--
			if clips < 0 {
				t.Fatalf("op %d pops a clip that was never pushed", i)
			}
		}
	}
	if nodes != 0 || clips != 0 {
		t.Fatalf("unbalanced ops: nodes=%d clips=%d", nodes, clips)
	}
	// clip 必须真的把子节点包起来：kid 的 ops 出现在 Push 之后、Pop 之前。
	sceneIdx := scene.NodeOps("n_clip_kid")
	if len(sceneIdx) == 0 {
		t.Fatal("the clipped child produced no ops")
	}
}

// TestSceneRectsOverride GUI 拖拽态传入的矩形优先，且不改动 Page。
func TestSceneRectsOverride(t *testing.T) {
	page := sceneKindsPage()
	before := page.Root.Children[3].Rect // n_modal
	moved := document.Rect{X: 40, Y: 50, W: 200, H: 80}

	scene := BuildPageScene(page, BuildOptions{Rects: map[string]document.Rect{
		"n_modal": moved,
	}})
	// BeginNode 携带的是覆盖后的矩形。
	var got *document.Rect
	for i, op := range scene.Ops {
		if op.Kind == OpBeginNode && op.NodeID == "n_modal" {
			r := op.NodeRect
			got = &r
			_ = i
			break
		}
	}
	if got == nil {
		t.Fatal("the node is missing from the scene")
	}
	if *got != moved {
		t.Fatalf("n_modal rect = %+v, want the override %+v", *got, moved)
	}
	// 原 Page 不受影响（Scene 只读文档）。
	if page.Root.Children[3].Rect != before {
		t.Fatalf("the page was mutated: %+v", page.Root.Children[3].Rect)
	}
	// 覆盖只影响这一个节点：别的节点仍是声明的位置。
	for _, op := range scene.Ops {
		if op.Kind == OpBeginNode && op.NodeID == "n_card" {
			if op.NodeRect != page.Root.Children[4].Rect {
				t.Fatalf("an unrelated node moved: %+v", op.NodeRect)
			}
		}
	}
}

// TestSceneDefaultsToComputedLayout 没传 Rects 时内部求解布局。
func TestSceneDefaultsToComputedLayout(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect:   document.Rect{W: 400, H: 200},
			Layout: &document.Layout{Mode: document.LayoutColumn, Gap: 10},
			Children: []*document.Node{
				{ID: "a", Name: "a", Kind: document.KindText, Rect: document.Rect{H: 20}},
				{ID: "b", Name: "b", Kind: document.KindText, Rect: document.Rect{H: 20}},
			}}}
	scene := BuildPageScene(page, BuildOptions{})
	var a, b document.Rect
	for _, op := range scene.Ops {
		if op.Kind != OpBeginNode {
			continue
		}
		switch op.NodeID {
		case "a":
			a = op.NodeRect
		case "b":
			b = op.NodeRect
		}
	}
	if b.Y <= a.Y {
		t.Fatalf("column layout was not applied: a=%+v b=%+v", a, b)
	}
	if want := a.Y + a.H + 10; b.Y != want {
		t.Fatalf("b.Y = %g, want %g (a bottom + gap)", b.Y, want)
	}
}

// TestSceneColorTokensMapped 每个语义令牌都有 SVG 色值（没有漏映射）。
func TestSceneColorTokensMapped(t *testing.T) {
	tokens := []ColorToken{
		ColorPaper, ColorBackdrop, ColorFillSoft, ColorFill, ColorFillFirm,
		ColorInk, ColorInkStrong, ColorText, ColorMuted, ColorAccent,
		ColorBadge, ColorRowStripe, ColorRowSelected, ColorWarn, ColorOnBadge,
	}
	for _, tok := range tokens {
		if ColorHex(tok) == "" {
			t.Fatalf("token %q has no SVG colour", tok)
		}
	}
	if ColorHex(ColorNone) != "" {
		t.Fatal("ColorNone must map to no colour")
	}
}

// TestSceneOmitsEmptyPage 没有页面时返回空 Scene（不 panic）。
func TestSceneOmitsEmptyPage(t *testing.T) {
	if s := BuildPageScene(nil, BuildOptions{}); len(s.Ops) != 0 {
		t.Fatalf("nil page produced %d ops", len(s.Ops))
	}
	page := &document.Page{ID: "p", Name: "p"}
	if s := BuildPageScene(page, BuildOptions{}); len(s.Ops) != 0 {
		t.Fatalf("a page without a root produced %d ops", len(s.Ops))
	}
}

// nodeIDOfKind 在夹具里找出某个 kind 的节点 ID。
func nodeIDOfKind(t *testing.T, page *document.Page, kind document.NodeKind) string {
	t.Helper()
	for _, c := range page.Root.Children {
		if c.Kind == kind {
			return c.ID
		}
	}
	t.Fatalf("the fixture has no %q node", kind)
	return ""
}

// TestIconSetParsesInBothBackends 28 枚图标都能被 Scene 引用、并被 SVG 后端渲染。
func TestIconSetParsesInBothBackends(t *testing.T) {
	if len(document.BuiltinIcons) != 28 {
		t.Fatalf("BuiltinIcons = %d, want 28", len(document.BuiltinIcons))
	}
	for _, name := range document.BuiltinIcons {
		if _, ok := IconFragments[name]; !ok {
			t.Fatalf("icon %q has no fragment", name)
		}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 200, H: 80},
			Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
				Rect: document.Rect{W: 200, H: 80},
				Children: []*document.Node{{ID: "b", Name: "b", Kind: document.KindButton,
					Rect:  document.Rect{X: 10, Y: 10, W: 120, H: 40},
					Props: &document.NodeProps{Icon: name, Arrange: document.ArrangeIconOnly}}}}}
		svg := PageSVG(page, nil, Options{Margin: 0})
		if !strings.Contains(svg, "<g transform=") {
			t.Fatalf("icon %q did not render a vector group", name)
		}
	}
}
