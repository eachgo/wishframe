package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
)

// TestFlowToolOverMCP wishframe_flow 的 JSON 与 Mermaid 两种形态。
func TestFlowToolOverMCP(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})

	if !containsTool(ToolNames, ToolFlow) {
		t.Fatalf("ToolNames lacks %q", ToolFlow)
	}

	res := h.callTool(1, ToolFlow, map[string]any{})
	if res.IsError {
		t.Fatalf("flow = %s", res.text(t))
	}
	var out bridge.FlowResult
	if err := json.Unmarshal([]byte(res.text(t)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Format != "json" || out.Graph == nil || len(out.Graph.Pages) == 0 {
		t.Fatalf("out = %+v", out)
	}

	res = h.callTool(2, ToolFlow, map[string]any{"format": "mermaid"})
	if res.IsError {
		t.Fatalf("flow mermaid = %s", res.text(t))
	}
	var text bridge.FlowResult
	if err := json.Unmarshal([]byte(res.text(t)), &text); err != nil {
		t.Fatal(err)
	}
	if text.Format != "mermaid" || !strings.HasPrefix(text.Text, "flowchart LR") {
		t.Fatalf("mermaid = %+v", text)
	}
}

// TestFlowToolUnknownPageIsToolError 未知页面是工具错误（isError，会话继续）。
func TestFlowToolUnknownPageIsToolError(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})
	res := h.callTool(1, ToolFlow, map[string]any{"page": "nope"})
	if !res.IsError {
		t.Fatal("an unknown page filter succeeded")
	}
	// 未知 format 同样是工具错误。
	res = h.callTool(2, ToolFlow, map[string]any{"format": "graphviz"})
	if !res.IsError {
		t.Fatal("an unknown format succeeded")
	}
}
