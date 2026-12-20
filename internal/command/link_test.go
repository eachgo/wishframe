package command

import (
	"encoding/json"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

func linkBus(t *testing.T) (*Bus, *document.Document) {
	t.Helper()
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{
			{ID: "p_a", Name: "home", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_1", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300},
					Children: []*document.Node{{
						ID: "n_2", Name: "go", Kind: document.KindButton,
						Rect:  document.Rect{X: 10, Y: 10, W: 100, H: 30},
						Props: &document.NodeProps{Label: "去结账"},
					}}}},
			{ID: "p_b", Name: "checkout", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_3", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300}}},
		},
	}
	return NewBus(doc), doc
}

func linkOf(t *testing.T, bus *Bus, nodeID string) string {
	t.Helper()
	doc := bus.Document()
	for i := range doc.Pages {
		if n, ok := doc.Pages[i].FindNode(nodeID); ok {
			if n.Props == nil {
				return ""
			}
			return n.Props.LinkPage
		}
	}
	t.Fatalf("node %q is gone", nodeID)
	return ""
}

// TestApplyLinkPage link_page 可以设置、可以清空，两条都可撤销/重做。
func TestApplyLinkPage(t *testing.T) {
	bus, _ := linkBus(t)
	set := Transaction{Summary: "link", Ops: []Op{{
		Type: OpUpdateProps, NodeID: "n_2",
		Props: &document.NodeProps{LinkPage: "p_b"},
	}}}
	if _, err := bus.Apply(set); err != nil {
		t.Fatalf("set link: %v", err)
	}
	if got := linkOf(t, bus, "n_2"); got != "p_b" {
		t.Fatalf("link_page = %q", got)
	}
	if _, err := bus.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := linkOf(t, bus, "n_2"); got != "" {
		t.Fatalf("undo left link_page = %q", got)
	}
	if _, err := bus.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := linkOf(t, bus, "n_2"); got != "p_b" {
		t.Fatalf("redo lost link_page (%q)", got)
	}

	// 显式传空串在一个 merge 补丁里等于"清除跳转"。
	//
	// 这条路径必须从 JSON 进来："" 与"没写"在 Go 结构体里长得一样，
	// 是 UnmarshalJSON 记下了"link_page 出现过"这件事（协议的真实入口）。
	var clearOp Op
	if err := json.Unmarshal([]byte(`{"type":"update_props","node_id":"n_2","merge":true,`+
		`"props":{"link_page":""}}`), &clearOp); err != nil {
		t.Fatal(err)
	}
	if !clearOp.Props.HasKey(document.PropLinkPage) {
		t.Fatal("an explicit empty link_page was not recorded as present")
	}
	clear := Transaction{Summary: "unlink", Ops: []Op{clearOp}}
	if _, err := bus.Apply(clear); err != nil {
		t.Fatalf("clear link: %v", err)
	}
	if got := linkOf(t, bus, "n_2"); got != "" {
		t.Fatalf("link_page = %q after clearing", got)
	}
	if _, err := bus.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := linkOf(t, bus, "n_2"); got != "p_b" {
		t.Fatalf("undo of the clear lost the link (%q)", got)
	}
}

// TestMergePropsKeepsLinkPageWhenAbsent 不给 link_page 的补丁不许顺手清掉它。
func TestMergePropsKeepsLinkPageWhenAbsent(t *testing.T) {
	merged := MergeProps(&document.NodeProps{LinkPage: "p_b", Label: "旧的"},
		&document.NodeProps{Label: "新的"})
	if merged.LinkPage != "p_b" {
		t.Fatalf("link_page = %q, want it kept", merged.LinkPage)
	}
	if merged.Label != "新的" {
		t.Fatalf("label = %q", merged.Label)
	}
}

// TestDeletePageLeavesBrokenLink 删页面不静默改别人的 props；坏链接交给体检报。
func TestDeletePageLeavesBrokenLink(t *testing.T) {
	bus, _ := linkBus(t)
	if _, err := bus.Apply(Transaction{Summary: "link", Ops: []Op{{
		Type: OpUpdateProps, NodeID: "n_2",
		Props: &document.NodeProps{LinkPage: "p_b"},
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.Apply(Transaction{Summary: "drop page", Ops: []Op{{
		Type: OpDeletePage, PageID: "p_b",
	}}}); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if got := linkOf(t, bus, "n_2"); got != "p_b" {
		t.Fatalf("delete_page rewrote link_page to %q", got)
	}
	set, err := document.CheckPages(bus.Document(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[document.IssueBrokenLink]; n != 1 {
		t.Fatalf("broken_link count = %d, want 1", n)
	}
}
