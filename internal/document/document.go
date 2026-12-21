package document

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// NodeIDPrefix 与 AnnotationIDPrefix 是内核生成 ID 的前缀，便于人眼区分对象类型。
const (
	NodeIDPrefix       = "n_"
	AnnotationIDPrefix = "a_"
	PageIDPrefix       = "p_"
)

// ErrNilDocument 由需要文档非空的辅助函数返回。
var ErrNilDocument = errors.New("document: nil document")

// NewDocument 创建一个空文档：schema 版本为当前版本，revision 为 0，
// 页面与批注切片非 nil，便于直接追加。
func NewDocument(title string) *Document {
	return &Document{
		SchemaVersion: SchemaVersion,
		Revision:      0,
		Meta:          Meta{Title: title},
		Pages:         []Page{},
		Annotations:   []Annotation{},
	}
}

// Clone 深拷贝整个文档。切片、指针（Layout / Props / Children / 坐标）全部独立，
// 因此对副本的任何修改都不会影响原文档。
func (d *Document) Clone() *Document {
	if d == nil {
		return nil
	}
	out := &Document{
		SchemaVersion: d.SchemaVersion,
		Revision:      d.Revision,
		Meta:          d.Meta.Clone(),
	}
	if d.Pages != nil {
		out.Pages = make([]Page, len(d.Pages))
		for i := range d.Pages {
			out.Pages[i] = *d.Pages[i].Clone()
		}
	}
	if d.Annotations != nil {
		out.Annotations = make([]Annotation, len(d.Annotations))
		for i, a := range d.Annotations {
			out.Annotations[i] = a.Clone()
		}
	}
	return out
}

// Validate 校验文档的结构不变量。任何一条不满足都会返回带定位信息的错误，
// 命令总线据此保证"整批事务要么全部生效要么完全回滚"。
//
// 校验项：
//   - schema_version 为当前支持的版本，revision 非负；
//   - 页面 ID / 名称非空且各自唯一，viewport 为正值，root 非 nil；
//   - 节点 ID 全局唯一，同页内 name 非空且唯一，kind 合法，宽高非负；
//   - 节点树无环（自引用或互为祖先）；
//   - 批注 ID 唯一，target 可解析（部件存在，或页面存在且带坐标），
//     author / kind / status 取值合法。
func (d *Document) Validate() error {
	if d == nil {
		return ErrNilDocument
	}
	if d.SchemaVersion != SchemaVersion {
		return fmt.Errorf("document: unsupported schema_version %q, want %q", d.SchemaVersion, SchemaVersion)
	}
	if d.Revision < 0 {
		return fmt.Errorf("document: negative revision %d", d.Revision)
	}

	nodePage := make(map[string]string)
	pageIDs := make(map[string]struct{}, len(d.Pages))
	pageNames := make(map[string]struct{}, len(d.Pages))

	for i := range d.Pages {
		page := &d.Pages[i]
		if err := ValidatePageID(page.ID); err != nil {
			return fmt.Errorf("document: page #%d: %w", i, err)
		}
		switch {
		case page.ID == "":
			return fmt.Errorf("document: page #%d has empty id", i)
		case page.Name == "":
			return fmt.Errorf("document: page %q has empty name", page.ID)
		}
		if _, dup := pageIDs[page.ID]; dup {
			return fmt.Errorf("document: duplicate page id %q", page.ID)
		}
		pageIDs[page.ID] = struct{}{}
		if _, dup := pageNames[page.Name]; dup {
			return fmt.Errorf("document: duplicate page name %q", page.Name)
		}
		pageNames[page.Name] = struct{}{}
		if !finite(page.Viewport.W) || !finite(page.Viewport.H) {
			return fmt.Errorf("document: page %q has a non-finite viewport %gx%g",
				page.ID, page.Viewport.W, page.Viewport.H)
		}
		if page.Viewport.W <= 0 || page.Viewport.H <= 0 {
			return fmt.Errorf("document: page %q has non-positive viewport %gx%g", page.ID, page.Viewport.W, page.Viewport.H)
		}
		if page.Root == nil {
			return fmt.Errorf("document: page %q has nil root", page.ID)
		}
		if err := validateTree(page.Root, page.ID, nodePage); err != nil {
			return err
		}
	}

	annIDs := make(map[string]struct{}, len(d.Annotations))
	for i := range d.Annotations {
		a := &d.Annotations[i]
		if a.ID == "" {
			return fmt.Errorf("document: annotation #%d has empty id", i)
		}
		if _, dup := annIDs[a.ID]; dup {
			return fmt.Errorf("document: duplicate annotation id %q", a.ID)
		}
		annIDs[a.ID] = struct{}{}
		if !a.Author.Valid() {
			return fmt.Errorf("document: annotation %q has invalid author %q", a.ID, a.Author)
		}
		if !a.Kind.Valid() {
			return fmt.Errorf("document: annotation %q has invalid kind %q", a.ID, a.Kind)
		}
		if !a.Status.Valid() {
			return fmt.Errorf("document: annotation %q has invalid status %q", a.ID, a.Status)
		}
		if err := validateAnnotationTarget(a, nodePage, pageIDs); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePageID 检查页面 ID 能否安全地当文件名片段、条目名与 JSON 键：
// 非空、不含路径分隔符与 Windows 保留字符、不以 "." 开头、不含 NUL 与
// 其它 ASCII 控制字符。
//
// 这条规则同时被文档校验（Document.Validate）、新建页面（add_page）与 ZIP
// 归档读写（page 条目名就是 pages/<id>.json）共用——写进归档的东西必须读得回来。
func ValidatePageID(id string) error {
	if id == "" {
		return errors.New("document: page id is empty")
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] == 0x7f {
			return fmt.Errorf("document: page id %q contains a control character", id)
		}
	}
	if strings.HasPrefix(id, ".") {
		return fmt.Errorf("document: page id %q must not start with a dot", id)
	}
	if strings.ContainsAny(id, `/\:*?"<>|`) {
		return fmt.Errorf("document: page id %q contains a path or shell character", id)
	}
	return nil
}

func validateAnnotationTarget(a *Annotation, nodePage map[string]string, pageIDs map[string]struct{}) error {
	switch {
	case a.Target.NodeID != "":
		owner, ok := nodePage[a.Target.NodeID]
		if !ok {
			return fmt.Errorf("document: annotation %q targets unknown node %q", a.ID, a.Target.NodeID)
		}
		if a.Target.PageID != "" && a.Target.PageID != owner {
			return fmt.Errorf("document: annotation %q targets node %q in page %q, not page %q",
				a.ID, a.Target.NodeID, owner, a.Target.PageID)
		}
	case a.Target.PageID != "":
		if _, ok := pageIDs[a.Target.PageID]; !ok {
			return fmt.Errorf("document: annotation %q targets unknown page %q", a.ID, a.Target.PageID)
		}
		if a.Target.X == nil || a.Target.Y == nil {
			return fmt.Errorf("document: annotation %q has page target without x/y coordinates", a.ID)
		}
	default:
		return fmt.Errorf("document: annotation %q has empty target", a.ID)
	}
	return nil
}

// validateNodeLayout 校验排布参数：模式、枚举、非负的 gap/padding。
func validateNodeLayout(n *Node) error {
	if l := n.Layout; l != nil {
		if !finite(l.Gap) || !finite(l.Padding) {
			return fmt.Errorf("document: node %q has a non-finite layout gap/padding %g/%g",
				n.ID, l.Gap, l.Padding)
		}
	}
	l := n.Layout
	if l == nil {
		return nil
	}
	if !l.Mode.Valid() {
		return fmt.Errorf("document: node %q has invalid layout mode %q", n.ID, l.Mode)
	}
	if !ValidAlign(l.Align) {
		return fmt.Errorf("document: node %q has invalid layout align %q", n.ID, l.Align)
	}
	if !ValidJustify(l.Justify) {
		return fmt.Errorf("document: node %q has invalid layout justify %q", n.ID, l.Justify)
	}
	if l.Gap < 0 || l.Padding < 0 {
		return fmt.Errorf("document: node %q has negative layout gap/padding %g/%g", n.ID, l.Gap, l.Padding)
	}
	if l.Columns < 0 {
		return fmt.Errorf("document: node %q has negative layout columns %d", n.ID, l.Columns)
	}
	return nil
}

// validateNodeProps 校验控件属性里的枚举与非法值。
func validateNodeProps(n *Node) error {
	p := n.Props
	if p == nil {
		return nil
	}
	if !ValidShape(p.Shape) {
		return fmt.Errorf("document: node %q has invalid placeholder shape %q", n.ID, p.Shape)
	}
	if !ValidArrange(p.Arrange) {
		return fmt.Errorf("document: node %q has invalid button arrange %q", n.ID, p.Arrange)
	}
	for i, a := range p.ColumnAlign {
		if !ValidColumnAlign(a) {
			return fmt.Errorf("document: node %q has invalid column_align[%d] %q", n.ID, i, a)
		}
	}
	if !ValidDirection(p.Direction) {
		return fmt.Errorf("document: node %q has invalid direction %q", n.ID, p.Direction)
	}
	if p.ActiveIndex != nil && *p.ActiveIndex < 0 {
		return fmt.Errorf("document: node %q has negative active_index %d", n.ID, *p.ActiveIndex)
	}
	if p.Max != 0 && p.Min > p.Max {
		return fmt.Errorf("document: node %q has slider min %g above max %g", n.ID, p.Min, p.Max)
	}
	return nil
}

// validateNodePlacement 校验 PlacementSpec 的枚举与非法负值。
func validateNodePlacement(n *Node) error {
	if p := n.Placement; p != nil {
		values := []float64{p.Weight, p.MinW, p.MinH, p.MaxW, p.MaxH, p.OffsetX, p.OffsetY}
		for _, ref := range []*float64{p.WPct, p.HPct, p.XPct, p.YPct} {
			if ref != nil {
				values = append(values, *ref)
			}
		}
		for _, v := range values {
			if !finite(v) {
				return fmt.Errorf("document: node %q has a non-finite placement value", n.ID)
			}
		}
	}
	pl := n.Placement
	if pl == nil {
		return nil
	}
	if !ValidPlacementPosition(pl.Position) {
		return fmt.Errorf("document: node %q has invalid placement position %q", n.ID, pl.Position)
	}
	if !ValidSizeMode(pl.WMode) {
		return fmt.Errorf("document: node %q has invalid placement w_mode %q", n.ID, pl.WMode)
	}
	if !ValidSizeMode(pl.HMode) {
		return fmt.Errorf("document: node %q has invalid placement h_mode %q", n.ID, pl.HMode)
	}
	if !ValidAnchor(pl.Anchor) {
		return fmt.Errorf("document: node %q has invalid anchor %q", n.ID, pl.Anchor)
	}
	if pl.Weight < 0 {
		return fmt.Errorf("document: node %q has negative placement weight %g", n.ID, pl.Weight)
	}
	for name, v := range map[string]float64{
		"min_w": pl.MinW, "min_h": pl.MinH, "max_w": pl.MaxW, "max_h": pl.MaxH,
	} {
		if v < 0 {
			return fmt.Errorf("document: node %q has negative placement %s %g", n.ID, name, v)
		}
	}
	if pl.MinW > 0 && pl.MaxW > 0 && pl.MaxW < pl.MinW {
		return fmt.Errorf("document: node %q has placement max_w %g below min_w %g", n.ID, pl.MaxW, pl.MinW)
	}
	if pl.MinH > 0 && pl.MaxH > 0 && pl.MaxH < pl.MinH {
		return fmt.Errorf("document: node %q has placement max_h %g below min_h %g", n.ID, pl.MaxH, pl.MinH)
	}
	for name, v := range map[string]*float64{
		"w_pct": pl.WPct, "h_pct": pl.HPct, "x_pct": pl.XPct, "y_pct": pl.YPct,
	} {
		if v != nil && *v < 0 {
			return fmt.Errorf("document: node %q has negative placement %s %g", n.ID, name, *v)
		}
	}
	return nil
}

func validateTree(root *Node, pageID string, nodePage map[string]string) error {
	names := make(map[string]struct{})
	path := make(map[*Node]struct{})
	var walk func(n *Node, depth int) error
	walk = func(n *Node, depth int) error {
		// 深度上限：合法原型不会嵌套这么深，而深层树会让布局求解与渲染
		// 递归到爆栈（外部来的 .wfp 尤其不能信）。
		if depth > MaxNodeDepth {
			return fmt.Errorf("document: page %q nests deeper than %d levels (at node %q)",
				pageID, MaxNodeDepth, n.Name)
		}
		if n == nil {
			return fmt.Errorf("document: page %q contains nil node", pageID)
		}
		if _, cycle := path[n]; cycle {
			return fmt.Errorf("document: cycle detected at node %q in page %q", n.ID, pageID)
		}
		path[n] = struct{}{}
		defer delete(path, n)

		if n.ID == "" {
			return fmt.Errorf("document: page %q contains node with empty id (name %q)", pageID, n.Name)
		}
		if owner, dup := nodePage[n.ID]; dup {
			return fmt.Errorf("document: duplicate node id %q (page %q and page %q)", n.ID, owner, pageID)
		}
		nodePage[n.ID] = pageID

		if n.Name == "" {
			return fmt.Errorf("document: node %q in page %q has empty name", n.ID, pageID)
		}
		if _, dup := names[n.Name]; dup {
			return fmt.Errorf("document: duplicate node name %q in page %q", n.Name, pageID)
		}
		names[n.Name] = struct{}{}

		if !n.Kind.Valid() {
			return fmt.Errorf("document: node %q has invalid kind %q", n.ID, n.Kind)
		}
		// NaN / Inf 会污染整棵布局求解的结果（比较永远为假、坐标变 NaN），
		// 而且它们的 JSON 表示不是合法 JSON——必须在入口挡住。
		if !finiteRect(n.Rect) {
			return fmt.Errorf("document: node %q has a non-finite rect %+v", n.ID, n.Rect)
		}
		if n.Rect.W < 0 || n.Rect.H < 0 {
			return fmt.Errorf("document: node %q has negative size %gx%g", n.ID, n.Rect.W, n.Rect.H)
		}
		if err := validateNodeLayout(n); err != nil {
			return err
		}
		if err := validateNodeProps(n); err != nil {
			return err
		}
		if err := validateNodePlacement(n); err != nil {
			return err
		}
		for _, c := range n.Children {
			if err := walk(c, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, 1)
}

// MaxNodeDepth 是允许的最大嵌套层数（页面根本身算第 1 层）。
const MaxNodeDepth = 64

// finite 报告浮点数是否既不是 NaN 也不是无穷大。
func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// finiteRect 报告矩形的四个分量都是有限值。
func finiteRect(r Rect) bool {
	return finite(r.X) && finite(r.Y) && finite(r.W) && finite(r.H)
}

// FindPage 按页面 ID 或语义名查找页面。
func (d *Document) FindPage(idOrName string) (*Page, bool) {
	if d == nil || idOrName == "" {
		return nil, false
	}
	for i := range d.Pages {
		if d.Pages[i].ID == idOrName || d.Pages[i].Name == idOrName {
			return &d.Pages[i], true
		}
	}
	return nil, false
}

// FindNodeByID 按不可变 ID 查找节点。pageID 为空时在所有页面中查找。
func (d *Document) FindNodeByID(pageID, nodeID string) (*Node, bool) {
	if d == nil || nodeID == "" {
		return nil, false
	}
	if pageID != "" {
		page, ok := d.FindPage(pageID)
		if !ok {
			return nil, false
		}
		return page.FindNode(nodeID)
	}
	for i := range d.Pages {
		if n, ok := d.Pages[i].FindNode(nodeID); ok {
			return n, true
		}
	}
	return nil, false
}

// FindNodeByName 按语义名查找节点。pageID 为空时在所有页面中查找。
func (d *Document) FindNodeByName(pageID, name string) (*Node, bool) {
	if d == nil || name == "" {
		return nil, false
	}
	if pageID != "" {
		page, ok := d.FindPage(pageID)
		if !ok {
			return nil, false
		}
		return page.FindNodeByName(name)
	}
	for i := range d.Pages {
		if n, ok := d.Pages[i].FindNodeByName(name); ok {
			return n, true
		}
	}
	return nil, false
}

// FindAnnotation 按 ID 查找批注。
func (d *Document) FindAnnotation(id string) (*Annotation, bool) {
	if d == nil || id == "" {
		return nil, false
	}
	for i := range d.Annotations {
		if d.Annotations[i].ID == id {
			return &d.Annotations[i], true
		}
	}
	return nil, false
}

// NextNodeID 生成下一个未被占用的节点 ID，形如 n_0007。
// 新 ID 由现有 ID 中最大的同类序号推导，因此跨进程保存/加载后依然连续。
func (d *Document) NextNodeID() string {
	max := int64(0)
	if d != nil {
		for i := range d.Pages {
			WalkNodes(d.Pages[i].Root, func(n *Node) bool {
				if seq, ok := idSeq(n.ID, NodeIDPrefix); ok && seq > max {
					max = seq
				}
				return true
			})
		}
	}
	return formatID(NodeIDPrefix, max+1)
}

// NextNodeSeq 返回当前文档里下一个可用的节点序号（如 7 表示可以生成 n_0007）。
//
// 与 NextNodeID 同源，供需要批量分配 ID 的调用方复用一次扫描结果。
func NextNodeSeq(d *Document) int64 {
	max := int64(0)
	if d != nil {
		for i := range d.Pages {
			WalkNodes(d.Pages[i].Root, func(n *Node) bool {
				if seq, ok := idSeq(n.ID, NodeIDPrefix); ok && seq > max {
					max = seq
				}
				return true
			})
		}
	}
	return max + 1
}

// FormatNodeID 把序号格式化成节点 ID（形如 n_0007）。
func FormatNodeID(seq int64) string { return formatID(NodeIDPrefix, seq) }

// NextAnnotationID 生成下一个未被占用的批注 ID，形如 a_0003。
func (d *Document) NextAnnotationID() string {
	max := int64(0)
	if d != nil {
		for _, a := range d.Annotations {
			if seq, ok := idSeq(a.ID, AnnotationIDPrefix); ok && seq > max {
				max = seq
			}
		}
	}
	return formatID(AnnotationIDPrefix, max+1)
}

// NextUniqueName 返回在当前页面内未被占用的语义名：base 空闲则原样返回，
// 否则依次尝试 base_2、base_3……（同页重名会破坏"按名指代"的约定）。
func (d *Document) NextUniqueName(page *Page, base string) string {
	if page == nil {
		return base
	}
	taken := make(map[string]struct{})
	WalkNodes(page.Root, func(n *Node) bool {
		taken[n.Name] = struct{}{}
		return true
	})
	if base == "" {
		base = "node"
	}
	if _, clash := taken[base]; !clash {
		return base
	}
	for i := 2; ; i++ {
		candidate := base + "_" + strconv.Itoa(i)
		if _, clash := taken[candidate]; !clash {
			return candidate
		}
	}
}

func idSeq(id, prefix string) (int64, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	seq, err := strconv.ParseInt(id[len(prefix):], 10, 64)
	if err != nil {
		return 0, false
	}
	return seq, true
}

func formatID(prefix string, seq int64) string {
	digits := strconv.FormatInt(seq, 10)
	if len(digits) < 4 {
		digits = strings.Repeat("0", 4-len(digits)) + digits
	}
	return prefix + digits
}
