package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// TestCheckAlwaysReturnsSet doc.check 无论单页还是多页都回 CheckSet（M-02）。
func TestCheckAlwaysReturnsSet(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	for _, tc := range []struct {
		name   string
		params CheckParams
		pages  int
	}{
		{"single page", CheckParams{Page: "main_window"}, 1},
		{"all", CheckParams{All: true}, 2},
		{"listed pages", CheckParams{Pages: []string{"settings_dialog"}}, 1},
		{"no params", CheckParams{}, 2},
	} {
		_, raw := rpc(t, h, MethodCheck, tc.params)
		var set document.CheckSet
		if err := json.Unmarshal(raw, &set); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if set.Pages == nil {
			t.Fatalf("%s: pages is null", tc.name)
		}
		if len(set.Pages) != tc.pages {
			t.Fatalf("%s: pages = %d, want %d", tc.name, len(set.Pages), tc.pages)
		}
		// 汇总计数与逐页一致（单页时就是那一页的数字）。
		sum := 0
		for _, p := range set.Pages {
			sum += p.Errors + p.Warnings
		}
		if set.Errors+set.Warnings != sum {
			t.Fatalf("%s: aggregates %d+%d != %d", tc.name, set.Errors, set.Warnings, sum)
		}
	}

	// 客户端便捷方法 CheckPage 仍然给单页报告（内部取 Pages[0]）。
	_, raw := rpc(t, h, MethodCheck, CheckParams{Page: "main_window"})
	var single document.CheckSet
	if err := json.Unmarshal(raw, &single); err != nil {
		t.Fatal(err)
	}
	if len(single.Pages) != 1 || single.Pages[0].PageID != "p_main" {
		t.Fatalf("CheckPage shape = %+v", single)
	}
}

// TestSearchOverRPC doc.search 是独立的搜索方法。
func TestSearchOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	_, raw := rpc(t, h, MethodSearch, SearchParams{Query: "sidebar"})
	var res SearchResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Count == 0 || res.Hits[0].NodeID != "n_tree" {
		t.Fatalf("hits = %+v", res.Hits)
	}

	// 限定单页。
	_, raw = rpc(t, h, MethodSearch, SearchParams{Query: "sidebar", Page: "main_window"})
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 {
		t.Fatalf("page-scoped hits = %+v", res.Hits)
	}

	// 空 query 是参数错误。
	resp := h.Handle(mustRequest(t, MethodSearch, SearchParams{Query: "  "}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("empty query = %+v", resp.Error)
	}

	// page.tree 的 query 参数仍然可用（向下兼容）。
	_, raw = rpc(t, h, MethodTree, TreeParams{Page: "main_window", Query: "sidebar"})
	var legacy SearchResult
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Count != res.Count {
		t.Fatalf("tree query and doc.search disagree: %+v vs %+v", legacy, res)
	}
}

// TestUndoRedoOverRPC 智能体可以走共享撤销栈，作者记为 agent。
func TestUndoRedoOverRPC(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	// 先做一笔事务。
	ops := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "tree_renamed"}}
	if resp := h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "rename", Ops: ops})); resp.Error != nil {
		t.Fatalf("apply: %+v", resp.Error)
	}

	_, raw := rpc(t, h, MethodUndo, nil)
	var ev command.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Author != document.AuthorAgent {
		t.Fatalf("undo author = %q, want agent", ev.Author)
	}
	if node, _ := b.Bus().Document().FindNodeByID("p_main", "n_tree"); node.Name == "tree_renamed" {
		t.Fatal("undo did not revert the rename")
	}

	_, raw = rpc(t, h, MethodRedo, nil)
	ev = command.Event{}
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Author != document.AuthorAgent {
		t.Fatalf("redo author = %q", ev.Author)
	}
	if node, _ := b.Bus().Document().FindNodeByID("p_main", "n_tree"); node.Name != "tree_renamed" {
		t.Fatalf("redo did not restore the rename: %q", node.Name)
	}
}

// TestUndoEmptyStackIsUnavailable 空栈返回 CodeUnavailable 并说明原因。
func TestUndoEmptyStackIsUnavailable(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)

	resp := h.Handle(mustRequest(t, MethodUndo, nil))
	if resp.Error == nil {
		t.Fatal("undo on an empty stack succeeded")
	}
	if resp.Error.Code != CodeUnavailable {
		t.Fatalf("code = %d, want unavailable", resp.Error.Code)
	}
	if !strings.Contains(resp.Error.Message, "undo stack is empty") {
		t.Fatalf("message = %q", resp.Error.Message)
	}
	if resp.Error.Data == nil || !strings.Contains(resp.Error.Data.Reason, "nothing to undo") {
		t.Fatalf("data = %+v", resp.Error.Data)
	}

	resp = h.Handle(mustRequest(t, MethodRedo, nil))
	if resp.Error == nil || resp.Error.Code != CodeUnavailable {
		t.Fatalf("redo on an empty stack = %+v", resp.Error)
	}
}

// TestUndoRefusedWhenAgentPaused 暂停期间撤销/重做同样被拒（与 tx.apply 同门控）。
func TestUndoRefusedWhenAgentPaused(t *testing.T) {
	b := &gatedBackend{stubBackend: newTestBackend(t)}
	h := NewHandler(b)

	ops := []command.Op{{Type: command.OpRename, PageID: "p_main", NodeID: "n_tree", Name: "x"}}
	if resp := h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "rename", Ops: ops})); resp.Error != nil {
		t.Fatalf("apply: %+v", resp.Error)
	}

	b.paused = true
	for _, method := range []string{MethodUndo, MethodRedo} {
		resp := h.Handle(mustRequest(t, method, nil))
		if resp.Error == nil {
			t.Fatalf("%s was accepted while paused", method)
		}
		if resp.Error.Code != CodeUnavailable {
			t.Fatalf("%s code = %d", method, resp.Error.Code)
		}
		if !strings.Contains(resp.Error.Message, "暂停") {
			t.Fatalf("%s message = %q", method, resp.Error.Message)
		}
	}
}

// TestPreviewPlacementNotes 带 anchor 的节点在预检里给出落点提示。
func TestPreviewPlacementNotes(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)

	// 造一个 overlay + anchor 的子节点：声明坐标与最终落点必然不同。
	wPct := 50.0
	ops := []command.Op{{
		Type: command.OpAddNode, PageID: "p_main",
		Node: &document.Node{
			ID: "n_anchored", Name: "anchored", Kind: document.KindCard,
			Rect: document.Rect{X: 1, Y: 2, W: 200, H: 80},
			Placement: &document.PlacementSpec{
				Position: document.PlacementOverlay,
				Anchor:   "bottom-center",
				WPct:     &wPct,
			},
		},
	}}
	resp := h.Handle(mustRequest(t, MethodPreview, PreviewParams{Summary: "anchored", Ops: ops}))
	if resp.Error != nil {
		t.Fatalf("preview: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var out PreviewResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Valid {
		t.Fatalf("preview invalid: %+v", out)
	}
	if len(out.LayoutNotes) != 1 {
		t.Fatalf("layout notes = %+v", out.LayoutNotes)
	}
	note := out.LayoutNotes[0]
	for _, want := range []string{"anchored", "n_anchored", "anchor=bottom-center", "abs_rect"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note = %q, want it to mention %q", note, want)
		}
	}

	// 普通自由布局的节点不产生提示。
	plain := []command.Op{{
		Type: command.OpAddNode, PageID: "p_main",
		Node: &document.Node{ID: "n_plain", Name: "plain", Kind: document.KindText,
			Rect: document.Rect{X: 40, Y: 40, W: 100, H: 20}},
	}}
	resp = h.Handle(mustRequest(t, MethodPreview, PreviewParams{Summary: "plain", Ops: plain}))
	raw, _ = json.Marshal(resp.Result)
	out = PreviewResult{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.LayoutNotes) != 0 {
		t.Fatalf("a plain node produced notes: %+v", out.LayoutNotes)
	}
}
