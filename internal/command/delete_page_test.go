package command

import (
	"testing"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// storageLoad 从磁盘读一份原型（JSON / ZIP 都行）。
func storageLoad(path string) (*document.Document, error) {
	return storage.OpenStore(path).Load(path)
}

// TestDeletePageClearsNodeAnnotations 删页时，钉在被删页内节点上的批注必须
// 一起清掉：只清"页级批注"会留下悬空目标，Validate 整批回滚，页面就删不掉。
func TestDeletePageClearsNodeAnnotations(t *testing.T) {
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{
			{ID: "p_a", Name: "a", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_a", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300},
					Children: []*document.Node{{ID: "n_btn", Name: "btn", Kind: document.KindButton,
						Rect: document.Rect{X: 10, Y: 10, W: 80, H: 30}}}}},
			{ID: "p_keep", Name: "keep", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_keep", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300}}},
		},
		Annotations: []document.Annotation{
			{ID: "a_page", Target: document.AnnotationTarget{PageID: "p_a"},
				Author: document.AuthorHuman, Kind: document.AnnotationIntent, Body: "页级", Status: document.StatusOpen},
			{ID: "a_node", Target: document.AnnotationTarget{PageID: "p_a", NodeID: "n_btn"},
				Author: document.AuthorHuman, Kind: document.AnnotationIntent, Body: "节点级", Status: document.StatusOpen},
			{ID: "a_keep", Target: document.AnnotationTarget{PageID: "p_keep", NodeID: "n_keep"},
				Author: document.AuthorHuman, Kind: document.AnnotationIntent, Body: "另一页", Status: document.StatusOpen},
		},
	}
	tx := Transaction{Summary: "删页", Ops: []Op{{Type: OpDeletePage, PageID: "p_a"}}}
	if _, err := NewBus(doc).Apply(tx); err != nil {
		t.Fatalf("delete_page with node annotations: %v", err)
	}
}

// TestDeletePageKeepsOtherPagesAnnotations 别页的批注不许被顺手删掉。
func TestDeletePageKeepsOtherPagesAnnotations(t *testing.T) {
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Pages: []document.Page{
			{ID: "p_a", Name: "a", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_a", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300}}},
			{ID: "p_b", Name: "b", Viewport: document.Viewport{W: 400, H: 300},
				Root: &document.Node{ID: "n_b", Name: "root", Kind: document.KindContainer,
					Rect: document.Rect{W: 400, H: 300},
					Children: []*document.Node{{ID: "n_b2", Name: "btn", Kind: document.KindButton,
						Rect: document.Rect{X: 0, Y: 0, W: 80, H: 30}}}}},
		},
		Annotations: []document.Annotation{
			{ID: "a_b", Target: document.AnnotationTarget{PageID: "p_b", NodeID: "n_b2"},
				Author: document.AuthorHuman, Kind: document.AnnotationIntent, Body: "留着", Status: document.StatusOpen},
		},
	}
	bus := NewBus(doc)
	if _, err := bus.Apply(Transaction{Summary: "删页", Ops: []Op{{Type: OpDeletePage, PageID: "p_a"}}}); err != nil {
		t.Fatal(err)
	}
	got := bus.Document()
	if len(got.Annotations) != 1 || got.Annotations[0].ID != "a_b" {
		t.Fatalf("annotations = %+v, want just a_b", got.Annotations)
	}
}

// TestDeletePageOnBuiltinSample 内置示例（带节点批注）删页必须成功。
func TestDeletePageOnBuiltinSample(t *testing.T) {
	doc, err := storageLoad("../../testdata/sample.wishframe.json")
	if err != nil {
		t.Skipf("sample unavailable: %v", err)
	}
	bus := NewBus(doc)
	pages := bus.Document().Pages
	if len(pages) < 1 {
		t.Skip("sample has no pages")
	}
	if len(pages) == 1 {
		t.Skip("sample has a single page, nothing to delete")
	}
	if _, err := bus.Apply(Transaction{Summary: "删掉示例的一页",
		Ops: []Op{{Type: OpDeletePage, PageID: pages[1].ID}}}); err != nil {
		t.Fatalf("delete_page on the built-in sample: %v", err)
	}
	if err := bus.Document().Validate(); err != nil {
		t.Fatalf("document invalid after delete: %v", err)
	}
}
