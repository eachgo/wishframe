package document

import "sort"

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
	PropLabel       = "label"
	PropText        = "text"
	PropPlaceholder = "placeholder"
	PropItems       = "items"
	PropColumns     = "columns"
	PropDirection   = "direction"
	PropRatio       = "ratio"
	PropActiveTab   = "active_tab"
	PropRef         = "ref"
	PropDisabled    = "disabled"
	PropChecked     = "checked"
	PropShape       = "shape"
	PropIcon        = "icon"
	PropArrange     = "arrange"
	PropActiveIndex = "active_index"
	PropValue       = "value"
	PropMin         = "min"
	PropMax         = "max"
)

// 属性的通用说明（kind 专属的部分在 propsByKind 里）。
var propCatalog = map[string]PropSpec{
	PropLabel:       {Key: PropLabel, Type: PropString, Desc: "显示名 / 文案"},
	PropText:        {Key: PropText, Type: PropString, Desc: "正文（文本类控件）"},
	PropPlaceholder: {Key: PropPlaceholder, Type: PropString, Desc: "输入框的占位提示"},
	PropItems:       {Key: PropItems, Type: PropStringList, Desc: "按钮组 / 列表项 / 面包屑层级 / 分段项"},
	PropColumns:     {Key: PropColumns, Type: PropStringList, Desc: "表格列头"},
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
	PropValue: {Key: PropValue, Type: PropNumber, Desc: "滑杆当前值"},
	PropMin:   {Key: PropMin, Type: PropNumber, Desc: "滑杆下界"},
	PropMax:   {Key: PropMax, Type: PropNumber, Desc: "滑杆上界"},
}

// 每种控件额外支持的属性。label 与 ref 对所有控件都合法（通用名与外部引用），
// 因此不在下面的表里重复。
var propsByKind = map[NodeKind][]string{
	KindContainer:   {},
	KindSplitPane:   {PropRatio, PropDirection},
	KindTabs:        {PropItems, PropActiveTab},
	KindModal:       {},
	KindCard:        {},
	KindButton:      {PropIcon, PropArrange, PropDisabled},
	KindInput:       {PropPlaceholder, PropText, PropDisabled},
	KindTextarea:    {PropPlaceholder, PropText, PropDisabled},
	KindCheckbox:    {PropChecked, PropDisabled},
	KindToggle:      {PropChecked, PropDisabled},
	KindSelect:      {PropPlaceholder, PropItems, PropDisabled},
	KindSegmented:   {PropItems, PropActiveIndex, PropDirection, PropDisabled},
	KindSlider:      {PropValue, PropMin, PropMax, PropDirection, PropDisabled},
	KindText:        {PropText},
	KindToolbar:     {PropItems},
	KindStatusbar:   {PropItems},
	KindBreadcrumb:  {PropItems},
	KindList:        {PropItems},
	KindTable:       {PropColumns, PropItems},
	KindTree:        {PropItems},
	KindPlaceholder: {PropShape},
}

// PropsSchema 返回某个控件支持的属性表，按固定顺序排列：
// 先是 label/ref，再是 kind 专属字段。未知 kind 返回通用两项。
func PropsSchema(k NodeKind) []PropSpec {
	out := make([]PropSpec, 0, 4)
	out = append(out, propCatalog[PropLabel], propCatalog[PropRef])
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
const CoordinateSpace = "rect 一律是父容器坐标系里的绝对像素（页面根则以页面左上角为原点）：" +
	"free 容器里它就是最终位置；row/column/grid 容器里它是尺寸基数与兜底坐标，最终位置由布局求解器算出" +
	"（见 page.tree / node.inspect 返回的 computed_rect）；placement 里的 w_pct/x_pct 等百分比相对父容器矩形的宽/高，" +
	"允许大于 100 以实现出血。"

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
