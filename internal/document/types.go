package document

// SchemaVersion 是当前内核支持的文档 schema 版本。校验时会拒绝任何其他取值，
// 以便存储层在读盘的第一时间发现不兼容文件。
const SchemaVersion = "0.1"

// NodeKind 是语义控件类型，取值覆盖 doc/spec.md §3.3 列出的全部 21 种内置控件。
type NodeKind string

const (
	// 容器与结构
	KindContainer NodeKind = "container"  // 普通区域划分容器
	KindSplitPane NodeKind = "split_pane" // 可拖拽分栏
	KindTabs      NodeKind = "tabs"       // 选项卡容器
	KindModal     NodeKind = "modal"      // 弹窗容器
	KindCard      NodeKind = "card"       // 卡片：带明确边界的容器（HMI/仪表盘常用）

	// 基础交互
	KindButton    NodeKind = "button"
	KindInput     NodeKind = "input"
	KindTextarea  NodeKind = "textarea"
	KindCheckbox  NodeKind = "checkbox"
	KindToggle    NodeKind = "toggle"
	KindSelect    NodeKind = "select"
	KindSegmented NodeKind = "segmented" // 分段控件（档位条/模式切换）
	KindSlider    NodeKind = "slider"    // 滑杆/连续量输入

	// 信息与导航
	KindText       NodeKind = "text"
	KindToolbar    NodeKind = "toolbar"
	KindStatusbar  NodeKind = "statusbar"
	KindBreadcrumb NodeKind = "breadcrumb"

	// 数据展示
	KindList  NodeKind = "list"
	KindTable NodeKind = "table"
	KindTree  NodeKind = "tree"

	// 外部衔接
	KindPlaceholder NodeKind = "placeholder"
)

// AllNodeKinds 按类别顺序列出全部合法控件类型，供校验、控件托盘与文档生成复用。
var AllNodeKinds = []NodeKind{
	KindContainer, KindSplitPane, KindTabs, KindModal, KindCard,
	KindButton, KindInput, KindTextarea, KindCheckbox, KindToggle, KindSelect,
	KindSegmented, KindSlider,
	KindText, KindToolbar, KindStatusbar, KindBreadcrumb,
	KindList, KindTable, KindTree,
	KindPlaceholder,
}

var nodeKinds = func() map[NodeKind]struct{} {
	m := make(map[NodeKind]struct{}, len(AllNodeKinds))
	for _, k := range AllNodeKinds {
		m[k] = struct{}{}
	}
	return m
}()

// Valid 报告控件类型是否属于内置控件集。
func (k NodeKind) Valid() bool {
	_, ok := nodeKinds[k]
	return ok
}

// String 返回控件类型的原始字符串。
func (k NodeKind) String() string { return string(k) }

// LayoutMode 是容器的排布模式。
type LayoutMode string

const (
	LayoutFree   LayoutMode = "free"   // 绝对定位，rect 为主值
	LayoutRow    LayoutMode = "row"    // 水平自动排布
	LayoutColumn LayoutMode = "column" // 垂直自动排布
	LayoutGrid   LayoutMode = "grid"   // 网格自动排布
)

// Valid 报告排布模式是否合法。
func (m LayoutMode) Valid() bool {
	switch m {
	case LayoutFree, LayoutRow, LayoutColumn, LayoutGrid:
		return true
	}
	return false
}

// Rect 是画布几何：左上角坐标与宽高。
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Center 返回矩形的中心点坐标。
func (r Rect) Center() (x, y float64) {
	return r.X + r.W/2, r.Y + r.H/2
}

// Equal 报告两个矩形是否几何相同（逐字段精确比较，不做容差）。
func (r Rect) Equal(o Rect) bool {
	return r.X == o.X && r.Y == o.Y && r.W == o.W && r.H == o.H
}

// Justify 取值：主轴分布。空串等价于 JustifyStart。
const (
	JustifyStart        = "start"
	JustifyCenter       = "center"
	JustifyEnd          = "end"
	JustifySpaceBetween = "space-between"
	JustifySpaceEvenly  = "space-evenly"
)

// ValidJustify 报告主轴分布取值是否合法（空串合法，等于 start）。
func ValidJustify(v string) bool {
	switch v {
	case "", JustifyStart, JustifyCenter, JustifyEnd, JustifySpaceBetween, JustifySpaceEvenly:
		return true
	}
	return false
}

// ValidAlign 报告跨轴对齐取值是否合法（空串合法，等于 start）。
func ValidAlign(v string) bool {
	switch v {
	case "", AlignStart, AlignCenter, AlignEnd, AlignStretch:
		return true
	}
	return false
}

// Layout 描述容器的排布参数。rect 在 free 模式下是来源，在 row/column/grid
// 模式下是计算结果。
//
// v2 增补：Justify 控制主轴分布（start/center/end/space-between/space-evenly），
// Align 支持 stretch，Clip 表示容器按自身矩形裁剪超出部分。
type Layout struct {
	Mode LayoutMode `json:"mode"`
	// Gap 是子节点之间的间距，标量像素。
	Gap float64 `json:"gap,omitempty"`
	// Padding 是容器四边的内边距，标量像素（不是 {top,left,...} 对象）。
	Padding float64 `json:"padding,omitempty"`
	// Align 是跨轴对齐："" / start / center / end / stretch。
	Align string `json:"align,omitempty"`
	// Justify 是主轴分布："" / start / center / end / space-between / space-evenly。
	Justify string `json:"justify,omitempty"`
	// Clip 为真时子节点被裁在容器边界内。
	Clip bool `json:"clip,omitempty"`
	// Columns 是 grid 的列数；0 表示按容器宽度与首个子项宽度自动推算。
	Columns int `json:"columns,omitempty"`
}

// Clone 深拷贝布局参数。
func (l *Layout) Clone() *Layout {
	if l == nil {
		return nil
	}
	cp := *l
	return &cp
}

// Viewport 是页面画布尺寸。
type Viewport struct {
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// NodeProps 是控件的语义属性。全部为可选字段，因此统一带 omitempty；
// 刻意不做成 map，避免智能体与 GUI 在弱类型属性上各自猜测。
type NodeProps struct {
	Label       string   `json:"label,omitempty"`       // 按钮/输入框/占位区的显示名
	Text        string   `json:"text,omitempty"`        // 文本类控件正文
	Placeholder string   `json:"placeholder,omitempty"` // 输入占位提示
	Items       []string `json:"items,omitempty"`       // 工具栏按钮、列表项、面包屑层级
	Columns     []string `json:"columns,omitempty"`     // 表格列头
	Direction   string   `json:"direction,omitempty"`   // 分栏方向：horizontal / vertical
	Ratio       float64  `json:"ratio,omitempty"`       // 分栏比例：左/上侧占比
	ActiveTab   string   `json:"active_tab,omitempty"`  // 当前激活的标签页
	Ref         string   `json:"ref,omitempty"`         // 外部设计稿或 design.md 条目引用
	Disabled    bool     `json:"disabled,omitempty"`
	Checked     bool     `json:"checked,omitempty"`

	// placeholder 的形状："" / rect / circle / capsule / irregular。
	// irregular 表示异形（图表、仪表盘、自由插画），线框里画波浪轮廓。
	Shape string `json:"shape,omitempty"`
	// button 的图标与图文排布：
	// Arrange 取 "" / text_only / icon_only / icon_left / icon_top；
	// Icon 是图标名（线框里画成占位方块或简单字形）。
	Icon    string `json:"icon,omitempty"`
	Arrange string `json:"arrange,omitempty"`

	// segmented：当前选中项下标（0 起）。用指针是为了让"显式写 0"能区分于
	// "没写"——int + omitempty 会把选中第一项的 0 吞掉。
	ActiveIndex *int `json:"active_index,omitempty"`
	// slider：当前值、下界、上界（Max <= Min 时按 Min+100 处理）。
	Value float64 `json:"value,omitempty"`
	Min   float64 `json:"min,omitempty"`
	Max   float64 `json:"max,omitempty"`

	// 文本视觉层级（text / card / button / modal / placeholder 适用）。
	// 省略时保持既有行为：13px 常规字重。取值见 AllFontSizes / AllFontWeights。
	FontSize   string `json:"font_size,omitempty"`
	FontWeight string `json:"font_weight,omitempty"`

	// table：列宽权重。按权重比例分配表宽；省略或长度与 columns 不匹配时退回等宽。
	ColumnWidths []float64 `json:"column_widths,omitempty"`
	// table：每列的对齐方式 left / center / right（空串等于 left）。
	// 比 columns 短或缺项时，缺的列按 left 画。
	ColumnAlign []string `json:"column_align,omitempty"`
	// table：高亮的行下标（0 起）。nil 或 -1 表示没有选中行——用指针是为了让
	// "选中第 0 行"和"没有选中"能区分开（int 的 0 与省略在 JSON 里分不清）。
	SelectedRow *int `json:"selected_row,omitempty"`

	// linkPageSet 记录解码时 link_page 是否**出现过**（哪怕是空串）。
	//
	// merge:true 的语义是"只覆盖给了值的字段"，而 LinkPage 用 omitempty，
	// "" 与"没写"在结构体里长得一样。要让 `{"link_page":""}` 真的清除跳转，
	// 就必须在解码时把"出现过"这件事记下来。
	linkPageSet bool

	// LinkPage 是这个部件点击后要跳转到的页面 ID（如 "p_checkout"）。
	//
	// 只记录"跳到哪一页"，不表达转场动画、条件分支或参数——那是原型的
	// 说明文字（behavior 批注）该写的事。空串表示没有跳转；显式写 "" 在
	// merge 里等于清除。
	LinkPage string `json:"link_page,omitempty"`
}

// Clone 深拷贝属性（切片与指针独立）。
func (p *NodeProps) Clone() *NodeProps {
	if p == nil {
		return nil
	}
	cp := *p
	if p.Items != nil {
		cp.Items = append([]string(nil), p.Items...)
	}
	if p.Columns != nil {
		cp.Columns = append([]string(nil), p.Columns...)
	}
	if p.ColumnWidths != nil {
		cp.ColumnWidths = append([]float64(nil), p.ColumnWidths...)
	}
	if p.ColumnAlign != nil {
		cp.ColumnAlign = append([]string(nil), p.ColumnAlign...)
	}
	if p.SelectedRow != nil {
		row := *p.SelectedRow
		cp.SelectedRow = &row
	}
	if p.ActiveIndex != nil {
		idx := *p.ActiveIndex
		cp.ActiveIndex = &idx
	}
	return &cp
}

// placeholder 的形状取值。空串等价于 rect。
const (
	ShapeRect      = "rect"
	ShapeCircle    = "circle"
	ShapeCapsule   = "capsule"
	ShapeIrregular = "irregular"
)

// AllShapes 按线框风格列出占位符形状。
var AllShapes = []string{ShapeRect, ShapeCircle, ShapeCapsule, ShapeIrregular}

// ValidShape 报告占位符形状是否合法（空串合法，等于 rect）。
func ValidShape(v string) bool {
	switch v {
	case "", ShapeRect, ShapeCircle, ShapeCapsule, ShapeIrregular:
		return true
	}
	return false
}

// button 的图文排布取值。空串等价于 text_only。
const (
	ArrangeTextOnly = "text_only"
	ArrangeIconOnly = "icon_only"
	ArrangeIconLeft = "icon_left"
	ArrangeIconTop  = "icon_top"
)

// AllArranges 按排布方式列出按钮的图文组合。
var AllArranges = []string{ArrangeTextOnly, ArrangeIconOnly, ArrangeIconLeft, ArrangeIconTop}

// ValidArrange 报告按钮图文排布是否合法（空串合法，等于 text_only）。
func ValidArrange(v string) bool {
	switch v {
	case "", ArrangeTextOnly, ArrangeIconOnly, ArrangeIconLeft, ArrangeIconTop:
		return true
	}
	return false
}

// ValidDirection 报告方向取值是否合法（空串合法）。
func ValidDirection(v string) bool {
	switch v {
	case "", "horizontal", "vertical":
		return true
	}
	return false
}

// Placement 的位置模式：流式（参与父容器 row/column/grid 排布）或叠层
// （脱离流式排布，按父容器矩形做百分比/锚点定位）。
const (
	PlacementFlow    = "flow"
	PlacementOverlay = "overlay"
)

// 尺寸模式：fixed（用 rect 的宽高）/ fill（按权重瓜分剩余空间）/ percent（父容器百分比）。
const (
	SizeFixed   = "fixed"
	SizeFill    = "fill"
	SizePercent = "percent"
)

// 9 点锚点。
const (
	AnchorTopLeft      = "top-left"
	AnchorTopCenter    = "top-center"
	AnchorTopRight     = "top-right"
	AnchorCenterLeft   = "center-left"
	AnchorCenter       = "center"
	AnchorCenterRight  = "center-right"
	AnchorBottomLeft   = "bottom-left"
	AnchorBottomCenter = "bottom-center"
	AnchorBottomRight  = "bottom-right"
)

// AllAnchors 按阅读顺序列出 9 个锚点，供校验、GUI 下拉与文档生成复用。
var AllAnchors = []string{
	AnchorTopLeft, AnchorTopCenter, AnchorTopRight,
	AnchorCenterLeft, AnchorCenter, AnchorCenterRight,
	AnchorBottomLeft, AnchorBottomCenter, AnchorBottomRight,
}

// ValidAnchor 报告锚点取值是否合法（空串合法，表示不使用锚点）。
func ValidAnchor(v string) bool {
	if v == "" {
		return true
	}
	for _, a := range AllAnchors {
		if a == v {
			return true
		}
	}
	return false
}

// ValidPlacementPosition 报告位置模式是否合法（空串等于 flow）。
func ValidPlacementPosition(v string) bool {
	switch v {
	case "", PlacementFlow, PlacementOverlay:
		return true
	}
	return false
}

// ValidSizeMode 报告尺寸模式是否合法（空串等于 fixed）。
func ValidSizeMode(v string) bool {
	switch v {
	case "", SizeFixed, SizeFill, SizePercent:
		return true
	}
	return false
}

// PlacementSpec 描述节点相对父容器矩形的定位与尺寸。
//
// 它只在"有父容器"时有意义：页面根节点忽略自己的 Placement。
// 单轴优先级：XPct/YPct > Anchor > 保留原 rect 坐标；三者都叠加 OffsetX/OffsetY。
type PlacementSpec struct {
	// Position 取 "" / flow / overlay。overlay 表示脱离流式排布。
	Position string `json:"position,omitempty"`

	// WMode / HMode 取 "" / fixed / fill / percent。
	WMode string `json:"w_mode,omitempty"`
	HMode string `json:"h_mode,omitempty"`
	// WPct / HPct 是相对父容器宽高的百分比；允许 > 100 以实现贴边出血。
	WPct *float64 `json:"w_pct,omitempty"`
	HPct *float64 `json:"h_pct,omitempty"`
	// Weight 是 fill 的权重；<= 0 时按 1 处理。
	Weight float64 `json:"weight,omitempty"`

	// MinW/MinH/MaxW/MaxH 夹紧计算结果，0 表示不限。
	MinW float64 `json:"min_w,omitempty"`
	MinH float64 `json:"min_h,omitempty"`
	MaxW float64 `json:"max_w,omitempty"`
	MaxH float64 `json:"max_h,omitempty"`

	// Anchor 是 9 点锚点；XPct/YPct 是相对父容器宽高的百分比定位。
	Anchor string   `json:"anchor,omitempty"`
	XPct   *float64 `json:"x_pct,omitempty"`
	YPct   *float64 `json:"y_pct,omitempty"`
	// OffsetX / OffsetY 是在上述定位基础上叠加的像素偏移，允许负数。
	OffsetX float64 `json:"offset_x,omitempty"`
	OffsetY float64 `json:"offset_y,omitempty"`
}

// IsOverlay 报告该节点是否脱离流式排布（按父容器矩形定位）。
func (p *PlacementSpec) IsOverlay() bool {
	return p != nil && p.Position == PlacementOverlay
}

// Clone 深拷贝定位参数，含全部 *float64 指针。
func (p *PlacementSpec) Clone() *PlacementSpec {
	if p == nil {
		return nil
	}
	cp := *p
	cp.WPct = cloneFloatPtr(p.WPct)
	cp.HPct = cloneFloatPtr(p.HPct)
	cp.XPct = cloneFloatPtr(p.XPct)
	cp.YPct = cloneFloatPtr(p.YPct)
	return &cp
}

// EffectiveWeight 返回参与 fill 分配的权重：<= 0 时按 1 处理。
func (p *PlacementSpec) EffectiveWeight() float64 {
	if p == nil || p.Weight <= 0 {
		return 1
	}
	return p.Weight
}

func cloneFloatPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}

// NodeState 是动态面板的一个命名状态（如 default / empty / loading / error）。
// 状态本身只描述“与默认相比的差异”，避免为每个分支复制整棵子树。
type NodeState struct {
	Name string `json:"name"`
	Text string `json:"text,omitempty"` // 该状态覆盖的文案
	// Visible 是**可见白名单**：只显示列出的直接子节点（ID），未列出的隐藏。
	Visible []string `json:"visible,omitempty"`
	// Hidden 是**排除名单**：隐藏列出的直接子节点（ID），其余照常显示。
	// 与 Visible 互斥——同时非空时命令层直接拒绝，免得"到底谁说了算"要靠猜。
	// Visible 与 Hidden 都为空 = 全部按默认显示。
	Hidden []string `json:"hidden,omitempty"`

	// 解码时记录"这个字段是否显式出现过"（P2-2）。set_state 只传 name 时
	// 表示"只激活/引用已有状态定义"，不能把已有的 visible/hidden/text 清空；
	// 显式写 `"visible":[]` 才是"清空白名单"。
	textSet    bool
	visibleSet bool
	hiddenSet  bool
}

// Clone 深拷贝状态。
func (s NodeState) Clone() NodeState {
	cp := s
	if s.Visible != nil {
		cp.Visible = append([]string(nil), s.Visible...)
	}
	if s.Hidden != nil {
		cp.Hidden = append([]string(nil), s.Hidden...)
	}
	return cp
}

// Node 是语义部件树的一个节点。children 用指针切片，便于移动与重挂载；
// 逻辑上仍是一棵严格的树（无环、ID 全局唯一）。
type Node struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Kind        NodeKind       `json:"kind"`
	Rect        Rect           `json:"rect"`
	Layout      *Layout        `json:"layout,omitempty"`
	Placement   *PlacementSpec `json:"placement,omitempty"`
	Props       *NodeProps     `json:"props,omitempty"`
	States      []NodeState    `json:"states,omitempty"`
	ActiveState string         `json:"active_state,omitempty"`
	Children    []*Node        `json:"children,omitempty"`
}

// Clone 深拷贝节点及其整棵子树。
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	cp := *n
	cp.Layout = n.Layout.Clone()
	cp.Placement = n.Placement.Clone()
	cp.Props = n.Props.Clone()
	cp.States = cloneStates(n.States)
	if n.Children != nil {
		cp.Children = make([]*Node, len(n.Children))
		for i, c := range n.Children {
			cp.Children[i] = c.Clone()
		}
	}
	return &cp
}

// Page 是独立画布页面或弹窗视口。
type Page struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Viewport    Viewport    `json:"viewport"`
	States      []NodeState `json:"states,omitempty"`
	ActiveState string      `json:"active_state,omitempty"`
	Root        *Node       `json:"root"`
}

// Clone 深拷贝页面（含整棵节点树）。
func (p *Page) Clone() *Page {
	if p == nil {
		return nil
	}
	cp := *p
	cp.States = cloneStates(p.States)
	cp.Root = p.Root.Clone()
	return &cp
}

// WalkNodes 深度优先（先序）遍历 root 及其所有后代。
// fn 返回 false 时跳过该节点的子树，但继续遍历其兄弟节点。
func WalkNodes(root *Node, fn func(n *Node) bool) {
	if root == nil || fn == nil {
		return
	}
	if !fn(root) {
		return
	}
	for _, c := range root.Children {
		WalkNodes(c, fn)
	}
}

// FindNode 在当前页面内按不可变 ID 查找节点。
func (p *Page) FindNode(id string) (*Node, bool) {
	var found *Node
	WalkNodes(p.Root, func(n *Node) bool {
		if n.ID == id {
			found = n
			return false
		}
		return found == nil
	})
	return found, found != nil
}

// FindNodeByName 在当前页面内按语义名查找节点。
func (p *Page) FindNodeByName(name string) (*Node, bool) {
	var found *Node
	WalkNodes(p.Root, func(n *Node) bool {
		if n.Name == name {
			found = n
			return false
		}
		return found == nil
	})
	return found, found != nil
}

// FindParent 返回 nodeID 的父节点。根节点的父节点为 nil。
func (p *Page) FindParent(nodeID string) (*Node, bool) {
	var parent *Node
	var walk func(n *Node) bool
	walk = func(n *Node) bool {
		for _, c := range n.Children {
			if c.ID == nodeID {
				parent = n
				return true
			}
			if walk(c) {
				return true
			}
		}
		return false
	}
	if p.Root == nil {
		return nil, false
	}
	if p.Root.ID == nodeID {
		return nil, false
	}
	if walk(p.Root) {
		return parent, true
	}
	return nil, false
}

// Meta 是文档级元信息。
type Meta struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	DesignRefs  []string `json:"design_refs,omitempty"` // 外部设计规范文档路径，如 docs/design.md
}

// Clone 深拷贝元信息。
func (m Meta) Clone() Meta {
	cp := m
	if m.DesignRefs != nil {
		cp.DesignRefs = append([]string(nil), m.DesignRefs...)
	}
	return cp
}

// Document 是顶层容器：元信息、schema 版本、单调递增修订号、页面与批注。
type Document struct {
	SchemaVersion string       `json:"schema_version"`
	Revision      int64        `json:"revision"`
	Meta          Meta         `json:"meta"`
	Pages         []Page       `json:"pages"`
	Annotations   []Annotation `json:"annotations"`
}

// AnnotationAuthor 区分批注与事务的发起方。
type AnnotationAuthor string

const (
	AuthorHuman AnnotationAuthor = "human"
	AuthorAgent AnnotationAuthor = "agent"
)

// Valid 报告作者取值是否合法。
func (a AnnotationAuthor) Valid() bool {
	return a == AuthorHuman || a == AuthorAgent
}

// AnnotationKind 是批注的语义分类。
type AnnotationKind string

const (
	AnnotationIntent     AnnotationKind = "intent"     // 意图
	AnnotationBehavior   AnnotationKind = "behavior"   // 交互行为
	AnnotationConstraint AnnotationKind = "constraint" // 布局或业务约束
	AnnotationDesignRef  AnnotationKind = "design_ref" // 外部视觉/设计规范引用
	AnnotationQuestion   AnnotationKind = "question"   // 待确认问题
)

// Valid 报告批注分类是否合法。
func (k AnnotationKind) Valid() bool {
	switch k {
	case AnnotationIntent, AnnotationBehavior, AnnotationConstraint, AnnotationDesignRef, AnnotationQuestion:
		return true
	}
	return false
}

// AnnotationStatus 是批注的流转状态。
type AnnotationStatus string

const (
	StatusOpen     AnnotationStatus = "open"
	StatusResolved AnnotationStatus = "resolved"
)

// Valid 报告批注状态是否合法。
func (s AnnotationStatus) Valid() bool {
	return s == StatusOpen || s == StatusResolved
}

// AnnotationTarget 指向被批注的对象：具体部件，或页面上的一个坐标点。
// 部件批注用 NodeID（可附带 PageID 做一致性校验）；坐标批注必须给出 X/Y。
type AnnotationTarget struct {
	NodeID string   `json:"node_id,omitempty"`
	PageID string   `json:"page_id,omitempty"`
	X      *float64 `json:"x,omitempty"`
	Y      *float64 `json:"y,omitempty"`
}

// Clone 深拷贝批注目标。
func (t AnnotationTarget) Clone() AnnotationTarget {
	cp := t
	if t.X != nil {
		x := *t.X
		cp.X = &x
	}
	if t.Y != nil {
		y := *t.Y
		cp.Y = &y
	}
	return cp
}

// Annotation 是钉在部件或画布坐标上的结构化说明。
type Annotation struct {
	ID     string           `json:"id"`
	Target AnnotationTarget `json:"target"`
	Author AnnotationAuthor `json:"author"`
	Kind   AnnotationKind   `json:"kind"`
	Body   string           `json:"body"`
	Status AnnotationStatus `json:"status"`
}

// Clone 深拷贝批注。
func (a Annotation) Clone() Annotation {
	cp := a
	cp.Target = a.Target.Clone()
	return cp
}

func cloneStates(in []NodeState) []NodeState {
	if in == nil {
		return nil
	}
	out := make([]NodeState, len(in))
	for i, s := range in {
		out[i] = s.Clone()
	}
	return out
}
