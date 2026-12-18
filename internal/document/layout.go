package document

import "math"

// 自动布局求解器 v2。
//
// 设计约束（与 doc/spec.md §3.2 一致）：
//   - 自由布局（LayoutMode free 或 Layout == nil）以节点自身的 Rect 为准；
//   - row / column / grid 是"计算结果"，绝不回写 AST 里的 Rect —— 求解器只产出
//     `节点 ID → 计算后矩形` 的映射，由 GUI / 协议按需取用；
//   - 只排布"当前动态状态下可见"的子节点，被 State 隐藏的部件不占位。
//
// v2 新增：
//   - 流式与叠层分流：`placement.position == overlay` 的子节点脱离 row/column/grid，
//     按父矩形做百分比/锚点定位；
//   - 尺寸模式：fixed / fill（按权重瓜分剩余主轴空间）/ percent（父容器百分比），
//     并支持 Min/Max 夹紧；
//   - 主轴 justify 五种分布、跨轴 align 含 stretch；
//   - free 容器里带 Placement 的子节点同样支持百分比与锚点。
//
// 参照系约定：流式排布（row/column/grid 的主轴与跨轴）以容器的**内容区**
// （去掉 padding）为参照；百分比/锚点定位（overlay 与 free+Placement）以**父节点
// 矩形**为参照，因此 `w_pct: 120` 可以真的出血到父容器之外。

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
	align, justify := AlignStart, JustifyStart
	if layout != nil {
		mode = layout.Mode
		pad = math.Max(0, layout.Padding)
		gap = math.Max(0, layout.Gap)
		align = normalizeAlign(layout.Align)
		justify = normalizeJustify(layout.Justify)
	}

	// 叠层子节点：在 row/column/grid 里脱离流式排布，最后按父矩形定位。
	var overlay []*Node
	flow := children
	if mode != LayoutFree {
		flow = make([]*Node, 0, len(children))
		for _, c := range children {
			if c.Placement.IsOverlay() {
				overlay = append(overlay, c)
				continue
			}
			flow = append(flow, c)
		}
	}

	switch mode {
	case LayoutRow:
		layoutRow(flow, rect, pad, gap, align, justify, out)
	case LayoutColumn:
		layoutColumn(flow, rect, pad, gap, align, justify, out)
	case LayoutGrid:
		cols := 0
		if layout != nil {
			cols = layout.Columns
		}
		layoutGrid(flow, rect, pad, gap, align, cols, out)
	default:
		// 自由布局：没有 Placement 的子节点保留自己的 Rect；带 Placement 的
		// 子节点按百分比/锚点相对父矩形定位。两种情况都继续递归子树。
		for _, c := range flow {
			if c.Placement != nil {
				layoutPlaced(c, rect, out)
				continue
			}
			layoutNode(c, c.Rect, out)
		}
	}

	for _, c := range overlay {
		layoutPlaced(c, rect, out)
	}
}

// layoutRow 沿 X 轴顺序排布，跨轴（Y）按 align 摆放，主轴按 justify 分布。
func layoutRow(children []*Node, rect Rect, pad, gap float64, align, justify string, out map[string]Rect) {
	innerW := math.Max(0, rect.W-pad*2)
	innerH := math.Max(0, rect.H-pad*2)
	n := len(children)
	if n == 0 {
		return
	}

	widths := make([]float64, n)
	var fillIdx []int
	nonFill := 0.0
	for i, c := range children {
		w, isFill := resolveSize(sizeMode(c, true), pctOf(c, true), c.Rect.W, innerW)
		if isFill {
			fillIdx = append(fillIdx, i)
			continue
		}
		w = clampSize(w, minOf(c, true), maxOf(c, true))
		widths[i] = math.Min(w, innerW)
		nonFill += widths[i]
	}

	gaps := gap * float64(n-1)
	rem := math.Max(0, innerW-nonFill-gaps)
	distributed := distributeFill(children, fillIdx, rem, true, widths)
	free := math.Max(0, innerW-nonFill-distributed-gaps)
	x := rect.X + pad + justifyOffset(justify, free, n)
	between := justifyGap(justify, free, gap, n)

	for i, c := range children {
		w := widths[i]
		h, y := crossSize(c, rect.Y+pad, innerH, align, false)
		layoutNode(c, Rect{X: x, Y: y, W: w, H: h}, out)
		x += w + between
	}
}

// layoutColumn 沿 Y 轴顺序排布，跨轴（X）按 align 摆放，主轴按 justify 分布。
func layoutColumn(children []*Node, rect Rect, pad, gap float64, align, justify string, out map[string]Rect) {
	innerW := math.Max(0, rect.W-pad*2)
	innerH := math.Max(0, rect.H-pad*2)
	n := len(children)
	if n == 0 {
		return
	}

	heights := make([]float64, n)
	var fillIdx []int
	nonFill := 0.0
	for i, c := range children {
		h, isFill := resolveSize(sizeMode(c, false), pctOf(c, false), c.Rect.H, innerH)
		if isFill {
			fillIdx = append(fillIdx, i)
			continue
		}
		h = clampSize(h, minOf(c, false), maxOf(c, false))
		heights[i] = math.Min(h, innerH)
		nonFill += heights[i]
	}

	gaps := gap * float64(n-1)
	rem := math.Max(0, innerH-nonFill-gaps)
	distributed := distributeFill(children, fillIdx, rem, false, heights)
	free := math.Max(0, innerH-nonFill-distributed-gaps)
	y := rect.Y + pad + justifyOffset(justify, free, n)
	between := justifyGap(justify, free, gap, n)

	for i, c := range children {
		h := heights[i]
		w, x := crossSize(c, rect.X+pad, innerW, align, true)
		layoutNode(c, Rect{X: x, Y: y, W: w, H: h}, out)
		y += h + between
	}
}

// layoutGrid 按容器可用宽度与首个子项宽度自动决定列数并换行。
//
// 列宽取第一个可见流式子节点的宽度（保证列对齐）；它不可用时退化为均分列宽。
// 行高由该行内容决定（fill 子项按行高铺满）。
func layoutGrid(children []*Node, rect Rect, pad, gap float64, align string, wantCols int, out map[string]Rect) {
	n := len(children)
	if n == 0 {
		return
	}
	innerW := math.Max(0, rect.W-pad*2)
	innerH := math.Max(0, rect.H-pad*2)

	cellW := math.Max(0, children[0].Rect.W)
	if wantCols > 0 {
		// 显式列数：均分可用宽度，不再按首个子项宽度推算。
		cellW = (innerW - gap*float64(wantCols-1)) / float64(wantCols)
		cellW = math.Max(0, cellW)
	}
	rows := 1
	if cellW <= 0 || innerW <= 0 {
		cols := int(math.Ceil(math.Sqrt(float64(n))))
		if cols < 1 {
			cols = 1
		}
		cellW = (innerW - gap*float64(cols-1)) / float64(cols)
		cellW = math.Max(0, cellW)
	}
	if cellW <= 0 {
		cellW = innerW
	}

	cols := wantCols
	if cols <= 0 {
		cols = 1
		if cellW+gap > 0 {
			cols = int((innerW + gap) / (cellW + gap))
		}
	}
	if cols < 1 {
		cols = 1
	}
	rows = (n + cols - 1) / cols
	defaultRowH := 0.0
	if rows > 0 && innerH > 0 {
		defaultRowH = math.Max(0, (innerH-gap*float64(rows-1))/float64(rows))
	}

	y := rect.Y + pad
	for start := 0; start < n; start += cols {
		end := start + cols
		if end > n {
			end = n
		}
		block := children[start:end]

		// 第一遍：宽度，以及"确定高度"与行高。
		widths := make([]float64, len(block))
		heights := make([]float64, len(block))
		fillH := make([]bool, len(block))
		rowH := 0.0
		for i, c := range block {
			w, wFill := resolveSize(sizeMode(c, true), pctOf(c, true), c.Rect.W, cellW)
			if wFill || w <= 0 || w > cellW || align == AlignStretch {
				w = cellW
			}
			widths[i] = clampSize(w, minOf(c, true), maxOf(c, true))

			h, hFill := resolveSize(sizeMode(c, false), pctOf(c, false), c.Rect.H, innerH)
			if hFill {
				fillH[i] = true
				// fill 的行高候选仍参考它声明的尺寸，避免整行都没有高度。
				rowH = math.Max(rowH, math.Min(math.Max(0, c.Rect.H), math.Max(defaultRowH, 0)))
				continue
			}
			heights[i] = math.Max(0, h)
			rowH = math.Max(rowH, heights[i])
		}
		if rowH <= 0 {
			rowH = defaultRowH
		}

		// 第二遍：分配 fill 高度并摆放。
		x := rect.X + pad
		for i, c := range block {
			h := heights[i]
			if fillH[i] || h <= 0 {
				h = rowH
			}
			h = clampSize(h, minOf(c, false), maxOf(c, false))
			layoutNode(c, Rect{X: x, Y: y, W: widths[i], H: h}, out)
			x += cellW + gap
		}
		y += rowH + gap
	}
}

// layoutPlaced 按父节点矩形做百分比/锚点定位（overlay 与 free+Placement 共用）。
func layoutPlaced(c *Node, parent Rect, out map[string]Rect) {
	pl := c.Placement
	w := placedSize(sizeMode(c, true), pctOf(c, true), c.Rect.W, parent.W)
	w = clampSize(w, minOf(c, true), maxOf(c, true))
	h := placedSize(sizeMode(c, false), pctOf(c, false), c.Rect.H, parent.H)
	h = clampSize(h, minOf(c, false), maxOf(c, false))

	x, y := parent.X, parent.Y
	switch {
	case pl.XPct != nil:
		// 百分比定位：父矩形宽的比例 + 像素偏移。
		x = parent.X + parent.W*(*pl.XPct/100)
	case pl.Anchor != "":
		x = anchorX(pl.Anchor, parent, w)
	default:
		// 既没有百分比也没有锚点：沿用声明坐标（free 语义），再叠加偏移。
		x = c.Rect.X
	}
	switch {
	case pl.YPct != nil:
		y = parent.Y + parent.H*(*pl.YPct/100)
	case pl.Anchor != "":
		y = anchorY(pl.Anchor, parent, h)
	default:
		y = c.Rect.Y
	}
	layoutNode(c, Rect{X: x + pl.OffsetX, Y: y + pl.OffsetY, W: w, H: h}, out)
}

// ── 尺寸与定位辅助 ──────────────────────────────────────────────────────────

// resolveSize 解析流式布局里的单轴尺寸。
//
// fill 返回 (0, true) 表示"待分配"，由 distributeFill 按权重补齐。
func resolveSize(mode string, pct *float64, fixed, ref float64) (float64, bool) {
	switch mode {
	case SizeFill:
		return 0, true
	case SizePercent:
		if pct == nil {
			return 0, false
		}
		return ref * (*pct / 100), false
	default:
		return math.Max(0, fixed), false
	}
}

// placedSize 解析百分比/锚点定位时的单轴尺寸：fill 直接撑满父矩形。
func placedSize(mode string, pct *float64, fixed, ref float64) float64 {
	switch mode {
	case SizeFill:
		return ref
	case SizePercent:
		if pct == nil {
			return math.Max(0, fixed)
		}
		return ref * (*pct / 100)
	default:
		return math.Max(0, fixed)
	}
}

// distributeFill 把 rem 按权重分给 fill 子节点，返回实际分出去的总量。
func distributeFill(children []*Node, idx []int, rem float64, horizontal bool, sizes []float64) float64 {
	if len(idx) == 0 || rem <= 0 {
		return 0
	}
	total := 0.0
	for _, i := range idx {
		total += children[i].Placement.EffectiveWeight()
	}
	if total <= 0 {
		total = float64(len(idx))
	}
	assigned := 0.0
	for _, i := range idx {
		c := children[i]
		share := rem * c.Placement.EffectiveWeight() / total
		// 四舍五入到 0.5px：权重除法会留下 47.19999999999993 这类噪声，
		// 既不好读，也让 diff 与 SVG 输出抖动。
		share = math.Round(share*2) / 2
		share = clampSize(share, minOf(c, horizontal), maxOf(c, horizontal))
		sizes[i] = share
		assigned += share
	}
	return assigned
}

// crossSize 返回跨轴尺寸与跨轴起点。
func crossSize(c *Node, origin, inner float64, align string, horizontalCross bool) (size, pos float64) {
	// horizontalCross 表示"跨轴是水平方向"（column 容器），此时读 W 轴参数。
	mode := sizeMode(c, horizontalCross)
	pct := pctOf(c, horizontalCross)
	declared := c.Rect.H
	if horizontalCross {
		declared = c.Rect.W
	}

	if mode == SizeFill || align == AlignStretch {
		size = inner
	} else if mode == SizePercent && pct != nil {
		size = inner * (*pct / 100)
	} else {
		size = math.Max(0, declared)
	}
	if horizontalCross {
		size = clampSize(size, minOf(c, true), maxOf(c, true))
	} else {
		size = clampSize(size, minOf(c, false), maxOf(c, false))
	}
	// 刻意不把跨轴尺寸夹到内容区：线框里的溢出是合法表达（也保持 v1 行为）。
	pos = origin
	switch align {
	case AlignCenter:
		pos = origin + (inner-size)/2
	case AlignEnd:
		pos = origin + inner - size
	}
	return size, pos
}

// clampSize 应用 Min/Max 夹紧；0 表示不限。
func clampSize(v, min, max float64) float64 {
	if min > 0 && v < min {
		v = min
	}
	if max > 0 && v > max {
		v = max
	}
	return math.Max(0, v)
}

// justifyOffset 返回主轴起始偏移。
func justifyOffset(justify string, free float64, n int) float64 {
	if n == 0 {
		return 0
	}
	switch justify {
	case JustifyCenter:
		return free / 2
	case JustifyEnd:
		return free
	case JustifySpaceEvenly:
		return free / float64(n+1)
	}
	return 0
}

// justifyGap 返回主轴元素之间的间距（基础 gap + 分布出来的额外间距）。
func justifyGap(justify string, free, gap float64, n int) float64 {
	switch justify {
	case JustifySpaceBetween:
		if n >= 2 && free > 0 {
			return gap + free/float64(n-1)
		}
	case JustifySpaceEvenly:
		if n >= 1 && free > 0 {
			return gap + free/float64(n+1)
		}
	}
	return gap
}

// anchorX 按锚点的水平部分对齐子项。
func anchorX(anchor string, parent Rect, w float64) float64 {
	switch anchorHorizontal(anchor) {
	case "left":
		return parent.X
	case "right":
		return parent.X + parent.W - w
	}
	return parent.X + (parent.W-w)/2
}

// anchorY 按锚点的垂直部分对齐子项。
func anchorY(anchor string, parent Rect, h float64) float64 {
	switch anchorVertical(anchor) {
	case "top":
		return parent.Y
	case "bottom":
		return parent.Y + parent.H - h
	}
	return parent.Y + (parent.H-h)/2
}

// anchorVertical 取锚点的垂直分量：`top-left` → top，`center` → center。
func anchorVertical(anchor string) string {
	switch anchor {
	case AnchorTopLeft, AnchorTopCenter, AnchorTopRight:
		return "top"
	case AnchorBottomLeft, AnchorBottomCenter, AnchorBottomRight:
		return "bottom"
	}
	return "center"
}

// anchorHorizontal 取锚点的水平分量：`center-right` → right。
func anchorHorizontal(anchor string) string {
	switch anchor {
	case AnchorTopLeft, AnchorCenterLeft, AnchorBottomLeft:
		return "left"
	case AnchorTopRight, AnchorCenterRight, AnchorBottomRight:
		return "right"
	}
	return "center"
}

// sizeMode 返回某轴的尺寸模式（空串按 fixed 处理）。
func sizeMode(n *Node, horizontal bool) string {
	if n == nil || n.Placement == nil {
		return SizeFixed
	}
	mode := n.Placement.HMode
	if horizontal {
		mode = n.Placement.WMode
	}
	if mode == "" {
		return SizeFixed
	}
	return mode
}

func pctOf(n *Node, horizontal bool) *float64 {
	if n == nil || n.Placement == nil {
		return nil
	}
	if horizontal {
		return n.Placement.WPct
	}
	return n.Placement.HPct
}

func minOf(n *Node, horizontal bool) float64 {
	if n == nil || n.Placement == nil {
		return 0
	}
	if horizontal {
		return n.Placement.MinW
	}
	return n.Placement.MinH
}

func maxOf(n *Node, horizontal bool) float64 {
	if n == nil || n.Placement == nil {
		return 0
	}
	if horizontal {
		return n.Placement.MaxW
	}
	return n.Placement.MaxH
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

// normalizeJustify 把未知或空的取值收敛到 start。
func normalizeJustify(justify string) string {
	switch justify {
	case JustifyCenter, JustifyEnd, JustifySpaceBetween, JustifySpaceEvenly:
		return justify
	default:
		return JustifyStart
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
