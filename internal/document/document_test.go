package document

import (
	"reflect"
	"strings"
	"testing"
)

// testDoc 构造一份最小的合法桌面端文档，供各测试复用。
func testDoc(t *testing.T) *Document {
	t.Helper()
	doc := NewDocument("Test Prototype")
	doc.Meta.DesignRefs = []string{"docs/design.md"}
	doc.Revision = 3
	doc.Pages = []Page{{
		ID:       "p_main",
		Name:     "main_window",
		Viewport: Viewport{W: 1200, H: 800},
		Root: &Node{
			ID: "n_root", Name: "window_root", Kind: KindContainer,
			Rect:   Rect{X: 0, Y: 0, W: 1200, H: 800},
			Layout: &Layout{Mode: LayoutColumn},
			Children: []*Node{
				{
					ID: "n_tb", Name: "top_toolbar", Kind: KindToolbar,
					Rect:  Rect{X: 0, Y: 0, W: 1200, H: 44},
					Props: &NodeProps{Items: []string{"Open", "Save"}},
				},
				{
					ID: "n_tree", Name: "sidebar_tree", Kind: KindTree,
					Rect:  Rect{X: 0, Y: 44, W: 264, H: 756},
					Props: &NodeProps{Label: "Outline"},
				},
			},
		},
	}}
	doc.Annotations = []Annotation{{
		ID:     "a_0001",
		Target: AnnotationTarget{NodeID: "n_tree"},
		Author: AuthorHuman,
		Kind:   AnnotationBehavior,
		Body:   "双击重命名",
		Status: StatusOpen,
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("testDoc fixture is invalid: %v", err)
	}
	return doc
}

func TestNewDocumentDefaults(t *testing.T) {
	doc := NewDocument("Hello")
	if doc.SchemaVersion != SchemaVersion {
		t.Errorf("SchemaVersion = %q, want %q", doc.SchemaVersion, SchemaVersion)
	}
	if doc.Revision != 0 {
		t.Errorf("Revision = %d, want 0", doc.Revision)
	}
	if doc.Meta.Title != "Hello" {
		t.Errorf("Title = %q, want Hello", doc.Meta.Title)
	}
	if doc.Pages == nil || doc.Annotations == nil {
		t.Fatal("Pages and Annotations must be non-nil")
	}
}

func TestAllNodeKindsCoverSpec(t *testing.T) {
	want := []NodeKind{
		"container", "split_pane", "tabs", "modal", "card",
		"button", "input", "textarea", "checkbox", "toggle", "select",
		"segmented", "slider",
		"text", "toolbar", "statusbar", "breadcrumb",
		"list", "table", "tree",
		"placeholder",
	}
	if len(AllNodeKinds) != len(want) {
		t.Fatalf("AllNodeKinds has %d entries, want %d", len(AllNodeKinds), len(want))
	}
	for i, k := range want {
		if AllNodeKinds[i] != k {
			t.Errorf("AllNodeKinds[%d] = %q, want %q", i, AllNodeKinds[i], k)
		}
		if !k.Valid() {
			t.Errorf("kind %q should be valid", k)
		}
	}
	if NodeKind("chart").Valid() {
		t.Error("kind \"chart\" must not be valid")
	}
	for _, mode := range []LayoutMode{LayoutFree, LayoutRow, LayoutColumn, LayoutGrid} {
		if !mode.Valid() {
			t.Errorf("layout mode %q should be valid", mode)
		}
	}
	if LayoutMode("absolute").Valid() {
		t.Error("layout mode \"absolute\" must not be valid")
	}
}

func TestCloneIsolatesEverything(t *testing.T) {
	orig := testDoc(t)
	before := orig.Clone()

	clone := orig.Clone()

	// 逐层修改副本，任何一处泄漏都会体现在 orig 上。
	clone.Revision = 99
	clone.Meta.Title = "Changed"
	clone.Meta.DesignRefs[0] = "docs/other.md"
	clone.Pages[0].Name = "changed_page"
	clone.Pages[0].Viewport.W = 640
	root := clone.Pages[0].Root
	root.Name = "changed_root"
	root.Layout.Mode = LayoutRow
	root.Rect.W = 1
	tb := root.Children[0]
	tb.Name = "changed_toolbar"
	tb.Props.Items[0] = "MUTATED"
	tb.Props.Label = "MUTATED"
	tree := root.Children[1]
	tree.Children = append(tree.Children, &Node{ID: "n_child", Name: "child", Kind: KindText})
	tree.States = append(tree.States, NodeState{Name: "empty", Text: "no data"})
	clone.Annotations[0].Body = "MUTATED"
	clone.Annotations[0].Status = StatusResolved
	x, y := 10.0, 20.0
	clone.Annotations = append(clone.Annotations, Annotation{
		ID:     "a_0002",
		Target: AnnotationTarget{PageID: "p_main", X: &x, Y: &y},
		Author: AuthorAgent, Kind: AnnotationQuestion, Body: "?", Status: StatusOpen,
	})

	if !reflect.DeepEqual(orig, before) {
		t.Fatalf("mutating the clone leaked into the original:\n got %#v\nwant %#v", orig, before)
	}
}

func TestCloneNilDocument(t *testing.T) {
	var doc *Document
	if got := doc.Clone(); got != nil {
		t.Fatalf("nil Clone() = %#v, want nil", got)
	}
}

func TestValidateRejectsBadSchemaVersion(t *testing.T) {
	doc := testDoc(t)
	doc.SchemaVersion = "9.9"
	assertErrContains(t, doc.Validate(), "schema_version")
}

func TestValidateRejectsDuplicateNodeName(t *testing.T) {
	doc := testDoc(t)
	doc.Pages[0].Root.Children[0].Name = "sidebar_tree"
	assertErrContains(t, doc.Validate(), "duplicate node name")
}

func TestValidateRejectsEmptyNodeName(t *testing.T) {
	doc := testDoc(t)
	doc.Pages[0].Root.Children[0].Name = ""
	assertErrContains(t, doc.Validate(), "empty name")
}

func TestValidateRejectsInvalidNodeKind(t *testing.T) {
	doc := testDoc(t)
	doc.Pages[0].Root.Children[1].Kind = "chart"
	assertErrContains(t, doc.Validate(), "invalid kind")
}

func TestValidateRejectsDuplicateNodeID(t *testing.T) {
	doc := testDoc(t)
	doc.Pages[0].Root.Children[1].ID = "n_tb"
	assertErrContains(t, doc.Validate(), "duplicate node id")
}

func TestValidateRejectsCycle(t *testing.T) {
	doc := testDoc(t)
	tree := doc.Pages[0].Root.Children[1]
	tree.Children = []*Node{doc.Pages[0].Root}
	assertErrContains(t, doc.Validate(), "cycle")
}

func TestValidateRejectsUnknownAnnotationTarget(t *testing.T) {
	doc := testDoc(t)
	doc.Annotations[0].Target = AnnotationTarget{NodeID: "n_missing"}
	assertErrContains(t, doc.Validate(), "unknown node")

	doc = testDoc(t)
	zero := 0.0
	doc.Annotations[0].Target = AnnotationTarget{PageID: "p_other", X: &zero, Y: &zero}
	assertErrContains(t, doc.Validate(), "unknown page")

	doc = testDoc(t)
	doc.Annotations[0].Target = AnnotationTarget{PageID: "p_main"}
	assertErrContains(t, doc.Validate(), "x/y")
}

func TestValidateRejectsEmptyAnnotationTarget(t *testing.T) {
	doc := testDoc(t)
	doc.Annotations[0].Target = AnnotationTarget{}
	assertErrContains(t, doc.Validate(), "empty target")
}

func TestValidateRejectsAnnotationOnWrongPage(t *testing.T) {
	doc := testDoc(t)
	doc.Pages = append(doc.Pages, Page{
		ID: "p_settings", Name: "settings_dialog", Viewport: Viewport{W: 640, H: 480},
		Root: &Node{ID: "n_settings", Name: "settings_root", Kind: KindModal, Rect: Rect{W: 640, H: 480}},
	})
	doc.Annotations[0].Target.PageID = "p_settings"
	assertErrContains(t, doc.Validate(), "not page")
}

func TestValidateRejectsNegativeSize(t *testing.T) {
	doc := testDoc(t)
	doc.Pages[0].Root.Children[0].Rect.W = -1
	assertErrContains(t, doc.Validate(), "negative size")
}

func TestQueries(t *testing.T) {
	doc := testDoc(t)

	if p, ok := doc.FindPage("p_main"); !ok || p.Name != "main_window" {
		t.Errorf("FindPage by id failed: %v %v", p, ok)
	}
	if p, ok := doc.FindPage("main_window"); !ok || p.ID != "p_main" {
		t.Errorf("FindPage by name failed: %v %v", p, ok)
	}
	if _, ok := doc.FindPage("nope"); ok {
		t.Error("FindPage(unknown) should not resolve")
	}

	if n, ok := doc.FindNodeByID("p_main", "n_tree"); !ok || n.Name != "sidebar_tree" {
		t.Errorf("FindNodeByID failed: %v %v", n, ok)
	}
	if n, ok := doc.FindNodeByID("", "n_tree"); !ok || n.Name != "sidebar_tree" {
		t.Errorf("FindNodeByID without page failed: %v %v", n, ok)
	}
	if _, ok := doc.FindNodeByID("p_main", "n_missing"); ok {
		t.Error("FindNodeByID(unknown) should not resolve")
	}
	if n, ok := doc.FindNodeByName("p_main", "top_toolbar"); !ok || n.ID != "n_tb" {
		t.Errorf("FindNodeByName failed: %v %v", n, ok)
	}
	if _, ok := doc.FindNodeByName("p_main", "n_missing"); ok {
		t.Error("FindNodeByName(unknown) should not resolve")
	}

	page, _ := doc.FindPage("p_main")
	if parent, ok := page.FindParent("n_tree"); !ok || parent.ID != "n_root" {
		t.Errorf("FindParent(n_tree) = %v %v, want n_root", parent, ok)
	}
	if _, ok := page.FindParent("n_root"); ok {
		t.Error("root should have no parent")
	}
}

func TestNextIDsAndNames(t *testing.T) {
	doc := testDoc(t)
	if got, want := doc.NextNodeID(), "n_0001"; got != want {
		t.Errorf("NextNodeID = %q, want %q", got, want)
	}
	if got, want := doc.NextAnnotationID(), "a_0002"; got != want {
		t.Errorf("NextAnnotationID = %q, want %q", got, want)
	}

	doc.Pages[0].Root.Children = append(doc.Pages[0].Root.Children, &Node{
		ID: "n_0041", Name: "panel_left", Kind: KindContainer, Rect: Rect{W: 10, H: 10},
	})
	if got, want := doc.NextNodeID(), "n_0042"; got != want {
		t.Errorf("NextNodeID after n_0041 = %q, want %q", got, want)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("document invalid after append: %v", err)
	}

	page := &doc.Pages[0]
	if got, want := doc.NextUniqueName(page, "sidebar_tree"), "sidebar_tree_2"; got != want {
		t.Errorf("NextUniqueName(collision) = %q, want %q", got, want)
	}
	if got, want := doc.NextUniqueName(page, "filter_bar"), "filter_bar"; got != want {
		t.Errorf("NextUniqueName(free) = %q, want %q", got, want)
	}
	if got, want := doc.NextUniqueName(page, ""), "node"; got != want {
		t.Errorf("NextUniqueName(empty) = %q, want %q", got, want)
	}
}

func assertErrContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q", err, want)
	}
}
