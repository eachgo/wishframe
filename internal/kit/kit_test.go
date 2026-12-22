package kit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// fixturePage 造一页：一个容器（含两个子节点）+ 一个独立按钮。
//
//	p_card   (100,80,300×140)
//	  n_title (110,90,200×24)
//	  n_body  (110,120,260×80)
//	n_go     (100,240,80×30)   ← 指向 p_other 的跳转 + 动态状态
func fixturePage() *document.Page {
	return &document.Page{
		ID: "p_main", Name: "main", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 800, H: 600},
			Children: []*document.Node{
				{ID: "n_card", Name: "card", Kind: document.KindCard,
					Rect: document.Rect{X: 100, Y: 80, W: 300, H: 140},
					Children: []*document.Node{
						{ID: "n_title", Name: "title", Kind: document.KindText,
							Rect:  document.Rect{X: 110, Y: 90, W: 200, H: 24},
							Props: &document.NodeProps{Text: "标题"}},
						{ID: "n_body", Name: "body", Kind: document.KindText,
							Rect:  document.Rect{X: 110, Y: 120, W: 260, H: 80},
							Props: &document.NodeProps{Text: "正文"}},
					}},
				{ID: "n_go", Name: "go", Kind: document.KindButton,
					Rect:        document.Rect{X: 100, Y: 240, W: 80, H: 30},
					Props:       &document.NodeProps{Label: "去下一屏", LinkPage: "p_other"},
					States:      []document.NodeState{{Name: "loading", Text: "载入中"}},
					ActiveState: "loading"},
			}},
	}
}

func TestExtractSingleNodeNormalisesToOrigin(t *testing.T) {
	st, err := ExtractStencil(fixturePage(), []string{"n_go"}, StencilMeta{Name: "按钮"})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Nodes) != 1 {
		t.Fatalf("nodes = %d", len(st.Nodes))
	}
	root := st.Nodes[0]
	if root.Rect.X != 0 || root.Rect.Y != 0 {
		t.Fatalf("root rect = (%g,%g), want origin", root.Rect.X, root.Rect.Y)
	}
	if st.Width != 80 || st.Height != 30 {
		t.Fatalf("size = %g×%g, want 80×30", st.Width, st.Height)
	}
}

func TestExtractContainerSubtractsEveryNode(t *testing.T) {
	st, err := ExtractStencil(fixturePage(), []string{"n_card"}, StencilMeta{Name: "卡片"})
	if err != nil {
		t.Fatal(err)
	}
	card := st.Nodes[0]
	if card.Rect.X != 0 || card.Rect.Y != 0 {
		t.Fatalf("card at (%g,%g)", card.Rect.X, card.Rect.Y)
	}
	// 子节点也必须一起平移：否则它会留在原页面的位置（100,80 处）。
	var title, body *document.Node
	for _, c := range card.Children {
		switch c.ID {
		case "n_title":
			title = c
		case "n_body":
			body = c
		}
	}
	if title == nil || body == nil {
		t.Fatalf("children lost: %+v", card.Children)
	}
	if title.Rect.X != 10 || title.Rect.Y != 10 {
		t.Fatalf("title rect = (%g,%g), want (10,10)", title.Rect.X, title.Rect.Y)
	}
	if body.Rect.Y != 40 {
		t.Fatalf("body y = %g, want 40", body.Rect.Y)
	}
	if st.Width != 300 || st.Height != 140 {
		t.Fatalf("size = %g×%g", st.Width, st.Height)
	}
}

func TestExtractDedupesParentAndChild(t *testing.T) {
	// 同时选中容器与它的子节点：只应留下容器（否则子节点会被复制两份）。
	st, err := ExtractStencil(fixturePage(), []string{"n_card", "n_title", "n_go"},
		StencilMeta{Name: "混合"})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Nodes) != 2 {
		t.Fatalf("top-level nodes = %d, want 2 (card + go)", len(st.Nodes))
	}
	if st.Nodes[0].ID != "n_card" || st.Nodes[1].ID != "n_go" {
		t.Fatalf("order = %q,%q, want document order", st.Nodes[0].ID, st.Nodes[1].ID)
	}
	// 整组归零：包围盒从 (100,80) 到 (380,270)。
	if st.Nodes[0].Rect.X != 0 || st.Nodes[0].Rect.Y != 0 {
		t.Fatalf("first node at (%g,%g)", st.Nodes[0].Rect.X, st.Nodes[0].Rect.Y)
	}
	if st.Nodes[1].Rect.Y != 160 {
		t.Fatalf("second node y = %g, want 160", st.Nodes[1].Rect.Y)
	}
	// 联合包围盒：卡片 300 宽（100..400），按钮 80 宽（100..180）→ 300 宽；
	// 纵向 80..270 → 190 高。
	if st.Width != 300 || st.Height != 190 {
		t.Fatalf("union size = %g×%g, want 300×190", st.Width, st.Height)
	}
}

func TestExtractStripsCrossDocumentReferences(t *testing.T) {
	st, err := ExtractStencil(fixturePage(), []string{"n_go"}, StencilMeta{Name: "按钮"})
	if err != nil {
		t.Fatal(err)
	}
	n := st.Nodes[0]
	if n.Props.LinkPage != "" {
		t.Fatalf("link_page survived: %q", n.Props.LinkPage)
	}
	if len(n.States) != 0 || n.ActiveState != "" {
		t.Fatalf("states survived: %+v %q", n.States, n.ActiveState)
	}
	// 其它属性要留着：净化只针对跨文档引用。
	if n.Props.Label != "去下一屏" {
		t.Fatalf("label = %q", n.Props.Label)
	}
}

func TestExtractUsesComputedLayout(t *testing.T) {
	page := fixturePage()
	// 把卡片放进 row 自动布局：声明坐标不再是最终位置。
	card := page.Root.Children[0]
	card.Layout = &document.Layout{Mode: document.LayoutRow, Gap: 0}
	card.Children[0].Rect = document.Rect{X: 0, Y: 0, W: 100, H: 20}
	card.Children[1].Rect = document.Rect{X: 0, Y: 0, W: 100, H: 20}
	st, err := ExtractStencil(page, []string{"n_card"}, StencilMeta{Name: "布局卡片"})
	if err != nil {
		t.Fatal(err)
	}
	cardOut := st.Nodes[0]
	if cardOut.Rect.X != 0 || cardOut.Rect.Y != 0 {
		t.Fatalf("card at (%g,%g)", cardOut.Rect.X, cardOut.Rect.Y)
	}
	// row 布局把第二个子节点排到第一个右边：归零后它必须在 x>0。
	second := cardOut.Children[1]
	if second.Rect.X <= 0 {
		t.Fatalf("second child x = %g: computed layout was ignored", second.Rect.X)
	}
}

func TestInstantiateShiftsIDsNamesAndCoords(t *testing.T) {
	st, err := ExtractStencil(fixturePage(), []string{"n_card"}, StencilMeta{Name: "卡片"})
	if err != nil {
		t.Fatal(err)
	}
	doc := document.NewDocument("t")
	page := fixturePage()
	doc.Pages = []document.Page{*page}

	out, err := Instantiate(doc, page, st, 500, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("top nodes = %d", len(out))
	}
	root := out[0]
	if root.Rect.X != 500 || root.Rect.Y != 300 {
		t.Fatalf("root at (%g,%g), want (500,300)", root.Rect.X, root.Rect.Y)
	}
	if root.ID == "n_card" {
		t.Fatal("ID was not remapped")
	}
	// 子节点也要平移并换 ID/名字。
	child := root.Children[0]
	if child.Rect.X != 510 || child.Rect.Y != 310 {
		t.Fatalf("child at (%g,%g), want (510,310)", child.Rect.X, child.Rect.Y)
	}
	if child.ID == "n_title" || child.Name == "title" {
		t.Fatalf("child kept its identity: %q / %q", child.ID, child.Name)
	}
	// 名字去重：原页已经有 title，新名字要带后缀。
	if !strings.HasPrefix(child.Name, "title_") {
		t.Fatalf("child name = %q, want a title_N suffix", child.Name)
	}
	// 整棵子树的 ID 必须互不相同。
	seen := map[string]struct{}{}
	document.WalkNodes(root, func(n *document.Node) bool {
		if _, dup := seen[n.ID]; dup {
			t.Fatalf("duplicate id %q", n.ID)
		}
		seen[n.ID] = struct{}{}
		return true
	})
}

func TestInstantiateKeepsFreeNames(t *testing.T) {
	st, err := ExtractStencil(fixturePage(), []string{"n_go"}, StencilMeta{Name: "按钮"})
	if err != nil {
		t.Fatal(err)
	}
	// 换一个没有 go 这个名字的页面：名字应当原样保留。
	fresh := &document.Page{ID: "p_x", Name: "x", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_r", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300}}}
	doc := document.NewDocument("t")
	doc.Pages = []document.Page{*fresh}
	out, err := Instantiate(doc, fresh, st, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Name != "go" {
		t.Fatalf("name = %q, want the original", out[0].Name)
	}
}

// ── Store ──────────────────────────────────────────────────────────────────

func tempStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(filepath.Join(t.TempDir(), "kits"))
}

func sampleStencil(t *testing.T) Stencil {
	t.Helper()
	st, err := ExtractStencil(fixturePage(), []string{"n_go"}, StencilMeta{
		Name: "主按钮", Description: "带跳转的主行动按钮", Tags: []string{"按钮", "行动"}})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestStoreListEmptyWhenDirMissing(t *testing.T) {
	s := tempStore(t)
	list, err := s.List()
	if err != nil {
		t.Fatalf("List on a missing dir: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestStoreCRUD(t *testing.T) {
	s := tempStore(t)
	st := sampleStencil(t)
	k, err := s.UpsertStencil(DefaultKitID, DefaultKitName, st)
	if err != nil {
		t.Fatal(err)
	}
	if k.ID != DefaultKitID || k.Name != DefaultKitName || len(k.Items) != 1 {
		t.Fatalf("kit = %+v", k.Summary())
	}
	if k.Format != Format || k.UpdatedAt == "" {
		t.Fatalf("format/updated_at = %q / %q", k.Format, k.UpdatedAt)
	}

	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Count != 1 {
		t.Fatalf("list = %+v err = %v", list, err)
	}
	if len(list[0].Items) != 1 || list[0].Items[0].NodeCount != 1 {
		t.Fatalf("summary items = %+v", list[0].Items)
	}

	// 同名再存一次是"替换"，不是追加。
	st.Description = "改过的说明"
	if _, err := s.UpsertStencil(DefaultKitID, DefaultKitName, st); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(DefaultKitID)
	if err != nil || len(got.Items) != 1 || got.Items[0].Description != "改过的说明" {
		t.Fatalf("after upsert = %+v (%v)", got.Items, err)
	}

	if err := s.DeleteStencil(DefaultKitID, st.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(DefaultKitID); len(got.Items) != 0 {
		t.Fatalf("stencil survived delete: %+v", got.Items)
	}
	if err := s.DeleteStencil(DefaultKitID, st.ID); err != ErrStencilNotFound {
		t.Fatalf("second delete = %v, want ErrStencilNotFound", err)
	}
	if err := s.DeleteKit(DefaultKitID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(DefaultKitID); err != ErrKitNotFound {
		t.Fatalf("get after delete = %v", err)
	}
}

func TestExportRefusesOverwrite(t *testing.T) {
	s := tempStore(t)
	st := sampleStencil(t)
	if _, err := s.UpsertStencil(DefaultKitID, DefaultKitName, st); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "shared"+Ext)
	if err := s.Export(DefaultKitID, dest, false); err != nil {
		t.Fatalf("first export: %v", err)
	}
	if err := s.Export(DefaultKitID, dest, false); err != ErrTargetExists {
		t.Fatalf("second export = %v, want ErrTargetExists", err)
	}
	if err := s.Export(DefaultKitID, dest, true); err != nil {
		t.Fatalf("export --force: %v", err)
	}
}

func TestImportRejectsConflictAndGarbage(t *testing.T) {
	src := tempStore(t)
	st := sampleStencil(t)
	if _, err := src.UpsertStencil("team", "团队控件", st); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "team"+Ext)
	if err := src.Export("team", file, false); err != nil {
		t.Fatal(err)
	}

	dst := tempStore(t)
	if _, err := dst.Import(file, false); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := dst.Import(file, false); err != ErrKitExists {
		t.Fatalf("second import = %v, want ErrKitExists", err)
	}
	if _, err := dst.Import(file, true); err != nil {
		t.Fatalf("import --force: %v", err)
	}

	// 畸形 JSON：严格解码必须拒绝。
	bad := filepath.Join(t.TempDir(), "bad"+Ext)
	if err := os.WriteFile(bad, []byte(`{"format":"wishframe.kit/v1","id":"x"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Import(bad, true); err == nil {
		t.Fatal("truncated JSON was accepted")
	}
	// 未知字段同样拒绝。
	unknown := filepath.Join(t.TempDir(), "unknown"+Ext)
	body, _ := json.Marshal(map[string]any{
		"format": Format, "id": "u", "name": "u", "items": []any{}, "surprise": 1,
	})
	if err := os.WriteFile(unknown, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Import(unknown, true); err == nil {
		t.Fatal("an unknown field was accepted")
	}
	// 格式版本不对也拒绝。
	old := filepath.Join(t.TempDir(), "old"+Ext)
	if err := os.WriteFile(old, []byte(`{"format":"wishframe.kit/v0","id":"o","name":"o","items":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Import(old, true); err == nil {
		t.Fatal("a wrong format version was accepted")
	}
}

func TestValidateRejectsBadKits(t *testing.T) {
	good := sampleStencil(t)
	cases := map[string]Kit{
		"bad format":    {Format: "nope", ID: "k", Name: "k", Items: []Stencil{good}},
		"bad kit id":    {Format: Format, ID: "../etc", Name: "k", Items: []Stencil{good}},
		"empty name":    {Format: Format, ID: "k", Name: " ", Items: []Stencil{good}},
		"bad item id":   {Format: Format, ID: "k", Name: "k", Items: []Stencil{{ID: "a/b", Name: "n", Nodes: good.Nodes}}},
		"no nodes":      {Format: Format, ID: "k", Name: "k", Items: []Stencil{{ID: "s", Name: "n"}}},
		"negative size": {Format: Format, ID: "k", Name: "k", Items: []Stencil{{ID: "s", Name: "n", Width: -1, Nodes: good.Nodes}}},
		"invalid kind":  {Format: Format, ID: "k", Name: "k", Items: []Stencil{{ID: "s", Name: "n", Nodes: []*document.Node{{ID: "a", Name: "a", Kind: "banana"}}}}},
	}
	for name, k := range cases {
		if err := k.Validate(); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	ok := Kit{Format: Format, ID: "k", Name: "k", Items: []Stencil{good}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid kit was rejected: %v", err)
	}
	// 同 kit 内重复的控件 ID 要拒绝。
	dup := Kit{Format: Format, ID: "k", Name: "k", Items: []Stencil{good, good}}
	if err := dup.Validate(); err == nil {
		t.Fatal("duplicate stencil ids accepted")
	}
}

func TestDefaultDirHonoursEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WISHFRAME_KIT_DIR", dir)
	if got := DefaultDir(); got != dir {
		t.Fatalf("DefaultDir() = %q, want %q", got, dir)
	}
	t.Setenv("WISHFRAME_KIT_DIR", "")
	got := DefaultDir()
	if strings.Contains(got, "\x00") || got == "" {
		t.Fatalf("DefaultDir() = %q", got)
	}
	if !strings.HasSuffix(filepath.ToSlash(got), "wishframe/kits") &&
		!strings.HasSuffix(filepath.ToSlash(got), ".wishframe-kits") {
		t.Fatalf("DefaultDir() = %q, want <config>/wishframe/kits", got)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"主按钮":         "主按钮",
		"Send Button": "send-button",
		"a/b:c":       "a-b-c",
		"":            "stencil",
		"···":         "stencil",
	} {
		if got := Slugify(in); got != want {
			t.Fatalf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestImportConflictKeepsKitID 冲突时返回的 Kit 必须带着 ID：CLI 与 GUI 都靠
// 它说"已存在的是哪一个"，返回零值会让错误信息打印一对空引号。
func TestImportConflictKeepsKitID(t *testing.T) {
	src := tempStore(t)
	st := sampleStencil(t)
	if _, err := src.UpsertStencil("team", "团队控件", st); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "team"+Ext)
	if err := src.Export("team", file, false); err != nil {
		t.Fatal(err)
	}
	dst := tempStore(t)
	if _, err := dst.Import(file, false); err != nil {
		t.Fatal(err)
	}
	k, err := dst.Import(file, false)
	if !errors.Is(err, ErrKitExists) {
		t.Fatalf("second import = %v, want ErrKitExists", err)
	}
	if k.ID != "team" || k.Name != "团队控件" {
		t.Fatalf("conflicting import returned %+v, want the existing kit's identity", k.Summary())
	}
}
