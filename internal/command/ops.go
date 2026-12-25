package command

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// OpType 是写入原语的类型，取值覆盖 doc/spec.md §6.3 的全部 17 类。
type OpType string

const (
	OpAddNode           OpType = "add_node"           // 在指定父容器下创建语义部件
	OpMoveResize        OpType = "move_resize"        // 调整部件几何位置或尺寸
	OpRename            OpType = "rename"             // 修改部件语义名
	OpUpdateProps       OpType = "update_props"       // 更新文案/列表/表格列头/布局参数
	OpReparent          OpType = "reparent"           // 调整层级归属与顺序
	OpDeleteNode        OpType = "delete_node"        // 删除部件及其子树
	OpSetState          OpType = "set_state"          // 创建、切换或修改动态面板状态
	OpAddAnnotation     OpType = "add_annotation"     // 由智能体写入疑问/实现说明
	OpUpdateAnnotation  OpType = "update_annotation"  // 修改批注正文/分类（不改状态）
	OpDeleteAnnotation  OpType = "delete_annotation"  // 删除批注
	OpResolveAnnotation OpType = "resolve_annotation" // 标记批注已落实

	// 文档与页面生命周期（M4.2）：让智能体能在一次事务里改文档、加页、改视口。
	OpUpdateDocument OpType = "update_document" // 修改 meta.title / description / design_refs
	OpAddPage        OpType = "add_page"        // 新增页面（可建根容器）
	OpRenamePage     OpType = "rename_page"     // 页面改名
	OpDeletePage     OpType = "delete_page"     // 删除页面（至少保留 1 页）
	OpSetViewport    OpType = "set_viewport"    // 修改页面视口尺寸
	OpUpdateLayout   OpType = "update_layout"   // 修改页面根或任意容器的 layout
)

// AllOpTypes 按 spec §6.3 的顺序列出全部原语。
var AllOpTypes = []OpType{
	OpAddNode, OpMoveResize, OpRename, OpUpdateProps, OpReparent,
	OpDeleteNode, OpSetState, OpAddAnnotation, OpUpdateAnnotation, OpDeleteAnnotation,
	OpResolveAnnotation,
	OpUpdateDocument, OpAddPage, OpRenamePage, OpDeletePage, OpSetViewport, OpUpdateLayout,
}

// Valid 报告原语类型是否受支持。
func (t OpType) Valid() bool {
	for _, known := range AllOpTypes {
		if t == known {
			return true
		}
	}
	return false
}

// Op 是一条写入原语（共 17 种，见 AllOpTypes）。字段按原语分组，未使用的
// 字段留空，因此一个 JSON 对象就能表达全部原语，同时每个原语仍然逐字段做强
// 类型校验。
type Op struct {
	Type OpType `json:"type"`

	// 目标定位：PageID 为空时在全文档范围内按 NodeID 查找。
	PageID   string `json:"page_id,omitempty"`
	NodeID   string `json:"node_id,omitempty"`
	ParentID string `json:"parent_id,omitempty"`

	// add_node / reparent：插入位置；nil 或 -1 表示追加到末尾。
	Node  *document.Node `json:"node,omitempty"`
	Index *int           `json:"index,omitempty"`

	// move_resize
	Rect *document.Rect `json:"rect,omitempty"`

	// rename
	Name string `json:"name,omitempty"`

	// update_props
	Props  *document.NodeProps `json:"props,omitempty"`
	Layout *document.Layout    `json:"layout,omitempty"`
	// Merge 为真时，props 只覆盖"写了值的字段"，其余字段保留原值。
	// 默认 false = 整份替换（v0.4 的行为，向下兼容）。
	Merge bool `json:"merge,omitempty"`

	// add_node / update_props：定位参数。update_props 里 ClearPlacement 为真时
	// 先清掉现有 Placement，再看 Placement 是否给出新的；两者同时给出时以
	// Placement 为准（"清空后再设置"是同一个意图的两种写法）。
	Placement      *document.PlacementSpec `json:"placement,omitempty"`
	ClearPlacement bool                    `json:"clear_placement,omitempty"`

	// set_state：NodeID 与 PageID 二选一作为宿主。
	State    *document.NodeState `json:"state,omitempty"`
	Activate bool                `json:"activate,omitempty"`
	Remove   bool                `json:"remove,omitempty"`

	// update_document：整份 meta 替换（title 必填）。
	Meta *document.Meta `json:"meta,omitempty"`

	// add_page：新页面的规格；rename_page 用 PageID + Name。
	Page *PageSpec `json:"page,omitempty"`

	// set_viewport
	Viewport *document.Viewport `json:"viewport,omitempty"`

	// add_annotation / update_annotation / resolve_annotation / delete_annotation
	Annotation   *document.Annotation      `json:"annotation,omitempty"`
	AnnotationID string                    `json:"annotation_id,omitempty"`
	Status       document.AnnotationStatus `json:"status,omitempty"`
	// update_annotation：只改给出的部分。Kind/Body 用指针区分"没写"与"改成空"，
	// 空 Body 会被拒绝（批注没有内容就没有意义）。
	Kind *document.AnnotationKind `json:"kind,omitempty"`
	Body *string                  `json:"body,omitempty"`
}

// PageSpec 是 add_page 的参数：新建一张空白页面。
type PageSpec struct {
	// ID 留空时按 p_0001 递增生成。
	ID string `json:"id,omitempty"`
	// Name 是页面语义名（必填、同文档内唯一）。
	Name string `json:"name"`
	// Viewport 留空时用 1280x800。
	Viewport *document.Viewport `json:"viewport,omitempty"`
	// RootKind 留空时用 container。
	RootKind document.NodeKind `json:"root_kind,omitempty"`
	// RootLayout 是根容器的排布；留空时 free。
	RootLayout *document.Layout `json:"root_layout,omitempty"`
}

// Transaction 是一次原子提交：要么全部 Ops 生效，要么完全回滚。
type Transaction struct {
	Author  document.AnnotationAuthor `json:"author"`
	Summary string                    `json:"summary"`
	Ops     []Op                      `json:"ops"`
}

// Event 是事务成功后广播给订阅者的变更事件。
type Event struct {
	Revision       int64                     `json:"revision"`
	Author         document.AnnotationAuthor `json:"author,omitempty"`
	Summary        string                    `json:"summary"`
	ChangedNodeIDs []string                  `json:"changed_node_ids,omitempty"`
	Diff           document.DocumentDiff     `json:"diff"`
}

func applyOp(doc *document.Document, op Op) error {
	switch op.Type {
	case OpAddNode:
		return applyAddNode(doc, op)
	case OpMoveResize:
		return applyMoveResize(doc, op)
	case OpRename:
		return applyRename(doc, op)
	case OpUpdateProps:
		return applyUpdateProps(doc, op)
	case OpReparent:
		return applyReparent(doc, op)
	case OpDeleteNode:
		return applyDeleteNode(doc, op)
	case OpSetState:
		return applySetState(doc, op)
	case OpAddAnnotation:
		return applyAddAnnotation(doc, op)
	case OpUpdateAnnotation:
		return applyUpdateAnnotation(doc, op)
	case OpDeleteAnnotation:
		return applyDeleteAnnotation(doc, op)
	case OpResolveAnnotation:
		return applyResolveAnnotation(doc, op)
	case OpUpdateDocument:
		return applyUpdateDocument(doc, op)
	case OpAddPage:
		return applyAddPage(doc, op)
	case OpRenamePage:
		return applyRenamePage(doc, op)
	case OpDeletePage:
		return applyDeletePage(doc, op)
	case OpSetViewport:
		return applySetViewport(doc, op)
	case OpUpdateLayout:
		return applyUpdateLayout(doc, op)
	case "":
		return errors.New("op type is required")
	default:
		return fmt.Errorf("unknown op type %q", op.Type)
	}
}

func applyAddNode(doc *document.Document, op Op) error {
	if op.Node == nil {
		return errors.New("add_node requires node")
	}
	if op.PageID == "" {
		return errors.New("add_node requires page_id")
	}
	page, ok := doc.FindPage(op.PageID)
	if !ok {
		return fmt.Errorf("unknown page %q", op.PageID)
	}
	node := op.Node.Clone()
	// 整棵子树都要校验：children 里的非法 kind 或"该 kind 不支持的 props"
	// 以前会被放过，等到 Validate/渲染时才暴露（或干脆静默失效）。
	if err := validateNodeTree(node, "node"); err != nil {
		return err
	}
	// 允许把定位参数单独挂上来（与写在 node 里等价，便于智能体分开表达）。
	if op.Placement != nil {
		node.Placement = op.Placement.Clone()
	}
	// 省略 id 的节点（包括 children 里任意嵌套节点）自动分配唯一 ID；
	// 显式给出的 id 保持原值，交给 Document.Validate 做唯一性校验。
	assignNodeIDs(doc, page, node)
	parent := page.Root
	if op.ParentID != "" {
		found, ok := page.FindNode(op.ParentID)
		if !ok {
			return fmt.Errorf("unknown parent node %q in page %q", op.ParentID, page.ID)
		}
		parent = found
	}
	if node.ID == parent.ID {
		return fmt.Errorf("node %q cannot be its own parent", node.ID)
	}
	return insertChild(parent, node, op.Index)
}

func applyMoveResize(doc *document.Document, op Op) error {
	if op.Rect == nil {
		return errors.New("move_resize requires rect")
	}
	if op.Rect.W < 0 || op.Rect.H < 0 {
		return fmt.Errorf("move_resize rejects negative size %gx%g", op.Rect.W, op.Rect.H)
	}
	_, node, err := resolveNode(doc, op.PageID, op.NodeID)
	if err != nil {
		return err
	}
	node.Rect = *op.Rect
	return nil
}

func applyRename(doc *document.Document, op Op) error {
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return errors.New("rename requires name")
	}
	page, node, err := resolveNode(doc, op.PageID, op.NodeID)
	if err != nil {
		return err
	}
	if existing, ok := page.FindNodeByName(name); ok && existing.ID != node.ID {
		return fmt.Errorf("duplicate node name %q in page %q", name, page.ID)
	}
	node.Name = name
	return nil
}

func applyUpdateProps(doc *document.Document, op Op) error {
	if op.Props == nil && op.Layout == nil && op.Placement == nil && !op.ClearPlacement {
		return errors.New("update_props requires props, layout or placement")
	}
	_, node, err := resolveNode(doc, op.PageID, op.NodeID)
	if err != nil {
		return err
	}
	if op.Layout != nil {
		if !op.Layout.Mode.Valid() {
			return fmt.Errorf("invalid layout mode %q", op.Layout.Mode)
		}
		node.Layout = op.Layout.Clone()
	}
	if op.Props != nil {
		if err := validateOpProps(node.Kind, op.Props); err != nil {
			return err
		}
		if op.Merge {
			node.Props = MergeProps(node.Props, op.Props)
		} else {
			node.Props = op.Props.Clone()
		}
	}
	if op.ClearPlacement {
		node.Placement = nil
	}
	if op.Placement != nil {
		node.Placement = op.Placement.Clone()
	}
	return nil
}

func applyReparent(doc *document.Document, op Op) error {
	if op.ParentID == "" {
		return errors.New("reparent requires parent_id")
	}
	page, node, err := resolveNode(doc, op.PageID, op.NodeID)
	if err != nil {
		return err
	}
	parentPage, parent, err := resolveNode(doc, op.PageID, op.ParentID)
	if err != nil {
		return err
	}
	if parentPage.ID != page.ID {
		return fmt.Errorf("reparent cannot cross pages (%q → %q)", page.ID, parentPage.ID)
	}
	if parent.ID == node.ID {
		return fmt.Errorf("node %q cannot be reparented onto itself", node.ID)
	}
	if isDescendant(node, parent.ID) {
		return fmt.Errorf("reparent would create a cycle: %q is inside %q", parent.ID, node.ID)
	}
	oldParent, ok := page.FindParent(node.ID)
	if !ok {
		return fmt.Errorf("node %q is a page root and cannot be reparented", node.ID)
	}
	removeChild(oldParent, node.ID)
	return insertChild(parent, node, op.Index)
}

func applyDeleteNode(doc *document.Document, op Op) error {
	page, node, err := resolveNode(doc, op.PageID, op.NodeID)
	if err != nil {
		return err
	}
	parent, ok := page.FindParent(node.ID)
	if !ok {
		return fmt.Errorf("node %q is a page root and cannot be deleted", node.ID)
	}
	gone := make(map[string]struct{})
	document.WalkNodes(node, func(n *document.Node) bool {
		gone[n.ID] = struct{}{}
		return true
	})
	removeChild(parent, node.ID)

	// 删除子树时一并清理指向这些部件的批注，避免留下悬空目标。
	kept := doc.Annotations[:0]
	for _, a := range doc.Annotations {
		if _, dead := gone[a.Target.NodeID]; dead && a.Target.NodeID != "" {
			continue
		}
		kept = append(kept, a)
	}
	doc.Annotations = kept
	return nil
}

func applySetState(doc *document.Document, op Op) error {
	if op.State == nil {
		return errors.New("set_state requires state")
	}
	name := strings.TrimSpace(op.State.Name)
	// 空名字 + Activate 表示"回到无状态"：这是切回"默认"的唯一写法，
	// 不会新增或改写任何状态定义。
	if name == "" && !op.Remove && !op.Activate {
		return errors.New("set_state requires state.name")
	}
	state := op.State.Clone()
	state.Name = name

	var states *[]document.NodeState
	var active *string
	// host 是被挂状态的容器（页面级状态挂在页面根容器上）：校验 visible/hidden
	// 时用它取"直接子节点"集合。
	var host *document.Node
	switch {
	case op.NodeID != "":
		_, node, err := resolveNode(doc, op.PageID, op.NodeID)
		if err != nil {
			return err
		}
		states, active, host = &node.States, &node.ActiveState, node
	case op.PageID != "":
		page, ok := doc.FindPage(op.PageID)
		if !ok {
			return fmt.Errorf("unknown page %q", op.PageID)
		}
		states, active, host = &page.States, &page.ActiveState, page.Root
	default:
		return errors.New("set_state requires node_id or page_id")
	}

	// 两种过滤互斥：同时给出时"到底谁说了算"没有合理答案，直接拒绝。
	if len(state.Visible) > 0 && len(state.Hidden) > 0 {
		return errors.New("set_state: state.visible and state.hidden cannot both be set " +
			"(visible is a whitelist, hidden is a blacklist; pick one)")
	}
	// 名单里的每一项必须是宿主的**直接子节点 ID**：这是渲染层唯一会读的东西，
	// 写错了（或写成名字）不会报错但会静默失效，所以在这里拦住。
	if err := checkStateIDs(host, "visible", state.Visible); err != nil {
		return err
	}
	if err := checkStateIDs(host, "hidden", state.Hidden); err != nil {
		return err
	}

	if name == "" {
		// 清空激活态。
		*active = ""
		return nil
	}

	idx := -1
	for i, s := range *states {
		if s.Name == name {
			idx = i
			break
		}
	}
	if op.Remove {
		if idx < 0 {
			return fmt.Errorf("state %q not found", name)
		}
		*states = append((*states)[:idx], (*states)[idx+1:]...)
		if *active == name {
			*active = ""
		}
		return nil
	}
	if idx >= 0 {
		// P2-2：对已有状态做"按字段合并"——没写的字段保留原值（只传 name
		// 就是"只激活/引用"，不会把白名单清空）；显式给了（含空列表/空串）
		// 才覆盖。
		existing := (*states)[idx]
		merged := state.Clone()
		if !state.SpecifiesText() {
			merged.Text = existing.Text
		}
		if !state.SpecifiesVisible() {
			merged.Visible = append([]string(nil), existing.Visible...)
		}
		if !state.SpecifiesHidden() {
			merged.Hidden = append([]string(nil), existing.Hidden...)
		}
		if len(merged.Visible) > 0 && len(merged.Hidden) > 0 {
			return errors.New("set_state: state.visible and state.hidden cannot both be set " +
				"(visible is a whitelist, hidden is a blacklist; pick one)")
		}
		if err := checkStateIDs(host, "visible", merged.Visible); err != nil {
			return err
		}
		if err := checkStateIDs(host, "hidden", merged.Hidden); err != nil {
			return err
		}
		(*states)[idx] = merged
	} else {
		*states = append(*states, state)
	}
	if op.Activate {
		*active = name
	}
	return nil
}

// validateNodeTree 递归校验一棵待插入的子树：kind 合法、props 属于该 kind。
//
// path 用于错误定位（"node.children[1]"），这样深层嵌套里写错时调用方不用猜。
func validateNodeTree(n *document.Node, path string) error {
	if n == nil {
		return nil
	}
	if !n.Kind.Valid() {
		return fmt.Errorf("%s: invalid kind %q", path, n.Kind)
	}
	if err := validateOpProps(n.Kind, n.Props); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for i, c := range n.Children {
		if err := validateNodeTree(c, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

// checkStateIDs 校验 state.visible / state.hidden 里的每一项都是 host 的直接子节点 ID。
//
// 写错时给出可执行的提示：如果那个字符串正好是某个直接子节点的**名字**，
// 就把正确的 ID 直接写进错误里（did you mean id "n_0007"）——名字与 ID 长得像、
// 写错了却完全静默，是这类字段最常见的坑。
func checkStateIDs(host *document.Node, field string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if host == nil {
		return fmt.Errorf("set_state: %s refers to children of a container with no root", field)
	}
	byID := make(map[string]struct{}, len(host.Children))
	byName := make(map[string]string, len(host.Children))
	for _, c := range host.Children {
		byID[c.ID] = struct{}{}
		byName[c.Name] = c.ID
	}
	for _, want := range ids {
		want = strings.TrimSpace(want)
		if want == "" {
			return fmt.Errorf("set_state: %s contains an empty id", field)
		}
		if _, ok := byID[want]; ok {
			continue
		}
		if id, ok := byName[want]; ok {
			return fmt.Errorf("set_state: state.%s lists %q, which is a name, not an id: "+
				"did you mean id %q?", field, want, id)
		}
		return fmt.Errorf("set_state: state.%s lists %q, which is not a direct child of %q "+
			"(use the child's id, not a nested node)", field, want, nodeLabel(host))
	}
	return nil
}

// nodeLabel 给错误信息用的容器标识（名字优先，退回 ID）。
func nodeLabel(n *document.Node) string {
	if n == nil {
		return "?"
	}
	if n.Name != "" {
		return n.Name
	}
	return n.ID
}

func applyAddAnnotation(doc *document.Document, op Op) error {
	if op.Annotation == nil {
		return errors.New("add_annotation requires annotation")
	}
	ann := op.Annotation.Clone()
	if ann.ID == "" {
		ann.ID = doc.NextAnnotationID()
	} else if _, exists := doc.FindAnnotation(ann.ID); exists {
		return fmt.Errorf("duplicate annotation id %q", ann.ID)
	}
	if ann.Status == "" {
		ann.Status = document.StatusOpen
	}
	// 客户端省略 author 时默认记为 agent：与 `wf schema` 的文案一致，
	// 智能体不必每次重复写 author，Live 与 Headless 行为也一致。
	if ann.Author == "" {
		ann.Author = document.AuthorAgent
	}
	if !ann.Author.Valid() {
		return fmt.Errorf("invalid annotation author %q", ann.Author)
	}
	if !ann.Kind.Valid() {
		return fmt.Errorf("invalid annotation kind %q", ann.Kind)
	}
	if ann.Target.NodeID == "" && ann.Target.PageID == "" {
		return errors.New("add_annotation requires a target node_id or page_id")
	}
	doc.Annotations = append(doc.Annotations, ann)
	return nil
}

func applyResolveAnnotation(doc *document.Document, op Op) error {
	if op.AnnotationID == "" {
		return errors.New("resolve_annotation requires annotation_id")
	}
	status := op.Status
	if status == "" {
		status = document.StatusResolved
	}
	if !status.Valid() {
		return fmt.Errorf("invalid annotation status %q", status)
	}
	ann, ok := doc.FindAnnotation(op.AnnotationID)
	if !ok {
		return fmt.Errorf("unknown annotation %q", op.AnnotationID)
	}
	ann.Status = status
	return nil
}

// MergeProps 把 patch 里"写了值的字段"覆盖到 base 上，其余字段原样保留。
//
// 为什么要它：update_props 默认是整份替换，改一个字段时忘了带 items/columns
// 就会把它们静默清空（盲测里真有智能体踩到）。merge:true 时只覆盖 patch 的
// PresentKeys()——也就是"非零/显式给出"的字段。代价是布尔与数值无法用 merge
// 改回零值（false / 0），那类修改请用默认的整份替换。
func MergeProps(base, patch *document.NodeProps) *document.NodeProps {
	out := base.Clone()
	if out == nil {
		out = &document.NodeProps{}
	}
	if patch == nil {
		return out
	}
	for _, key := range patch.PresentKeys() {
		switch key {
		case document.PropLabel:
			out.Label = patch.Label
		case document.PropText:
			out.Text = patch.Text
		case document.PropPlaceholder:
			out.Placeholder = patch.Placeholder
		case document.PropItems:
			out.Items = append([]string(nil), patch.Items...)
		case document.PropColumns:
			out.Columns = append([]string(nil), patch.Columns...)
		case document.PropDirection:
			out.Direction = patch.Direction
		case document.PropRatio:
			out.Ratio = patch.Ratio
		case document.PropActiveTab:
			out.ActiveTab = patch.ActiveTab
		case document.PropRef:
			out.Ref = patch.Ref
		case document.PropDisabled:
			out.Disabled = patch.Disabled
		case document.PropChecked:
			out.Checked = patch.Checked
		case document.PropShape:
			out.Shape = patch.Shape
		case document.PropIcon:
			out.Icon = patch.Icon
		case document.PropArrange:
			out.Arrange = patch.Arrange
		case document.PropActiveIndex:
			out.ActiveIndex = patch.ActiveIndex
		case document.PropValue:
			out.Value = patch.Value
		case document.PropMin:
			out.Min = patch.Min
		case document.PropMax:
			out.Max = patch.Max
		case document.PropFontSize:
			out.FontSize = patch.FontSize
		case document.PropFontWeight:
			out.FontWeight = patch.FontWeight
		case document.PropColumnWidths:
			out.ColumnWidths = append([]float64(nil), patch.ColumnWidths...)
		case document.PropColumnAlign:
			out.ColumnAlign = append([]string(nil), patch.ColumnAlign...)
		case document.PropSelectedRow:
			row := *patch.SelectedRow
			out.SelectedRow = &row
		case document.PropLinkPage:
			out.LinkPage = patch.LinkPage
		}
	}
	return out
}

// applyUpdateAnnotation 修改批注的正文与/或分类。
//
// 只动给出的字段：没写 kind 就保留原分类，没写 body 就保留原正文。
// 正文被改成空串是错误（批注没有内容就没有意义）；要撤销内容请用
// resolve_annotation 或 delete_annotation。
func applyUpdateAnnotation(doc *document.Document, op Op) error {
	if op.AnnotationID == "" {
		return errors.New("update_annotation requires annotation_id")
	}
	ann, ok := doc.FindAnnotation(op.AnnotationID)
	if !ok {
		return fmt.Errorf("unknown annotation %q", op.AnnotationID)
	}
	if op.Kind == nil && op.Body == nil && op.Status == "" {
		return errors.New("update_annotation requires kind, body or status")
	}
	if op.Kind != nil {
		if !op.Kind.Valid() {
			return fmt.Errorf("invalid annotation kind %q", *op.Kind)
		}
		ann.Kind = *op.Kind
	}
	if op.Body != nil {
		body := strings.TrimSpace(*op.Body)
		if body == "" {
			return errors.New("update_annotation: body cannot be empty")
		}
		ann.Body = body
	}
	if op.Status != "" {
		if !op.Status.Valid() {
			return fmt.Errorf("invalid annotation status %q", op.Status)
		}
		ann.Status = op.Status
	}
	return nil
}

// applyDeleteAnnotation 删除一条批注（页面与节点的批注都在同一个列表里）。
func applyDeleteAnnotation(doc *document.Document, op Op) error {
	if op.AnnotationID == "" {
		return errors.New("delete_annotation requires annotation_id")
	}
	for i := range doc.Annotations {
		if doc.Annotations[i].ID != op.AnnotationID {
			continue
		}
		doc.Annotations = append(doc.Annotations[:i], doc.Annotations[i+1:]...)
		return nil
	}
	return fmt.Errorf("unknown annotation %q", op.AnnotationID)
}

// validateOpProps 按 kind 校验属性键：写了一个"合法但该控件不支持"的字段
// （例如给 tree 写 shape）时，直接报错并列出这个 kind 的合法字段。
//
// 与 document.PropsSchema 共用同一份元数据，`wf schema` 输出的就是它。
func validateOpProps(kind document.NodeKind, props *document.NodeProps) error {
	for _, key := range props.PresentKeys() {
		if document.KindSupportsProp(kind, key) {
			continue
		}
		return fmt.Errorf("property %q is not supported by kind %q: valid properties are %s",
			key, kind, strings.Join(document.PropKeys(kind), ", "))
	}
	return nil
}

// assignNodeIDs 为子树里所有缺 id 的节点分配文档内唯一的 n_XXXX，
// 缺 name 的节点也补一个同页唯一的语义名（与托盘插入的行为一致）。
//
// 显式给出的 id 原样保留：调用方可能要在同一批后续 op 里按 id 引用它，
// 那正是需要显式写 id 的场景。
func assignNodeIDs(doc *document.Document, page *document.Page, node *document.Node) {
	if doc == nil || node == nil {
		return
	}
	// 一次性算出当前最大序号，避免每分配一个就全文档重扫。
	next := document.NextNodeSeq(doc)
	// 名称去重：先收齐本页已有名字，再把新分配的名字也记进去，
	// 这样同一批里的多个匿名节点不会撞名。
	taken := make(map[string]struct{})
	if page != nil {
		document.WalkNodes(page.Root, func(n *document.Node) bool {
			taken[n.Name] = struct{}{}
			return true
		})
	}
	uniqueName := func(base string) string {
		if base == "" {
			base = "node"
		}
		if _, clash := taken[base]; !clash {
			taken[base] = struct{}{}
			return base
		}
		for i := 2; ; i++ {
			cand := fmt.Sprintf("%s_%d", base, i)
			if _, clash := taken[cand]; !clash {
				taken[cand] = struct{}{}
				return cand
			}
		}
	}

	var assign func(n *document.Node)
	assign = func(n *document.Node) {
		if n == nil {
			return
		}
		if n.ID == "" {
			n.ID = document.FormatNodeID(next)
			next++
		}
		if n.Name == "" {
			n.Name = uniqueName(n.Kind.String())
		}
		for _, c := range n.Children {
			assign(c)
		}
	}
	assign(node)
}

// resolveNode 定位部件并同时返回其所属页面。
func resolveNode(doc *document.Document, pageID, nodeID string) (*document.Page, *document.Node, error) {
	if nodeID == "" {
		return nil, nil, errors.New("node_id is required")
	}
	if pageID != "" {
		page, ok := doc.FindPage(pageID)
		if !ok {
			return nil, nil, fmt.Errorf("unknown page %q", pageID)
		}
		node, ok := page.FindNode(nodeID)
		if !ok {
			return nil, nil, fmt.Errorf("unknown node %q in page %q", nodeID, page.ID)
		}
		return page, node, nil
	}
	for i := range doc.Pages {
		if node, ok := doc.Pages[i].FindNode(nodeID); ok {
			return &doc.Pages[i], node, nil
		}
	}
	return nil, nil, fmt.Errorf("unknown node %q", nodeID)
}

func insertChild(parent *document.Node, child *document.Node, index *int) error {
	if index == nil || *index == -1 {
		parent.Children = append(parent.Children, child)
		return nil
	}
	i := *index
	if i < 0 || i > len(parent.Children) {
		return fmt.Errorf("index %d out of range [0,%d]", i, len(parent.Children))
	}
	parent.Children = append(parent.Children, nil)
	copy(parent.Children[i+1:], parent.Children[i:])
	parent.Children[i] = child
	return nil
}

func removeChild(parent *document.Node, childID string) {
	for i, c := range parent.Children {
		if c.ID == childID {
			parent.Children = append(parent.Children[:i], parent.Children[i+1:]...)
			return
		}
	}
}

func isDescendant(root *document.Node, nodeID string) bool {
	found := false
	document.WalkNodes(root, func(n *document.Node) bool {
		if n.ID == nodeID {
			found = true
			return false
		}
		return !found
	})
	return found
}

// ── 文档与页面生命周期 ──────────────────────────────────────────────────────

// applyUpdateDocument 替换文档级元信息（标题、描述、外部设计引用）。
func applyUpdateDocument(doc *document.Document, op Op) error {
	if op.Meta == nil {
		return errors.New("update_document requires meta")
	}
	meta := op.Meta.Clone()
	meta.Title = strings.TrimSpace(meta.Title)
	if meta.Title == "" {
		return errors.New("update_document requires a non-empty meta.title")
	}
	for i, ref := range meta.DesignRefs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return fmt.Errorf("update_document: design_refs[%d] is empty", i)
		}
		meta.DesignRefs[i] = ref
	}
	doc.Meta = meta
	return nil
}

// applyAddPage 新增一张空白页面：新页的根容器铺满视口。
func applyAddPage(doc *document.Document, op Op) error {
	if op.Page == nil {
		return errors.New("add_page requires page")
	}
	name := strings.TrimSpace(op.Page.Name)
	if name == "" {
		return errors.New("add_page requires page.name")
	}
	if _, exists := doc.FindPage(name); exists {
		return fmt.Errorf("duplicate page name %q", name)
	}
	id := strings.TrimSpace(op.Page.ID)
	if id != "" {
		// 页面 ID 同时是归档条目名（pages/<id>.json）与 JSON 键，规则与
		// Document.Validate、存储层共用同一份（document.ValidatePageID）。
		if err := document.ValidatePageID(id); err != nil {
			return fmt.Errorf("add_page: %w", err)
		}
		if _, exists := doc.FindPage(id); exists {
			return fmt.Errorf("duplicate page id %q", id)
		}
	} else {
		id = doc.NextPageID()
	}

	viewport := document.Viewport{W: 1280, H: 800}
	if op.Page.Viewport != nil {
		viewport = *op.Page.Viewport
	}
	if viewport.W <= 0 || viewport.H <= 0 {
		return fmt.Errorf("add_page: viewport must be positive, got %gx%g", viewport.W, viewport.H)
	}
	kind := op.Page.RootKind
	if kind == "" {
		kind = document.KindContainer
	}
	if !kind.Valid() {
		return fmt.Errorf("add_page: invalid root_kind %q", kind)
	}
	layout := &document.Layout{Mode: document.LayoutFree}
	if op.Page.RootLayout != nil {
		if !op.Page.RootLayout.Mode.Valid() {
			return fmt.Errorf("add_page: invalid root_layout mode %q", op.Page.RootLayout.Mode)
		}
		layout = op.Page.RootLayout.Clone()
	}

	doc.Pages = append(doc.Pages, document.Page{
		ID:       id,
		Name:     name,
		Viewport: viewport,
		Root: &document.Node{
			ID:     doc.NextNodeID(),
			Name:   name + "_root",
			Kind:   kind,
			Rect:   document.Rect{W: viewport.W, H: viewport.H},
			Layout: layout,
		},
	})
	return nil
}

// applyRenamePage 修改页面语义名。
func applyRenamePage(doc *document.Document, op Op) error {
	page, err := mustPage(doc, op.PageID)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return errors.New("rename_page requires name")
	}
	if existing, ok := doc.FindPage(name); ok && existing.ID != page.ID {
		return fmt.Errorf("duplicate page name %q", name)
	}
	page.Name = name
	return nil
}

// applyDeletePage 删除一张页面；文档至少保留一页。
func applyDeletePage(doc *document.Document, op Op) error {
	page, err := mustPage(doc, op.PageID)
	if err != nil {
		return err
	}
	if len(doc.Pages) <= 1 {
		return errors.New("delete_page: a document needs at least one page")
	}
	kept := make([]document.Page, 0, len(doc.Pages)-1)
	for i := range doc.Pages {
		if doc.Pages[i].ID == page.ID {
			continue
		}
		kept = append(kept, doc.Pages[i])
	}
	doc.Pages = kept

	// 一并清掉指向这一页的批注，避免悬空目标：页级批注（PageID 匹配、没有
	// NodeID）与钉在页内任何节点上的批注都要清。只清页级的那种会留下
	// "指向已不存在节点"的批注，Validate 因此整批回滚——带节点批注的页面
	// 就永远删不掉了。
	gone := make(map[string]struct{}, 8)
	gone[page.ID] = struct{}{}
	if page.Root != nil {
		collectNodeIDs(page.Root, gone)
	}
	anns := make([]document.Annotation, 0, len(doc.Annotations))
	for _, a := range doc.Annotations {
		if a.Target.NodeID != "" {
			if _, onNode := gone[a.Target.NodeID]; onNode {
				continue
			}
		} else if _, onPage := gone[a.Target.PageID]; onPage {
			continue
		}
		anns = append(anns, a)
	}
	doc.Annotations = anns
	return nil
}

// collectNodeIDs 把一棵子树里的全部节点 ID 收进 set。
func collectNodeIDs(n *document.Node, set map[string]struct{}) {
	if n == nil {
		return
	}
	set[n.ID] = struct{}{}
	for _, c := range n.Children {
		collectNodeIDs(c, set)
	}
}

// applySetViewport 修改页面视口尺寸（不改动根容器已声明的 rect）。
func applySetViewport(doc *document.Document, op Op) error {
	if op.Viewport == nil {
		return errors.New("set_viewport requires viewport")
	}
	if op.Viewport.W <= 0 || op.Viewport.H <= 0 {
		return fmt.Errorf("set_viewport: viewport must be positive, got %gx%g",
			op.Viewport.W, op.Viewport.H)
	}
	page, err := mustPage(doc, op.PageID)
	if err != nil {
		return err
	}
	page.Viewport = *op.Viewport
	return nil
}

// applyUpdateLayout 修改页面根或任意容器的 layout。
//
// NodeID 为空时目标是页面根（这正是智能体"把这一页改成两栏"的最短写法）。
func applyUpdateLayout(doc *document.Document, op Op) error {
	if op.Layout == nil {
		return errors.New("update_layout requires layout")
	}
	if !op.Layout.Mode.Valid() {
		return fmt.Errorf("update_layout: invalid layout mode %q", op.Layout.Mode)
	}
	if !document.ValidAlign(op.Layout.Align) {
		return fmt.Errorf("update_layout: invalid align %q", op.Layout.Align)
	}
	if !document.ValidJustify(op.Layout.Justify) {
		return fmt.Errorf("update_layout: invalid justify %q", op.Layout.Justify)
	}
	if op.Layout.Gap < 0 || op.Layout.Padding < 0 {
		return errors.New("update_layout: gap and padding must not be negative")
	}
	page, err := mustPage(doc, op.PageID)
	if err != nil {
		return err
	}
	target := page.Root
	if op.NodeID != "" {
		found, ok := page.FindNode(op.NodeID)
		if !ok {
			return fmt.Errorf("unknown node %q in page %q", op.NodeID, page.ID)
		}
		target = found
	}
	if target == nil {
		return fmt.Errorf("page %q has no root node", page.ID)
	}
	target.Layout = op.Layout.Clone()
	return nil
}

// mustPage 按 ID 或名称定位页面，未找到时给出明确错误。
func mustPage(doc *document.Document, idOrName string) (*document.Page, error) {
	if idOrName == "" {
		return nil, errors.New("page_id is required")
	}
	page, ok := doc.FindPage(idOrName)
	if !ok {
		return nil, fmt.Errorf("unknown page %q", idOrName)
	}
	return page, nil
}
