package document

import (
	"reflect"
	"testing"
)

func TestSpatialHint(t *testing.T) {
	vp := Viewport{W: 1200, H: 800}
	cases := []struct {
		name string
		rect Rect
		want string
	}{
		{"full page root", Rect{X: 0, Y: 0, W: 1200, H: 800}, SpatialFullPage},
		{"top bar", Rect{X: 0, Y: 0, W: 1200, H: 44}, SpatialTopBar},
		{"bottom bar", Rect{X: 0, Y: 760, W: 1200, H: 40}, SpatialBottomBar},
		{"left sidebar", Rect{X: 0, Y: 44, W: 264, H: 716}, SpatialLeftSidebar},
		{"right sidebar", Rect{X: 936, Y: 44, W: 264, H: 716}, SpatialRightSidebar},
		{"top left", Rect{X: 24, Y: 60, W: 200, H: 100}, SpatialTopLeft},
		{"top center", Rect{X: 500, Y: 60, W: 200, H: 100}, SpatialTopCenter},
		{"top right", Rect{X: 960, Y: 60, W: 200, H: 100}, SpatialTopRight},
		{"center left", Rect{X: 40, Y: 300, W: 180, H: 200}, SpatialCenterLeft},
		{"center", Rect{X: 500, Y: 380, W: 200, H: 60}, SpatialCenter},
		{"center right", Rect{X: 1000, Y: 300, W: 160, H: 200}, SpatialCenterRight},
		{"bottom left", Rect{X: 20, Y: 700, W: 200, H: 80}, SpatialBottomLeft},
		{"bottom center", Rect{X: 520, Y: 700, W: 200, H: 80}, SpatialBottomCenter},
		{"bottom right", Rect{X: 1000, Y: 700, W: 180, H: 80}, SpatialBottomRight},
		{"small button in the middle", Rect{X: 620, Y: 400, W: 90, H: 32}, SpatialCenter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SpatialHint(tc.rect, vp); got != tc.want {
				t.Errorf("SpatialHint(%+v) = %q, want %q", tc.rect, got, tc.want)
			}
		})
	}
}

func TestSpatialHintInvalidViewport(t *testing.T) {
	for _, vp := range []Viewport{{}, {W: 0, H: 800}, {W: 1200, H: -1}} {
		if got := SpatialHint(Rect{X: 0, Y: 0, W: 10, H: 10}, vp); got != SpatialUnknown {
			t.Errorf("SpatialHint with viewport %+v = %q, want %q", vp, got, SpatialUnknown)
		}
	}
}

func TestSpatialHintIsScaleInvariant(t *testing.T) {
	rect := Rect{X: 0, Y: 0, W: 300, H: 44}
	vp := Viewport{W: 1200, H: 800}
	half := Viewport{W: 600, H: 400}
	oneAndHalf := Rect{X: 0, Y: 0, W: 450, H: 22}
	if a, b, c := SpatialHint(rect, vp), SpatialHint(Rect{X: 0, Y: 0, W: 150, H: 22}, half), SpatialHint(oneAndHalf, vp); a != b || a != c {
		t.Fatalf("hint should be scale invariant: %q %q %q", a, b, c)
	}
}

func TestBuildPageTree(t *testing.T) {
	doc := testDoc(t)
	page, _ := doc.FindPage("p_main")
	tree := BuildPageTree(page, doc.Annotations)

	if tree.ID != "n_root" || tree.Name != "window_root" {
		t.Fatalf("root tree node = %+v", tree)
	}
	if tree.SpatialHint != SpatialFullPage {
		t.Errorf("root spatial hint = %q, want %q", tree.SpatialHint, SpatialFullPage)
	}
	if len(tree.Children) != 2 {
		t.Fatalf("root has %d children, want 2", len(tree.Children))
	}
	tb, treeNode := tree.Children[0], tree.Children[1]
	if tb.SpatialHint != SpatialTopBar {
		t.Errorf("toolbar hint = %q, want %q", tb.SpatialHint, SpatialTopBar)
	}
	if treeNode.SpatialHint != SpatialLeftSidebar {
		t.Errorf("tree hint = %q, want %q", treeNode.SpatialHint, SpatialLeftSidebar)
	}
	if treeNode.AnnotationCount != 1 {
		t.Errorf("sidebar_tree annotation count = %d, want 1", treeNode.AnnotationCount)
	}
	if tb.AnnotationCount != 0 {
		t.Errorf("toolbar annotation count = %d, want 0", tb.AnnotationCount)
	}
	if tb.Rect != (Rect{X: 0, Y: 0, W: 1200, H: 44}) {
		t.Errorf("toolbar rect = %+v", tb.Rect)
	}
}

func TestBuildPageTreeNilPage(t *testing.T) {
	tree := BuildPageTree(nil, nil)
	if tree.SpatialHint != SpatialUnknown || tree.Kind != KindContainer {
		t.Fatalf("nil page tree = %+v", tree)
	}
}

func TestBuildSummary(t *testing.T) {
	doc := testDoc(t)
	sum := BuildSummary(doc)

	if sum.Revision != 3 || sum.Title != "Test Prototype" {
		t.Fatalf("summary header = %+v", sum)
	}
	if !reflect.DeepEqual(sum.DesignRefs, []string{"docs/design.md"}) {
		t.Errorf("DesignRefs = %v", sum.DesignRefs)
	}
	if sum.PageCount != 1 || len(sum.Pages) != 1 {
		t.Fatalf("page counts = %d/%d", sum.PageCount, len(sum.Pages))
	}
	if sum.NodeCount != 3 {
		t.Errorf("NodeCount = %d, want 3", sum.NodeCount)
	}
	if sum.AnnotationCount != 1 || sum.OpenAnnotationCount != 1 {
		t.Errorf("annotation counts = %d/%d, want 1/1", sum.AnnotationCount, sum.OpenAnnotationCount)
	}
	ps := sum.Pages[0]
	if ps.ID != "p_main" || ps.Name != "main_window" || ps.Viewport.W != 1200 {
		t.Errorf("page summary = %+v", ps)
	}
	if ps.NodeCount != 3 || ps.AnnotationCount != 1 {
		t.Errorf("page summary counts = %d/%d", ps.NodeCount, ps.AnnotationCount)
	}

	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate after summary: %v", err)
	}

	doc.Annotations[0].Status = StatusResolved
	if got := BuildSummary(doc).OpenAnnotationCount; got != 0 {
		t.Errorf("OpenAnnotationCount after resolve = %d, want 0", got)
	}

	if got := BuildSummary(nil); got.Revision != 0 || got.SchemaVersion != SchemaVersion {
		t.Errorf("BuildSummary(nil) = %+v", got)
	}
}
