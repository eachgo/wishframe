package document

import (
	"strings"
	"testing"
)

// flowDoc 造两页：首页有两个按钮分别指向 p_b 与不存在的 p_ghost，详情页返回首页。
func flowDoc() *Document {
	return &Document{
		SchemaVersion: SchemaVersion,
		Pages: []Page{
			{ID: "p_a", Name: "首页", Viewport: Viewport{W: 800, H: 600},
				Root: &Node{ID: "n_a", Name: "a_root", Kind: KindContainer,
					Rect: Rect{W: 800, H: 600},
					Children: []*Node{
						{ID: "n_go", Name: "go_b", Kind: KindButton,
							Rect:  Rect{X: 10, Y: 10, W: 100, H: 30},
							Props: &NodeProps{Label: "去详情", LinkPage: "p_b"}},
						{ID: "n_ghost", Name: "go_ghost", Kind: KindButton,
							Rect:  Rect{X: 10, Y: 50, W: 100, H: 30},
							Props: &NodeProps{Label: "去火星", LinkPage: "p_missing"}},
					}}},
			{ID: "p_b", Name: "详情页", Viewport: Viewport{W: 800, H: 600},
				Root: &Node{ID: "n_b", Name: "b_root", Kind: KindContainer,
					Rect: Rect{W: 800, H: 600},
					Children: []*Node{
						{ID: "n_back", Name: "back", Kind: KindButton,
							Rect:  Rect{X: 10, Y: 10, W: 100, H: 30},
							Props: &NodeProps{Label: "返回", LinkPage: "p_a"}},
					}}},
		},
	}
}

// TestBuildFlowBasics 节点、边、断链、入度与入口。
func TestBuildFlowBasics(t *testing.T) {
	g := BuildFlow(flowDoc())
	if len(g.Pages) != 2 {
		t.Fatalf("pages = %d", len(g.Pages))
	}
	if !g.Pages[0].IsFirst || g.Pages[1].IsFirst {
		t.Fatalf("IsFirst = %v / %v", g.Pages[0].IsFirst, g.Pages[1].IsFirst)
	}
	if g.Pages[0].WidgetCount != 3 || g.Pages[1].WidgetCount != 2 {
		t.Fatalf("widget counts = %d / %d", g.Pages[0].WidgetCount, g.Pages[1].WidgetCount)
	}
	if len(g.Edges) != 2 {
		t.Fatalf("edges = %+v", g.Edges)
	}
	// 边按页面顺序 + 先序：首页那条在前。
	if g.Edges[0].FromPage != "p_a" || g.Edges[0].ToPage != "p_b" ||
		g.Edges[0].Trigger != "去详情" {
		t.Fatalf("first edge = %+v", g.Edges[0])
	}
	if g.Edges[1].FromPage != "p_b" || g.Edges[1].ToPage != "p_a" {
		t.Fatalf("second edge = %+v", g.Edges[1])
	}
	if len(g.Broken) != 1 || g.Broken[0].Target != "p_missing" ||
		g.Broken[0].FromNode != "n_ghost" {
		t.Fatalf("broken = %+v", g.Broken)
	}
	// 环路：两页入度都是 1，因此没有入口也没有孤儿。
	if len(g.Entries) != 0 {
		t.Fatalf("entries = %v, want none (a cycle)", g.Entries)
	}
	if len(g.Orphans) != 0 {
		t.Fatalf("orphans = %v", g.Orphans)
	}
}

// TestBuildFlowEmpty 空文档不 panic，切片是空而不是 nil。
func TestBuildFlowEmpty(t *testing.T) {
	for _, doc := range []*Document{nil, NewDocument("empty")} {
		g := BuildFlow(doc)
		if g.Pages == nil || g.Edges == nil || g.Broken == nil ||
			g.Entries == nil || g.Orphans == nil {
			t.Fatalf("nil slice in %+v", g)
		}
		if len(g.Pages) != 0 {
			t.Fatalf("pages = %d", len(g.Pages))
		}
		if !strings.Contains(g.Mermaid(), "flowchart LR") {
			t.Fatal("mermaid output lacks the header")
		}
	}
}

// TestBuildFlowSinglePageNoLinks 单页且没有跳转：它是入口，不是孤儿。
func TestBuildFlowSinglePageNoLinks(t *testing.T) {
	doc := NewDocument("one")
	doc.Pages = []Page{{ID: "p_only", Name: "only", Viewport: Viewport{W: 400, H: 300},
		Root: &Node{ID: "n_1", Name: "root", Kind: KindContainer, Rect: Rect{W: 400, H: 300}}}}
	g := BuildFlow(doc)
	if len(g.Pages) != 1 || g.Pages[0].InDegree != 0 || g.Pages[0].OutDegree != 0 {
		t.Fatalf("page = %+v", g.Pages)
	}
	if len(g.Entries) != 1 || g.Entries[0] != "p_only" {
		t.Fatalf("entries = %v", g.Entries)
	}
	if len(g.Orphans) != 0 {
		t.Fatalf("the first page must not be reported as an orphan: %v", g.Orphans)
	}
}

// TestBuildFlowOrphans 没人指向、也不是首屏的页面是孤儿。
func TestBuildFlowOrphans(t *testing.T) {
	doc := flowDoc()
	doc.Pages = append(doc.Pages, Page{ID: "p_island", Name: "孤岛",
		Viewport: Viewport{W: 400, H: 300},
		Root:     &Node{ID: "n_i", Name: "root", Kind: KindContainer, Rect: Rect{W: 400, H: 300}}})
	g := BuildFlow(doc)
	if len(g.Orphans) != 1 || g.Orphans[0] != "p_island" {
		t.Fatalf("orphans = %v", g.Orphans)
	}
	// 首屏有入边时 orphan 仍然为空（正常情况）。
	doc2 := flowDoc()
	g2 := BuildFlow(doc2)
	if len(g2.Orphans) != 0 {
		t.Fatalf("orphans = %v", g2.Orphans)
	}
}

// TestBuildFlowSameTargetTwice 同一页里两个按钮指向同一目标：两条边，入度 2。
func TestBuildFlowSameTargetTwice(t *testing.T) {
	doc := flowDoc()
	page := &doc.Pages[0]
	page.Root.Children = append(page.Root.Children, &Node{
		ID: "n_go2", Name: "go_b2", Kind: KindButton,
		Rect:  Rect{X: 10, Y: 90, W: 100, H: 30},
		Props: &NodeProps{Label: "也去详情", LinkPage: "p_b"},
	})
	g := BuildFlow(doc)
	if len(g.Edges) != 3 {
		t.Fatalf("edges = %d, want 3", len(g.Edges))
	}
	// 目标页入度 2（两条来自首页）+ 0（详情页自己不被自己指）。
	if g.Pages[1].InDegree != 2 {
		t.Fatalf("in-degree = %d, want 2", g.Pages[1].InDegree)
	}
}

// TestFlowMermaidIsDeterministic 同一份文档两次输出的字节完全一致。
func TestFlowMermaidIsDeterministic(t *testing.T) {
	a := BuildFlow(flowDoc()).Mermaid()
	b := BuildFlow(flowDoc()).Mermaid()
	if a != b {
		t.Fatalf("mermaid output differs:\n%s\n---\n%s", a, b)
	}
	if !strings.HasPrefix(a, "flowchart LR\n") {
		t.Fatalf("header = %q", strings.SplitN(a, "\n", 2)[0])
	}
	// 页面节点与边都在。
	for _, want := range []string{"p_a[", "p_b[", "p_a -->|去详情| p_b", "p_b -->|返回| p_a"} {
		if !strings.Contains(a, want) {
			t.Fatalf("mermaid lacks %q:\n%s", want, a)
		}
	}
	// 断链用虚线，并且标出"不存在"。
	if !strings.Contains(a, "-.->") || !strings.Contains(a, "不存在") {
		t.Fatalf("broken link is not marked:\n%s", a)
	}
}

// TestFlowMermaidEscapesLabels 标签里的引号与方括号不能破坏语法。
func TestFlowMermaidEscapesLabels(t *testing.T) {
	doc := flowDoc()
	doc.Pages[0].Name = `首页 "[v2]"`
	doc.Pages[0].Root.Children[0].Props.Label = `去"详情"|真的`
	out := BuildFlow(doc).Mermaid()
	for _, bad := range []string{`[v2]`, `去"详情"`} {
		if strings.Contains(out, bad) {
			t.Fatalf("mermaid kept an unsafe label %q:\n%s", bad, out)
		}
	}
}

// TestFilterFlow 过滤只保留与某页相关的边与断链，节点集合不变。
func TestFilterFlow(t *testing.T) {
	g := BuildFlow(flowDoc())
	f := g.FilterFlow("p_b")
	if len(f.Pages) != len(g.Pages) {
		t.Fatalf("filter changed the node set: %d", len(f.Pages))
	}
	if len(f.Edges) != 2 {
		t.Fatalf("edges for p_b = %+v", f.Edges)
	}
	if len(f.Broken) != 0 {
		t.Fatalf("broken for p_b = %+v (that link starts on p_a)", f.Broken)
	}
	f2 := g.FilterFlow("p_a")
	if len(f2.Broken) != 1 {
		t.Fatalf("broken for p_a = %+v", f2.Broken)
	}
	if got := g.FilterFlow(""); len(got.Edges) != len(g.Edges) {
		t.Fatal("an empty filter should not change anything")
	}
}
