package document

import "testing"

// pageStateOverlapDoc 两页：一页无状态（两个重叠子容器），一页带 active_state
// only_base 只显示 n_a。
func pageStateOverlapDoc() *Document {
	base := func() []Page {
		return []Page{{
			ID: "p_1", Name: "t1", Viewport: Viewport{W: 320, H: 200},
			Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
				Rect: Rect{W: 320, H: 200},
				Children: []*Node{
					{ID: "n_a", Name: "base", Kind: KindContainer, Rect: Rect{W: 320, H: 200}},
					{ID: "n_b", Name: "variant", Kind: KindContainer, Rect: Rect{W: 320, H: 200}},
				}},
		}}
	}
	doc := &Document{SchemaVersion: SchemaVersion, Pages: base()}
	doc.Pages = append(doc.Pages, Page{
		ID: "p_2", Name: "t2", Viewport: Viewport{W: 320, H: 200},
		States:      []NodeState{{Name: "only_base", Visible: []string{"n_a"}}},
		ActiveState: "only_base",
		Root: &Node{ID: "n_root2", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 320, H: 200},
			Children: []*Node{
				{ID: "n_a2", Name: "base", Kind: KindContainer, Rect: Rect{W: 320, H: 200}},
				{ID: "n_b2", Name: "variant", Kind: KindContainer, Rect: Rect{W: 320, H: 200}},
			}},
	})
	return doc
}

// TestCheckOverlapsHonorsPageActiveState P1-2：被页面 active_state 隐藏的变体
// 不参与当前态的重叠报错；没有状态时仍然报。
func TestCheckOverlapsHonorsPageActiveState(t *testing.T) {
	doc := pageStateOverlapDoc()
	set, err := CheckPages(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[IssueOverlaps]; n == 0 {
		t.Fatal("a page without states should still report the overlap")
	}
	if n := set.Pages[1].Counts[IssueOverlaps]; n != 0 {
		t.Fatalf("active_state=only_base still reported %d overlaps: %+v",
			n, set.Pages[1].Issues)
	}
	// 页面状态隐藏的节点也不该报 out_of_viewport 之类的逐节点诊断。
	for _, is := range set.Pages[1].Issues {
		if is.NodeID == "n_b2" {
			t.Fatalf("hidden variant got a diagnostic: %+v", is)
		}
	}
}

// TestCheckOverlapsHonorsNodeActiveState 节点级 active_state 同样生效。
func TestCheckOverlapsHonorsNodeActiveState(t *testing.T) {
	doc := NewDocument("node state")
	doc.Pages = []Page{{
		ID: "p_1", Name: "t", Viewport: Viewport{W: 320, H: 200},
		Root: &Node{ID: "root", Name: "root", Kind: KindContainer, Rect: Rect{W: 320, H: 200},
			Children: []*Node{{
				ID: "box", Name: "box", Kind: KindContainer, Rect: Rect{W: 320, H: 200},
				States:      []NodeState{{Name: "only_a", Visible: []string{"a"}}},
				ActiveState: "only_a",
				Children: []*Node{
					{ID: "a", Name: "a", Kind: KindContainer, Rect: Rect{W: 100, H: 100}},
					{ID: "b", Name: "b", Kind: KindContainer, Rect: Rect{W: 100, H: 100}},
				},
			}}},
	}}
	report := CheckPage(&doc.Pages[0])
	if n := report.Counts[IssueOverlaps]; n != 0 {
		t.Fatalf("node active_state did not suppress overlaps: %+v", report.Issues)
	}
}
