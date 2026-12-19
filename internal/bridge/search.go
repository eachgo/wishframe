package bridge

import (
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// 跨节点文本搜索（wf tree --query / MCP wishframe_tree 的 query）。
//
// 智能体常问"哪个部件显示了这个文案"，而 page.tree 只给结构与名字。
// 这里在**同一份文档**上按 name / label / text / placeholder / items 做子串匹配，
// 并给出从页面根到命中节点的路径，方便它接着用 node.inspect 细看。

// SearchHit 是一条搜索命中。
type SearchHit struct {
	PageID   string `json:"page_id"`
	PageName string `json:"page_name"`
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
	Kind     string `json:"kind"`
	// Path 是从页面根到命中节点的名字链（含自身），用 / 连接。
	Path string `json:"path"`
	// Field 说明命中的是哪个字段：name / label / placeholder / items。
	Field string `json:"field"`
	// Match 是命中的那段原文（items 命中时是那一项）。
	Match string `json:"match"`
	// SpatialHint 便于直接判断它在页面上的位置。
	SpatialHint string `json:"spatial_hint,omitempty"`
}

// SearchResult 是搜索的返回体：命中列表 + 计数 + 用到的查询词。
type SearchResult struct {
	Query string      `json:"query"`
	Count int         `json:"count"`
	Hits  []SearchHit `json:"hits"`
}

// searchFields 是参与匹配的字段顺序（同一个节点命中多处时只报第一个字段，
// 但 items 的每一项都会单独报一条——"哪一行提到了 xxx"比"这个表提到了"有用）。
const (
	searchFieldName        = "name"
	searchFieldLabel       = "label"
	searchFieldText        = "text"
	searchFieldPlaceholder = "placeholder"
	searchFieldItems       = "items"
)

// SearchNodes 在给定页面里按 query 做大小写不敏感的子串搜索。
//
// pageIDs 为空表示整个文档。返回的 hits 按页面顺序、先序遍历顺序排列，
// 因此结果稳定、可复现（同一份文档两次搜索顺序一致）。
func SearchNodes(doc *document.Document, pageIDs []string, query string) SearchResult {
	q := strings.TrimSpace(query)
	out := SearchResult{Query: q, Hits: []SearchHit{}}
	if doc == nil || q == "" {
		return out
	}
	needle := strings.ToLower(q)

	want := make(map[string]struct{}, len(pageIDs))
	for _, id := range pageIDs {
		if page, ok := doc.FindPage(id); ok {
			want[page.ID] = struct{}{}
		}
	}

	for i := range doc.Pages {
		page := &doc.Pages[i]
		if len(want) > 0 {
			if _, ok := want[page.ID]; !ok {
				continue
			}
		}
		if page.Root == nil {
			continue
		}
		rects := document.ComputePageLayout(page)
		var walk func(n *document.Node, path []string)
		walk = func(n *document.Node, path []string) {
			if n == nil {
				return
			}
			here := append(append([]string(nil), path...), n.Name)
			for _, hit := range matchNode(page, n, here, rects, needle) {
				out.Hits = append(out.Hits, hit)
			}
			for _, c := range document.VisibleChildren(n) {
				walk(c, here)
			}
		}
		walk(page.Root, nil)
	}
	out.Count = len(out.Hits)
	return out
}

// matchNode 返回一个节点上所有命中（items 每项一条）。
func matchNode(page *document.Page, n *document.Node, path []string, rects map[string]document.Rect, needle string) []SearchHit {
	mk := func(field, match string) SearchHit {
		rect := n.Rect
		if r, ok := rects[n.ID]; ok {
			rect = r
		}
		return SearchHit{
			PageID: page.ID, PageName: page.Name,
			NodeID: n.ID, NodeName: n.Name, Kind: string(n.Kind),
			Path:        strings.Join(path, "/"),
			Field:       field,
			Match:       match,
			SpatialHint: document.SpatialHint(rect, page.Viewport),
		}
	}
	// 每个字段独立判断、全部收集：同一个节点既命中 label 又命中某条 items 时，
	// 两条命中都要返回（早先命中 label 就 return 了，items 永远看不到）。
	var out []SearchHit
	if containsFold(n.Name, needle) {
		out = append(out, mk(searchFieldName, n.Name))
	}
	props := n.Props
	if props == nil {
		return out
	}
	if containsFold(props.Label, needle) {
		out = append(out, mk(searchFieldLabel, props.Label))
	}
	if containsFold(props.Text, needle) {
		out = append(out, mk(searchFieldText, props.Text))
	}
	if containsFold(props.Placeholder, needle) {
		out = append(out, mk(searchFieldPlaceholder, props.Placeholder))
	}
	for _, item := range props.Items {
		if containsFold(item, needle) {
			out = append(out, mk(searchFieldItems, item))
		}
	}
	return out
}

// containsFold 是大小写不敏感的子串判断（空 needle 恒为 false）。
func containsFold(s, needle string) bool {
	if s == "" || needle == "" {
		return false
	}
	return strings.Contains(strings.ToLower(s), needle)
}
