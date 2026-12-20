package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/document"
)

// TestM5EndToEnd 走一遍 M5 的完整闭环：schema → patch（两页 + 跳转 + 表格对齐）
// → search → check（broken_link 命中与修复）→ undo/redo → PNG 快照。
//
// 这条链路刻意全部经 MCP 工具调用发起：它是智能体实际看到的那一层，
// 底层 Handler / Bus / Scene 的单元测试再全，也不能替代"命令真的能连起来"。
func TestM5EndToEnd(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	rb := rasterBackend{testBackend: backend, w: 2560, h: 1600}
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(rb)}})

	// ① 自描述：28 图标、link_page、column_align、snapshot_formats。
	res := h.callTool(1, ToolSchema, map[string]any{"section": "all"})
	if res.IsError {
		t.Fatalf("schema = %s", res.text(t))
	}
	var schema struct {
		Icons []string `json:"icons"`
		Kinds []struct {
			Kind  string `json:"kind"`
			Props []struct {
				Key string `json:"key"`
			} `json:"props"`
		} `json:"kinds"`
		CheckRules []struct {
			Key  string `json:"key"`
			Rule string `json:"rule"`
		} `json:"check_rules"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &schema); err != nil {
		t.Fatalf("schema json: %v", err)
	}
	if len(schema.Icons) != 28 {
		t.Fatalf("schema icons = %d, want 28", len(schema.Icons))
	}
	// link_page 对每种 kind 都出现在 props 里；column_align 出现在 table 上。
	for _, k := range schema.Kinds {
		keys := make(map[string]bool, len(k.Props))
		for _, p := range k.Props {
			keys[p.Key] = true
		}
		if !keys[document.PropLinkPage] {
			t.Fatalf("kind %s lacks link_page", k.Kind)
		}
		if k.Kind == string(document.KindTable) && !keys[document.PropColumnAlign] {
			t.Fatalf("table lacks column_align")
		}
	}
	rules := make(map[string]string, len(schema.CheckRules))
	for _, r := range schema.CheckRules {
		rules[r.Key] = r.Rule
	}
	if rules["broken_link"] == "" || rules["snapshot_formats"] == "" {
		t.Fatalf("schema rules missing: %v", rules)
	}

	// ② patch：新建 p_checkout，并在首页放一个带 link_page 的按钮 + 一张按列对齐的表格。
	ops := []map[string]any{
		{"type": "add_page", "page": map[string]any{"id": "p_checkout", "name": "checkout"}},
		{"type": "add_node", "parent_id": "n_tree", "node": map[string]any{
			"name": "go_ghost", "kind": "button",
			"rect":  map[string]any{"x": 20, "y": 200, "w": 120, "h": 32},
			"props": map[string]any{"label": "去结算", "link_page": "p_ghost"},
		}},
		{"type": "add_node", "parent_id": "n_tree", "node": map[string]any{
			"name": "orders", "kind": "table",
			"rect": map[string]any{"x": 20, "y": 250, "w": 300, "h": 120},
			"props": map[string]any{
				"columns":      []string{"名称", "金额"},
				"column_align": []string{"left", "right"},
				"items":        []string{"苹果|12", "香蕉|7"},
			},
		}},
	}
	res = h.callTool(2, ToolPatch, map[string]any{"summary": "M5 e2e setup", "ops": ops})
	if res.IsError {
		t.Fatalf("patch = %s", res.text(t))
	}
	var patched struct {
		Revision int64             `json:"revision"`
		Changed  []string          `json:"changed_node_ids"`
		Check    document.CheckSet `json:"check"`
	}
	if err := json.Unmarshal([]byte(res.text(t)), &patched); err != nil {
		t.Fatalf("patch json: %v", err)
	}
	if len(patched.Changed) < 2 {
		t.Fatalf("changed = %v", patched.Changed)
	}

	// ③ search：新按钮能被搜到。
	res = h.callTool(3, ToolSearch, map[string]any{"query": "去结算"})
	if res.IsError {
		t.Fatalf("search = %s", res.text(t))
	}
	var found bridge.SearchResult
	if err := json.Unmarshal([]byte(res.text(t)), &found); err != nil {
		t.Fatal(err)
	}
	if found.Count == 0 || found.Hits[0].NodeID == "" {
		t.Fatalf("search hits = %+v", found.Hits)
	}
	buttonID := found.Hits[0].NodeID

	// ④ check：link_page 指向不存在的 p_ghost，必须检出 broken_link。
	if n := h.brokenLinks(t, 4); n != 1 {
		t.Fatalf("broken_link count = %d, want 1", n)
	}

	// ⑤ 修复：改成真实存在的 p_checkout，broken_link 清零。
	res = h.callTool(5, ToolPatch, map[string]any{
		"summary": "link to checkout",
		"ops": []map[string]any{{
			"type": "update_props", "node_id": buttonID,
			"props": map[string]any{"link_page": "p_checkout"},
		}},
	})
	if res.IsError {
		t.Fatalf("fix link = %s", res.text(t))
	}
	if n := h.brokenLinks(t, 6); n != 0 {
		t.Fatalf("broken_link count = %d after the fix, want 0", n)
	}

	// ⑥ undo/redo 往返：撤销修复 → 又断；重做 → 又好。
	if res := h.callTool(7, ToolUndo, map[string]any{}); res.IsError {
		t.Fatalf("undo = %s", res.text(t))
	}
	if n := h.brokenLinks(t, 8); n != 1 {
		t.Fatalf("after undo broken_link = %d, want 1", n)
	}
	if res := h.callTool(9, ToolRedo, map[string]any{}); res.IsError {
		t.Fatalf("redo = %s", res.text(t))
	}
	if n := h.brokenLinks(t, 10); n != 0 {
		t.Fatalf("after redo broken_link = %d, want 0", n)
	}
	// 修复真的落到了文档里（不是只改了体检结果）。
	res = h.callTool(11, ToolInspect, map[string]any{"target": buttonID})
	if res.IsError {
		t.Fatalf("inspect = %s", res.text(t))
	}
	if !strings.Contains(res.text(t), `"link_page":"p_checkout"`) {
		t.Fatalf("inspect = %s", res.text(t))
	}

	// ⑦ PNG 快照：原生 image 块 + 元数据，尺寸跟着 scale 走（mock 给 2560×1600）。
	res = h.callTool(12, ToolSnapshot, map[string]any{
		"page": "p_checkout", "format": "png", "scale": 2,
	})
	if res.IsError {
		t.Fatalf("png snapshot = %s", res.text(t))
	}
	var img content
	for _, c := range res.Content {
		if c.Type == "image" {
			img = c
		}
	}
	if img.Type != "image" || img.MimeType != "image/png" || img.Data == "" {
		t.Fatalf("no image block: %+v", res.Content)
	}
	if !strings.Contains(res.Content[0].Text, `"width":2560`) &&
		!strings.Contains(res.Content[0].Text, `"width": 2560`) {
		t.Fatalf("metadata = %s", res.Content[0].Text)
	}

	// ⑧ SVG 快照仍然可用（离线路径没有被 PNG 抢走）。
	res = h.callTool(13, ToolSnapshot, map[string]any{"page": "p_checkout"})
	if res.IsError || !strings.Contains(res.text(t), `"format":"svg"`) {
		t.Fatalf("svg snapshot = %s", res.text(t))
	}
}

// brokenLinks 跑一次全文档体检，返回 broken_link 总数。
func (h *harness) brokenLinks(t *testing.T, id int) int {
	t.Helper()
	res := h.callTool(id, ToolCheck, map[string]any{"all": true})
	if res.IsError {
		t.Fatalf("check = %s", res.text(t))
	}
	var set document.CheckSet
	if err := json.Unmarshal([]byte(res.text(t)), &set); err != nil {
		t.Fatalf("check json: %v", err)
	}
	total := 0
	for _, page := range set.Pages {
		total += page.Counts[document.IssueBrokenLink]
	}
	return total
}
