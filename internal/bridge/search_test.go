package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// searchDoc 是两页的搜索夹具：一页东西多一点，一页只有一个按钮。
func searchDoc(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("search")
	doc.Pages = []document.Page{
		{
			ID: "p_main", Name: "main", Viewport: document.Viewport{W: 800, H: 600},
			Root: &document.Node{ID: "n_root", Name: "main_root", Kind: document.KindContainer,
				Rect: document.Rect{W: 800, H: 600},
				Children: []*document.Node{
					{ID: "n_tb", Name: "toolbar", Kind: document.KindToolbar,
						Rect:  document.Rect{X: 0, Y: 0, W: 800, H: 44},
						Props: &document.NodeProps{Items: []string{"Open", "Save"}}},
					{ID: "n_search", Name: "search_box", Kind: document.KindInput,
						Rect:  document.Rect{X: 10, Y: 60, W: 200, H: 32},
						Props: &document.NodeProps{Placeholder: "搜索项目…"}},
					{ID: "n_tbl", Name: "orders", Kind: document.KindTable,
						Rect:  document.Rect{X: 10, Y: 110, W: 600, H: 200},
						Props: &document.NodeProps{Columns: []string{"单号", "状态"}, Items: []string{"A-1|已发货", "A-2|待付款"}}},
				}},
		},
		{
			ID: "p_settings", Name: "settings", Viewport: document.Viewport{W: 800, H: 600},
			Root: &document.Node{ID: "n_sroot", Name: "settings_root", Kind: document.KindContainer,
				Rect: document.Rect{W: 800, H: 600},
				Children: []*document.Node{
					{ID: "n_save", Name: "save_button", Kind: document.KindButton,
						Rect:  document.Rect{X: 20, Y: 20, W: 120, H: 32},
						Props: &document.NodeProps{Label: "Save"}},
				}},
		},
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return doc
}

// TestSearchNodesAcrossPages 跨页搜索 name / label / items，命中带路径。
func TestSearchNodesAcrossPages(t *testing.T) {
	doc := searchDoc(t)

	// 同一个节点可以有多条命中（名字与文案都含 "save"），因此是 3 条：
	// 工具条的 items、设置页按钮的 name 与 label。
	res := SearchNodes(doc, nil, "save")
	if res.Count != 3 || len(res.Hits) != 3 {
		t.Fatalf("hits = %+v", res.Hits)
	}
	if res.Hits[0].PageID != "p_main" || res.Hits[0].Field != "items" || res.Hits[0].Match != "Save" {
		t.Fatalf("first hit = %+v", res.Hits[0])
	}
	if res.Hits[0].Path != "main_root/toolbar" {
		t.Fatalf("path = %q", res.Hits[0].Path)
	}
	if res.Hits[1].PageID != "p_settings" || res.Hits[1].Field != "name" {
		t.Fatalf("second hit = %+v", res.Hits[1])
	}
	if res.Hits[2].Field != "label" || res.Hits[2].Match != "Save" {
		t.Fatalf("third hit = %+v", res.Hits[2])
	}
}

// TestSearchNodesSinglePage 指定页面时只搜那一页。
func TestSearchNodesSinglePage(t *testing.T) {
	doc := searchDoc(t)
	res := SearchNodes(doc, []string{"p_settings"}, "save")
	if res.Count != 2 {
		t.Fatalf("hits = %+v", res.Hits)
	}
	for _, h := range res.Hits {
		if h.PageID != "p_settings" {
			t.Fatalf("a hit came from another page: %+v", h)
		}
	}
	// 中文占位提示也能搜到。
	res = SearchNodes(doc, []string{"p_main"}, "搜索")
	if res.Count != 1 || res.Hits[0].Field != "placeholder" {
		t.Fatalf("placeholder hit = %+v", res.Hits)
	}
}

// TestSearchNodesMatchesChineseTableCells 表格 items 逐项命中。
func TestSearchNodesMatchesChineseTableCells(t *testing.T) {
	doc := searchDoc(t)
	res := SearchNodes(doc, nil, "已发货")
	if res.Count != 1 {
		t.Fatalf("hits = %+v", res.Hits)
	}
	if res.Hits[0].NodeID != "n_tbl" || res.Hits[0].Match != "A-1|已发货" {
		t.Fatalf("hit = %+v", res.Hits[0])
	}
	if res.Hits[0].Field != searchFieldItems {
		t.Fatalf("field = %q", res.Hits[0].Field)
	}
}

// TestSearchNodesEdgeCases 空查询、空文档、大小写与无命中。
func TestSearchNodesEdgeCases(t *testing.T) {
	doc := searchDoc(t)
	if res := SearchNodes(doc, nil, "   "); res.Count != 0 || res.Hits == nil {
		t.Fatalf("blank query = %+v", res)
	}
	if res := SearchNodes(nil, nil, "x"); res.Count != 0 {
		t.Fatalf("nil doc = %+v", res)
	}
	if res := SearchNodes(doc, nil, "SAVE"); res.Count != 3 {
		t.Fatalf("search is not case-insensitive: %+v", res.Hits)
	}
	if res := SearchNodes(doc, nil, "nope"); res.Count != 0 || len(res.Hits) != 0 {
		t.Fatalf("no-match = %+v", res)
	}
}

// TestTreeWithQuerySearches page.tree 带 query 时返回命中列表而不是树。
func TestTreeWithQuerySearches(t *testing.T) {
	b := &stubBackend{bus: command.NewBus(searchDoc(t))}
	h := NewHandler(b)

	resp := h.Handle(mustRequest(t, MethodTree, TreeParams{Query: "save"}))
	if resp.Error != nil {
		t.Fatalf("tree query: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var res SearchResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 3 {
		t.Fatalf("hits = %+v", res.Hits)
	}

	// 带 page 限定单页。
	resp = h.Handle(mustRequest(t, MethodTree, TreeParams{Page: "settings", Query: "save"}))
	raw, _ = json.Marshal(resp.Result)
	res = SearchResult{}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 2 {
		t.Fatalf("page-scoped hits = %+v", res.Hits)
	}

	// 不带 query 仍然返回树。
	resp = h.Handle(mustRequest(t, MethodTree, TreeParams{Page: "main"}))
	raw, _ = json.Marshal(resp.Result)
	var tree document.TreeNode
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatalf("plain tree: %v", err)
	}
	if tree.ID != "n_root" || len(tree.Children) != 3 {
		t.Fatalf("tree = %+v", tree)
	}
}

// TestSchemaCoversV05Additions 自描述里带上字号档位、列宽、新 op 与搜索规则。
func TestSchemaCoversV05Additions(t *testing.T) {
	schema := BuildSchema()
	if strings.TrimSpace(schema.SearchRule) == "" {
		t.Fatal("search_rule is empty")
	}
	// 新 op 进了 ops 清单。
	ops := map[string]bool{}
	for _, op := range schema.Ops {
		ops[string(op.Type)] = true
	}
	for _, want := range []string{"update_annotation", "delete_annotation"} {
		if !ops[want] {
			t.Fatalf("op %q missing from the schema", want)
		}
	}
	// update_props 的 merge 字段有说明。
	merge := false
	for _, op := range schema.Ops {
		if op.Type != "update_props" {
			continue
		}
		for _, f := range op.Fields {
			if f.Name == "merge" {
				merge = true
			}
		}
	}
	if !merge {
		t.Fatal("update_props.merge missing from the schema")
	}
	// kind 的属性表里有新字段。
	wantProps := map[string][]string{
		"text":  {"font_size", "font_weight"},
		"table": {"column_widths", "selected_row"},
	}
	for kind, keys := range wantProps {
		have := map[string]bool{}
		for _, k := range schema.Kinds {
			if string(k.Kind) != kind {
				continue
			}
			for _, p := range k.Props {
				have[p.Key] = true
			}
		}
		for _, key := range keys {
			if !have[key] {
				t.Fatalf("kind %q lacks prop %q in the schema", kind, key)
			}
		}
	}
	// font_size 的枚举完整。
	for _, k := range schema.Kinds {
		if k.Kind != document.KindText {
			continue
		}
		for _, p := range k.Props {
			if p.Key == document.PropFontSize && len(p.Enum) != 5 {
				t.Fatalf("font_size enum = %v", p.Enum)
			}
		}
	}
}

// TestSearchNodeWithLabelAndItemsBothMatch 同一节点命中 label 与 items 时两条都要返回。
func TestSearchNodeWithLabelAndItemsBothMatch(t *testing.T) {
	doc := document.NewDocument("multi")
	doc.Pages = []document.Page{{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300},
			Children: []*document.Node{{
				ID: "n_sel", Name: "picker", Kind: document.KindSelect,
				Rect: document.Rect{X: 0, Y: 0, W: 200, H: 32},
				Props: &document.NodeProps{
					Label: "模型 sensevoice",
					Items: []string{"sensevoice-small", "whisper-large-v3"},
				},
			}}},
	}}
	res := SearchNodes(doc, nil, "sensevoice")
	if res.Count != 2 {
		t.Fatalf("hits = %+v", res.Hits)
	}
	fields := []string{res.Hits[0].Field, res.Hits[1].Field}
	if fields[0] != "label" || fields[1] != "items" {
		t.Fatalf("fields = %v, want both label and items", fields)
	}
	// 两条命中指向同一个节点。
	if res.Hits[0].NodeID != res.Hits[1].NodeID {
		t.Fatalf("hits point at different nodes: %+v", res.Hits)
	}
}
