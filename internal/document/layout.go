package document

import "math"

// 自动布局求解器。
//
// 设计约束（与 doc/spec.md §3.2 一致）：
//   - 自由布局（LayoutMode free 或 Layout == nil）以节点自身的 Rect 为准；
//   - row / column / grid 是"计算结果"，绝不回写 AST 里的 Rect —— 求解器只产出
//     `节点 ID → 计算后矩形` 的映射，由 GUI / 协议按需取用；
//   - 只排布"当前动态状态下可见"的子节点，被 State 隐藏的部件不占位；
//   - 子节点尺寸取自身 Rect 的宽高（不压缩、不拉伸内容），跨轴按 Align 摆放，
//     stretch 时铺满容器可用跨轴尺寸。

// 对齐取值。空串等价于 AlignStart。
const (
	AlignStart   = "start"
	AlignCenter  = "center"
	AlignEnd     = "end"
	AlignStretch = "stretch"
)

// ComputePageLayout 计算整页的布局结果。
//
// 返回的映射包含页面根及其全部可见后代；没有页面或没有根时返回空映射。
// 计算过程只读 AST，不会修改任何节点的 Rect。
func ComputePageLayout(page *Page) map[string]Rect {
	if page == nil || page.Root == nil {
		return map[string]Rect{}
	}
	return ComputeNodeLayout(page.Root)
}

// ComputeNodeLayout 计算以 node 为根的子树布局结果（含 node 自身）。
//
// node 自身的 Rect 被视为既定，不做调整；其容器布局只影响子节点及其后代。
func ComputeNodeLayout(node *Node) map[string]Rect {
	out := make(map[string]Rect)
	if node == nil {
		return out
	}
	layoutNode(node, node.Rect, out)
	return out
}

// layoutNode 以 rect 为节点的最终矩形，递归排布其可见子树。
func layoutNode(n *Node, rect Rect, out map[string]Rect) {
	if n == nil {
		return
	}
	out[n.ID] = rect

	children := VisibleChildren(n)
	if len(children) == 0 {
		return
	}

	layout := n.Layout
	mode := LayoutFree
	pad, gap := 0.0, 0.0
	align := AlignStart
	if layout != nil {
		mode = layout.Mode
		pad = math.Max(0, layout.Padding)
		gap = math.Max(0, layout.Gap)
		align = normalizeAlign(layout.Align)
	}

	switch mode {
	case LayoutRow:
		layoutRow(children, rect, pad, gap, align, out)
	case LayoutColumn:
		layoutColumn(children, rect, pad, gap, align, out)
	case LayoutGrid:
		layoutGrid(children, rect, pad, gap, align, out)
	default:
		// 自由布局：子节点保留自己的 Rect，但仍然递归下去，
		// 因为子节点本身也可能是 row/column/grid 容器。
		for _, c := range children {
			layoutNode(c, c.Rect, out)
		}
	}
}

// layoutRow 沿 X 轴顺序排布，跨轴（Y）按 align 摆放。
func layoutRow(children []*Node, rect Rect, pad, gap float64, align string, out map[string]Rect) {
	availW := math.Max(0, rect.W-pad*2)
	availH := math.Max(0, rect.H-pad*2)
	x := rect.X + pad
	for _, c := range children {
		w := math.Max(0, c.Rect.W)
		if w > availW {
			w = availW
		}
		h := math.Max(0, c.Rect.H)
		y := rect.Y + pad
		switch align {
		case AlignCenter:
			y = rect.Y + pad + (availH-h)/2
		case AlignEnd:
			y = rect.Y + pad + availH - h
		case AlignStretch:
			h = availH
		}
		layoutNode(c, Rect{X: x, Y: y, W: w, H: h}, out)
		x += w + gap
	}
}

// layoutColumn 沿 Y 轴顺序排布，跨轴（X）按 align 摆放。
func layoutColumn(children []*Node, rect Rect, pad, gap float64, align string, out map[string]Rect) {
	availW := math.Max(0, rect.W-pad*2)
	availH := math.Max(0, rect.H-pad*2)
	y := rect.Y + pad
	for _, c := range children {
		h := math.Max(0, c.Rect.H)
		if h > availH {
			h = availH
		}
		w := math.Max(0, c.Rect.W)
		x := rect.X + pad
		switch align {
		case AlignCenter:
			x = rect.X + pad + (availW-w)/2
		case AlignEnd:
			x = rect.X + pad + availW - w
		case AlignStretch:
			w = availW
		}
		layoutNode(c, Rect{X: x, Y: y, W: w, H: h}, out)
		y += h + gap
	}
}

// layoutGrid 按容器可用宽度与首个子项宽度自动决定列数并换行。
//
// 列宽取第一个可见子节点的宽度（保证列对齐）；它不可用时退化为均分列宽。
func layoutGrid(children []*Node, rect Rect, pad, gap float64, align string, out map[string]Rect) {
	availW := math.Max(0, rect.W-pad*2)
	cellW := math.Max(0, children[0].Rect.W)
	if cellW <= 0 || availW <= 0 {
		cols := int(math.Ceil(math.Sqrt(float64(len(children)))))
		if cols < 1 {
			cols = 1
		}
		cellW = (availW - gap*float64(cols-1)) / float64(cols)
		cellW = math.Max(0, cellW)
	}
	if cellW <= 0 {
		cellW = availW
	}

	cols := 1
	if cellW+gap > 0 {
		cols = int((availW + gap) / (cellW + gap))
	}
	if cols < 1 {
		cols = 1
	}

	x := rect.X + pad
	y := rect.Y + pad
	rowH := 0.0
	col := 0
	for _, c := range children {
		// 自身有宽度的子项保留宽度（超宽则夹到列宽）；自身没有宽度的子项、
		// 以及 stretch 对齐时，铺满列宽。
		w := math.Max(0, c.Rect.W)
		if w <= 0 || w > cellW || align == AlignStretch {
			w = cellW
		}
		h := math.Max(0, c.Rect.H)
		layoutNode(c, Rect{X: x, Y: y, W: w, H: h}, out)

		if h > rowH {
			rowH = h
		}
		col++
		if col >= cols {
			col = 0
			x = rect.X + pad
			y += rowH + gap
			rowH = 0
			continue
		}
		x += cellW + gap
	}
}

// normalizeAlign 把未知或空的取值收敛到 start。
func normalizeAlign(align string) string {
	switch align {
	case AlignCenter, AlignEnd, AlignStretch:
		return align
	default:
		return AlignStart
	}
}

// UsesAutoLayout 报告该节点是否按 row / column / grid 自动排布子节点。
func UsesAutoLayout(n *Node) bool {
	if n == nil || n.Layout == nil {
		return false
	}
	switch n.Layout.Mode {
	case LayoutRow, LayoutColumn, LayoutGrid:
		return true
	}
	return false
}
