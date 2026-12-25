package command

import (
	"encoding/json"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// stateMergeDoc 一页两个子节点，用来验证 set_state 按字段合并（P2-2）。
func stateMergeDoc() *document.Document {
	return &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{{
			ID: "p_1", Name: "t", Viewport: document.Viewport{W: 320, H: 200},
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{X: 0, Y: 0, W: 320, H: 200},
				Children: []*document.Node{
					{ID: "n_a", Name: "a", Kind: document.KindContainer,
						Rect: document.Rect{W: 100, H: 100}},
					{ID: "n_b", Name: "b", Kind: document.KindContainer,
						Rect: document.Rect{W: 100, H: 100}},
				}},
		}},
	}
}

func applyJSONOps(t *testing.T, bus *Bus, raw string) {
	t.Helper()
	var ops []Op
	if err := json.Unmarshal([]byte(raw), &ops); err != nil {
		t.Fatalf("decode ops: %v", err)
	}
	if _, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: "state", Ops: ops}); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

func pageStateOf(t *testing.T, bus *Bus, name string) document.NodeState {
	t.Helper()
	page, ok := bus.Document().FindPage("p_1")
	if !ok {
		t.Fatal("page gone")
	}
	for _, st := range page.States {
		if st.Name == name {
			return st
		}
	}
	t.Fatalf("state %q not found in %+v", name, page.States)
	return document.NodeState{}
}

// TestSetStateByNameOnlyKeepsDefinition P2-2：只传 name 的 set_state 是"激活/
// 引用"语义，不能把已有白名单与覆盖文案清空。
func TestSetStateByNameOnlyKeepsDefinition(t *testing.T) {
	bus := NewBus(stateMergeDoc())
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a","visible":["n_a"],"text":"ONLY A"},"activate":true}]`)
	st := pageStateOf(t, bus, "only_a")
	if len(st.Visible) != 1 || st.Visible[0] != "n_a" || st.Text != "ONLY A" {
		t.Fatalf("definition after create = %+v", st)
	}

	// 只传 name（切到该状态 / 重新激活）：定义原样保留。
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a"},"activate":true}]`)
	st = pageStateOf(t, bus, "only_a")
	if len(st.Visible) != 1 || st.Visible[0] != "n_a" {
		t.Fatalf("name-only set_state wiped the whitelist: %+v", st)
	}
	if st.Text != "ONLY A" {
		t.Fatalf("name-only set_state wiped the text override: %q", st.Text)
	}
	page, _ := bus.Document().FindPage("p_1")
	if page.ActiveState != "only_a" {
		t.Fatalf("active_state = %q, want only_a", page.ActiveState)
	}
}

// TestSetStateExplicitEmptyClearsWhitelist 显式写 "visible":[] 才是清空白名单。
func TestSetStateExplicitEmptyClearsWhitelist(t *testing.T) {
	bus := NewBus(stateMergeDoc())
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a","visible":["n_a"],"text":"ONLY A"},"activate":true}]`)
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a","visible":[]}}]`)
	st := pageStateOf(t, bus, "only_a")
	if len(st.Visible) != 0 {
		t.Fatalf("explicit empty visible did not clear the whitelist: %+v", st)
	}
	// 没写的 text 仍保留。
	if st.Text != "ONLY A" {
		t.Fatalf("text = %q, want it preserved", st.Text)
	}
}

// TestSetStatePartialUpdateReplacesGivenField 给出 visible 就替换 visible，
// 未给出的 hidden/text 保留。
func TestSetStatePartialUpdateReplacesGivenField(t *testing.T) {
	bus := NewBus(stateMergeDoc())
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a","visible":["n_a"],"text":"T"},"activate":true}]`)
	applyJSONOps(t, bus, `[{"type":"set_state","page_id":"p_1",
		"state":{"name":"only_a","visible":["n_b"]}}]`)
	st := pageStateOf(t, bus, "only_a")
	if len(st.Visible) != 1 || st.Visible[0] != "n_b" {
		t.Fatalf("visible = %v, want [n_b]", st.Visible)
	}
	if st.Text != "T" {
		t.Fatalf("text = %q, want T preserved", st.Text)
	}
}

// TestNodeStateRejectsUnknownField 状态也走严格解码。
func TestNodeStateRejectsUnknownField(t *testing.T) {
	var ops []Op
	if err := json.Unmarshal([]byte(`[{"type":"set_state","page_id":"p_1","state":{"name":"x","visble":["n_a"]}}]`), &ops); err == nil {
		t.Fatal("an unknown state field was accepted")
	}
}
