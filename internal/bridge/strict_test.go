package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// TestUnknownFieldsAreRejected 未知 JSON 字段不再被静默丢弃（B-01）。
func TestUnknownFieldsAreRejected(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)

	cases := []struct {
		name   string
		params string
		want   string
	}{
		{"unknown op key", `{"summary":"x","colour":"red","ops":[]}`, "colour"},
		{"unknown node key", `{"summary":"x","ops":[{"type":"add_node","page_id":"p_main",
			"node":{"name":"n","kind":"text","rect":{"x":0,"y":0,"w":1,"h":1},"colour":"red"}}]}`, "colour"},
		{"unknown props key", `{"summary":"x","ops":[{"type":"add_node","page_id":"p_main",
			"node":{"name":"n","kind":"text","rect":{"x":0,"y":0,"w":1,"h":1},
			"props":{"fontSize":"lg"}}}]}`, "fontSize"},
		{"unknown rect key", `{"summary":"x","ops":[{"type":"move_resize","page_id":"p_main",
			"node_id":"n_tree","rect":{"x":0,"y":0,"w":10,"h":10,"z":1}}]}`, "z"},
	}
	for _, tc := range cases {
		resp := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("1"),
			Method: MethodApply, Params: json.RawMessage(tc.params)})
		if resp.Error == nil {
			t.Fatalf("%s: the unknown field was accepted", tc.name)
		}
		if resp.Error.Code != CodeInvalidParams {
			t.Fatalf("%s: code = %d, want invalid params", tc.name, resp.Error.Code)
		}
		body := resp.Error.Error() + " " + resp.Error.Message
		if resp.Error.Data != nil {
			body += " " + resp.Error.Data.Reason
		}
		if !strings.Contains(body, tc.want) {
			t.Fatalf("%s: error = %q, want it to name %q", tc.name, body, tc.want)
		}
	}

	// 空参数与 null 仍然容错（ping / summary 传空对象不该报错）。
	for _, params := range []string{"", "null", "{}"} {
		var raw json.RawMessage
		if params != "" {
			raw = json.RawMessage(params)
		}
		resp := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("2"),
			Method: MethodSummary, Params: raw})
		if resp.Error != nil {
			t.Fatalf("params %q: %+v", params, resp.Error)
		}
	}

	// 合法的字段照常通过。
	resp := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: json.RawMessage("3"),
		Method: MethodApply, Params: json.RawMessage(`{"summary":"ok","ops":[
			{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"sidebar_v2"}]}`)})
	if resp.Error != nil {
		t.Fatalf("a valid payload was rejected: %+v", resp.Error)
	}
}

// TestAddNodeValidatesChildren add_node 的子树里非法 kind / 不支持的 props 整批回滚。
func TestAddNodeValidatesChildren(t *testing.T) {
	backend := newTestBackend(t)
	h := NewHandler(backend)
	before := backend.Bus().Revision()

	// 子节点 kind 非法。
	bad := []command.Op{{
		Type: command.OpAddNode, PageID: "p_main",
		Node: &document.Node{
			Name: "panel", Kind: document.KindContainer,
			Rect: document.Rect{W: 200, H: 200},
			Children: []*document.Node{{
				Name: "kid", Kind: document.NodeKind("chart"),
				Rect: document.Rect{W: 10, H: 10},
			}},
		},
	}}
	resp := h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "kids", Ops: bad}))
	if resp.Error == nil {
		t.Fatal("an invalid nested kind was accepted")
	}
	if !strings.Contains(backend.bus.Document().Pages[0].Name, "main") {
		t.Fatal("the document changed after a rejected batch")
	}
	if backend.Bus().Revision() != before {
		t.Fatalf("revision moved %d → %d on a rejected batch", before, backend.Bus().Revision())
	}

	// 子节点 props 与它的 kind 不匹配（text 不支持 shape）。
	bad[0].Node.Children[0] = &document.Node{
		Name: "kid", Kind: document.KindText,
		Rect:  document.Rect{W: 10, H: 10},
		Props: &document.NodeProps{Shape: document.ShapeCircle},
	}
	resp = h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "kids", Ops: bad}))
	if resp.Error == nil {
		t.Fatal("a child prop unsupported by its kind was accepted")
	}
	if resp.Error.Data == nil || !strings.Contains(resp.Error.Data.Reason, "children[0]") {
		t.Fatalf("the error should point at the child: %+v", resp.Error.Data)
	}

	// 合法子树照常落地。
	good := []command.Op{{
		Type: command.OpAddNode, PageID: "p_main",
		Node: &document.Node{
			ID: "n_panel", Name: "panel", Kind: document.KindContainer,
			Rect: document.Rect{X: 0, Y: 0, W: 200, H: 200},
			Children: []*document.Node{{
				ID: "n_kid", Name: "kid", Kind: document.KindText,
				Rect: document.Rect{X: 8, Y: 8, W: 100, H: 20},
				// text 支持 font_size：嵌套节点的合法 props 不能被误杀。
				Props: &document.NodeProps{Text: "hi", FontSize: document.FontSizeLG},
			}},
		},
	}}
	resp = h.Handle(mustRequest(t, MethodApply, ApplyParams{Summary: "good", Ops: good}))
	if resp.Error != nil {
		t.Fatalf("a valid nested subtree was rejected: %+v", resp.Error)
	}
	page, _ := backend.Bus().Document().FindPage("p_main")
	if node, ok := page.FindNode("n_panel"); !ok || len(node.Children) != 1 {
		t.Fatalf("the subtree did not land: %+v", page.Root)
	}
	if kid, ok := page.FindNode("n_kid"); !ok || kid.Props.FontSize != document.FontSizeLG {
		t.Fatalf("the child lost its props: %+v", kid)
	}
}
