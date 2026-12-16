package document

import "testing"

// 动态状态解析的测试：纯文档模型，不涉及 GUI。

// stateFixture 构造一个带状态的面板：
//
//	panel (states: default / empty(Visible=[p_hint], Text="Nothing here yet"))
//	├── p_list
//	└── p_hint
func stateFixture() *Page {
	return &Page{
		ID: "p", Name: "p", Viewport: Viewport{W: 800, H: 600},
		States:      []NodeState{{Name: "default"}, {Name: "loading", Text: "Loading…"}},
		ActiveState: "default",
		Root: &Node{
			ID: "root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 800, H: 600},
			Children: []*Node{
				{
					ID: "panel", Name: "panel", Kind: KindContainer,
					Rect: Rect{W: 400, H: 300},
					States: []NodeState{
						{Name: "default"},
						{Name: "empty", Visible: []string{"p_hint"}, Text: "Nothing here yet"},
					},
					ActiveState: "default",
					Children: []*Node{
						{ID: "p_list", Name: "p_list", Kind: KindList, Rect: Rect{W: 400, H: 200},
							Props: &NodeProps{Items: []string{"a"}}},
						{ID: "p_hint", Name: "p_hint", Kind: KindText, Rect: Rect{W: 400, H: 40},
							Props: &NodeProps{Text: "hint"}},
					},
				},
			},
		},
	}
}

func nodeIDs(nodes []*Node) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out
}

func TestVisibleChildrenWithoutState(t *testing.T) {
	page := stateFixture()
	panel := page.Root.Children[0]

	// 没有状态、或状态名不在定义里：全部子节点可见。
	if got := nodeIDs(VisibleChildren(panel)); len(got) != 2 {
		t.Fatalf("children = %v, want both", got)
	}
	panel.ActiveState = "missing"
	if got := nodeIDs(VisibleChildren(panel)); len(got) != 2 {
		t.Fatalf("unknown state children = %v, want both", got)
	}
}

func TestVisibleChildrenWithState(t *testing.T) {
	page := stateFixture()
	panel := page.Root.Children[0]
	panel.ActiveState = "empty"

	got := nodeIDs(VisibleChildren(panel))
	if len(got) != 1 || got[0] != "p_hint" {
		t.Fatalf("children = %v, want [p_hint]", got)
	}
	// 顺序沿用原文档顺序，而不是 Visible 列表顺序。
	panel.ActiveState = "reordered"
	panel.States = append(panel.States, NodeState{Name: "reordered", Visible: []string{"p_hint", "p_list"}})
	panel.ActiveState = "reordered"
	if got := nodeIDs(VisibleChildren(panel)); len(got) != 2 || got[0] != "p_list" {
		t.Fatalf("children = %v, want document order [p_list p_hint]", got)
	}
}

func TestEffectiveTextOverride(t *testing.T) {
	page := stateFixture()
	panel := page.Root.Children[0]

	if got := EffectiveText(panel); got != "" {
		t.Fatalf("default state text = %q, want empty", got)
	}
	panel.ActiveState = "empty"
	if got := EffectiveText(panel); got != "Nothing here yet" {
		t.Fatalf("override text = %q", got)
	}
	// 状态命中但没有 Text：不覆盖。
	panel.ActiveState = "default"
	if got := EffectiveText(panel); got != "" {
		t.Fatalf("default override = %q, want empty", got)
	}
	// nil 节点安全。
	if got := EffectiveText(nil); got != "" {
		t.Fatalf("nil text = %q", got)
	}
}

func TestEffectiveNodeView(t *testing.T) {
	page := stateFixture()
	panel := page.Root.Children[0]

	view := EffectiveNodeView(panel)
	if !view.Stateful || view.State.Name != "default" || len(view.Children) != 2 || view.Text != "" {
		t.Fatalf("default view = %+v", view)
	}
	if view.Node != panel {
		t.Fatal("view.Node must be the original node")
	}

	panel.ActiveState = "empty"
	view = EffectiveNodeView(panel)
	if !view.Stateful || view.Text != "Nothing here yet" {
		t.Fatalf("empty view = %+v", view)
	}
	if len(view.Children) != 1 || view.Children[0].ID != "p_hint" {
		t.Fatalf("empty children = %v", nodeIDs(view.Children))
	}

	// 无状态节点的视图是"原样"。
	leaf := EffectiveNodeView(panel.Children[0])
	if leaf.Stateful || len(leaf.Children) != 0 || leaf.Node == nil {
		t.Fatalf("leaf view = %+v", leaf)
	}

	if got := EffectiveNodeView(nil); got.Node != nil || got.Stateful {
		t.Fatalf("nil view = %+v", got)
	}
}

func TestActivePageState(t *testing.T) {
	page := stateFixture()

	state, ok := ActivePageState(page)
	if !ok || state.Name != "default" {
		t.Fatalf("page state = %+v ok=%v", state, ok)
	}

	page.ActiveState = "loading"
	state, ok = ActivePageState(page)
	if !ok || state.Text != "Loading…" {
		t.Fatalf("loading state = %+v ok=%v", state, ok)
	}

	page.ActiveState = "unknown"
	if _, ok := ActivePageState(page); ok {
		t.Fatal("unknown page state must not resolve")
	}
	if _, ok := ActivePageState(nil); ok {
		t.Fatal("nil page must not resolve")
	}
	page.ActiveState = ""
	if _, ok := ActivePageState(page); ok {
		t.Fatal("empty active state must not resolve")
	}
}

func TestActiveNodeState(t *testing.T) {
	page := stateFixture()
	panel := page.Root.Children[0]
	if _, ok := ActiveNodeState(panel); !ok {
		t.Fatal("panel should have an active state")
	}
	if _, ok := ActiveNodeState(page.Root.Children[0].Children[0]); ok {
		t.Fatal("a leaf has no states")
	}
}
