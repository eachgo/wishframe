package command

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// ── update_props merge（v0.5 #3） ──────────────────────────────────────────

// TestUpdatePropsMergeKeepsUntouchedFields merge 只覆盖给出的字段。
func TestUpdatePropsMergeKeepsUntouchedFields(t *testing.T) {
	bus := newOpBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "seed", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_tbl",
		Props: &document.NodeProps{
			Columns: []string{"文件", "状态"},
			Items:   []string{"a.wav|已发布"},
		},
	}}})

	// merge：只改一列宽，columns/items 必须还在。
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "widths", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_tbl", Merge: true,
		Props: &document.NodeProps{ColumnWidths: []float64{2, 1}},
	}}})
	node := mustFind(t, bus, "n_tbl")
	if len(node.Props.Columns) != 2 || len(node.Props.Items) != 1 {
		t.Fatalf("merge dropped untouched fields: %+v", node.Props)
	}
	if len(node.Props.ColumnWidths) != 2 || node.Props.ColumnWidths[0] != 2 {
		t.Fatalf("merge did not apply the new field: %+v", node.Props)
	}

	// 默认（merge=false）仍是整份替换：这是 v0.4 的兼容行为。
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "replace", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_tbl",
		Props: &document.NodeProps{ColumnWidths: []float64{1}},
	}}})
	node = mustFind(t, bus, "n_tbl")
	if len(node.Props.Columns) != 0 || len(node.Props.Items) != 0 {
		t.Fatalf("without merge the props must be replaced wholesale: %+v", node.Props)
	}
}

// TestUpdatePropsMergeFontTier merge 也能改字号档位。
func TestUpdatePropsMergeFontTier(t *testing.T) {
	bus := newOpBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "seed", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_text",
		Props: &document.NodeProps{Text: "KPI 42%"},
	}}})
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "bigger", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_text", Merge: true,
		Props: &document.NodeProps{FontSize: "xl", FontWeight: "bold"},
	}}})
	node := mustFind(t, bus, "n_text")
	if node.Props.Text != "KPI 42%" {
		t.Fatalf("merge lost the text: %+v", node.Props)
	}
	if node.Props.FontSize != "xl" || node.Props.FontWeight != "bold" {
		t.Fatalf("font tier not applied: %+v", node.Props)
	}
}

// TestMergePropsZeroValuesAreNotCleared 记录 merge 的已知边界：零值无法表达。
func TestMergePropsZeroValuesAreNotCleared(t *testing.T) {
	base := &document.NodeProps{Disabled: true, Value: 5, Label: "x"}
	got := MergeProps(base, &document.NodeProps{Label: "y"})
	if !got.Disabled || got.Value != 5 {
		t.Fatalf("merge should keep the untouched scalars: %+v", got)
	}
	if got.Label != "y" {
		t.Fatalf("label = %q", got.Label)
	}
	// 原对象不被修改。
	if base.Label != "x" {
		t.Fatal("MergeProps mutated its input")
	}
}

// ── 批注编辑与删除（v0.5 #3） ──────────────────────────────────────────────

// TestUpdateAndDeleteAnnotation 改正文/分类、删除、撤销都走同一条事务栈。
func TestUpdateAndDeleteAnnotation(t *testing.T) {
	bus := newOpBus(t)
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "note", Ops: []Op{{
		Type: OpAddAnnotation,
		Annotation: &document.Annotation{
			Target: document.AnnotationTarget{NodeID: "n_tb"},
			Kind:   document.AnnotationQuestion, Body: "要几行？",
		},
	}}})
	id := bus.Document().Annotations[0].ID

	// 只改正文：分类保留。
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "edit", Ops: []Op{{
		Type: OpUpdateAnnotation, AnnotationID: id, Body: strPtr("要 3 行"),
	}}})
	ann, ok := bus.Document().FindAnnotation(id)
	if !ok || ann.Body != "要 3 行" {
		t.Fatalf("body = %+v", ann)
	}
	if ann.Kind != document.AnnotationQuestion {
		t.Fatalf("kind changed although not given: %q", ann.Kind)
	}

	// 改分类与状态。
	kind := document.AnnotationBehavior
	status := document.StatusResolved
	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "reclassify", Ops: []Op{{
		Type: OpUpdateAnnotation, AnnotationID: id, Kind: &kind, Status: status,
	}}})
	ann, _ = bus.Document().FindAnnotation(id)
	if ann.Kind != document.AnnotationBehavior || ann.Status != document.StatusResolved {
		t.Fatalf("annotation = %+v", ann)
	}

	// 删除：批注消失，且事件里记为 removed_annotations。
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "drop", Ops: []Op{{
		Type: OpDeleteAnnotation, AnnotationID: id,
	}}})
	if _, ok := bus.Document().FindAnnotation(id); ok {
		t.Fatal("annotation still present after delete")
	}
	if len(ev.Diff.RemovedAnnotations) != 1 || ev.Diff.RemovedAnnotations[0].ID != id {
		t.Fatalf("diff = %+v", ev.Diff.RemovedAnnotations)
	}

	// 撤销删除：批注回来了。
	if _, err := bus.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, ok := bus.Document().FindAnnotation(id); !ok {
		t.Fatal("undo did not restore the deleted annotation")
	}
}

// TestAnnotationOpErrors 参数与目标的错误分支。
func TestAnnotationOpErrors(t *testing.T) {
	bus := newOpBus(t)
	cases := []struct {
		name string
		op   Op
		want string
	}{
		{"update without id", Op{Type: OpUpdateAnnotation, Body: strPtr("x")}, "annotation_id"},
		{"update without fields", Op{Type: OpUpdateAnnotation, AnnotationID: "a_1"}, "requires kind, body or status"},
		{"update unknown", Op{Type: OpUpdateAnnotation, AnnotationID: "nope", Body: strPtr("x")}, "unknown annotation"},
		{"update empty body", Op{Type: OpUpdateAnnotation, AnnotationID: "a_1", Body: strPtr("  ")}, "cannot be empty"},
		{"delete without id", Op{Type: OpDeleteAnnotation}, "annotation_id"},
		{"delete unknown", Op{Type: OpDeleteAnnotation, AnnotationID: "nope"}, "unknown annotation"},
	}
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "seed", Ops: []Op{{
		Type: OpAddAnnotation,
		Annotation: &document.Annotation{
			Target: document.AnnotationTarget{NodeID: "n_tb"},
			Kind:   document.AnnotationQuestion, Body: "原文",
		},
	}}})
	// 需要"能找到目标"的分支换成真实 ID，其余保持不存在的 ID，
	// 这样"先校验参数、再查目标"的顺序也被测到。
	id := bus.Document().Annotations[0].ID
	for i := range cases {
		switch cases[i].name {
		case "update empty body":
			cases[i].op.AnnotationID = id
		case "update without fields":
			cases[i].op.AnnotationID = id
		}
	}
	for _, tc := range cases {
		if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "x", Ops: []Op{tc.op}}); err == nil {
			t.Fatalf("%s: expected an error", tc.name)
		} else if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error = %q, want %q", tc.name, err, tc.want)
		}
	}
	// 失败的批次不能留下痕迹。
	if got := bus.Document().Annotations[0].Body; got != "原文" {
		t.Fatalf("a rejected batch changed the annotation: %q", got)
	}
}

// ── 测试夹具 ────────────────────────────────────────────────────────────────

// newOpBus 返回一份带表格/文本/工具条节点的小文档总线。
func newOpBus(t *testing.T) *Bus {
	t.Helper()
	doc := document.NewDocument("ops")
	doc.Pages = []document.Page{{
		ID: "p_main", Name: "main", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect:   document.Rect{W: 800, H: 600},
			Layout: &document.Layout{Mode: document.LayoutFree},
			Children: []*document.Node{
				{ID: "n_tb", Name: "toolbar", Kind: document.KindToolbar,
					Rect: document.Rect{X: 0, Y: 0, W: 800, H: 44}},
				{ID: "n_tbl", Name: "tbl", Kind: document.KindTable,
					Rect: document.Rect{X: 0, Y: 50, W: 400, H: 200}},
				{ID: "n_text", Name: "kpi", Kind: document.KindText,
					Rect: document.Rect{X: 0, Y: 260, W: 200, H: 40}},
			}},
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return NewBus(doc)
}

func mustFind(t *testing.T, bus *Bus, nodeID string) *document.Node {
	t.Helper()
	node, ok := bus.Document().FindNodeByID("p_main", nodeID)
	if !ok {
		t.Fatalf("node %q missing", nodeID)
	}
	return node
}

func strPtr(s string) *string { return &s }
