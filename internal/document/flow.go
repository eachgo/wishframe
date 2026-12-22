package document

import (
	"fmt"
	"strings"
)

// 页面流（Flow）：从现有数据推导"页面之间怎么走"，不新增任何持久化字段。
//
// 唯一的事实来源是 `Props.LinkPage`（见 ValidatePageID 与 geometry 的
// broken_link 体检）：页面顺序取 `Document.Pages` 的切片顺序（写盘顺序、
// 也是 `wf tree` / `page_order` 用的同一份），边的顺序取页面顺序 + 先序
// 遍历顺序，因此同一个文档每次导出的图与 Mermaid 文本完全一致。

// FlowGraph 是一份文档的页面流转图。
type FlowGraph struct {
	Pages []FlowPage `json:"pages"`
	Edges []FlowEdge `json:"edges"`
	// Broken 是"指向不存在的页面"的跳转（与体检的 broken_link 同一口径）。
	Broken []FlowBrokenLink `json:"broken"`
	// Entries 是入度为 0 的页面（没有别的页指向它）。
	Entries []string `json:"entries"`
	// Orphans 是"没人指向、也不是首屏"的页面：原型里最容易漏画入口的地方。
	Orphans []string `json:"orphans"`
}

// FlowPage 是图上的一个节点（一页）。
type FlowPage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	WidgetCount int    `json:"widget_count"`
	InDegree    int    `json:"in_degree"`
	OutDegree   int    `json:"out_degree"`
	// IsFirst 标记切片里的第一页（原型的默认入口）。
	IsFirst bool `json:"is_first,omitempty"`
}

// FlowEdge 是一条页面跳转。
type FlowEdge struct {
	FromPage     string `json:"from_page"`
	FromPageName string `json:"from_page_name"`
	FromNode     string `json:"from_node"`
	FromNodeName string `json:"from_node_name"`
	ToPage       string `json:"to_page"`
	ToPageName   string `json:"to_page_name"`
	// Trigger 是这个跳转的"触发物"：节点上的文案，没有文案就是 click。
	Trigger string `json:"trigger"`
}

// FlowBrokenLink 是一条断掉的跳转。
type FlowBrokenLink struct {
	FromPage     string `json:"from_page"`
	FromNode     string `json:"from_node"`
	FromNodeName string `json:"from_node_name"`
	Target       string `json:"target"`
}

// BuildFlow 从文档推导页面流。
func BuildFlow(doc *Document) FlowGraph {
	g := FlowGraph{Pages: []FlowPage{}, Edges: []FlowEdge{}, Broken: []FlowBrokenLink{}}
	if doc == nil {
		g.Entries = []string{}
		g.Orphans = []string{}
		return g
	}
	byID := make(map[string]*Page, len(doc.Pages))
	for i := range doc.Pages {
		byID[doc.Pages[i].ID] = &doc.Pages[i]
	}
	// 先建节点（顺序 = 文档里的页面顺序）。
	index := make(map[string]int, len(doc.Pages))
	for i := range doc.Pages {
		p := &doc.Pages[i]
		index[p.ID] = i
		g.Pages = append(g.Pages, FlowPage{
			ID:          p.ID,
			Name:        p.Name,
			WidgetCount: countNodes(p.Root),
			IsFirst:     i == 0,
		})
	}

	for i := range doc.Pages {
		page := &doc.Pages[i]
		if page.Root == nil {
			continue
		}
		WalkNodes(page.Root, func(n *Node) bool {
			link := linkOf(n)
			if link == "" {
				return true
			}
			target, ok := byID[link]
			if !ok {
				g.Broken = append(g.Broken, FlowBrokenLink{
					FromPage:     page.ID,
					FromNode:     n.ID,
					FromNodeName: n.Name,
					Target:       link,
				})
				return true
			}
			g.Edges = append(g.Edges, FlowEdge{
				FromPage:     page.ID,
				FromPageName: page.Name,
				FromNode:     n.ID,
				FromNodeName: n.Name,
				ToPage:       target.ID,
				ToPageName:   target.Name,
				Trigger:      flowTrigger(n),
			})
			g.Pages[i].OutDegree++
			if j, ok := index[target.ID]; ok {
				g.Pages[j].InDegree++
			}
			return true
		})
	}

	// 入度为 0 的页面：入口候选。首屏无论如何都算入口（它就是打开文档看到的那页）。
	for i := range g.Pages {
		if g.Pages[i].InDegree == 0 {
			g.Entries = append(g.Entries, g.Pages[i].ID)
		}
	}
	// 孤儿：没人指向、也不是首屏。首页自己有入边时 orphans 为空 —— 它是
	// "所有页都有人指向"的正常情况，不是问题。
	for _, p := range g.Pages {
		if p.IsFirst || p.InDegree > 0 {
			continue
		}
		g.Orphans = append(g.Orphans, p.ID)
	}
	if g.Entries == nil {
		g.Entries = []string{}
	}
	if g.Orphans == nil {
		g.Orphans = []string{}
	}
	return g
}

// FilterFlow 只保留与某页相关的边与断链（该页的出边与入边）。
//
// 页面过滤**不改节点集合**：哪一页有多少入口/出口是全局事实，砍掉会让
// "这页没人指向"看不出来；过滤只让视图聚焦。
func (g FlowGraph) FilterFlow(pageID string) FlowGraph {
	if strings.TrimSpace(pageID) == "" {
		return g
	}
	edges := make([]FlowEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		if e.FromPage == pageID || e.ToPage == pageID {
			edges = append(edges, e)
		}
	}
	broken := make([]FlowBrokenLink, 0, len(g.Broken))
	for _, b := range g.Broken {
		if b.FromPage == pageID {
			broken = append(broken, b)
		}
	}
	out := g
	out.Edges = edges
	out.Broken = broken
	return out
}

// Mermaid 输出可直接粘贴进 Markdown / PR 的 `flowchart LR`。
//
// 输出是确定性的：节点按页面顺序、边按推导顺序，标签转义掉会破坏 Mermaid
// 语法的字符；断链用虚线箭头加 "?" 标签，视觉上一眼能区分"没画"和"跳到不存在"。
func (g FlowGraph) Mermaid() string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	for _, p := range g.Pages {
		b.WriteString("  ")
		b.WriteString(mermaidID(p.ID))
		b.WriteString(`["`)
		b.WriteString(mermaidLabel(p.Name))
		b.WriteString(`"]`)
		if p.IsFirst {
			b.WriteString(":::first")
		} else if p.InDegree == 0 {
			b.WriteString(":::entry")
		}
		b.WriteString("\n")
	}
	for _, e := range g.Edges {
		fmt.Fprintf(&b, "  %s -->|%s| %s\n",
			mermaidID(e.FromPage), mermaidLabel(e.Trigger), mermaidID(e.ToPage))
	}
	for _, br := range g.Broken {
		fmt.Fprintf(&b, "  %s -.->|%s| missing_%s[%s]\n",
			mermaidID(br.FromPage), mermaidLabel(br.Target),
			mermaidID(br.Target), mermaidLabel(br.Target+"（不存在）"))
	}
	if len(g.Pages) > 0 {
		b.WriteString("  classDef first stroke-width:2px\n")
		b.WriteString("  classDef entry stroke-dasharray:4 2\n")
	}
	return b.String()
}

// mermaidID 把页面 ID 变成一个合法的 Mermaid 节点名（字母数字下划线）。
func mermaidID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		return "page"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "p_" + out
	}
	return out
}

// mermaidLabel 转义标签里会破坏语法的字符。
func mermaidLabel(s string) string {
	replacer := strings.NewReplacer(
		`"`, `'`,
		"\n", " ",
		"\r", " ",
		"[", "(",
		"]", ")",
		"{", "(",
		"}", ")",
		"|", "/",
		"<", "(",
		">", ")",
		"`", "'",
	)
	return strings.TrimSpace(replacer.Replace(s))
}

// linkOf 返回节点的跳转目标（没有就是空串）。
func linkOf(n *Node) string {
	if n == nil || n.Props == nil {
		return ""
	}
	return strings.TrimSpace(n.Props.LinkPage)
}

// flowTrigger 是这个跳转的触发物：优先用画布上看得到的文案。
func flowTrigger(n *Node) string {
	if n == nil {
		return "click"
	}
	if text := strings.TrimSpace(EffectiveText(n)); text != "" {
		return text
	}
	if n.Props != nil {
		for _, v := range []string{n.Props.Label, n.Props.Text, n.Props.Placeholder} {
			if t := strings.TrimSpace(v); t != "" {
				return t
			}
		}
	}
	if strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return "click"
}

// countNodes 数一棵子树里的节点数（不含 nil）。
func countNodes(n *Node) int {
	if n == nil {
		return 0
	}
	count := 0
	WalkNodes(n, func(*Node) bool {
		count++
		return true
	})
	return count
}

// FlowPageIDs 返回所有页面 ID（按文档顺序），供调用方校验过滤参数。
func (g FlowGraph) FlowPageIDs() []string {
	out := make([]string, 0, len(g.Pages))
	for _, p := range g.Pages {
		out = append(out, p.ID)
	}
	return out
}
