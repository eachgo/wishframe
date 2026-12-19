package command

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// TestSetStateHiddenBlacklist hidden 是排除名单：列出的隐藏，其余照常显示。
func TestSetStateHiddenBlacklist(t *testing.T) {
	bus := newOpBus(t)
	root := bus.Document().Pages[0].Root
	keep, drop := root.Children[0], root.Children[1]

	mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "hide", Ops: []Op{{
		Type: OpSetState, PageID: "p_main", NodeID: "n_root", Activate: true,
		State: &document.NodeState{Name: "lean", Hidden: []string{drop.ID}},
	}}})

	page, _ := bus.Document().FindPage("p_main")
	visible := document.VisibleChildren(page.Root)
	if len(visible) != len(root.Children)-1 {
		t.Fatalf("visible children = %d, want %d", len(visible), len(root.Children)-1)
	}
	for _, c := range visible {
		if c.ID == drop.ID {
			t.Fatal("the hidden child is still visible")
		}
	}
	if visible[0].ID != keep.ID {
		t.Fatalf("the visible child changed order: %+v", visible[0])
	}
	// 回显里带 hidden。
	sums := document.StateSummaries(page.Root.States, page.Root.ActiveState)
	if len(sums) != 1 || len(sums[0].Hidden) != 1 || sums[0].Hidden[0] != drop.ID {
		t.Fatalf("state summary = %+v", sums)
	}
}

// TestSetStateVisibleAndHiddenAreExclusive 两者同时非空直接拒绝。
func TestSetStateVisibleAndHiddenAreExclusive(t *testing.T) {
	bus := newOpBus(t)
	root := bus.Document().Pages[0].Root
	bad := Op{Type: OpSetState, PageID: "p_main", NodeID: "n_root",
		State: &document.NodeState{
			Name:    "both",
			Visible: []string{root.Children[0].ID},
			Hidden:  []string{root.Children[1].ID},
		}}
	_, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "x", Ops: []Op{bad}})
	if err == nil {
		t.Fatal("visible + hidden was accepted")
	}
	if !strings.Contains(err.Error(), "visible") || !strings.Contains(err.Error(), "hidden") {
		t.Fatalf("error = %q", err)
	}
}

// TestSetStateIDsMustBeDirectChildren 名单里写名字或写孙节点都被拒绝，
// 写名字时给出正确的 ID。
func TestSetStateIDsMustBeDirectChildren(t *testing.T) {
	bus := newOpBus(t)
	root := bus.Document().Pages[0].Root
	named := root.Children[0]

	// 写名字：错误里给出 did you mean id。
	op := Op{Type: OpSetState, PageID: "p_main", NodeID: "n_root",
		State: &document.NodeState{Name: "x", Visible: []string{named.Name}}}
	_, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "x", Ops: []Op{op}})
	if err == nil {
		t.Fatal("a name was accepted where an id is required")
	}
	if !strings.Contains(err.Error(), "did you mean id") || !strings.Contains(err.Error(), named.ID) {
		t.Fatalf("error = %q, want the correct id in the hint", err)
	}

	// 写不存在的 ID。
	op.State = &document.NodeState{Name: "x", Hidden: []string{"n_ghost"}}
	if _, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "x", Ops: []Op{op}}); err == nil {
		t.Fatal("an unknown id was accepted")
	} else if !strings.Contains(err.Error(), "not a direct child") {
		t.Fatalf("error = %q", err)
	}

	// 写在页面级状态上也一样校验。
	op = Op{Type: OpSetState, PageID: "p_main",
		State: &document.NodeState{Name: "page_state", Hidden: []string{named.Name}}}
	if _, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "x", Ops: []Op{op}}); err == nil {
		t.Fatal("a page-level state accepted a name")
	}

	// 正确的 ID 通过。
	op = Op{Type: OpSetState, PageID: "p_main",
		State: &document.NodeState{Name: "page_state", Hidden: []string{named.ID}}}
	if _, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "x", Ops: []Op{op}}); err != nil {
		t.Fatalf("a valid id was rejected: %v", err)
	}
}

// TestActiveIndexZeroIsKept 显式写 active_index: 0 必须留在 JSON 与 diff 里。
func TestActiveIndexZeroIsKept(t *testing.T) {
	bus := newOpBus(t)
	zero := 0
	// active_index 属于 segmented 控件：先用 n_tbl 之外的节点。
	mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "seed", Ops: []Op{{
		Type: OpAddNode, PageID: "p_main", Node: &document.Node{
			ID: "n_seg", Name: "seg", Kind: document.KindSegmented,
			Rect:  document.Rect{X: 0, Y: 340, W: 300, H: 32},
			Props: &document.NodeProps{Items: []string{"A", "B"}},
		},
	}}})
	ev := mustApply(t, bus, Transaction{Author: document.AuthorAgent, Summary: "first tab", Ops: []Op{{
		Type: OpUpdateProps, PageID: "p_main", NodeID: "n_seg",
		Props: &document.NodeProps{Items: []string{"A", "B"}, ActiveIndex: &zero},
	}}})
	node := mustFind(t, bus, "n_seg")
	if node.Props.ActiveIndex == nil || *node.Props.ActiveIndex != 0 {
		t.Fatalf("active_index = %v", node.Props.ActiveIndex)
	}
	// diff 能看到这个节点变了（Property 变更）。
	if len(ev.Diff.ChangedNodes) != 1 {
		t.Fatalf("diff = %+v", ev.Diff.ChangedNodes)
	}
	// 序列化保留 0。
	data, err := json.Marshal(node.Props)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"active_index":0`) {
		t.Fatalf("active_index:0 was dropped: %s", data)
	}
}
