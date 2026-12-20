package document

import "strings"

// 文本视觉层级与表格列宽的共享取值。
//
// 这些是"画出来有多大/多粗"的唯一事实来源：SVG 快照、GUI 画布、体检的字宽
// 与行高估算都从这里取，改一处即可处处一致。

// 字号档位（props.font_size）。省略等于 md（13px），保持 v0.4 的行为不变。
const (
	FontSizeXS = "xs"
	FontSizeSM = "sm"
	FontSizeMD = "md"
	FontSizeLG = "lg"
	FontSizeXL = "xl"
)

// AllFontSizes 是 props.font_size 的合法取值（由小到大）。
var AllFontSizes = []string{FontSizeXS, FontSizeSM, FontSizeMD, FontSizeLG, FontSizeXL}

// fontSizes 是档位到像素的映射（DIP，1:1 缩放时）。
var fontSizes = map[string]float64{
	FontSizeXS: 10,
	FontSizeSM: 11,
	FontSizeMD: 13,
	FontSizeLG: 18,
	FontSizeXL: 24,
}

// DefaultFontSize 是省略 font_size 时的字号：与 v0.4 的 text 渲染一致。
const DefaultFontSize = 13.0

// FontSizePx 返回 props.font_size 对应的像素字号（非法/空值回落到 13px）。
func FontSizePx(size string) float64 {
	if px, ok := fontSizes[strings.TrimSpace(size)]; ok {
		return px
	}
	return DefaultFontSize
}

// 字重档位（props.font_weight）。省略等于 normal（400）。
const (
	FontWeightNormal = "normal"
	FontWeightMedium = "medium"
	FontWeightBold   = "bold"
)

// AllFontWeights 是 props.font_weight 的合法取值。
var AllFontWeights = []string{FontWeightNormal, FontWeightMedium, FontWeightBold}

// fontWeights 是档位到 CSS 数值字重的映射。
var fontWeights = map[string]int{
	FontWeightNormal: 400,
	FontWeightMedium: 500,
	FontWeightBold:   700,
}

// FontWeightValue 返回 props.font_weight 对应的数值字重（非法/空值回落到 400）。
func FontWeightValue(weight string) int {
	if w, ok := fontWeights[strings.TrimSpace(weight)]; ok {
		return w
	}
	return 400
}

// ValidColumnAlign 报告表格列对齐是否合法（空串合法，等于 left）。
func ValidColumnAlign(v string) bool {
	switch v {
	case "", "left", "center", "right":
		return true
	}
	return false
}

// ValidFontSize / ValidFontWeight 报告取值是否合法（空串合法，等于默认档）。
func ValidFontSize(v string) bool {
	switch strings.TrimSpace(v) {
	case "", FontSizeXS, FontSizeSM, FontSizeMD, FontSizeLG, FontSizeXL:
		return true
	}
	return false
}

// ValidFontWeight 报告字重取值是否合法（空串合法，等于 normal）。
func ValidFontWeight(v string) bool {
	switch strings.TrimSpace(v) {
	case "", FontWeightNormal, FontWeightMedium, FontWeightBold:
		return true
	}
	return false
}

// ResolvedFontSize / ResolvedFontWeight 是"最终画出来的"字号与字重：
// 节点自己写了就用它，否则用该 kind 的默认（与 v0.4 渲染一致）。
func ResolvedFontSize(kind NodeKind, props *NodeProps) float64 {
	if props != nil && strings.TrimSpace(props.FontSize) != "" {
		return FontSizePx(props.FontSize)
	}
	if d, ok := DefaultKindFontSize[kind]; ok {
		return d
	}
	return DefaultFontSize
}

// ResolvedFontWeight 返回最终字重。
func ResolvedFontWeight(props *NodeProps) int {
	if props == nil {
		return 400
	}
	return FontWeightValue(props.FontWeight)
}

// DefaultKindFontSize 是各 kind 在没写 font_size 时的字号（与 v0.4 的绘制一致）。
var DefaultKindFontSize = map[NodeKind]float64{
	KindText:        13,
	KindButton:      12,
	KindInput:       12,
	KindTextarea:    12,
	KindSelect:      12,
	KindPlaceholder: 12,
	KindCard:        11,
	KindModal:       12,
}

// ── 表格列宽 ────────────────────────────────────────────────────────────────

// TableColumnWidths 按 column_widths 权重分配表宽；任何不合法输入都退回等宽。
//
// 规则（与 wf schema 的描述一致）：
//   - weights 为空、长度与列数不符、含非正数或非有限值时，全部等宽；
//   - 否则每列宽度 = total × w_i / Σw，最后一列吸收舍入误差，保证加起来正好
//     等于 total（免得右侧漏一条 1px 的缝）。
func TableColumnWidths(total float64, columns int, weights []float64) []float64 {
	if columns <= 0 {
		return nil
	}
	out := make([]float64, columns)
	if total < 0 {
		total = 0
	}
	sum := 0.0
	usable := len(weights) == columns
	if usable {
		for _, w := range weights {
			if !(w > 0) || w != w { // 非正数或 NaN
				usable = false
				break
			}
			sum += w
		}
		if sum <= 0 {
			usable = false
		}
	}
	if !usable {
		each := total / float64(columns)
		for i := range out {
			out[i] = each
		}
		return out
	}
	used := 0.0
	for i := 0; i < columns; i++ {
		if i == columns-1 {
			out[i] = total - used
			break
		}
		w := total * weights[i] / sum
		out[i] = w
		used += w
	}
	return out
}

// TableSelectedRow 返回有效的选中行下标；-1 表示没有选中（nil、负数或越界）。
func TableSelectedRow(props *NodeProps, rows int) int {
	if props == nil || props.SelectedRow == nil {
		return -1
	}
	row := *props.SelectedRow
	if row < 0 || row >= rows {
		return -1
	}
	return row
}

// ActiveIndexOr 返回分段控件的高亮下标：nil 或不合法时回落到 def。
//
// 渲染层（SVG / 画布）都用它，因此"没写 active_index"与"写了 0"在画面上一样，
// 但在 JSON 与 diff 里能区分开（这正是把字段改成指针的原因）。
func ActiveIndexOr(props *NodeProps, count, def int) int {
	if props == nil || props.ActiveIndex == nil {
		return def
	}
	v := *props.ActiveIndex
	if v < 0 || v >= count {
		return def
	}
	return v
}
