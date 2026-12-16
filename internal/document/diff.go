package document

import (
	"reflect"
)

// NodeDiff 描述单个节点在一次修订之间的变化。新增/删除的节点只填
// 当前（或删除前）快照字段；被修改的节点成对给出前后值。
type NodeDiff struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	PageID          string         `json:"page_id"`
	Kind            NodeKind       `json:"kind"`
	ParentID        string         `json:"parent_id,omitempty"`
	BeforeName      string         `json:"before_name,omitempty"`
	BeforeParentID  string         `json:"before_parent_id,omitempty"`
	Rect            *Rect          `json:"rect,omitempty"`
	BeforeRect      *Rect          `json:"before_rect,omitempty"`
	Props           *NodeProps     `json:"props,omitempty"`
	BeforeProps     *NodeProps     `json:"before_props,omitempty"`
	Layout          *Layout        `json:"layout,omitempty"`
	BeforeLayout    *Layout        `json:"before_layout,omitempty"`
	Placement       *PlacementSpec `json:"placement,omitempty"`
	BeforePlacement *PlacementSpec `json:"before_placement,omitempty"`
	States          []NodeState    `json:"states,omitempty"`
	BeforeStates    []NodeState    `json:"before_states,omitempty"`
	ActiveState     string         `json:"active_state,omitempty"`

	Renamed          bool `json:"renamed,omitempty"`
	Moved            bool `json:"moved,omitempty"`
	Resized          bool `json:"resized,omitempty"`
	Reparented       bool `json:"reparented,omitempty"`
	PropsChanged     bool `json:"props_changed,omitempty"`
	LayoutChanged    bool `json:"layout_changed,omitempty"`
	PlacementChanged bool `json:"placement_changed,omitempty"`
	StatesChanged    bool `json:"states_changed,omitempty"`
}

// AnnotationDiff 描述单条批注的新增、删除或状态/正文变化。
type AnnotationDiff struct {
	ID            string           `json:"id"`
	Target        AnnotationTarget `json:"target"`
	Author        AnnotationAuthor `json:"author,omitempty"`
	Kind          AnnotationKind   `json:"kind,omitempty"`
	Body          string           `json:"body,omitempty"`
	BeforeBody    string           `json:"before_body,omitempty"`
	Status        AnnotationStatus `json:"status,omitempty"`
	BeforeStatus  AnnotationStatus `json:"before_status,omitempty"`
	StatusChanged bool             `json:"status_changed,omitempty"`
	BodyChanged   bool             `json:"body_changed,omitempty"`
	TargetChanged bool             `json:"target_changed,omitempty"`
}

// DocumentDiff 是 doc.diff 原语的返回体，也是命令总线事件里携带的变更载荷。
// 各项列表按文档顺序排列，保证同一对输入总是得到同一份输出。
type DocumentDiff struct {
	BeforeRevision     int64            `json:"before_revision"`
	AfterRevision      int64            `json:"after_revision"`
	AddedNodes         []NodeDiff       `json:"added_nodes,omitempty"`
	RemovedNodes       []NodeDiff       `json:"removed_nodes,omitempty"`
	ChangedNodes       []NodeDiff       `json:"changed_nodes,omitempty"`
	AddedAnnotations   []AnnotationDiff `json:"added_annotations,omitempty"`
	RemovedAnnotations []AnnotationDiff `json:"removed_annotations,omitempty"`
	ChangedAnnotations []AnnotationDiff `json:"changed_annotations,omitempty"`
}

// IsEmpty 报告两份文档之间是否存在任何实质变更。
func (d DocumentDiff) IsEmpty() bool {
	return len(d.AddedNodes) == 0 && len(d.RemovedNodes) == 0 && len(d.ChangedNodes) == 0 &&
		len(d.AddedAnnotations) == 0 && len(d.RemovedAnnotations) == 0 && len(d.ChangedAnnotations) == 0
}

// ChangedNodeIDs 返回被新增、删除或修改的节点 ID，按"新增 → 删除 → 修改"的
// 稳定顺序去重。GUI 用它高亮受影响部件，智能体用它定位后续 inspect 目标。
func (d DocumentDiff) ChangedNodeIDs() []string {
	out := make([]string, 0, len(d.AddedNodes)+len(d.RemovedNodes)+len(d.ChangedNodes))
	seen := make(map[string]struct{}, cap(out))
	add := func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, n := range d.AddedNodes {
		add(n.ID)
	}
	for _, n := range d.RemovedNodes {
		add(n.ID)
	}
	for _, n := range d.ChangedNodes {
		add(n.ID)
	}
	return out
}

type indexedNode struct {
	node     *Node
	pageID   string
	parentID string
}

// Diff 计算 before → after 的精确变更集。节点按全局 ID 对齐，因此移动、
// 改名与重挂载都能识别为同一部件的变化，而不是删除 + 新增。
func Diff(before, after *Document) DocumentDiff {
	out := DocumentDiff{}
	if before != nil {
		out.BeforeRevision = before.Revision
	}
	if after != nil {
		out.AfterRevision = after.Revision
	}

	beforeIdx := indexDocument(before)
	afterIdx := indexDocument(after)

	for _, entry := range sortedByPageOrder(after, afterIdx) {
		prev, existed := beforeIdx[entry.node.ID]
		if !existed {
			out.AddedNodes = append(out.AddedNodes, newNodeDiff(entry))
			continue
		}
		if nd, changed := diffNode(prev, entry); changed {
			out.ChangedNodes = append(out.ChangedNodes, nd)
		}
	}
	for _, entry := range sortedByPageOrder(before, beforeIdx) {
		if _, still := afterIdx[entry.node.ID]; !still {
			out.RemovedNodes = append(out.RemovedNodes, newNodeDiff(entry))
		}
	}

	beforeAnns := indexAnnotations(before)
	afterAnns := indexAnnotations(after)
	if after != nil {
		for i := range after.Annotations {
			a := after.Annotations[i]
			prev, existed := beforeAnns[a.ID]
			if !existed {
				out.AddedAnnotations = append(out.AddedAnnotations, AnnotationDiff{
					ID: a.ID, Target: a.Target.Clone(), Author: a.Author, Kind: a.Kind,
					Body: a.Body, Status: a.Status,
				})
				continue
			}
			if ad, changed := diffAnnotation(prev, a); changed {
				out.ChangedAnnotations = append(out.ChangedAnnotations, ad)
			}
		}
	}
	if before != nil {
		for i := range before.Annotations {
			a := before.Annotations[i]
			if _, still := afterAnns[a.ID]; !still {
				out.RemovedAnnotations = append(out.RemovedAnnotations, AnnotationDiff{
					ID: a.ID, Target: a.Target.Clone(), Author: a.Author, Kind: a.Kind,
					Body: a.Body, Status: a.Status,
				})
			}
		}
	}
	return out
}

func newNodeDiff(entry indexedNode) NodeDiff {
	rect := entry.node.Rect
	return NodeDiff{
		ID:        entry.node.ID,
		Name:      entry.node.Name,
		PageID:    entry.pageID,
		Kind:      entry.node.Kind,
		ParentID:  entry.parentID,
		Rect:      &rect,
		Props:     entry.node.Props.Clone(),
		Layout:    entry.node.Layout.Clone(),
		Placement: entry.node.Placement.Clone(),
		States:    cloneStates(entry.node.States),
	}
}

func diffNode(before, after indexedNode) (NodeDiff, bool) {
	sameKind := before.node.Kind == after.node.Kind
	nd := NodeDiff{
		ID:             after.node.ID,
		Name:           after.node.Name,
		PageID:         after.pageID,
		Kind:           after.node.Kind,
		ParentID:       after.parentID,
		BeforeParentID: before.parentID,
		BeforeName:     before.node.Name,
		ActiveState:    after.node.ActiveState,
	}

	if before.node.Name != after.node.Name {
		nd.Renamed = true
	}
	if before.pageID != after.pageID || before.parentID != after.parentID {
		nd.Reparented = true
	}
	if before.node.Rect.X != after.node.Rect.X || before.node.Rect.Y != after.node.Rect.Y {
		nd.Moved = true
	}
	if before.node.Rect.W != after.node.Rect.W || before.node.Rect.H != after.node.Rect.H {
		nd.Resized = true
	}
	if nd.Moved || nd.Resized {
		beforeRect := before.node.Rect
		afterRect := after.node.Rect
		nd.BeforeRect = &beforeRect
		nd.Rect = &afterRect
	}
	if !reflect.DeepEqual(before.node.Props, after.node.Props) {
		nd.PropsChanged = true
		nd.BeforeProps = before.node.Props.Clone()
		nd.Props = after.node.Props.Clone()
	}
	if !reflect.DeepEqual(before.node.Layout, after.node.Layout) {
		nd.LayoutChanged = true
		nd.BeforeLayout = before.node.Layout.Clone()
		nd.Layout = after.node.Layout.Clone()
	}
	if !reflect.DeepEqual(before.node.Placement, after.node.Placement) {
		nd.PlacementChanged = true
		nd.BeforePlacement = before.node.Placement.Clone()
		nd.Placement = after.node.Placement.Clone()
	}
	if !reflect.DeepEqual(before.node.States, after.node.States) ||
		before.node.ActiveState != after.node.ActiveState {
		nd.StatesChanged = true
		nd.BeforeStates = cloneStates(before.node.States)
		nd.States = cloneStates(after.node.States)
	}

	changed := !sameKind || nd.Renamed || nd.Reparented || nd.Moved || nd.Resized ||
		nd.PropsChanged || nd.LayoutChanged || nd.PlacementChanged || nd.StatesChanged
	return nd, changed
}

func diffAnnotation(before, after Annotation) (AnnotationDiff, bool) {
	ad := AnnotationDiff{
		ID:           after.ID,
		Target:       after.Target.Clone(),
		Author:       after.Author,
		Kind:         after.Kind,
		Body:         after.Body,
		BeforeBody:   before.Body,
		Status:       after.Status,
		BeforeStatus: before.Status,
	}
	ad.StatusChanged = before.Status != after.Status
	ad.BodyChanged = before.Body != after.Body
	ad.TargetChanged = !reflect.DeepEqual(before.Target, after.Target)
	return ad, ad.StatusChanged || ad.BodyChanged || ad.TargetChanged
}

func indexDocument(doc *Document) map[string]indexedNode {
	idx := make(map[string]indexedNode)
	if doc == nil {
		return idx
	}
	for i := range doc.Pages {
		page := &doc.Pages[i]
		if page.Root == nil {
			continue
		}
		var walk func(n *Node, parentID string)
		walk = func(n *Node, parentID string) {
			idx[n.ID] = indexedNode{node: n, pageID: page.ID, parentID: parentID}
			for _, c := range n.Children {
				walk(c, n.ID)
			}
		}
		walk(page.Root, "")
	}
	return idx
}

func indexAnnotations(doc *Document) map[string]Annotation {
	idx := make(map[string]Annotation)
	if doc == nil {
		return idx
	}
	for _, a := range doc.Annotations {
		idx[a.ID] = a
	}
	return idx
}

// sortedByPageOrder 按"页面顺序 + 先序遍历顺序"返回索引里的节点，
// 让 diff 输出与原文档阅读顺序一致，避免 map 迭代带来的抖动。
func sortedByPageOrder(doc *Document, idx map[string]indexedNode) []indexedNode {
	if doc == nil {
		return nil
	}
	out := make([]indexedNode, 0, len(idx))
	for i := range doc.Pages {
		page := &doc.Pages[i]
		WalkNodes(page.Root, func(n *Node) bool {
			if entry, ok := idx[n.ID]; ok {
				out = append(out, entry)
			}
			return true
		})
	}
	return out
}
