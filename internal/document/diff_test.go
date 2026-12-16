package document

import (
	"reflect"
	"testing"
)

func diffFixture(t *testing.T) *Document {
	t.Helper()
	doc := NewDocument("Diff Fixture")
	doc.Revision = 7
	doc.Pages = []Page{{
		ID:       "p_main",
		Name:     "main_window",
		Viewport: Viewport{W: 1200, H: 800},
		Root: &Node{
			ID: "n_root", Name: "window_root", Kind: KindContainer,
			Rect: Rect{W: 1200, H: 800},
			Children: []*Node{
				{
					ID: "n_tb", Name: "top_toolbar", Kind: KindToolbar,
					Rect:  Rect{X: 0, Y: 0, W: 1200, H: 44},
					Props: &NodeProps{Items: []string{"Open", "Save"}},
				},
				{
					ID: "n_body", Name: "workspace_split", Kind: KindSplitPane,
					Rect:   Rect{X: 0, Y: 44, W: 1200, H: 756},
					Layout: &Layout{Mode: LayoutRow, Gap: 0},
					Props:  &NodeProps{Direction: "horizontal", Ratio: 0.22},
					Children: []*Node{
						{
							ID: "n_tree", Name: "sidebar_tree", Kind: KindTree,
							Rect:  Rect{X: 0, Y: 44, W: 264, H: 756},
							Props: &NodeProps{Label: "Outline"},
						},
						{
							ID: "n_canvas", Name: "editor_canvas", Kind: KindPlaceholder,
							Rect:  Rect{X: 264, Y: 44, W: 936, H: 756},
							Props: &NodeProps{Label: "Main Viewport", Ref: "docs/design.md#canvas"},
						},
					},
				},
			},
		},
	}}
	doc.Annotations = []Annotation{
		{
			ID: "a_0001", Target: AnnotationTarget{NodeID: "n_body"},
			Author: AuthorHuman, Kind: AnnotationBehavior, Body: "双击重命名", Status: StatusOpen,
		},
		{
			ID: "a_0002", Target: AnnotationTarget{NodeID: "n_canvas"},
			Author: AuthorAgent, Kind: AnnotationQuestion, Body: "画布要不要网格？", Status: StatusOpen,
		},
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("diff fixture invalid: %v", err)
	}
	return doc
}

// mutated 在 diffFixture 之上施加一组覆盖全部变更类型的改动。
func mutated(t *testing.T, before *Document) *Document {
	t.Helper()
	after := before.Clone()
	after.Revision = 8
	root := after.Pages[0].Root
	toolbar := root.Children[0]
	split := root.Children[1]

	// 改名 + props 变更
	toolbar.Name = "main_toolbar"
	toolbar.Props = &NodeProps{Items: []string{"Open", "Save", "Export"}}

	// 移动（split 整体下移）
	split.Rect.Y = 50

	// 删除 sidebar_tree，把它从 split 的孩子里摘掉
	split.Children = append([]*Node{}, split.Children[1:]...)

	// 重挂载 + 缩放 + 状态变更
	canvas := split.Children[0]
	canvas.Rect.W = 900
	canvas.States = []NodeState{{Name: "empty", Text: "No document open"}}
	canvas.ActiveState = "empty"
	root.Children = append(root.Children, canvas)
	split.Children = nil

	// 新增节点
	root.Children = append(root.Children, &Node{
		ID: "n_0001", Name: "status_bar", Kind: KindStatusbar,
		Rect: Rect{X: 0, Y: 770, W: 1200, H: 30},
	})

	// 批注：解决 a_0001，删除 a_0002，新增 a_0003
	after.Annotations[0].Status = StatusResolved
	after.Annotations = after.Annotations[:1]
	y := 12.0
	after.Annotations = append(after.Annotations, Annotation{
		ID:     "a_0003",
		Target: AnnotationTarget{PageID: "p_main", X: &y, Y: &y},
		Author: AuthorAgent, Kind: AnnotationConstraint, Body: "至少保留 44px 顶部栏", Status: StatusOpen,
	})

	if err := after.Validate(); err != nil {
		t.Fatalf("mutated document invalid: %v", err)
	}
	return after
}

func TestDiffDetectsEveryNodeChange(t *testing.T) {
	before := diffFixture(t)
	after := mutated(t, before)
	diff := Diff(before, after)

	if diff.BeforeRevision != 7 || diff.AfterRevision != 8 {
		t.Errorf("revisions = %d→%d, want 7→8", diff.BeforeRevision, diff.AfterRevision)
	}
	if diff.IsEmpty() {
		t.Fatal("diff should not be empty")
	}

	changed := map[string]NodeDiff{}
	for _, nd := range diff.ChangedNodes {
		changed[nd.ID] = nd
	}
	added := map[string]NodeDiff{}
	for _, nd := range diff.AddedNodes {
		added[nd.ID] = nd
	}
	deleted := map[string]NodeDiff{}
	for _, nd := range diff.RemovedNodes {
		deleted[nd.ID] = nd
	}

	tb, ok := changed["n_tb"]
	if !ok {
		t.Fatalf("top_toolbar missing from changed nodes: %+v", diff.ChangedNodes)
	}
	if !tb.Renamed || tb.BeforeName != "top_toolbar" || tb.Name != "main_toolbar" {
		t.Errorf("toolbar rename not detected: %+v", tb)
	}
	if !tb.PropsChanged || tb.BeforeProps == nil || len(tb.Props.Items) != 3 {
		t.Errorf("toolbar props change not detected: %+v", tb)
	}

	split, ok := changed["n_body"]
	if !ok {
		t.Fatalf("workspace_split missing from changed nodes")
	}
	if !split.Moved || split.Resized {
		t.Errorf("split should be moved but not resized: %+v", split)
	}
	if split.BeforeRect == nil || split.BeforeRect.Y != 44 || split.Rect.Y != 50 {
		t.Errorf("split before/after rect wrong: %+v", split)
	}

	canvas, ok := changed["n_canvas"]
	if !ok {
		t.Fatalf("editor_canvas missing from changed nodes")
	}
	if !canvas.Reparented || canvas.BeforeParentID != "n_body" || canvas.ParentID != "n_root" {
		t.Errorf("canvas reparent not detected: %+v", canvas)
	}
	if !canvas.Resized || canvas.Moved {
		t.Errorf("canvas should be resized but not moved: %+v", canvas)
	}
	if !canvas.StatesChanged || canvas.ActiveState != "empty" || len(canvas.States) != 1 {
		t.Errorf("canvas state change not detected: %+v", canvas)
	}

	st, ok := added["n_0001"]
	if !ok || st.Kind != KindStatusbar || st.ParentID != "n_root" || st.Rect == nil {
		t.Errorf("status bar addition not detected: %+v", st)
	}

	gone, ok := deleted["n_tree"]
	if !ok || gone.Name != "sidebar_tree" || gone.ParentID != "n_body" {
		t.Errorf("sidebar_tree removal not detected: %+v", gone)
	}

	// 未被触碰的节点不应出现在任何变更列表里。
	if _, ok := changed["n_root"]; ok {
		t.Error("untouched root must not be reported as changed")
	}
}

func TestDiffDetectsAnnotationChanges(t *testing.T) {
	before := diffFixture(t)
	after := mutated(t, before)
	diff := Diff(before, after)

	if len(diff.AddedAnnotations) != 1 || diff.AddedAnnotations[0].ID != "a_0003" {
		t.Fatalf("added annotations = %+v", diff.AddedAnnotations)
	}
	if len(diff.RemovedAnnotations) != 1 || diff.RemovedAnnotations[0].ID != "a_0002" {
		t.Fatalf("removed annotations = %+v", diff.RemovedAnnotations)
	}
	if len(diff.ChangedAnnotations) != 1 {
		t.Fatalf("changed annotations = %+v", diff.ChangedAnnotations)
	}
	ad := diff.ChangedAnnotations[0]
	if ad.ID != "a_0001" || !ad.StatusChanged || ad.BeforeStatus != StatusOpen || ad.Status != StatusResolved {
		t.Errorf("annotation resolution not detected: %+v", ad)
	}
	if ad.BodyChanged {
		t.Errorf("body should be unchanged: %+v", ad)
	}
}

func TestDiffChangedNodeIDs(t *testing.T) {
	before := diffFixture(t)
	after := mutated(t, before)
	diff := Diff(before, after)

	got := diff.ChangedNodeIDs()
	want := []string{"n_0001", "n_tree", "n_tb", "n_body", "n_canvas"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedNodeIDs = %v, want %v", got, want)
	}

	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("duplicate id %q in ChangedNodeIDs", id)
		}
		seen[id] = true
	}
}

func TestDiffIsDeterministic(t *testing.T) {
	before := diffFixture(t)
	after := mutated(t, before)
	first := Diff(before, after)
	for i := 0; i < 5; i++ {
		if got := Diff(before, after); !reflect.DeepEqual(got, first) {
			t.Fatalf("diff #%d differs from the first run", i)
		}
	}
}

func TestDiffNoChanges(t *testing.T) {
	before := diffFixture(t)
	if diff := Diff(before, before.Clone()); !diff.IsEmpty() {
		t.Fatalf("clone should produce an empty diff, got %+v", diff)
	}
	if ids := Diff(before, before.Clone()).ChangedNodeIDs(); len(ids) != 0 {
		t.Fatalf("ChangedNodeIDs on identical docs = %v", ids)
	}
}

func TestDiffNilSafety(t *testing.T) {
	doc := diffFixture(t)
	created := Diff(nil, doc)
	if len(created.AddedNodes) != 5 || len(created.AddedAnnotations) != 2 {
		t.Fatalf("Diff(nil, doc) added %d nodes / %d annotations", len(created.AddedNodes), len(created.AddedAnnotations))
	}
	destroyed := Diff(doc, nil)
	if len(destroyed.RemovedNodes) != 5 || len(destroyed.RemovedAnnotations) != 2 {
		t.Fatalf("Diff(doc, nil) removed %d nodes / %d annotations", len(destroyed.RemovedNodes), len(destroyed.RemovedAnnotations))
	}
	if !Diff(nil, nil).IsEmpty() {
		t.Error("Diff(nil, nil) must be empty")
	}
}

func TestDiffLayoutChange(t *testing.T) {
	before := diffFixture(t)
	after := before.Clone()
	after.Pages[0].Root.Children[1].Layout.Gap = 12

	diff := Diff(before, after)
	if len(diff.ChangedNodes) != 1 {
		t.Fatalf("changed nodes = %+v", diff.ChangedNodes)
	}
	nd := diff.ChangedNodes[0]
	if !nd.LayoutChanged || nd.Layout.Gap != 12 || nd.BeforeLayout.Gap != 0 {
		t.Fatalf("layout change not detected: %+v", nd)
	}
}

// ── M4：placement 与 layout v2 字段纳入变更检测 ──────────────────────────────

func TestDiffTracksPlacementAndLayoutV2(t *testing.T) {
	before := diffFixture(t)

	after := before.Clone()
	after.Revision = before.Revision + 1
	page, _ := after.FindPage("p_main")
	root := page.Root
	root.Layout = &Layout{Mode: LayoutRow, Justify: JustifySpaceBetween, Clip: true}
	node, ok := page.FindNodeByName("sidebar_tree")
	if !ok {
		t.Fatal("fixture node missing")
	}
	node.Placement = &PlacementSpec{
		Position: PlacementOverlay, Anchor: AnchorCenterRight,
		WMode: SizePercent, WPct: f64(120), OffsetX: 12,
	}

	d := Diff(before, after)

	var rootDiff *NodeDiff
	var nodeDiff *NodeDiff
	for i := range d.ChangedNodes {
		switch d.ChangedNodes[i].ID {
		case root.ID:
			rootDiff = &d.ChangedNodes[i]
		case node.ID:
			nodeDiff = &d.ChangedNodes[i]
		}
	}
	if rootDiff == nil {
		t.Fatalf("root layout change missing from the diff: %+v", d.ChangedNodes)
	}
	if !rootDiff.LayoutChanged {
		t.Fatal("layout change not flagged")
	}
	if rootDiff.Layout == nil || rootDiff.Layout.Justify != JustifySpaceBetween || !rootDiff.Layout.Clip {
		t.Fatalf("layout after = %+v", rootDiff.Layout)
	}
	// 夹具里的根节点原本没有 layout，因此变更前应当为空。
	if rootDiff.BeforeLayout != nil {
		t.Fatalf("layout before = %+v, want nil", rootDiff.BeforeLayout)
	}

	if nodeDiff == nil {
		t.Fatalf("placement change missing from the diff: %+v", d.ChangedNodes)
	}
	if !nodeDiff.PlacementChanged {
		t.Fatal("placement change not flagged")
	}
	if nodeDiff.Placement == nil || *nodeDiff.Placement.WPct != 120 {
		t.Fatalf("placement after = %+v", nodeDiff.Placement)
	}
	if nodeDiff.BeforePlacement != nil {
		t.Fatalf("placement before = %+v, want nil", nodeDiff.BeforePlacement)
	}

	// 把 placement 撤掉也算一次变更。
	back := after.Clone()
	back.Revision++
	page2, _ := back.FindPage("p_main")
	n2, _ := page2.FindNode(node.ID)
	n2.Placement = nil
	d2 := Diff(after, back)
	found := false
	for _, nd := range d2.ChangedNodes {
		if nd.ID == node.ID {
			found = true
			if !nd.PlacementChanged || nd.Placement != nil {
				t.Fatalf("clearing placement = %+v", nd)
			}
		}
	}
	if !found {
		t.Fatal("clearing the placement was not reported")
	}
}
