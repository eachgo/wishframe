package kit

import (
	"fmt"
	"math"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// ExtractStencil 从页面里"抠"出一组节点，做成可复用的控件模板。
//
// 坐标口径是这里最容易错的地方：Wishframe 里**每个节点（含子节点）的 rect
// 都是页面绝对坐标**。所以模板的归零必须对整棵子树的每个节点都减去同一个
// (minX, minY)，实例化时再加回去；只减顶层会把子节点留在原页面的位置上。
//
// 另外两件事同样重要：
//   - 父子同选要去重：同时选中容器和它的子节点时只保留容器，否则子节点会被
//     复制两份（一份在容器里、一份在顶层）。
//   - 跨项目净化：清掉 link_page 与动态状态。页面 ID 与状态名都是**文档内**
//     的标识，带到另一个项目里只会变成 broken_link / stale_state_ref。
func ExtractStencil(page *document.Page, selectedIDs []string, meta StencilMeta) (Stencil, error) {
	if page == nil || page.Root == nil {
		return Stencil{}, fmt.Errorf("kit: no page to extract from")
	}
	ids := dedupeTopLevel(page, selectedIDs)
	if len(ids) == 0 {
		return Stencil{}, fmt.Errorf("kit: no nodes to extract")
	}
	rects := document.ComputePageLayout(page)

	// 顶层节点按文档顺序排列（selectedIDs 的顺序来自选区，用户怎么点都算）。
	order := make(map[string]int)
	idx := 0
	document.WalkNodes(page.Root, func(n *document.Node) bool {
		order[n.ID] = idx
		idx++
		return true
	})
	ids = sortedByOrder(ids, order)

	nodes := make([]*document.Node, 0, len(ids))
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, id := range ids {
		node, ok := page.FindNode(id)
		if !ok {
			continue
		}
		clone := deepClone(node)
		// 先把整棵子树对齐到"算出来的绝对矩形"：声明坐标在 row/column/grid
		// 或 placement 下不等于最终位置，模板要的是**看到的样子**。
		absAlign(clone, rects, func(r document.Rect) document.Rect { return r })
		r := rectOf(clone, rects, node)
		if r.X < minX {
			minX = r.X
		}
		if r.Y < minY {
			minY = r.Y
		}
		if r.X+r.W > maxX {
			maxX = r.X + r.W
		}
		if r.Y+r.H > maxY {
			maxY = r.Y + r.H
		}
		nodes = append(nodes, clone)
	}
	if len(nodes) == 0 {
		return Stencil{}, fmt.Errorf("kit: no nodes to extract")
	}

	// 整棵子树统一平移：这是"归零"的唯一正确做法。
	for _, root := range nodes {
		document.WalkNodes(root, func(n *document.Node) bool {
			n.Rect.X -= minX
			n.Rect.Y -= minY
			return true
		})
		sanitize(root)
	}

	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = page.Name + " 控件"
	}
	id := strings.TrimSpace(meta.ID)
	if id == "" {
		id = Slugify(name)
	}
	return Stencil{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(meta.Description),
		Tags:        normalizeTags(meta.Tags),
		Width:       roundToHalf(maxX - minX),
		Height:      roundToHalf(maxY - minY),
		Nodes:       nodes,
	}, nil
}

// ExtractStencilFromNodes 把调用方直接给的节点（比如智能体一笔一笔画出来的）
// 做成模板：同样归零、同样净化。
func ExtractStencilFromNodes(nodes []*document.Node, meta StencilMeta) (Stencil, error) {
	live := make([]*document.Node, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		live = append(live, deepClone(n))
	}
	if len(live) == 0 {
		return Stencil{}, fmt.Errorf("kit: no nodes to extract")
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, root := range live {
		// 先用子树自己的包围盒（含后代）算出整体范围。
		document.WalkNodes(root, func(n *document.Node) bool {
			if n.Rect.X < minX {
				minX = n.Rect.X
			}
			if n.Rect.Y < minY {
				minY = n.Rect.Y
			}
			if n.Rect.X+n.Rect.W > maxX {
				maxX = n.Rect.X + n.Rect.W
			}
			if n.Rect.Y+n.Rect.H > maxY {
				maxY = n.Rect.Y + n.Rect.H
			}
			return true
		})
	}
	for _, root := range live {
		document.WalkNodes(root, func(n *document.Node) bool {
			n.Rect.X -= minX
			n.Rect.Y -= minY
			return true
		})
		sanitize(root)
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = live[0].Name
	}
	id := strings.TrimSpace(meta.ID)
	if id == "" {
		id = Slugify(name)
	}
	return Stencil{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(meta.Description),
		Tags:        normalizeTags(meta.Tags),
		Width:       roundToHalf(maxX - minX),
		Height:      roundToHalf(maxY - minY),
		Nodes:       live,
	}, nil
}

// Instantiate 把控件模板落到目标页面上，返回顶层节点列表。
//
// 调用方把这些顶层节点组装成 `OpAddNode` 提交即可——不需要新原语。
// 子树里每个节点都换新 ID 与新名字：ID 必须文档内唯一，名字必须页内唯一
// （"按名指代"是协议约定）。
func Instantiate(doc *document.Document, page *document.Page, st Stencil, offsetX, offsetY float64) ([]*document.Node, error) {
	if doc == nil || page == nil {
		return nil, fmt.Errorf("kit: no document/page to stamp into")
	}
	if len(st.Nodes) == 0 {
		return nil, fmt.Errorf("kit: stencil %q has no nodes", st.ID)
	}
	seq := document.NextNodeSeq(doc)
	taken := make(map[string]struct{})
	document.WalkNodes(page.Root, func(n *document.Node) bool {
		taken[n.Name] = struct{}{}
		return true
	})

	out := make([]*document.Node, 0, len(st.Nodes))
	for _, src := range st.Nodes {
		if src == nil {
			continue
		}
		clone := deepClone(src)
		document.WalkNodes(clone, func(n *document.Node) bool {
			// 坐标：整棵子树一起平移（子节点也是页面绝对坐标）。
			n.Rect.X += offsetX
			n.Rect.Y += offsetY
			// ID：文档内唯一。
			n.ID = document.FormatNodeID(seq)
			seq++
			// 名字：页内唯一，保留语义前缀（send_btn → send_btn_2）。
			n.Name = uniqueName(taken, n.Name)
			taken[n.Name] = struct{}{}
			return true
		})
		out = append(out, clone)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("kit: stencil %q has no usable nodes", st.ID)
	}
	return out, nil
}

// uniqueName 在已占用集合里给 base 找一个空闲名字。
func uniqueName(taken map[string]struct{}, base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "node"
	}
	if _, clash := taken[base]; !clash {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if _, clash := taken[candidate]; !clash {
			return candidate
		}
	}
}

// ── 内部工具 ────────────────────────────────────────────────────────────────

// dedupeTopLevel 去掉"祖先也被选中"的后代，保持输入顺序。
func dedupeTopLevel(page *document.Page, ids []string) []string {
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var walk func(n *document.Node, inside bool) bool
	walk = func(n *document.Node, inside bool) bool {
		if n == nil {
			return true
		}
		_, selected := wanted[n.ID]
		// inside 表示"某个被选中的祖先已经在收集了"：这些节点不必再单独收。
		if selected && !inside {
			if _, dup := seen[n.ID]; !dup {
				seen[n.ID] = struct{}{}
				out = append(out, n.ID)
			}
			inside = true
		}
		for _, c := range n.Children {
			if !walk(c, inside) {
				return false
			}
		}
		return true
	}
	if page.Root != nil {
		walk(page.Root, false)
	}
	return out
}

// sortedByOrder 按文档遍历顺序排序（stable）。
func sortedByOrder(ids []string, order map[string]int) []string {
	out := append([]string(nil), ids...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && order[out[j]] < order[out[j-1]]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// rectOf 返回节点对齐后的最终矩形。
func rectOf(n *document.Node, rects map[string]document.Rect, src *document.Node) document.Rect {
	if r, ok := rects[src.ID]; ok {
		return r
	}
	return n.Rect
}

// absAlign 把子树里每个节点的 Rect 换成计算后的绝对矩形。
func absAlign(root *document.Node, rects map[string]document.Rect, transform func(document.Rect) document.Rect) {
	var walk func(n *document.Node)
	walk = func(n *document.Node) {
		if n == nil {
			return
		}
		if r, ok := rects[n.ID]; ok {
			n.Rect = transform(r)
		} else {
			n.Rect = transform(n.Rect)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
}

// sanitize 清掉跨文档会失效的引用：页面跳转与动态状态。
func sanitize(n *document.Node) {
	document.WalkNodes(n, func(node *document.Node) bool {
		if node.Props != nil {
			node.Props.LinkPage = ""
		}
		node.States = nil
		node.ActiveState = ""
		return true
	})
}

// deepClone 深拷贝一棵子树（不含页级引用）。
func deepClone(n *document.Node) *document.Node {
	if n == nil {
		return nil
	}
	return n.Clone()
}

// normalizeTags 去掉空白与重复，并保留首次出现的顺序。
func normalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

// Slugify 把人类可读的名字变成一个安全的 ID（复用页面 ID 的规则）。
func Slugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r >= 0x4e00 && r <= 0x9fff:
			// 中文名字直接保留：ID 只需要"不是路径、不是保留字符"。
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "stencil"
	}
	if document.ValidatePageID(out) != nil {
		return "stencil"
	}
	return out
}

// roundToHalf 去掉浮点尾巴：模板尺寸记到 0.5px 就够了，避免 319.9999997。
func roundToHalf(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*2) / 2
}
