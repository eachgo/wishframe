package document

import (
	"math"
	"strings"
	"testing"
)

// TestValidateRejectsDeepTrees 嵌套超过上限的树被拒绝（B-02）。
func TestValidateRejectsDeepTrees(t *testing.T) {
	root := &Node{ID: "n0", Name: "n0", Kind: KindContainer,
		Rect: Rect{W: 100, H: 100}}
	cur := root
	for i := 1; i <= MaxNodeDepth; i++ {
		child := &Node{ID: nodeID(i), Name: nodeName(i), Kind: KindContainer,
			Rect: Rect{W: 100, H: 100}}
		cur.Children = []*Node{child}
		cur = child
	}
	doc := docWithRoot(t, root)
	if err := doc.Validate(); err == nil {
		t.Fatalf("a tree of depth %d was accepted", MaxNodeDepth+1)
	} else if !strings.Contains(err.Error(), "nests deeper") {
		t.Fatalf("error = %v", err)
	}

	// 恰好在上限内（根算第 1 层）：通过。
	root2 := &Node{ID: "n0", Name: "n0", Kind: KindContainer, Rect: Rect{W: 100, H: 100}}
	cur = root2
	for i := 1; i < MaxNodeDepth; i++ {
		child := &Node{ID: nodeID(i), Name: nodeName(i), Kind: KindContainer,
			Rect: Rect{W: 100, H: 100}}
		cur.Children = []*Node{child}
		cur = child
	}
	if err := docWithRoot(t, root2).Validate(); err != nil {
		t.Fatalf("depth %d was rejected: %v", MaxNodeDepth, err)
	}
}

// TestValidateRejectsNonFiniteNumbers NaN / Inf 不能进文档（B-02）。
func TestValidateRejectsNonFiniteNumbers(t *testing.T) {
	bad := []struct {
		name string
		mut  func(*Document)
		want string
	}{
		{"viewport NaN", func(d *Document) { d.Pages[0].Viewport.W = math.NaN() }, "non-finite viewport"},
		{"viewport Inf", func(d *Document) { d.Pages[0].Viewport.H = math.Inf(1) }, "non-finite viewport"},
		{"rect NaN", func(d *Document) { d.Pages[0].Root.Children[0].Rect.X = math.NaN() }, "non-finite rect"},
		{"rect Inf", func(d *Document) { d.Pages[0].Root.Children[0].Rect.W = math.Inf(-1) }, "non-finite rect"},
		{"layout gap Inf", func(d *Document) {
			d.Pages[0].Root.Layout = &Layout{Mode: LayoutColumn, Gap: math.Inf(1)}
		}, "non-finite layout"},
		{"placement offset NaN", func(d *Document) {
			d.Pages[0].Root.Children[0].Placement = &PlacementSpec{OffsetX: math.NaN()}
		}, "non-finite placement"},
		{"placement pct Inf", func(d *Document) {
			v := math.Inf(1)
			d.Pages[0].Root.Children[0].Placement = &PlacementSpec{WPct: &v}
		}, "non-finite placement"},
	}
	for _, tc := range bad {
		doc := baseDoc(t)
		tc.mut(doc)
		err := doc.Validate()
		if err == nil {
			t.Fatalf("%s: accepted", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error = %q, want %q", tc.name, err, tc.want)
		}
	}

	// 正常数值照常通过。
	if err := baseDoc(t).Validate(); err != nil {
		t.Fatalf("a valid document was rejected: %v", err)
	}
}

// ── 小工具 ─────────────────────────────────────────────────────────────────

func nodeID(i int) string   { return "n" + itoaDoc(i) }
func nodeName(i int) string { return "n" + itoaDoc(i) }

func itoaDoc(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// baseDoc 是一份合法的一页一节点文档。
func baseDoc(t *testing.T) *Document {
	t.Helper()
	return docWithRoot(t, &Node{ID: "n_root", Name: "root", Kind: KindContainer,
		Rect: Rect{W: 400, H: 300},
		Children: []*Node{
			{ID: "n_text", Name: "text", Kind: KindText, Rect: Rect{X: 10, Y: 10, W: 100, H: 20}},
		}})
}

// docWithRoot 把 root 装进一份单页文档。
func docWithRoot(t *testing.T, root *Node) *Document {
	t.Helper()
	doc := NewDocument("limits")
	doc.Pages = []Page{{
		ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300}, Root: root,
	}}
	return doc
}
