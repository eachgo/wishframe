package command

import (
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eachgo/wishframe/internal/document"
)

func baseDoc(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("Bus Fixture")
	doc.Revision = 10
	doc.Meta.DesignRefs = []string{"docs/design.md"}
	doc.Pages = []document.Page{{
		ID:       "p_main",
		Name:     "main_window",
		Viewport: document.Viewport{W: 1200, H: 800},
		Root: &document.Node{
			ID: "n_root", Name: "window_root", Kind: document.KindContainer,
			Rect: document.Rect{X: 0, Y: 0, W: 1200, H: 800},
			Children: []*document.Node{
				{
					ID: "n_tb", Name: "top_toolbar", Kind: document.KindToolbar,
					Rect:  document.Rect{X: 0, Y: 0, W: 1200, H: 44},
					Props: &document.NodeProps{Items: []string{"Open", "Save"}},
				},
				{
					ID: "n_tree", Name: "sidebar_tree", Kind: document.KindTree,
					Rect:  document.Rect{X: 0, Y: 44, W: 264, H: 756},
					Props: &document.NodeProps{Label: "Outline"},
				},
			},
		},
	}}
	doc.Annotations = []document.Annotation{{
		ID:     "a_0001",
		Target: document.AnnotationTarget{NodeID: "n_tree"},
		Author: document.AuthorHuman,
		Kind:   document.AnnotationBehavior,
		Body:   "双击重命名",
		Status: document.StatusOpen,
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("baseDoc fixture invalid: %v", err)
	}
	return doc
}

func newTestBus(t *testing.T) *Bus {
	t.Helper()
	return NewBus(baseDoc(t))
}

func intPtr(v int) *int { return &v }

func mustApply(t *testing.T, bus *Bus, tx Transaction) Event {
	t.Helper()
	ev, err := bus.Apply(tx)
	if err != nil {
		t.Fatalf("Apply(%q) failed: %v", tx.Summary, err)
	}
	return ev
}

func findChild(t *testing.T, page *document.Page, parentID, name string) *document.Node {
	t.Helper()
	parent, ok := page.FindNode(parentID)
	if !ok {
		t.Fatalf("parent %q not found", parentID)
	}
	for _, c := range parent.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestOpAddNode(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{
		Author: document.AuthorAgent, Summary: "add status bar",
		Ops: []Op{{
			Type: OpAddNode, PageID: "p_main", ParentID: "n_root",
			Node:  &document.Node{Name: "status_bar", Kind: document.KindStatusbar, Rect: document.Rect{Y: 770, H: 30}},
			Index: intPtr(1),
		}},
	})

	doc := bus.Document()
	page, _ := doc.FindPage("p_main")
	node := findChild(t, page, "n_root", "status_bar")
	if node == nil {
		t.Fatal("status_bar was not added")
	}
	if node.ID != "n_0001" {
		t.Errorf("generated id = %q, want n_0001", node.ID)
	}
	if page.Root.Children[1].ID != node.ID {
		t.Errorf("index was not honoured: %v", page.Root.Children[1].ID)
	}
	if ev.Revision != 11 || doc.Revision != 11 {
		t.Errorf("revision = %d/%d, want 11", ev.Revision, doc.Revision)
	}
	if len(ev.Diff.AddedNodes) != 1 || ev.Diff.AddedNodes[0].ID != "n_0001" {
		t.Errorf("event diff = %+v", ev.Diff)
	}
	if !reflect.DeepEqual(ev.ChangedNodeIDs, []string{"n_0001"}) {
		t.Errorf("ChangedNodeIDs = %v", ev.ChangedNodeIDs)
	}
	if err := doc.Validate(); err != nil {
		t.Errorf("document invalid: %v", err)
	}
}

func TestOpAddNodeGeneratesName(t *testing.T) {
	bus := newTestBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "add", Ops: []Op{{
		Type: OpAddNode, PageID: "p_main",
		Node: &document.Node{Kind: document.KindList},
	}}})
	page, _ := bus.Document().FindPage("p_main")
	if findChild(t, page, "n_root", "list") == nil {
		t.Fatalf("expected generated name \"list\", children: %v", names(page.Root.Children))
	}
}

func TestOpMoveResize(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "drag canvas", Ops: []Op{{
		Type: OpMoveResize, NodeID: "n_tree",
		Rect: &document.Rect{X: 12, Y: 50, W: 300, H: 700},
	}}})
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNode("n_tree")
	want := document.Rect{X: 12, Y: 50, W: 300, H: 700}
	if node.Rect != want {
		t.Errorf("rect = %+v, want %+v", node.Rect, want)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].Moved || !ev.Diff.ChangedNodes[0].Resized {
		t.Errorf("diff = %+v", ev.Diff.ChangedNodes)
	}
}

func TestOpRename(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "rename", Ops: []Op{{
		Type: OpRename, NodeID: "n_tree", Name: "sidebar_outline",
	}}})
	page, _ := bus.Document().FindPage("p_main")
	if _, ok := page.FindNodeByName("sidebar_outline"); !ok {
		t.Fatal("node was not renamed")
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].Renamed {
		t.Errorf("diff = %+v", ev.Diff.ChangedNodes)
	}
}

func TestOpUpdateProps(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "update toolbar", Ops: []Op{{
		Type: OpUpdateProps, NodeID: "n_tb",
		Props:  &document.NodeProps{Items: []string{"Open", "Save", "Export"}},
		Layout: &document.Layout{Mode: document.LayoutRow, Gap: 4},
	}}})
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNode("n_tb")
	if len(node.Props.Items) != 3 || node.Props.Items[2] != "Export" {
		t.Errorf("props = %+v", node.Props)
	}
	if node.Layout == nil || node.Layout.Mode != document.LayoutRow || node.Layout.Gap != 4 {
		t.Errorf("layout = %+v", node.Layout)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].PropsChanged || !ev.Diff.ChangedNodes[0].LayoutChanged {
		t.Errorf("diff = %+v", ev.Diff.ChangedNodes)
	}
}

func TestOpReparent(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "reorder", Ops: []Op{{
		Type: OpReparent, NodeID: "n_tb", ParentID: "n_tree", Index: intPtr(0),
	}}})
	page, _ := bus.Document().FindPage("p_main")
	if got := page.Root.Children[0].ID; got != "n_tree" {
		t.Fatalf("first child = %q, want n_tree", got)
	}
	if parent, ok := page.FindParent("n_tb"); !ok || parent.ID != "n_tree" {
		t.Fatalf("parent = %v %v, want n_tree", parent, ok)
	}
	tree, _ := page.FindNode("n_tree")
	if len(tree.Children) != 1 || tree.Children[0].ID != "n_tb" {
		t.Fatalf("n_tree children = %+v", tree.Children)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].Reparented {
		t.Errorf("diff = %+v", ev.Diff.ChangedNodes)
	}
}

func TestOpDeleteNodeCascadesAnnotations(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "drop sidebar", Ops: []Op{{
		Type: OpDeleteNode, NodeID: "n_tree",
	}}})
	doc := bus.Document()
	page, _ := doc.FindPage("p_main")
	if _, ok := page.FindNode("n_tree"); ok {
		t.Fatal("n_tree should be gone")
	}
	if len(doc.Annotations) != 0 {
		t.Fatalf("annotations targeting the deleted subtree must be removed, got %+v", doc.Annotations)
	}
	if len(ev.Diff.RemovedNodes) != 1 || len(ev.Diff.RemovedAnnotations) != 1 {
		t.Errorf("diff = %+v", ev.Diff)
	}
	if err := doc.Validate(); err != nil {
		t.Errorf("document invalid: %v", err)
	}
}

func TestOpDeleteNodeRemovesSubtree(t *testing.T) {
	bus := newTestBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "build filter panel", Ops: []Op{
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{
			ID: "n_sec", Name: "filter_panel", Kind: document.KindContainer,
			Rect: document.Rect{X: 0, Y: 100, W: 300, H: 200},
			Children: []*document.Node{
				{ID: "n_a", Name: "filter_label", Kind: document.KindText, Rect: document.Rect{W: 100, H: 20}},
				{ID: "n_b", Name: "filter_input", Kind: document.KindInput, Rect: document.Rect{W: 200, H: 24}},
			},
		}},
		{Type: OpAddAnnotation, Annotation: &document.Annotation{
			Target: document.AnnotationTarget{NodeID: "n_b"},
			Author: document.AuthorAgent, Kind: document.AnnotationConstraint, Body: "宽度至少 200",
		}},
	}})
	if len(bus.Document().Annotations) != 2 {
		t.Fatalf("annotations = %+v", bus.Document().Annotations)
	}

	ev := mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "drop panel", Ops: []Op{{
		Type: OpDeleteNode, NodeID: "n_sec",
	}}})
	doc := bus.Document()
	for _, id := range []string{"n_sec", "n_a", "n_b"} {
		if _, ok := doc.FindNodeByID("p_main", id); ok {
			t.Errorf("node %q should be deleted", id)
		}
	}
	if len(doc.Annotations) != 1 || doc.Annotations[0].ID != "a_0001" {
		t.Errorf("only the surviving annotation should remain: %+v", doc.Annotations)
	}
	if len(ev.Diff.RemovedNodes) != 3 {
		t.Errorf("removed nodes = %+v", ev.Diff.RemovedNodes)
	}
	if err := doc.Validate(); err != nil {
		t.Errorf("document invalid: %v", err)
	}
}

func TestOpSetStateOnNode(t *testing.T) {
	bus := newTestBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "add loading state", Ops: []Op{{
		Type: OpSetState, NodeID: "n_tree",
		State: &document.NodeState{Name: "loading", Text: "Loading…"}, Activate: true,
	}}})
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "edit loading state", Ops: []Op{{
		Type: OpSetState, NodeID: "n_tree",
		State: &document.NodeState{Name: "loading", Text: "Fetching…"},
	}}})
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNode("n_tree")
	if len(node.States) != 1 || node.States[0].Text != "Fetching…" {
		t.Fatalf("states = %+v", node.States)
	}
	if node.ActiveState != "loading" {
		t.Errorf("ActiveState = %q, want loading", node.ActiveState)
	}

	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "drop state", Ops: []Op{{
		Type: OpSetState, NodeID: "n_tree", State: &document.NodeState{Name: "loading"}, Remove: true,
	}}})
	page, _ = bus.Document().FindPage("p_main")
	node, _ = page.FindNode("n_tree")
	if len(node.States) != 0 || node.ActiveState != "" {
		t.Errorf("state removal failed: %+v active=%q", node.States, node.ActiveState)
	}
}

func TestOpSetStateOnPage(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "page state", Ops: []Op{{
		Type: OpSetState, PageID: "p_main",
		State: &document.NodeState{Name: "empty"}, Activate: true,
	}}})
	page, _ := bus.Document().FindPage("p_main")
	if page.ActiveState != "empty" || len(page.States) != 1 {
		t.Fatalf("page state = %+v active=%q", page.States, page.ActiveState)
	}
	if ev.Revision != 11 {
		t.Errorf("revision = %d", ev.Revision)
	}
}

func TestOpAddAnnotation(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "ask", Ops: []Op{{
		Type: OpAddAnnotation,
		Annotation: &document.Annotation{
			Target: document.AnnotationTarget{NodeID: "n_tb"},
			Author: document.AuthorAgent,
			Kind:   document.AnnotationQuestion,
			Body:   "要不要加导出按钮？",
		},
	}}})
	doc := bus.Document()
	if len(doc.Annotations) != 2 {
		t.Fatalf("annotations = %+v", doc.Annotations)
	}
	added := doc.Annotations[1]
	if added.ID != "a_0002" {
		t.Errorf("generated annotation id = %q, want a_0002", added.ID)
	}
	if added.Status != document.StatusOpen {
		t.Errorf("default status = %q, want open", added.Status)
	}
	if len(ev.Diff.AddedAnnotations) != 1 {
		t.Errorf("diff = %+v", ev.Diff.AddedAnnotations)
	}
}

func TestOpResolveAnnotation(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "done", Ops: []Op{{
		Type: OpResolveAnnotation, AnnotationID: "a_0001",
	}}})
	doc := bus.Document()
	if doc.Annotations[0].Status != document.StatusResolved {
		t.Fatalf("status = %q", doc.Annotations[0].Status)
	}
	if len(ev.Diff.ChangedAnnotations) != 1 || !ev.Diff.ChangedAnnotations[0].StatusChanged {
		t.Errorf("diff = %+v", ev.Diff.ChangedAnnotations)
	}

	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "reopen", Ops: []Op{{
		Type: OpResolveAnnotation, AnnotationID: "a_0001", Status: document.StatusOpen,
	}}})
	if got := bus.Document().Annotations[0].Status; got != document.StatusOpen {
		t.Errorf("reopened status = %q", got)
	}
}

func TestAllOpTypesAreImplemented(t *testing.T) {
	if len(AllOpTypes) != 15 {
		t.Fatalf("AllOpTypes has %d entries, want 15", len(AllOpTypes))
	}
	for _, ot := range AllOpTypes {
		if !ot.Valid() {
			t.Errorf("op type %q should be valid", ot)
		}
	}
	if OpType("explode").Valid() {
		t.Error("unknown op type must be invalid")
	}
}

func TestOpErrorCases(t *testing.T) {
	cases := []struct {
		name string
		op   Op
		want string
	}{
		{"empty type", Op{}, "op type is required"},
		{"unknown type", Op{Type: "explode"}, "unknown op type"},
		{"add without node", Op{Type: OpAddNode, PageID: "p_main"}, "requires node"},
		{"add without page", Op{Type: OpAddNode, Node: &document.Node{Kind: document.KindText}}, "requires page_id"},
		{"add unknown page", Op{Type: OpAddNode, PageID: "p_nope", Node: &document.Node{Kind: document.KindText}}, "unknown page"},
		{"add invalid kind", Op{Type: OpAddNode, PageID: "p_main", Node: &document.Node{Kind: "chart"}}, "invalid kind"},
		{"add unknown parent", Op{Type: OpAddNode, PageID: "p_main", ParentID: "n_nope", Node: &document.Node{Kind: document.KindText}}, "unknown parent"},
		{"add bad index", Op{Type: OpAddNode, PageID: "p_main", Index: intPtr(99), Node: &document.Node{Kind: document.KindText}}, "out of range"},
		{"resize without rect", Op{Type: OpMoveResize, NodeID: "n_tb"}, "requires rect"},
		{"resize negative", Op{Type: OpMoveResize, NodeID: "n_tb", Rect: &document.Rect{W: -1}}, "negative size"},
		{"resize unknown node", Op{Type: OpMoveResize, NodeID: "n_nope", Rect: &document.Rect{W: 1}}, "unknown node"},
		{"rename empty", Op{Type: OpRename, NodeID: "n_tb", Name: "  "}, "requires name"},
		{"props empty", Op{Type: OpUpdateProps, NodeID: "n_tb"}, "requires props, layout or placement"},
		{"props bad layout", Op{Type: OpUpdateProps, NodeID: "n_tb", Layout: &document.Layout{Mode: "absolute"}}, "invalid layout mode"},
		{"reparent self", Op{Type: OpReparent, NodeID: "n_tb", ParentID: "n_tb"}, "onto itself"},
		{"reparent cycle", Op{Type: OpReparent, NodeID: "n_root", ParentID: "n_tb"}, "cycle"},
		{"delete root", Op{Type: OpDeleteNode, NodeID: "n_root"}, "page root"},
		{"state without state", Op{Type: OpSetState, NodeID: "n_tb"}, "requires state"},
		{"state blank name", Op{Type: OpSetState, NodeID: "n_tb", State: &document.NodeState{}}, "requires state.name"},
		{"state without host", Op{Type: OpSetState, State: &document.NodeState{Name: "x"}}, "requires node_id or page_id"},
		{"state remove missing", Op{Type: OpSetState, NodeID: "n_tb", State: &document.NodeState{Name: "nope"}, Remove: true}, "not found"},
		{"annotation missing", Op{Type: OpAddAnnotation}, "requires annotation"},
		{"annotation no target", Op{Type: OpAddAnnotation, Annotation: &document.Annotation{Author: document.AuthorAgent, Kind: document.AnnotationQuestion}}, "requires a target"},
		{"annotation bad author", Op{Type: OpAddAnnotation, Annotation: &document.Annotation{Target: document.AnnotationTarget{NodeID: "n_tb"}, Author: "robot", Kind: document.AnnotationQuestion}}, "invalid annotation author"},
		{"annotation bad kind", Op{Type: OpAddAnnotation, Annotation: &document.Annotation{Target: document.AnnotationTarget{NodeID: "n_tb"}, Author: document.AuthorAgent, Kind: "rant"}}, "invalid annotation kind"},
		{"annotation duplicate id", Op{Type: OpAddAnnotation, Annotation: &document.Annotation{ID: "a_0001", Target: document.AnnotationTarget{NodeID: "n_tb"}, Author: document.AuthorAgent, Kind: document.AnnotationQuestion}}, "duplicate annotation id"},
		{"annotation unknown target", Op{Type: OpAddAnnotation, Annotation: &document.Annotation{Target: document.AnnotationTarget{NodeID: "n_nope"}, Author: document.AuthorAgent, Kind: document.AnnotationQuestion}}, "unknown node"},
		{"resolve without id", Op{Type: OpResolveAnnotation}, "requires annotation_id"},
		{"resolve bad status", Op{Type: OpResolveAnnotation, AnnotationID: "a_0001", Status: "maybe"}, "invalid annotation status"},
		{"resolve unknown", Op{Type: OpResolveAnnotation, AnnotationID: "a_9999"}, "unknown annotation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bus := newTestBus(t)
			_, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "bad", Ops: []Op{tc.op}})
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
			if bus.Revision() != 10 || bus.CanUndo() {
				t.Fatalf("bus mutated by a failed op: rev=%d canUndo=%v", bus.Revision(), bus.CanUndo())
			}
		})
	}
}

func TestTransactionValidation(t *testing.T) {
	bus := newTestBus(t)

	if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "noop"}); err != ErrTxEmpty {
		t.Errorf("empty tx error = %v, want ErrTxEmpty", err)
	}
	if _, err := bus.Apply(Transaction{Author: "robot", Summary: "x", Ops: []Op{{Type: OpRename, NodeID: "n_tb", Name: "a"}}}); err == nil {
		t.Error("invalid author must be rejected")
	}
	if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "  ", Ops: []Op{{Type: OpRename, NodeID: "n_tb", Name: "a"}}}); err == nil {
		t.Error("empty summary must be rejected")
	}
	if bus.CanUndo() {
		t.Error("rejected transactions must not push undo state")
	}
}

// TestApplyIsAtomic 是硬性回归测试：事务中后一步失败必须让文档、revision、
// 撤销栈与重做栈与执行前完全一致。
func TestApplyIsAtomic(t *testing.T) {
	cases := []struct {
		name string
		ops  []Op
		want string
	}{
		{
			name: "duplicate rename after successful add",
			ops: []Op{
				{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_new", Name: "filter_bar", Kind: document.KindContainer}},
				{Type: OpRename, NodeID: "n_tb", Name: "sidebar_tree"},
			},
			want: "duplicate node name",
		},
		{
			name: "reparent index out of range after successful add",
			ops: []Op{
				{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_new", Name: "filter_bar", Kind: document.KindContainer}},
				{Type: OpReparent, NodeID: "n_new", ParentID: "n_root", Index: intPtr(42)},
			},
			want: "out of range",
		},
		{
			name: "reparent cycle after successful move",
			ops: []Op{
				{Type: OpMoveResize, NodeID: "n_tb", Rect: &document.Rect{W: 100, H: 20}},
				{Type: OpReparent, NodeID: "n_root", ParentID: "n_tb"},
			},
			want: "cycle",
		},
		{
			name: "propagation of duplicate node id",
			ops: []Op{
				{Type: OpMoveResize, NodeID: "n_tb", Rect: &document.Rect{W: 100, H: 20}},
				{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_tree", Name: "clone", Kind: document.KindText}},
			},
			want: "duplicate node id",
		},
		{
			name: "annotation with unknown target",
			ops: []Op{
				{Type: OpSetState, NodeID: "n_tb", State: &document.NodeState{Name: "hover"}, Activate: true},
				{Type: OpAddAnnotation, Annotation: &document.Annotation{
					Target: document.AnnotationTarget{NodeID: "n_missing"},
					Author: document.AuthorAgent, Kind: document.AnnotationQuestion, Body: "?",
				}},
			},
			want: "unknown node",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bus := newTestBus(t)
			// 先做一次成功事务，让撤销栈/重做栈非空，才能证明回滚没有动它们。
			mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "seed", Ops: []Op{{
				Type: OpRename, NodeID: "n_tb", Name: "toolbar_main",
			}}})
			if _, err := bus.Undo(); err != nil {
				t.Fatalf("seed undo: %v", err)
			}
			if _, err := bus.Redo(); err != nil {
				t.Fatalf("seed redo: %v", err)
			}

			beforeDoc := bus.Document()
			beforeRev := bus.Revision()
			undoDepth, redoDepth := len(bus.undo), len(bus.redo)

			notified := 0
			unsub := bus.Subscribe(func(Event) { notified++ })
			defer unsub()

			_, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "should roll back", Ops: tc.ops})
			if err == nil {
				t.Fatalf("expected failure containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}

			if got := bus.Document(); !reflect.DeepEqual(got, beforeDoc) {
				t.Fatalf("document changed after rollback:\n got %+v\nwant %+v", got, beforeDoc)
			}
			if got := bus.Revision(); got != beforeRev {
				t.Fatalf("revision changed after rollback: %d → %d", beforeRev, got)
			}
			if len(bus.undo) != undoDepth || len(bus.redo) != redoDepth {
				t.Fatalf("history stacks changed after rollback: undo %d→%d redo %d→%d",
					undoDepth, len(bus.undo), redoDepth, len(bus.redo))
			}
			if notified != 0 {
				t.Fatalf("rolled back transaction must not notify subscribers (got %d)", notified)
			}
		})
	}
}

func TestApplyIsAtomicOnSuccess(t *testing.T) {
	bus := newTestBus(t)
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "batch", Ops: []Op{
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_a", Name: "filter_bar", Kind: document.KindContainer}},
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_b", Name: "result_table", Kind: document.KindTable}},
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_c", Name: "status_bar", Kind: document.KindStatusbar}},
	}})
	if ev.Revision != 11 || bus.Revision() != 11 {
		t.Fatalf("a multi-op transaction must increment revision exactly once: %d", ev.Revision)
	}
	if len(ev.ChangedNodeIDs) != 3 {
		t.Errorf("ChangedNodeIDs = %v", ev.ChangedNodeIDs)
	}
	if len(bus.Document().Pages[0].Root.Children) != 5 {
		t.Fatalf("children = %d, want 5", len(bus.Document().Pages[0].Root.Children))
	}
}

// TestSharedUndoStack 模拟"智能体批量提交 → 人类 Ctrl+Z 一键回滚 → 重做恢复"，
// 这正是 M0 要求人机共享撤销栈的核心场景。
func TestSharedUndoStack(t *testing.T) {
	bus := newTestBus(t)
	if bus.CanUndo() || bus.CanRedo() {
		t.Fatal("fresh bus must have empty undo/redo stacks")
	}

	var events []Event
	unsub := bus.Subscribe(func(ev Event) { events = append(events, ev) })
	defer unsub()

	agentTx := Transaction{Author: document.AuthorAgent, Summary: "agent: build filter bar", Ops: []Op{
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_f1", Name: "filter_bar", Kind: document.KindContainer}},
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_f2", Name: "filter_input", Kind: document.KindInput}},
		{Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_f3", Name: "result_table", Kind: document.KindTable}},
	}}
	applyEv := mustApply(t, bus, agentTx)
	if applyEv.Author != document.AuthorAgent {
		t.Errorf("event author = %q", applyEv.Author)
	}
	if len(bus.Document().Pages[0].Root.Children) != 5 {
		t.Fatal("agent nodes were not added")
	}
	if !bus.CanUndo() || bus.CanRedo() {
		t.Fatal("undo stack state after apply is wrong")
	}

	// 人类按 Ctrl+Z：一个事务对应一格撤销。
	undoEv, err := bus.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if undoEv.Revision != 12 {
		t.Errorf("undo revision = %d, want 12", undoEv.Revision)
	}
	if undoEv.Author != document.AuthorHuman {
		t.Errorf("undo author = %q, want human", undoEv.Author)
	}
	if !strings.Contains(undoEv.Summary, "agent: build filter bar") {
		t.Errorf("undo summary = %q", undoEv.Summary)
	}
	doc := bus.Document()
	if len(doc.Pages[0].Root.Children) != 2 {
		t.Fatalf("children after undo = %d, want 2", len(doc.Pages[0].Root.Children))
	}
	if _, ok := doc.FindNodeByID("p_main", "n_f1"); ok {
		t.Error("agent node survived undo")
	}
	if len(undoEv.Diff.RemovedNodes) != 3 {
		t.Errorf("undo diff removed = %+v", undoEv.Diff.RemovedNodes)
	}
	if !bus.CanRedo() || bus.CanUndo() {
		t.Fatal("stack state after undo is wrong")
	}
	if err := doc.Validate(); err != nil {
		t.Errorf("document invalid after undo: %v", err)
	}

	// 人类按 Ctrl+Y：完整恢复智能体的批量修改。
	redoEv, err := bus.Redo()
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if redoEv.Revision != 13 {
		t.Errorf("redo revision = %d, want 13", redoEv.Revision)
	}
	doc = bus.Document()
	if len(doc.Pages[0].Root.Children) != 5 {
		t.Fatalf("children after redo = %d, want 5", len(doc.Pages[0].Root.Children))
	}
	if _, ok := doc.FindNodeByID("p_main", "n_f3"); !ok {
		t.Error("agent node missing after redo")
	}
	if len(events) != 3 {
		t.Fatalf("subscriber received %d events, want 3", len(events))
	}
	if len(redoEv.Diff.AddedNodes) != 3 {
		t.Errorf("redo diff added = %+v", redoEv.Diff.AddedNodes)
	}

	// 后续新事务必须清空重做栈。
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "human tweak", Ops: []Op{{
		Type: OpRename, NodeID: "n_f2", Name: "filter_box",
	}}})
	if bus.CanRedo() {
		t.Error("a new transaction must clear the redo stack")
	}
}

func TestUndoRedoEmptyStacks(t *testing.T) {
	bus := newTestBus(t)
	if _, err := bus.Undo(); err != ErrNothingToUndo {
		t.Errorf("Undo err = %v, want ErrNothingToUndo", err)
	}
	if _, err := bus.Redo(); err != ErrNothingToRedo {
		t.Errorf("Redo err = %v, want ErrNothingToRedo", err)
	}
	if bus.Revision() != 10 {
		t.Errorf("revision = %d, want 10", bus.Revision())
	}
}

func TestDocumentReturnsCopy(t *testing.T) {
	bus := newTestBus(t)
	doc := bus.Document()
	doc.Meta.Title = "hacked"
	doc.Pages[0].Root.Children[0].Name = "hacked"
	doc.Pages[0].Root.Children[0].Props.Items[0] = "HACKED"

	cur := bus.Document()
	if cur.Meta.Title == "hacked" || cur.Pages[0].Root.Children[0].Name == "hacked" {
		t.Fatal("Document() leaked a mutable reference")
	}
	if cur.Pages[0].Root.Children[0].Props.Items[0] != "Open" {
		t.Fatal("Document() leaked props slices")
	}
}

func TestDiffSince(t *testing.T) {
	bus := newTestBus(t)

	empty, err := bus.DiffSince(10)
	if err != nil {
		t.Fatalf("DiffSince(current): %v", err)
	}
	if !empty.IsEmpty() {
		t.Fatalf("diff at current revision should be empty: %+v", empty)
	}

	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "add", Ops: []Op{{
		Type: OpAddNode, PageID: "p_main", Node: &document.Node{ID: "n_f1", Name: "filter_bar", Kind: document.KindContainer},
	}}})
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "move", Ops: []Op{{
		Type: OpMoveResize, NodeID: "n_tb", Rect: &document.Rect{W: 1200, H: 48},
	}}})

	diff, err := bus.DiffSince(10)
	if err != nil {
		t.Fatalf("DiffSince(10): %v", err)
	}
	if diff.AfterRevision != 12 || len(diff.AddedNodes) != 1 || len(diff.ChangedNodes) != 1 {
		t.Fatalf("cumulative diff = %+v", diff)
	}

	since11, err := bus.DiffSince(11)
	if err != nil {
		t.Fatalf("DiffSince(11): %v", err)
	}
	if len(since11.AddedNodes) != 0 || len(since11.ChangedNodes) != 1 {
		t.Fatalf("diff since 11 = %+v", since11)
	}

	if _, err := bus.DiffSince(99); err == nil || !strings.Contains(err.Error(), "ahead") {
		t.Fatalf("DiffSince(ahead) error = %v", err)
	}
	if _, err := bus.DiffSince(1); err == nil || !strings.Contains(err.Error(), "older") {
		t.Fatalf("DiffSince(too old) error = %v", err)
	}

	// 撤销之后 revision 继续递增，且 diff 反映"内容被回退"。
	if _, err := bus.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	afterUndo, err := bus.DiffSince(12)
	if err != nil {
		t.Fatalf("DiffSince(12) after undo: %v", err)
	}
	if afterUndo.AfterRevision != 13 || len(afterUndo.ChangedNodes) != 1 {
		t.Fatalf("diff across undo = %+v", afterUndo)
	}
	if _, err := bus.DiffSince(10); err != nil {
		t.Fatalf("old snapshots must stay queryable: %v", err)
	}
}

func TestSubscribeReentrancyAndUnsubscribe(t *testing.T) {
	bus := newTestBus(t)

	done := make(chan struct{})
	var got Event
	unsub := bus.Subscribe(func(ev Event) {
		// 回调在锁外执行，因此这些调用必须能立即返回而不是死锁。
		_ = bus.Document()
		if _, err := bus.DiffSince(ev.Revision); err != nil {
			t.Errorf("DiffSince from callback: %v", err)
		}
		got = ev
		close(done)
	})

	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "notify", Ops: []Op{{
		Type: OpRename, NodeID: "n_tb", Name: "main_toolbar",
	}}})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber callback did not run")
	}
	if got.Summary != "notify" || len(got.ChangedNodeIDs) != 1 {
		t.Fatalf("event = %+v", got)
	}

	unsub()
	unsub() // 重复退订必须安全
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "second", Ops: []Op{{
		Type: OpRename, NodeID: "n_tb", Name: "toolbar_two",
	}}})
	if got.Summary == "second" {
		t.Fatal("unsubscribed callback still received events")
	}
}

func TestSubscribeNilAndPanicIsolation(t *testing.T) {
	bus := newTestBus(t)
	bus.Subscribe(nil)()

	bus.Subscribe(func(Event) { panic("subscriber exploded") })
	survived := false
	bus.Subscribe(func(Event) { survived = true })

	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "panic", Ops: []Op{{
		Type: OpRename, NodeID: "n_tb", Name: "toolbar_panic",
	}}})
	if !survived {
		t.Fatal("a panicking subscriber must not block the others")
	}
	if bus.Revision() != 11 {
		t.Fatalf("revision = %d", bus.Revision())
	}
}

// TestConcurrentAccess 在 -race 下同时打 Apply / Document / DiffSince / Undo / Redo。
func TestConcurrentAccess(t *testing.T) {
	bus := newTestBus(t)
	bus.Subscribe(func(ev Event) { _ = ev.ChangedNodeIDs })

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				switch i % 5 {
				case 0:
					name := "node_" + strconv.Itoa(g) + "_" + strconv.Itoa(i)
					_, _ = bus.Apply(Transaction{
						Author:  document.AuthorAgent,
						Summary: "concurrent add " + name,
						Ops: []Op{{
							Type: OpAddNode, PageID: "p_main",
							Node: &document.Node{Name: name, Kind: document.KindText, Rect: document.Rect{W: 10, H: 10}},
						}},
					})
				case 1:
					doc := bus.Document()
					if err := doc.Validate(); err != nil {
						t.Errorf("Document() handed out an invalid snapshot: %v", err)
						return
					}
				case 2:
					_, _ = bus.DiffSince(int64(10 + i))
				case 3:
					_, _ = bus.Undo()
				case 4:
					_, _ = bus.Redo()
				}
			}
		}(g)
	}
	wg.Wait()

	final := bus.Document()
	if err := final.Validate(); err != nil {
		t.Fatalf("final document invalid: %v", err)
	}
	if final.Revision < 11 {
		t.Fatalf("final revision = %d, want at least 11", final.Revision)
	}
	if !bus.CanUndo() && !bus.CanRedo() {
		t.Log("history ended balanced; that is allowed")
	}
}

func names(nodes []*document.Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Name
	}
	return out
}

// ── M4：placement ───────────────────────────────────────────────────────────

func TestUpdatePropsPlacementRoundTrip(t *testing.T) {
	bus := newTestBus(t)
	page, _ := bus.Document().FindPage("p_main")
	node, ok := page.FindNodeByName("sidebar_tree")
	if !ok {
		t.Fatal("fixture node missing")
	}

	pl := &document.PlacementSpec{
		Position: document.PlacementOverlay,
		Anchor:   document.AnchorBottomCenter,
		WMode:    document.SizePercent, WPct: f64(80),
		HMode:   document.SizeFixed,
		OffsetY: -16,
	}
	ev, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "dock the tree",
		Ops: []Op{{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID, Placement: pl}},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].PlacementChanged {
		t.Fatalf("diff = %+v, want a placement change", ev.Diff.ChangedNodes)
	}

	// 总线持有自己的深拷贝：改调用方的 pl 不影响文档。
	*pl.WPct = 5
	page, _ = bus.Document().FindPage("p_main")
	got, _ := page.FindNode(node.ID)
	if got.Placement == nil || *got.Placement.WPct != 80 || got.Placement.Anchor != document.AnchorBottomCenter {
		t.Fatalf("placement = %+v", got.Placement)
	}

	// 撤销后回到没有 placement 的状态；重做再回来。
	if _, err := bus.Undo(); err != nil {
		t.Fatal(err)
	}
	page, _ = bus.Document().FindPage("p_main")
	got, _ = page.FindNode(node.ID)
	if got.Placement != nil {
		t.Fatalf("undo left a placement: %+v", got.Placement)
	}
	if _, err := bus.Redo(); err != nil {
		t.Fatal(err)
	}
	page, _ = bus.Document().FindPage("p_main")
	got, _ = page.FindNode(node.ID)
	if got.Placement == nil || *got.Placement.WPct != 80 {
		t.Fatalf("redo lost the placement: %+v", got.Placement)
	}
}

func TestUpdatePropsClearPlacement(t *testing.T) {
	bus := newTestBus(t)
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNodeByName("sidebar_tree")

	if _, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "set placement",
		Ops: []Op{{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID,
			Placement: &document.PlacementSpec{Anchor: document.AnchorCenter}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "clear placement",
		Ops: []Op{{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID, ClearPlacement: true}},
	}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	page, _ = bus.Document().FindPage("p_main")
	got, _ := page.FindNode(node.ID)
	if got.Placement != nil {
		t.Fatalf("placement not cleared: %+v", got.Placement)
	}

	// 同时给出 clear 与 placement：以 placement 为准。
	if _, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "set again",
		Ops: []Op{{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID,
			ClearPlacement: true,
			Placement:      &document.PlacementSpec{Position: document.PlacementOverlay}}},
	}); err != nil {
		t.Fatal(err)
	}
	page, _ = bus.Document().FindPage("p_main")
	got, _ = page.FindNode(node.ID)
	if got.Placement == nil || got.Placement.Position != document.PlacementOverlay {
		t.Fatalf("placement = %+v", got.Placement)
	}
}

func TestAddNodeWithPlacement(t *testing.T) {
	bus := newTestBus(t)
	ev, err := bus.Apply(Transaction{
		Author: document.AuthorAgent, Summary: "add a dock",
		Ops: []Op{{
			Type: OpAddNode, PageID: "p_main",
			Node: &document.Node{Name: "dock", Kind: document.KindCard,
				Rect: document.Rect{W: 200, H: 40}},
			Placement: &document.PlacementSpec{
				Position: document.PlacementOverlay,
				Anchor:   document.AnchorBottomCenter,
			},
		}},
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(ev.ChangedNodeIDs) != 1 {
		t.Fatalf("changed = %v", ev.ChangedNodeIDs)
	}
	page, _ := bus.Document().FindPage("p_main")
	added, ok := page.FindNode(ev.ChangedNodeIDs[0])
	if !ok {
		t.Fatal("added node missing")
	}
	if added.Placement == nil || added.Placement.Anchor != document.AnchorBottomCenter {
		t.Fatalf("placement = %+v", added.Placement)
	}
}

func TestPlacementBatchRollsBack(t *testing.T) {
	bus := newTestBus(t)
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNodeByName("sidebar_tree")
	beforeRev := bus.Revision()

	// 第二个 op 撞名失败：整批回滚，placement 也不能落地。
	_, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "doomed",
		Ops: []Op{
			{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID,
				Placement: &document.PlacementSpec{Anchor: document.AnchorCenter}},
			{Type: OpRename, PageID: "p_main", NodeID: node.ID, Name: "top_toolbar"},
		},
	})
	if err == nil {
		t.Fatal("expected a rollback")
	}
	if bus.Revision() != beforeRev {
		t.Fatalf("revision moved to %d", bus.Revision())
	}
	after, _ := bus.Document().FindPage("p_main")
	n, _ := after.FindNode(node.ID)
	if n.Placement != nil {
		t.Fatalf("placement applied despite rollback: %+v", n.Placement)
	}
}

func TestUpdatePropsRequiresSomething(t *testing.T) {
	bus := newTestBus(t)
	page, _ := bus.Document().FindPage("p_main")
	node, _ := page.FindNodeByName("sidebar_tree")
	_, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "nothing",
		Ops: []Op{{Type: OpUpdateProps, PageID: "p_main", NodeID: node.ID}},
	})
	if err == nil {
		t.Fatal("an empty update_props must fail")
	}
	if !strings.Contains(err.Error(), "props, layout or placement") {
		t.Fatalf("error = %v", err)
	}
}

// f64 返回指针，便于构造 PlacementSpec 的百分比字段。
func f64(v float64) *float64 { return &v }
