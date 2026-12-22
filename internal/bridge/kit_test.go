package bridge

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// kitHandler 造一个使用临时控件集目录的 Handler。
func kitHandler(t *testing.T) (*Handler, *kit.Store) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kits")
	return NewHandlerWithKits(newTestBackend(t), kit.NewStore(dir)), kit.NewStore(dir)
}

// TestKitSaveListStampUndo 走一遍闭环：save → list → stamp → undo。
func TestKitSaveListStampUndo(t *testing.T) {
	h, store := kitHandler(t)

	// 找一个"非容器"节点当作模板来源（fixture 里最深层的是 tree）。
	var nodeID string
	_, raw := rpc(t, h, MethodTree, TreeParams{Page: "p_main"})
	var tree document.Node
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	document.WalkNodes(&tree, func(n *document.Node) bool {
		if n.Kind == document.KindTree && nodeID == "" {
			nodeID = n.ID
		}
		return true
	})
	if nodeID == "" {
		t.Fatal("fixture has no tree node to use as a stencil")
	}

	resp, raw := rpc(t, h, MethodKitSave, KitSaveParams{
		Page: "p_main", NodeIDs: []string{nodeID}, Name: "主按钮", Tags: []string{"按钮"},
	})
	if resp.Error != nil {
		t.Fatalf("kit.save: %+v", resp.Error)
	}
	var saved struct {
		KitID   string `json:"kit_id"`
		Stencil struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			NodeCount int    `json:"node_count"`
		} `json:"stencil"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.KitID != kit.DefaultKitID || saved.Stencil.NodeCount != 1 {
		t.Fatalf("saved = %+v", saved)
	}
	// 真的写进了全局库。
	if _, err := store.Get(kit.DefaultKitID); err != nil {
		t.Fatalf("store: %v", err)
	}

	// list
	_, raw = rpc(t, h, MethodKitList, KitListParams{})
	var list KitListResult
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || len(list.Kits) != 1 || list.Kits[0].Count != 1 {
		t.Fatalf("list = %+v", list)
	}

	// stamp：整组是一笔事务，作者是 agent。
	opsBefore := h.backend.Bus().Revision()
	_, raw = rpc(t, h, MethodKitStamp, KitStampParams{
		Page: "p_main", StencilID: saved.Stencil.ID, X: 500, Y: 400,
	})
	var stamped KitStampResult
	if err := json.Unmarshal(raw, &stamped); err != nil {
		t.Fatal(err)
	}
	if stamped.Revision != opsBefore+1 {
		t.Fatalf("revision = %d, want %d (one transaction)", stamped.Revision, opsBefore+1)
	}
	if len(stamped.TopIDs) != 1 || len(stamped.CreatedIDs) != 1 {
		t.Fatalf("stamped = %+v", stamped)
	}
	node := findNodeAnywhere(t, h.backend.Bus().Document(), stamped.TopIDs[0])
	if node == nil {
		t.Fatal("the stamped node is not in the document")
	}
	if node.Rect.X != 500 || node.Rect.Y != 400 {
		t.Fatalf("placed at (%g,%g), want (500,400)", node.Rect.X, node.Rect.Y)
	}

	// undo：一次撤回整组。
	resp, _ = rpc(t, h, MethodUndo, nil)
	if resp.Error != nil {
		t.Fatalf("undo: %+v", resp.Error)
	}
	if findNodeAnywhere(t, h.backend.Bus().Document(), stamped.TopIDs[0]) != nil {
		t.Fatal("undo left the stamped group behind")
	}
}

// findNodeAnywhere 在整份文档里按 ID 找节点。
func findNodeAnywhere(t *testing.T, doc *document.Document, id string) *document.Node {
	t.Helper()
	for i := range doc.Pages {
		if n, ok := doc.Pages[i].FindNode(id); ok {
			return n
		}
	}
	return nil
}

// TestKitStampDefaultsToFreeSpot 省略坐标时自动找空位，不会堆在 (0,0)。
func TestKitStampDefaultsToFreeSpot(t *testing.T) {
	h, _ := kitHandler(t)
	nodes := []*document.Node{{ID: "n_x", Name: "chip", Kind: document.KindButton,
		Rect: document.Rect{W: 60, H: 24}}}
	if resp, _ := rpc(t, h, MethodKitSave, KitSaveParams{
		Nodes: nodes, Name: "小徽标",
	}); resp.Error != nil {
		t.Fatalf("kit.save from nodes: %+v", resp.Error)
	}
	_, raw := rpc(t, h, MethodKitStamp, KitStampParams{Page: "p_main", StencilID: "小徽标"})
	var out KitStampResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	node := findNodeAnywhere(t, h.backend.Bus().Document(), out.TopIDs[0])
	if node == nil {
		t.Fatal("stamp produced nothing")
	}
	if node.Rect.X == 0 && node.Rect.Y == 0 {
		t.Fatalf("stamp defaulted to the origin: %+v", node.Rect)
	}
}

// TestKitStampRefusedWhenPaused 暂停接收时放置也要被拒（与 tx.apply 同一道门）。
func TestKitStampRefusedWhenPaused(t *testing.T) {
	gated := &gatedBackend{stubBackend: newTestBackend(t)}
	dir := filepath.Join(t.TempDir(), "kits")
	h := NewHandlerWithKits(gated, kit.NewStore(dir))
	if _, err := kit.NewStore(dir).UpsertStencil(kit.DefaultKitID, kit.DefaultKitName, kit.Stencil{
		ID: "s", Name: "s", Width: 40, Height: 20,
		Nodes: []*document.Node{{ID: "n1", Name: "n1", Kind: document.KindButton,
			Rect: document.Rect{W: 40, H: 20}}},
	}); err != nil {
		t.Fatal(err)
	}
	gated.paused = true
	resp := h.Handle(mustRequest(t, MethodKitStamp, KitStampParams{Page: "p_main", StencilID: "s"}))
	if resp.Error == nil || resp.Error.Code != CodeUnavailable {
		t.Fatalf("stamp while paused = %+v, want CodeUnavailable", resp.Error)
	}
}

// TestKitSaveRejectsUnknownNode 提取不存在的节点要报"找不到"，而不是写出空模板。
func TestKitSaveRejectsUnknownNode(t *testing.T) {
	h, _ := kitHandler(t)
	resp := h.Handle(mustRequest(t, MethodKitSave, KitSaveParams{
		Page: "p_main", NodeIDs: []string{"n_ghost"}, Name: "幽灵",
	}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("save unknown node = %+v", resp.Error)
	}
}

// TestKitDeleteAndGet 删除控件 / 整个控件集与 get 的报错。
func TestKitDeleteAndGet(t *testing.T) {
	h, store := kitHandler(t)
	if _, err := store.UpsertStencil(kit.DefaultKitID, kit.DefaultKitName, kit.Stencil{
		ID: "s", Name: "s", Width: 10, Height: 10,
		Nodes: []*document.Node{{ID: "n1", Name: "n1", Kind: document.KindButton,
			Rect: document.Rect{W: 10, H: 10}}},
	}); err != nil {
		t.Fatal(err)
	}
	if resp, _ := rpc(t, h, MethodKitGet, KitGetParams{KitID: kit.DefaultKitID}); resp.Error != nil {
		t.Fatalf("get: %+v", resp.Error)
	}
	resp := h.Handle(mustRequest(t, MethodKitGet, KitGetParams{KitID: "nope"}))
	if resp.Error == nil || resp.Error.Code != CodeNotFound {
		t.Fatalf("get missing = %+v", resp.Error)
	}
	if resp, _ := rpc(t, h, MethodKitDelete, KitDeleteParams{
		KitID: kit.DefaultKitID, StencilID: "s"}); resp.Error != nil {
		t.Fatalf("delete stencil: %+v", resp.Error)
	}
	if resp, _ := rpc(t, h, MethodKitDelete, KitDeleteParams{KitID: kit.DefaultKitID}); resp.Error != nil {
		t.Fatalf("delete kit: %+v", resp.Error)
	}
	if _, err := store.Get(kit.DefaultKitID); err == nil {
		t.Fatal("the kit survived deletion")
	}
}

// TestSchemaDocumentsKits 自描述里必须写明控件集：目录规则、格式与方法。
func TestSchemaDocumentsKits(t *testing.T) {
	s := BuildSchema()
	if s.Kits == nil {
		t.Fatal("schema has no kits section")
	}
	if s.Kits.Format != kit.Format || s.Kits.Ext != kit.Ext {
		t.Fatalf("kits = %+v", s.Kits)
	}
	joined := strings.Join(s.Kits.Methods, ",")
	for _, m := range []string{MethodKitList, MethodKitStamp, MethodKitSave, MethodKitDelete, MethodKitGet} {
		if !strings.Contains(joined, m) {
			t.Fatalf("schema kits.methods lacks %q: %v", m, s.Kits.Methods)
		}
	}
	if !strings.Contains(s.Kits.Dir, "WISHFRAME_KIT_DIR") {
		t.Fatalf("dir rule = %q", s.Kits.Dir)
	}
}
