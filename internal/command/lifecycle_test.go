package command

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// 文档与页面生命周期原语：生效、回滚、撤销 / 重做。

func applyOK(t *testing.T, bus *Bus, summary string, ops ...Op) Event {
	t.Helper()
	ev, err := bus.Apply(Transaction{Author: document.AuthorAgent, Summary: summary, Ops: ops})
	if err != nil {
		t.Fatalf("%s: %v", summary, err)
	}
	return ev
}

func TestUpdateDocument(t *testing.T) {
	bus := newTestBus(t)
	before, _ := bus.Document().FindPage("p_main")

	applyOK(t, bus, "rebrand", Op{
		Type: OpUpdateDocument,
		Meta: &document.Meta{
			Title:       "Workspace v2",
			Description: "改版",
			DesignRefs:  []string{"docs/design.md"},
		},
	})
	doc := bus.Document()
	if doc.Meta.Title != "Workspace v2" || doc.Meta.Description != "改版" ||
		len(doc.Meta.DesignRefs) != 1 {
		t.Fatalf("meta = %+v", doc.Meta)
	}
	// 页面不受影响。
	if _, ok := doc.FindPage("p_main"); !ok || before == nil {
		t.Fatal("pages changed alongside meta")
	}

	if _, err := bus.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := bus.Document().Meta.Title; got == "Workspace v2" {
		t.Fatal("undo did not restore the title")
	}
	if _, err := bus.Redo(); err != nil {
		t.Fatal(err)
	}
	if got := bus.Document().Meta.Title; got != "Workspace v2" {
		t.Fatalf("redo title = %q", got)
	}
}

func TestUpdateDocumentValidation(t *testing.T) {
	bus := newTestBus(t)
	for _, tc := range []struct {
		name string
		op   Op
		want string
	}{
		{"no meta", Op{Type: OpUpdateDocument}, "requires meta"},
		{"empty title", Op{Type: OpUpdateDocument, Meta: &document.Meta{Title: "  "}}, "meta.title"},
		{"blank ref", Op{Type: OpUpdateDocument, Meta: &document.Meta{Title: "t", DesignRefs: []string{" "}}}, "design_refs"},
	} {
		if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: tc.name, Ops: []Op{tc.op}}); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want it to mention %q", tc.name, err, tc.want)
		}
	}
	if bus.Revision() != 10 {
		t.Fatalf("rejected transactions moved the revision to %d", bus.Revision())
	}
}

func TestAddRenameDeletePage(t *testing.T) {
	bus := newTestBus(t)

	applyOK(t, bus, "add settings page", Op{
		Type: OpAddPage,
		Page: &PageSpec{
			Name:       "settings_dialog",
			Viewport:   &document.Viewport{W: 640, H: 480},
			RootKind:   document.KindModal,
			RootLayout: &document.Layout{Mode: document.LayoutColumn, Gap: 8},
		},
	})
	doc := bus.Document()
	if len(doc.Pages) != 2 {
		t.Fatalf("pages = %d", len(doc.Pages))
	}
	added, ok := doc.FindPage("settings_dialog")
	if !ok {
		t.Fatal("new page missing")
	}
	if added.Viewport.W != 640 || added.Root.Kind != document.KindModal ||
		added.Root.Layout == nil || added.Root.Layout.Mode != document.LayoutColumn {
		t.Fatalf("new page = %+v", added)
	}
	if added.Root.Rect.W != 640 || added.Root.Rect.H != 480 {
		t.Fatalf("root rect = %+v, want it to fill the viewport", added.Root.Rect)
	}

	// 改名。
	applyOK(t, bus, "rename", Op{Type: OpRenamePage, PageID: added.ID, Name: "prefs"})
	if _, ok := bus.Document().FindPage("prefs"); !ok {
		t.Fatal("rename did not take effect")
	}

	// 删除：页面级批注一并清掉。
	applyOK(t, bus, "annotate page", Op{
		Type: OpAddAnnotation,
		Annotation: &document.Annotation{
			Target: document.AnnotationTarget{PageID: added.ID, X: f64(10), Y: f64(20)},
			Author: document.AuthorAgent, Kind: document.AnnotationQuestion, Body: "这页要几列？",
		},
	})
	if len(bus.Document().Annotations) != 2 {
		t.Fatalf("annotations = %d", len(bus.Document().Annotations))
	}
	applyOK(t, bus, "delete page", Op{Type: OpDeletePage, PageID: added.ID})
	doc = bus.Document()
	if len(doc.Pages) != 1 {
		t.Fatalf("pages after delete = %d", len(doc.Pages))
	}
	for _, a := range doc.Annotations {
		if a.Target.PageID == added.ID && a.Target.NodeID == "" {
			t.Fatal("page-level annotation survived the page delete")
		}
	}

	// 撤销：页面与它的批注都回来。
	if _, err := bus.Undo(); err != nil {
		t.Fatal(err)
	}
	doc = bus.Document()
	if len(doc.Pages) != 2 {
		t.Fatalf("undo did not restore the page: %d", len(doc.Pages))
	}
}

func TestPageLifecycleValidation(t *testing.T) {
	bus := newTestBus(t)
	// 文档只有一页时不能删。
	if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "delete last", Ops: []Op{{
		Type: OpDeletePage, PageID: "p_main",
	}}}); err == nil || !strings.Contains(err.Error(), "at least one page") {
		t.Fatalf("delete last page: %v", err)
	}
	// 重名页面。
	if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "dup page", Ops: []Op{{
		Type: OpAddPage, Page: &PageSpec{Name: "main_window"},
	}}}); err == nil || !strings.Contains(err.Error(), "duplicate page name") {
		t.Fatalf("duplicate page: %v", err)
	}
	// 未知页面 / 非法视口 / 非法布局。
	cases := []struct {
		name string
		op   Op
		want string
	}{
		{"unknown page", Op{Type: OpRenamePage, PageID: "p_ghost", Name: "x"}, "unknown page"},
		{"bad viewport", Op{Type: OpSetViewport, PageID: "p_main", Viewport: &document.Viewport{}}, "positive"},
		{"bad layout", Op{Type: OpUpdateLayout, PageID: "p_main", Layout: &document.Layout{Mode: "diagonal"}}, "layout mode"},
		{"negative gap", Op{Type: OpUpdateLayout, PageID: "p_main", Layout: &document.Layout{Mode: document.LayoutRow, Gap: -1}}, "negative"},
		{"blank page name", Op{Type: OpRenamePage, PageID: "p_main", Name: " "}, "requires name"},
	}
	for _, tc := range cases {
		if _, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: tc.name, Ops: []Op{tc.op}}); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestSetViewportAndUpdateLayout(t *testing.T) {
	bus := newTestBus(t)

	applyOK(t, bus, "resize page", Op{
		Type: OpSetViewport, PageID: "p_main",
		Viewport: &document.Viewport{W: 1440, H: 900},
	})
	page, _ := bus.Document().FindPage("p_main")
	if page.Viewport.W != 1440 || page.Viewport.H != 900 {
		t.Fatalf("viewport = %+v", page.Viewport)
	}
	// 根容器已声明的 rect 不被悄悄改写。
	if page.Root.Rect.W != 1200 {
		t.Fatalf("root rect = %+v, want it untouched", page.Root.Rect)
	}

	// 页面根改成两栏（不写 node_id）。
	applyOK(t, bus, "two column page", Op{
		Type: OpUpdateLayout, PageID: "p_main",
		Layout: &document.Layout{Mode: document.LayoutRow, Gap: 12, Justify: document.JustifySpaceBetween},
	})
	page, _ = bus.Document().FindPage("p_main")
	if page.Root.Layout == nil || page.Root.Layout.Mode != document.LayoutRow ||
		page.Root.Layout.Gap != 12 {
		t.Fatalf("root layout = %+v", page.Root.Layout)
	}

	// 指定 node_id 时改那个容器。
	applyOK(t, bus, "tree column", Op{
		Type: OpUpdateLayout, PageID: "p_main", NodeID: "n_tree",
		Layout: &document.Layout{Mode: document.LayoutColumn, Align: document.AlignStretch},
	})
	page, _ = bus.Document().FindPage("p_main")
	node, _ := page.FindNode("n_tree")
	if node.Layout == nil || node.Layout.Align != document.AlignStretch {
		t.Fatalf("node layout = %+v", node.Layout)
	}

	// 撤销三步回到初始布局。
	for i := 0; i < 3; i++ {
		if _, err := bus.Undo(); err != nil {
			t.Fatalf("undo %d: %v", i, err)
		}
	}
	page, _ = bus.Document().FindPage("p_main")
	if page.Viewport.W != 1200 {
		t.Fatalf("viewport after undo = %+v", page.Viewport)
	}
	if page.Root.Layout != nil {
		t.Fatalf("root layout after undo = %+v", page.Root.Layout)
	}
}

func TestLifecycleBatchRollsBack(t *testing.T) {
	bus := newTestBus(t)
	beforeRev := bus.Revision()
	before := bus.Document()

	// 第二个 op 失败（重名页面）：整批回滚，meta 也不能落地。
	_, err := bus.Apply(Transaction{
		Author: document.AuthorHuman, Summary: "doomed batch",
		Ops: []Op{
			{Type: OpUpdateDocument, Meta: &document.Meta{Title: "new title"}},
			{Type: OpAddPage, Page: &PageSpec{Name: "main_window"}},
		},
	})
	if err == nil {
		t.Fatal("expected a rollback")
	}
	if bus.Revision() != beforeRev {
		t.Fatalf("revision moved to %d", bus.Revision())
	}
	if got := bus.Document().Meta.Title; got != before.Meta.Title {
		t.Fatalf("title = %q, want it rolled back", got)
	}
	if len(bus.Document().Pages) != len(before.Pages) {
		t.Fatal("pages changed despite the rollback")
	}
}

func TestUpdatePropsUnknownFieldForKind(t *testing.T) {
	bus := newTestBus(t)
	// shape 是占位符的字段，写在 tree 上必须被拒绝并给出合法清单。
	_, err := bus.Apply(Transaction{
		Author: document.AuthorAgent, Summary: "bogus prop",
		Ops: []Op{{
			Type: OpUpdateProps, PageID: "p_main", NodeID: "n_tree",
			Props: &document.NodeProps{Shape: document.ShapeCircle},
		}},
	})
	if err == nil {
		t.Fatal("a prop the kind does not support must be rejected")
	}
	if !strings.Contains(err.Error(), "shape") || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(err.Error(), "items") {
		t.Fatalf("error should list the kind's valid props: %v", err)
	}
	if bus.Revision() != 10 {
		t.Fatalf("rejected transaction moved the revision to %d", bus.Revision())
	}
}

// TestAddNodeGeneratesIDsForNestedChildren 省略 id（含嵌套 children）时自动生成，
// 显式 id 保持原值且仍做唯一性校验。
func TestAddNodeGeneratesIDsForNestedChildren(t *testing.T) {
	bus := newTestBus(t)

	root := &document.Node{
		Name: "shell", Kind: document.KindSplitPane,
		Rect: document.Rect{X: 0, Y: 0, W: 1200, H: 800},
		Children: []*document.Node{
			{Kind: document.KindContainer, Rect: document.Rect{X: 0, Y: 0, W: 300, H: 800},
				Children: []*document.Node{{Kind: document.KindText, Rect: document.Rect{X: 8, Y: 8, W: 280, H: 24}}}},
			{ID: "n_explicit", Name: "explicit_child", Kind: document.KindText,
				Rect: document.Rect{X: 320, Y: 8, W: 400, H: 24}},
		},
	}
	ev := applyOK(t, bus, "auto ids", Op{Type: OpAddNode, PageID: "p_main", Node: root})
	if len(ev.ChangedNodeIDs) != 4 {
		t.Fatalf("changed = %v, want 4 new nodes", ev.ChangedNodeIDs)
	}

	page, _ := bus.Document().FindPage("p_main")
	shell, ok := page.FindNodeByName("shell")
	if !ok {
		t.Fatal("shell missing")
	}
	seen := map[string]string{}
	var walk func(n *document.Node, depth int)
	walk = func(n *document.Node, depth int) {
		if n.ID == "" {
			t.Fatalf("node %q has no id", n.Name)
		}
		if prev, dup := seen[n.ID]; dup {
			t.Fatalf("duplicate id %q for %q and %q", n.ID, prev, n.Name)
		}
		seen[n.ID] = n.Name
		if n.Name == "" {
			t.Fatalf("node %q has no name", n.ID)
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(shell, 0)

	// 显式 id 保留。
	if _, ok := page.FindNode("n_explicit"); !ok {
		t.Fatal("explicit child id was rewritten")
	}
	// 自动 id 形如 n_XXXX。
	if !strings.HasPrefix(shell.ID, document.NodeIDPrefix) {
		t.Fatalf("generated id = %q, want the n_ prefix", shell.ID)
	}
}

func TestAddNodeExplicitDuplicateIDStillRejected(t *testing.T) {
	bus := newTestBus(t)
	_, err := bus.Apply(Transaction{Author: document.AuthorHuman, Summary: "dup id", Ops: []Op{{
		Type: OpAddNode, PageID: "p_main",
		Node: &document.Node{ID: "n_tree", Name: "clash", Kind: document.KindText,
			Rect: document.Rect{X: 1, Y: 1, W: 10, H: 10}},
	}}})
	if err == nil || !strings.Contains(err.Error(), "duplicate node id") {
		t.Fatalf("err = %v, want a duplicate id error", err)
	}
}
