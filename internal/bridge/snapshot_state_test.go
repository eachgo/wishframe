package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// snapshotStateBackend 一页带两个互斥的状态变体，active_state=only_base。
func snapshotStateBackend(t *testing.T) *stubBackend {
	t.Helper()
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{{
			ID: "p_0001", Name: "t", Viewport: document.Viewport{W: 320, H: 200},
			States:      []document.NodeState{{Name: "only_base", Visible: []string{"n_a"}}},
			ActiveState: "only_base",
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 320, H: 200},
				Children: []*document.Node{
					{ID: "n_a", Name: "base", Kind: document.KindContainer,
						Rect: document.Rect{W: 320, H: 200},
						Children: []*document.Node{{ID: "n_a_txt", Name: "a", Kind: document.KindText,
							Rect:  document.Rect{X: 10, Y: 10, W: 100, H: 20},
							Props: &document.NodeProps{Text: "BASE"}}}},
					{ID: "n_b", Name: "variant", Kind: document.KindContainer,
						Rect: document.Rect{W: 320, H: 200},
						Children: []*document.Node{{ID: "n_b_txt", Name: "b", Kind: document.KindText,
							Rect:  document.Rect{X: 10, Y: 10, W: 100, H: 20},
							Props: &document.NodeProps{Text: "VARIANT"}}}},
				}},
		}},
	}
	b := newTestBackend(t)
	b.bus = command.NewBus(doc)
	return b
}

// TestSnapshotHonorsPageActiveState P1-1：快照按页面 active_state 出图。
func TestSnapshotHonorsPageActiveState(t *testing.T) {
	h := NewHandler(snapshotStateBackend(t))
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Inline: true})
	var res SnapshotResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SVG, "BASE") || strings.Contains(res.SVG, "VARIANT") {
		t.Fatalf("snapshot ignored page.ActiveState: %s", res.SVG)
	}
}

// TestSnapshotStateOverride P2-3：--state 只读切换渲染分支并回显 state。
func TestSnapshotStateOverride(t *testing.T) {
	b := snapshotStateBackend(t)
	h := NewHandler(b)
	rev := b.bus.Revision()
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Inline: true, State: "only_base"})
	var res SnapshotResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.State != "only_base" {
		t.Fatalf("state echo = %q", res.State)
	}
	if !strings.Contains(res.SVG, "BASE") || strings.Contains(res.SVG, "VARIANT") {
		t.Fatalf("snapshot with state=only_base drew the wrong branch: %s", res.SVG)
	}
	// 只读：不改文档、不涨修订号。
	if b.bus.Revision() != rev {
		t.Fatalf("snapshot --state changed the revision")
	}
	page, _ := b.bus.Document().FindPage("p_0001")
	if page.ActiveState != "only_base" {
		t.Fatalf("document active_state mutated to %q", page.ActiveState)
	}
}

// TestSnapshotStateUnknownIsError 不存在的状态报参数错误并列出可用状态。
func TestSnapshotStateUnknownIsError(t *testing.T) {
	h := NewHandler(snapshotStateBackend(t))
	resp := h.Handle(mustRequest(t, MethodSnapshot, SnapshotParams{State: "ghost"}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("unknown state = %+v, want -32602", resp.Error)
	}
	if !strings.Contains(resp.Error.Message, "only_base") {
		t.Fatalf("error should list available states: %q", resp.Error.Message)
	}
}

// TestSnapshotStateWithPNGRejected 只读状态切换仅支持 SVG，PNG 明确拒绝。
func TestSnapshotStateWithPNGRejected(t *testing.T) {
	h := NewHandler(snapshotStateBackend(t))
	resp := h.Handle(mustRequest(t, MethodSnapshot, SnapshotParams{Format: "png", State: "only_base"}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("png + state = %+v, want -32602", resp.Error)
	}
}
