package mcp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// TestKitToolsOverMCP save → list → stamp → undo 走一遍 MCP 工具面。
func TestKitToolsOverMCP(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kits")
	t.Setenv("WISHFRAME_KIT_DIR", dir)
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	for _, name := range []string{ToolKitList, ToolKitStamp, ToolKitSave} {
		if !containsTool(ToolNames, name) {
			t.Fatalf("ToolNames lacks %q", name)
		}
	}

	// 用"直接给子树"的方式存一个控件：智能体自己造组合的路径。
	nodes := []*document.Node{{ID: "n_chip", Name: "chip", Kind: document.KindButton,
		Rect:  document.Rect{W: 80, H: 28},
		Props: &document.NodeProps{Label: "徽标"}}}
	res := h.callTool(1, ToolKitSave, map[string]any{
		"name": "小徽标", "nodes": nodes, "tags": []string{"徽标"},
	})
	if res.IsError {
		t.Fatalf("kit save = %s", res.text(t))
	}
	var saved struct {
		KitID   string `json:"kit_id"`
		Stencil struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"stencil"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.KitID != kit.DefaultKitID || saved.Stencil.ID != "小徽标" {
		t.Fatalf("saved = %+v", saved)
	}

	res = h.callTool(2, ToolKitList, map[string]any{})
	if res.IsError {
		t.Fatalf("kit list = %s", res.text(t))
	}
	var list bridge.KitListResult
	if err := json.Unmarshal([]byte(res.text(t)), &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Kits[0].Items[0].Name != "小徽标" {
		t.Fatalf("list = %+v", list)
	}

	res = h.callTool(3, ToolKitStamp, map[string]any{
		"stencil_id": saved.Stencil.ID, "x": 200, "y": 120,
	})
	if res.IsError {
		t.Fatalf("kit stamp = %s", res.text(t))
	}
	var stamped bridge.KitStampResult
	if err := json.Unmarshal([]byte(res.text(t)), &stamped); err != nil {
		t.Fatal(err)
	}
	if len(stamped.TopIDs) != 1 || stamped.Revision == 0 {
		t.Fatalf("stamp = %+v", stamped)
	}

	// 一次撤销撤掉整组。
	if res := h.callTool(4, ToolUndo, map[string]any{}); res.IsError {
		t.Fatalf("undo = %s", res.text(t))
	}
	var found bool
	page, _ := backend.bus.Document().FindPage("p_main")
	if page != nil {
		_, found = page.FindNode(stamped.TopIDs[0])
	}
	if found {
		t.Fatal("undo left the stamped node behind")
	}
}

// TestKitStampMissingStencilIsToolError 找不到控件是工具错误（会话继续）。
func TestKitStampMissingStencilIsToolError(t *testing.T) {
	t.Setenv("WISHFRAME_KIT_DIR", filepath.Join(t.TempDir(), "kits"))
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})
	res := h.callTool(1, ToolKitStamp, map[string]any{"stencil_id": "nope"})
	if !res.IsError {
		t.Fatal("stamping a missing stencil succeeded")
	}
	if !containsFold(res.text(t), "no such stencil") && !containsFold(res.text(t), "not found") {
		t.Fatalf("unexpected message: %s", res.text(t))
	}
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexFold(s, sub) >= 0)
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalsFold(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func equalsFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
