package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// kitTempDir 把全局库指到临时目录（TestMain 已经隔离过一次，这里再收窄）。
func kitTempDir(t *testing.T) *kit.Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kits")
	t.Setenv("WISHFRAME_KIT_DIR", dir)
	return kit.NewStore(dir)
}

// TestSaveNodeAsStencilAndStamp 存为控件 → 放到画布 → 一次 Ctrl+Z 撤回整组。
func TestSaveNodeAsStencilAndStamp(t *testing.T) {
	kitTempDir(t)
	a := newTestApp(t)
	// 造一个容器 + 两个子节点，整体存成控件。
	if _, err := a.ctl.AddWidget(document.KindCard); err != nil {
		t.Fatal(err)
	}
	card := a.ctl.SelectedNodeID()
	for _, kind := range []document.NodeKind{document.KindText, document.KindButton} {
		a.ctl.Select(card)
		if _, err := a.ctl.AddWidget(kind); err != nil {
			t.Fatal(err)
		}
	}
	a.ctl.Select(card)

	st, err := a.ctl.SaveNodeAsStencil(card, kit.DefaultKitID, kit.DefaultKitName,
		kit.StencilMeta{Name: "卡片组合", Tags: []string{"卡片"}})
	if err != nil {
		t.Fatalf("SaveNodeAsStencil: %v", err)
	}
	if st.Width <= 0 || st.Height <= 0 || len(st.Nodes) != 1 {
		t.Fatalf("stencil = %+v", st.Summary(kit.DefaultKitID))
	}
	// 控件集确实落盘了。
	if _, err := a.ctl.kitStore().Get(kit.DefaultKitID); err != nil {
		t.Fatalf("kit not stored: %v", err)
	}
	// 列表里能看到它。
	sums := a.ctl.KitStencils("", "")
	if len(sums) != 1 || sums[0].NodeCount != 3 {
		t.Fatalf("summaries = %+v, want one stencil with 3 nodes", sums)
	}

	// 放置：整组是一笔事务。
	// 选中的是那张卡片（容器）：控件应当放进它里面，而不是页面根。
	before := len(mustNodeIn(t, a.ctl, card).Children)
	if _, err := a.ctl.StampStencil(kit.DefaultKitID, st.ID); err != nil {
		t.Fatalf("StampStencil: %v", err)
	}
	page := mustPage(t, a.ctl)
	if got := len(mustNodeIn(t, a.ctl, card).Children); got != before+1 {
		t.Fatalf("card children = %d, want %d (one new group inside the selected container)", got, before+1)
	}
	_ = page
	placed := a.ctl.SelectedNodeID()
	root := mustNodeIn(t, a.ctl, placed)
	if len(root.Children) != 2 {
		t.Fatalf("placed group has %d children, want 2", len(root.Children))
	}
	// 名字不能与原页冲突。
	if root.Name == mustNodeIn(t, a.ctl, card).Name {
		t.Fatalf("placed node reused the name %q", root.Name)
	}

	// 一次撤销撤掉整组。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := len(mustNodeIn(t, a.ctl, card).Children); got != before {
		t.Fatalf("after undo card children = %d, want %d", got, before)
	}
}

// TestSaveAsStencilDialogValidation 存为控件弹窗：空名称要内联报错、不写盘。
func TestSaveAsStencilDialogValidation(t *testing.T) {
	store := kitTempDir(t)
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("存为控件"); err != nil {
		t.Fatalf("click 存为控件: %v", err)
	}
	tt.Frame()
	if !a.kitSaveOpen.Peek() {
		t.Fatalf("the dialog did not open, texts: %v", tt.Texts())
	}
	a.kitSaveName.Set("   ")
	a.commitKitSave()
	if a.kitSaveErr.Peek() != "" {
		t.Fatalf("unexpected dialog error: %q", a.kitSaveErr.Peek())
	}
	// 名称空 → 字段内联报错，弹窗不关。
	if !a.kitSaveOpen.Peek() {
		t.Fatal("the dialog closed despite an invalid name")
	}
	if got := a.fieldError(kitErrName); got == "" {
		t.Fatal("no inline error for the empty name")
	}
	if list, _ := store.List(); len(list) != 0 {
		t.Fatalf("a kit was written despite the validation error: %+v", list)
	}

	// 填好名字后保存成功。
	a.kitSaveName.Set("主按钮")
	a.commitKitSave()
	if a.kitSaveOpen.Peek() {
		t.Fatal("the dialog stayed open after a successful save")
	}
	if list, _ := store.List(); len(list) != 1 || list[0].Count != 1 {
		t.Fatalf("kits = %+v", list)
	}
	if a.kitTab.Peek() != kitTabKits {
		t.Fatalf("tab = %q, want the kit panel after saving", a.kitTab.Peek())
	}
}

// TestKitPanelListsAndStamps 控件集面板：切过去、看到列表、点一行就放置。
func TestKitPanelListsAndStamps(t *testing.T) {
	kitTempDir(t)
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	node := a.ctl.SelectedNodeID()
	if _, err := a.ctl.SaveNodeAsStencil(node, kit.DefaultKitID, kit.DefaultKitName,
		kit.StencilMeta{Name: "发送按钮"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("控件集"); err != nil {
		t.Fatalf("switch to kits: %v", err)
	}
	a.reloadKits()
	tt.Frame()
	if !tt.HasText("发送按钮") {
		t.Fatalf("stencil not listed, texts: %v", tt.Texts())
	}
	// 选中按钮（不是容器）：控件落在页面根下。
	a.ctl.Select(node)
	before := len(mustPage(t, a.ctl).Root.Children)
	if err := tt.Click("发送按钮"); err != nil {
		t.Fatalf("click the stencil: %v", err)
	}
	tt.Frame()
	if got := len(mustPage(t, a.ctl).Root.Children); got != before+1 {
		t.Fatalf("children = %d, want %d", got, before+1)
	}
}

// TestKitImportConflictNeedsConfirmation 导入同 ID 控件集：先报冲突，再确认覆盖。
func TestKitImportConflictNeedsConfirmation(t *testing.T) {
	store := kitTempDir(t)
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.SaveNodeAsStencil(a.ctl.SelectedNodeID(), kit.DefaultKitID,
		kit.DefaultKitName, kit.StencilMeta{Name: "按钮甲"}); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(t.TempDir(), "shared"+kit.Ext)
	if err := store.Export(kit.DefaultKitID, shared, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.ImportKit(shared, false); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Fatalf("import = %v, want a conflict", err)
	}
	if _, err := a.ctl.ImportKit(shared, true); err != nil {
		t.Fatalf("forced import: %v", err)
	}
}

// TestKitPanelSurvivesBrokenFile 目录里有一个坏文件时，列表照常显示其余控件集。
func TestKitPanelSurvivesBrokenFile(t *testing.T) {
	store := kitTempDir(t)
	if _, err := store.UpsertStencil(kit.DefaultKitID, kit.DefaultKitName, kit.Stencil{
		ID: "ok", Name: "好控件", Width: 10, Height: 10,
		Nodes: []*document.Node{{ID: "n1", Name: "n1", Kind: document.KindButton,
			Rect: document.Rect{W: 10, H: 10}}},
	}); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(store.Dir(), "broken"+kit.Ext)
	if err := os.WriteFile(broken, []byte(`{"format":"wishframe.kit/v1"`), 0o600); err != nil {
		t.Fatal(err)
	}
	list := a_kitsOf(t, store)
	if len(list) != 1 || list[0].ID != kit.DefaultKitID {
		t.Fatalf("list = %+v, want the good kit only", list)
	}
}

// a_kitsOf 是"GUI 看到的列表"（跳过坏文件）。
func a_kitsOf(t *testing.T, store *kit.Store) []kit.KitSummary {
	t.Helper()
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	return list
}
