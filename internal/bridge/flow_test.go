package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// flowBackend 造一份两页、带跳转与断链的文档。
func flowBackend(t *testing.T) *stubBackend {
	t.Helper()
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{
			{ID: "p_a", Name: "首页", Viewport: document.Viewport{W: 600, H: 400},
				Root: &document.Node{ID: "n_a", Name: "a_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 600, H: 400},
					Children: []*document.Node{
						{ID: "n_go", Name: "go", Kind: document.KindButton,
							Rect:  document.Rect{X: 10, Y: 10, W: 80, H: 30},
							Props: &document.NodeProps{Label: "去详情", LinkPage: "p_b"}},
						{ID: "n_bad", Name: "bad", Kind: document.KindButton,
							Rect:  document.Rect{X: 10, Y: 50, W: 80, H: 30},
							Props: &document.NodeProps{Label: "去火星", LinkPage: "p_ghost"}},
					}}},
			{ID: "p_b", Name: "详情", Viewport: document.Viewport{W: 600, H: 400},
				Root: &document.Node{ID: "n_b", Name: "b_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 600, H: 400}}},
		},
	}
	b := newTestBackend(t)
	b.bus = command.NewBus(doc)
	return b
}

// TestFlowOverRPC doc.flow 的 JSON 形态。
func TestFlowOverRPC(t *testing.T) {
	h := NewHandler(flowBackend(t))
	_, raw := rpc(t, h, MethodFlow, FlowParams{})
	var res FlowResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Format != "json" || res.Graph == nil {
		t.Fatalf("result = %+v", res)
	}
	g := res.Graph
	if len(g.Pages) != 2 || len(g.Edges) != 1 || len(g.Broken) != 1 {
		t.Fatalf("graph = %+v", g)
	}
	if g.Edges[0].ToPage != "p_b" || g.Edges[0].Trigger != "去详情" {
		t.Fatalf("edge = %+v", g.Edges[0])
	}
	if g.Broken[0].Target != "p_ghost" {
		t.Fatalf("broken = %+v", g.Broken[0])
	}
}

// TestFlowMermaidOverRPC format=mermaid 返回可直接粘贴的文本。
func TestFlowMermaidOverRPC(t *testing.T) {
	h := NewHandler(flowBackend(t))
	_, raw := rpc(t, h, MethodFlow, FlowParams{Format: "mermaid"})
	var res FlowResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Format != "mermaid" || res.Graph != nil {
		t.Fatalf("result = %+v", res)
	}
	if !strings.HasPrefix(res.Text, "flowchart LR\n") {
		t.Fatalf("text = %q", res.Text)
	}
	if !strings.Contains(res.Text, "p_a -->|去详情| p_b") {
		t.Fatalf("text lacks the edge:\n%s", res.Text)
	}
}

// TestFlowPageFilter page 过滤只留相关边，节点集合不变。
func TestFlowPageFilter(t *testing.T) {
	h := NewHandler(flowBackend(t))
	_, raw := rpc(t, h, MethodFlow, FlowParams{Page: "p_b"})
	var res FlowResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Graph.Pages) != 2 {
		t.Fatalf("filter changed the node set: %+v", res.Graph.Pages)
	}
	if len(res.Graph.Edges) != 1 || len(res.Graph.Broken) != 0 {
		t.Fatalf("filtered graph = %+v", res.Graph)
	}
	if res.Page != "p_b" {
		t.Fatalf("page echo = %q", res.Page)
	}
}

// TestFlowRejectsBadInput 未知页面是 -32002，未知 format 是 -32602。
func TestFlowRejectsBadInput(t *testing.T) {
	h := NewHandler(flowBackend(t))
	resp := h.Handle(mustRequest(t, MethodFlow, FlowParams{Page: "nope"}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("unknown page = %+v", resp.Error)
	}
	resp = h.Handle(mustRequest(t, MethodFlow, FlowParams{Format: "dot"}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("unknown format = %+v", resp.Error)
	}
	// 未知字段被严格解码拒绝。
	req := Request{JSONRPC: JSONRPCVersion, ID: []byte("1"), Method: MethodFlow,
		Params: []byte(`{"formatt":"mermaid"}`)}
	if resp := h.Handle(req); resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("unknown field = %+v", resp.Error)
	}
}

// TestSchemaDocumentsFlow 自描述里要有 doc.flow 的一句话。
func TestSchemaDocumentsFlow(t *testing.T) {
	s := BuildSchema()
	if !strings.Contains(s.FlowRule, "doc.flow") || !strings.Contains(s.FlowRule, "link_page") {
		t.Fatalf("flow_rule = %q", s.FlowRule)
	}
	overview, err := BuildSchemaSection(SchemaSectionOverview)
	if err != nil {
		t.Fatal(err)
	}
	if overview.FlowRule == "" {
		t.Fatal("overview lost the flow rule")
	}
}
