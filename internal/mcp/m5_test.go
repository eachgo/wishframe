package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// TestToolSearchOverMCP wishframe_search 独立成工具（M-02）。
func TestToolSearchOverMCP(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	if !containsTool(ToolNames, ToolSearch) {
		t.Fatalf("ToolNames lacks %q", ToolSearch)
	}
	res := h.callTool(1, ToolSearch, map[string]any{"query": "sidebar"})
	if res.IsError {
		t.Fatalf("search = %s", res.text(t))
	}
	var found bridge.SearchResult
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count == 0 || found.Hits[0].NodeID != "n_tree" {
		t.Fatalf("hits = %+v", found.Hits)
	}

	// 单页限定。
	res = h.callTool(2, ToolSearch, map[string]any{"query": "sidebar", "page": "main_window"})
	if res.IsError {
		t.Fatalf("page-scoped search = %s", res.text(t))
	}
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count != 1 {
		t.Fatalf("page-scoped hits = %+v", found.Hits)
	}

	// 缺 query 是工具错误（会话继续）。
	res = h.callTool(3, ToolSearch, map[string]any{})
	if !res.IsError || !strings.Contains(res.text(t), "query") {
		t.Fatalf("empty query = %+v", res.text(t))
	}
}

// TestToolUndoRedoOverMCP wishframe_undo / wishframe_redo 走共享撤销栈并自动保存。
func TestToolUndoRedoOverMCP(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	h := newHarness(t, Config{
		Caller:   handlerCaller{h: bridge.NewHandler(backend)},
		Autosave: func(ctx context.Context) error { return backend.Save("") },
	})
	for _, name := range []string{ToolUndo, ToolRedo} {
		if !containsTool(ToolNames, name) {
			t.Fatalf("ToolNames lacks %q", name)
		}
	}

	// 先提交一笔。
	ops := []map[string]any{{
		"type": "rename", "page_id": "p_main", "node_id": "n_tree", "name": "renamed_tree",
	}}
	if res := h.callTool(1, ToolPatch, map[string]any{"summary": "rename", "ops": ops}); res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}
	saved := backend.saved

	res := h.callTool(2, ToolUndo, nil)
	if res.IsError {
		t.Fatalf("undo = %s", res.text(t))
	}
	var ev command.Event
	if err := json.Unmarshal([]byte(res.text(t)), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Author != document.AuthorAgent {
		t.Fatalf("author = %q, want agent", ev.Author)
	}
	if backend.saved <= saved {
		t.Fatal("undo did not trigger the autosave")
	}
	if node, _ := backend.Bus().Document().FindNodeByID("p_main", "n_tree"); node.Name == "renamed_tree" {
		t.Fatal("undo did not revert the rename")
	}

	// redo 把它带回来。
	res = h.callTool(3, ToolRedo, nil)
	if res.IsError {
		t.Fatalf("redo = %s", res.text(t))
	}
	if node, _ := backend.Bus().Document().FindNodeByID("p_main", "n_tree"); node.Name != "renamed_tree" {
		t.Fatalf("redo did not restore the rename: %q", node.Name)
	}
}

// TestToolUndoEmptyStack 空栈是 isError 结果（会话继续），并说明原因。
func TestToolUndoEmptyStack(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	for _, name := range []string{ToolUndo, ToolRedo} {
		res := h.callTool(1, name, nil)
		if !res.IsError {
			t.Fatalf("%s on an empty stack succeeded", name)
		}
		if body := res.text(t); !strings.Contains(body, "empty") {
			t.Fatalf("%s = %q, want it to say the stack is empty", name, body)
		}
	}
	// 会话仍然可用。
	if res := h.callTool(2, ToolPing, nil); res.IsError {
		t.Fatalf("the session broke: %s", res.text(t))
	}
}

func containsTool(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
