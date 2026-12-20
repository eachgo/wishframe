package document

import (
	"sort"
	"strings"
)

// 文档与协议的自描述元数据。
//
// `wf schema`、命令总线的属性校验、检查器的字段表都从这一份定义读取，
// 因此"文档写什么"与"工具认什么"不会各说各话。

// PropType 是属性的 JSON 取值类型。
type PropType string

const (
	PropString     PropType = "string"
	PropNumber     PropType = "number"
	PropBool       PropType = "bool"
	PropStringList PropType = "string[]"
	// PropNumberList 是数字数组（如表格列宽权重）。
	PropNumberList PropType = "number[]"
)

// PropSpec 描述一个可写属性。
type PropSpec struct {
	Key  string   `json:"key"`
	Type PropType `json:"type"`
	// Enum 非空时取值只能来自其中。
	Enum []string `json:"enum,omitempty"`
	Desc string   `json:"desc,omitempty"`
}

// 全部属性键（常量化的字符串，避免各处手写拼错）。
const (
	PropLabel        = "label"
	PropText         = "text"
	PropPlaceholder  = "placeholder"
	PropItems        = "items"
	PropColumns      = "columns"
	PropDirection    = "direction"
	PropRatio        = "ratio"
	PropActiveTab    = "active_tab"
	PropRef          = "ref"
	PropDisabled     = "disabled"
	PropChecked      = "checked"
	PropShape        = "shape"
	PropIcon         = "icon"
	PropArrange      = "arrange"
	PropActiveIndex  = "active_index"
	PropValue        = "value"
	PropMin          = "min"
	PropMax          = "max"
	PropFontSize     = "font_size"
	PropFontWeight   = "font_weight"
	PropColumnWidths = "column_widths"
	PropColumnAlign  = "column_align"
	PropSelectedRow  = "selected_row"
	PropLinkPage     = "link_page"
)

// 属性的通用说明（kind 专属的部分在 propsByKind 里）。
var propCatalog = map[string]PropSpec{
	PropLabel:       {Key: PropLabel, Type: PropString, Desc: "显示名 / 文案"},
	PropText:        {Key: PropText, Type: PropString, Desc: "正文（文本类控件）"},
	PropPlaceholder: {Key: PropPlaceholder, Type: PropString, Desc: "输入框的占位提示"},
	PropItems: {Key: PropItems, Type: PropStringList,
		Desc: "字符串列表，含义按 kind 区分（见 kinds[].items_semantics）；table 的行可用 | 分隔单元格"},
	PropColumns: {Key: PropColumns, Type: PropStringList, Desc: "表格列头"},
	PropDirection: {Key: PropDirection, Type: PropString, Enum: []string{"horizontal", "vertical"},
		Desc: "方向（分栏、分段、滑杆）"},
	PropRatio:     {Key: PropRatio, Type: PropNumber, Desc: "分栏比例，左/上侧占比 0–1"},
	PropActiveTab: {Key: PropActiveTab, Type: PropString, Desc: "当前激活的标签页名"},
	PropRef:       {Key: PropRef, Type: PropString, Desc: "外部设计稿或 design.md 条目引用"},
	PropDisabled:  {Key: PropDisabled, Type: PropBool, Desc: "禁用态"},
	PropChecked:   {Key: PropChecked, Type: PropBool, Desc: "勾选 / 打开"},
	PropShape: {Key: PropShape, Type: PropString, Enum: AllShapes,
		Desc: "占位符轮廓"},
	PropIcon:    {Key: PropIcon, Type: PropString, Desc: "按钮图标名"},
	PropArrange: {Key: PropArrange, Type: PropString, Enum: AllArranges, Desc: "按钮图文排布"},
	PropActiveIndex: {Key: PropActiveIndex, Type: PropNumber,
		Desc: "分段控件的默认选中项下标（0 起）"},
	PropFontSize: {Key: PropFontSize, Type: PropString, Enum: AllFontSizes,
		Desc: "字号档位：xs=10 / sm=11 / md=13（默认）/ lg=18 / xl=24；省略即 13px"},
	PropFontWeight: {Key: PropFontWeight, Type: PropString, Enum: AllFontWeights,
		Desc: "字重档位：normal（默认）/ medium / bold"},
	PropColumnWidths: {Key: PropColumnWidths, Type: PropNumberList,
		Desc: "表格列宽权重，按比例分配表宽；省略或长度与 columns 不符时退回等宽"},
	PropColumnAlign: {Key: PropColumnAlign, Type: PropStringList,
		Enum: []string{"", "left", "center", "right"},
		Desc: "表格每列的对齐方式 left / center / right；比 columns 短时缺的列按 left"},
	PropSelectedRow: {Key: PropSelectedRow, Type: PropNumber,
		Desc: "表格高亮的行下标（0 起）；-1 或省略表示没有选中行"},
	PropLinkPage: {Key: PropLinkPage, Type: PropString,
		Desc: "点击这个部件后跳转到的页面 ID（所有 kind 通用）；空串表示没有跳转"},
	PropValue: {Key: PropValue, Type: PropNumber, Desc: "滑杆当前值"},
	PropMin:   {Key: PropMin, Type: PropNumber, Desc: "滑杆下界"},
	PropMax:   {Key: PropMax, Type: PropNumber, Desc: "滑杆上界"},
}

// 每种控件额外支持的属性。label / ref / link_page 对所有控件都合法
// （通用名、外部引用、页面跳转），因此不在下面的表里重复。
var propsByKind = map[NodeKind][]string{
	KindContainer:   {},
	KindSplitPane:   {PropRatio, PropDirection},
	KindTabs:        {PropItems, PropActiveTab},
	KindModal:       {PropFontSize, PropFontWeight},
	KindCard:        {PropFontSize, PropFontWeight},
	KindButton:      {PropIcon, PropArrange, PropDisabled, PropFontSize, PropFontWeight},
	KindInput:       {PropPlaceholder, PropText, PropDisabled},
	KindTextarea:    {PropPlaceholder, PropText, PropDisabled},
	KindCheckbox:    {PropChecked, PropDisabled},
	KindToggle:      {PropChecked, PropDisabled},
	KindSelect:      {PropPlaceholder, PropItems, PropDisabled},
	KindSegmented:   {PropItems, PropActiveIndex, PropDirection, PropDisabled},
	KindSlider:      {PropValue, PropMin, PropMax, PropDirection, PropDisabled},
	KindText:        {PropText, PropFontSize, PropFontWeight},
	KindToolbar:     {PropItems},
	KindStatusbar:   {PropItems},
	KindBreadcrumb:  {PropItems},
	KindList:        {PropItems},
	KindTable:       {PropColumns, PropItems, PropColumnWidths, PropColumnAlign, PropSelectedRow},
	KindTree:        {PropItems},
	KindPlaceholder: {PropShape, PropFontSize, PropFontWeight},
}

// ItemsSemantics 说明每种 kind 的 items 各自怎么被渲染，避免"一句话套所有控件"。
//
// 渲染层的真实行为：
//   - toolbar：每个 item 一个按钮，水平排列，放不下就截断；
//   - statusbar：首项靠左、其余靠右；
//   - breadcrumb：层级路径，每级前面有 › 分隔符，最后一级高亮；
//   - list：每项一行，隔行底色，行高 24；
//   - tree：每项一行，按 index%3 做 0/1/2 三档缩进并画展开箭头；
//   - table：items 是数据行，每项占一行且只画在第一列（其余列留空）；
//   - tabs：每个 item 一个标签页，active_tab 选中的那个与内容区连通；
//   - segmented：每项一个等分档位，active_index 选中的那个高亮。
var ItemsSemantics = map[NodeKind]string{
	KindToolbar:    "每个 item 是一个工具按钮（水平排列，放不下就停止绘制）",
	KindStatusbar:  "首项靠左、其余靠右显示",
	KindBreadcrumb: "层级路径，每级之间用 › 分隔，最后一级加粗",
	KindList:       "每项一行，隔行底色，行高 24",
	KindTree:       "每项一行，按序号取 0/1/2 三档缩进并画展开箭头",
	KindTable: `数据行：每项占一行，用 "|" 分隔单元格（"v2.4.1|已发布|张三|查看"），` +
		`依次填进各列；没有 "|" 时整行只画在第一列（旧写法兼容）`,
	KindTabs:      "标签页标题，active_tab 选中的标签与内容区连通",
	KindSegmented: "等分档位，active_index 选中的档位高亮",
}

// ItemsSemanticsOf 返回某个 kind 的 items 渲染规则；不支持 items 的 kind 返回空串。
func ItemsSemanticsOf(k NodeKind) string { return ItemsSemantics[k] }

// PropsSchema 返回某个控件支持的属性表，按固定顺序排列：
// 先是 label/ref/link_page 三个通用字段，再是 kind 专属字段。
// 未知 kind 只返回通用三项。
func PropsSchema(k NodeKind) []PropSpec {
	out := make([]PropSpec, 0, 5)
	out = append(out, propCatalog[PropLabel], propCatalog[PropRef], propCatalog[PropLinkPage])
	for _, key := range propsByKind[k] {
		if spec, ok := propCatalog[key]; ok {
			out = append(out, spec)
		}
	}
	seen := make(map[string]struct{}, len(out))
	uniq := out[:0]
	for _, spec := range out {
		if _, dup := seen[spec.Key]; dup {
			continue
		}
		seen[spec.Key] = struct{}{}
		uniq = append(uniq, spec)
	}
	return uniq
}

// PropKeys 返回某个控件支持的属性键名，按 PropsSchema 的顺序。
func PropKeys(k NodeKind) []string {
	specs := PropsSchema(k)
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		out = append(out, s.Key)
	}
	return out
}

// KindSupportsProp 报告某个控件是否接受这个属性。
func KindSupportsProp(k NodeKind, key string) bool {
	for _, s := range PropsSchema(k) {
		if s.Key == key {
			return true
		}
	}
	return false
}

// KnownProp 报告该属性键是否属于当前 schema（任何 kind 都算）。
func KnownProp(key string) bool {
	_, ok := propCatalog[key]
	return ok
}

// AllPropKeys 返回全部已知属性键，供严格解码的错误提示使用。
func AllPropKeys() []string {
	out := make([]string, 0, len(propCatalog))
	for _, spec := range propCatalog {
		out = append(out, spec.Key)
	}
	sort.Strings(out)
	return out
}

// 默认页面名与视口：`wf new` 与 GUI 的新建文档共用同一组常量。
const (
	DefaultPageName  = "main_window"
	DefaultViewportW = 1280.0
	DefaultViewportH = 800.0
)

// ── 坐标空间约定 ────────────────────────────────────────────────────────────

// CoordinateSpace 用一句话说明 rect 的参照系，`wf schema` 原样输出。
//
// 契约很关键：rect 永远是**页面绝对坐标**（原点 = 页面左上角），即使节点嵌套在
// 父容器里也一样，不是相对父容器的偏移。free 模式下它就是最终位置；父容器是
// row/column/grid 时，rect.w/rect.h 与 placement 只作为排版输入，最终位置以
// abs_rect / computed_rect 为准。
const CoordinateSpace = "rect 一律是页面绝对坐标（原点 = 页面左上角），即使节点嵌套在父容器内也是页面坐标，不是相对父容器的偏移。" +
	"父容器为 free（或没有 layout）时它就是最终位置；父容器为 row/column/grid 时，rect.w / rect.h 与 placement 只作为排版输入，" +
	"最终位置以 page.tree / node.inspect 返回的 abs_rect（页面绝对矩形）与 computed_rect（与声明不同时的实际落点）为准。" +
	"placement 里的 w_pct / x_pct 等百分比相对父容器矩形的宽/高计算，允许大于 100 以实现出血。"

// NodeIDRule 说明节点 id 的生成规则，`wf schema` 原样输出。
const NodeIDRule = "add_node 的 node.id 可选：省略时（含 node.children 里任意嵌套节点）自动生成文档内唯一的 n_XXXX。" +
	"若需要在同一批后续 op 里引用某个节点，请显式给出语义化 id（例如 n_filter_bar、n_result_table），" +
	"既便于按名指代，也让 diff 与撤销历史更好读。显式给出的 id 仍必须全局唯一。name 必填（同页唯一）。"

// AddNodeExample 是一个"整页一条 op 建完"的示例，`wf schema` 原样输出。
// 用 children 嵌套可以直接建出树，不必分多条 op。
const AddNodeExample = `{"summary":"build the main window","ops":[` +
	`{"type":"add_node","page_id":"p_main","node":{` +
	`"id":"n_shell","name":"shell","kind":"split_pane",` +
	`"rect":{"x":0,"y":0,"w":1280,"h":800},` +
	`"props":{"direction":"horizontal","ratio":0.24},` +
	`"children":[` +
	`{"id":"n_side","name":"sidebar","kind":"container","rect":{"x":0,"y":0,"w":307,"h":800},` +
	`"children":[{"id":"n_tree","name":"nav_tree","kind":"tree","rect":{"x":8,"y":8,"w":291,"h":784},` +
	`"props":{"items":["Home","Settings"]}}]},` +
	`{"id":"n_main","name":"content","kind":"card","rect":{"x":307,"y":0,"w":973,"h":800},` +
	`"props":{"label":"Detail"},` +
	`"children":[{"id":"n_cta","name":"primary_cta","kind":"button","rect":{"x":339,"y":32,"w":120,"h":36},` +
	`"props":{"label":"Save","icon":"check","arrange":"icon_left"}}]}]}}]}`

// LayoutSemantics 说明每种排布模式如何决定子节点位置。
var LayoutSemantics = map[LayoutMode]string{
	LayoutFree:   "子节点保持各自 rect，不做二次排布",
	LayoutRow:    "按声明顺序水平排开：padding、gap、align(跨轴)、justify(主轴) 生效",
	LayoutColumn: "按声明顺序垂直排开：padding、gap、align(跨轴)、justify(主轴) 生效",
	LayoutGrid:   "按容器宽度与首个子项宽度自动分列并换行",
}

// ── 批注与事务元数据 ────────────────────────────────────────────────────────

// AnnotationKindInfo 描述一种批注分类，`wf schema` 原样输出。
type AnnotationKindInfo struct {
	Kind AnnotationKind `json:"kind"`
	Desc string         `json:"desc"`
}

// AnnotationKinds 按 spec §3.4 的顺序列出合法批注分类。
var AnnotationKinds = []AnnotationKindInfo{
	{AnnotationIntent, "意图：这个部件要解决什么问题"},
	{AnnotationBehavior, "交互行为：点击/输入之后会发生什么"},
	{AnnotationConstraint, "约束：布局对齐、业务或数据上的限制"},
	{AnnotationDesignRef, "设计引用：指向 design.md 或外部视觉稿"},
	{AnnotationQuestion, "待确认问题：需要人类回答的疑问"},
}

// NextPageID 生成下一个未被占用的页面 ID，形如 p_0002。
func (d *Document) NextPageID() string {
	max := int64(0)
	if d != nil {
		for _, p := range d.Pages {
			if seq, ok := idSeq(p.ID, PageIDPrefix); ok && seq > max {
				max = seq
			}
		}
	}
	return formatID(PageIDPrefix, max+1)
}

// HostsChildren 报告该控件能否作为容器接收子节点。
//
// 放在 document 里（而不是 GUI），因为智能体也要知道"哪些 kind 能当父容器"。
func HostsChildren(k NodeKind) bool {
	switch k {
	case KindContainer, KindSplitPane, KindTabs, KindModal, KindCard,
		KindToolbar, KindStatusbar:
		return true
	}
	return false
}

// TableRowCells 把表格的一行拆成单元格。
//
// 约定："|" 分隔单元格（"v2.4.1|已发布|张三|查看"）；没有 "|" 时整行只占
// 第一列，保持旧的单列写法兼容。超过 cols 的单元格被丢弃。
func TableRowCells(row string, cols int) []string {
	if cols <= 0 {
		return nil
	}
	parts := strings.Split(row, "|")
	out := make([]string, 0, cols)
	for i := 0; i < len(parts) && i < cols; i++ {
		out = append(out, strings.TrimSpace(parts[i]))
	}
	return out
}

// ── Layout 的完整字段表 ────────────────────────────────────────────────────

// LayoutField 描述 Layout 结构的一个字段，`wf schema` 原样输出。
type LayoutField struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Enum []string `json:"enum,omitempty"`
	Desc string   `json:"desc"`
}

// LayoutFields 返回 Layout 的全部字段（顺序稳定）。
//
// 刻意把类型写具体（float64 / int / bool），因为智能体最容易猜错两件事：
// padding/gap 是**标量像素**（不是 CSS 式的 {top,right,bottom,left} 对象），
// 以及 columns 只对 grid 有意义。
func LayoutFields() []LayoutField {
	return []LayoutField{
		{Name: "mode", Type: "string", Enum: []string{"free", "row", "column", "grid"},
			Desc: "排布模式；free（或省略 layout）用 rect 当最终位置"},
		{Name: "gap", Type: "float64",
			Desc: "row/column/grid 中相邻子项的间距，单位像素；不是对象，不能为负"},
		{Name: "padding", Type: "float64",
			Desc: "容器四边统一的内边距，单位像素的标量（不是 {top,left,...} 对象）；不能为负"},
		{Name: "columns", Type: "int",
			Desc: "仅 grid 使用：固定列数；0 或省略时按容器宽度与首个子项宽度自动推算"},
		{Name: "clip", Type: "bool",
			Desc: "为真时子节点被裁在容器边界内（出血的 overlay 不会再溢出）"},
		{Name: "align", Type: "string", Enum: []string{"", "start", "center", "end", "stretch"},
			Desc: "跨轴对齐；空串等价于 start。stretch 让子项铺满内容区跨轴"},
		{Name: "justify", Type: "string", Enum: []string{"", "start", "center", "end", "space-between", "space-evenly"},
			Desc: "主轴分布；空串等价于 start"},
	}
}

// LayoutExamples 是几个可直接抄的 layout 值。
var LayoutExamples = []string{
	`{"mode":"free"}`,
	`{"mode":"column","gap":12,"padding":16}`,
	`{"mode":"row","gap":8,"align":"center","justify":"space-between"}`,
	`{"mode":"grid","gap":8,"columns":3}`,
}

// AnnotationTargetRule 说明批注 target 的类型，`wf schema` 原样输出。
const AnnotationTargetRule = "target 是对象而不是字符串：" +
	`{"node_id":"n_0042"} 钉在部件上，或 ` +
	`{"page_id":"p_main","x":120,"y":48} 钉在页面坐标上（页面绝对坐标）。` +
	"两者可同时给出，其中 page_id 用于一致性校验。"

// AddAnnotationExample 是一条可直接提交的 add_annotation 事务示例。
const AddAnnotationExample = `{"summary":"ask about the table","ops":[` +
	`{"type":"add_annotation","annotation":{` +
	`"target":{"node_id":"n_result_table"},` +
	`"kind":"question","body":"这张表默认按哪一列排序？"}}]}`

// RectOutputRule 说明两个矩形字段的输出时机，`wf schema` 原样输出。
const RectOutputRule = "abs_rect 始终给出节点最终的页面绝对坐标（布局求解后的结果）；" +
	"computed_rect 只在它与声明的 rect 不同时输出（同一个值，出现与否取决于是否有差异）。" +
	"两者都不同于 rect：rect 是声明值，abs_rect 是最终落点。"

// ── 内置图标名 ──────────────────────────────────────────────────────────────

// BuiltinIcons 是渲染层内置的 28 个线框图标名（供 props.icon 使用，按字母序）。
//
// 这里是**唯一清单**：internal/render 的图标路径表必须与它一一对应（有测试
// 比对两边的集合），体检也用它判断"这个图标名是不是写错了"。
var BuiltinIcons = []string{
	"alert", "arrow-left", "arrow-right", "bell", "calendar", "check", "chevron-down",
	"clock", "close", "copy", "download", "edit", "filter", "folder", "home", "info",
	"link", "menu", "mic", "pause", "play", "plus", "refresh", "search", "settings",
	"trash", "upload", "user",
}

// IsBuiltinIcon 报告图标名是否内置。
func IsBuiltinIcon(name string) bool {
	for _, v := range BuiltinIcons {
		if v == name {
			return true
		}
	}
	return false
}
