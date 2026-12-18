package gui

import (
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// 动态状态的"预览"。
//
// 状态（States）描述的是"同一块区域在不同分支下长什么样"，看哪个分支属于
// **视图**而不是文档内容：人类点一下"激活"只是想看看空态/加载态的画法，
// 不该因此产生一条撤销记录，也不该把文档标脏（U-201）。
//
// 因此预览状态存在控制器里，**不写进文档**：
//   - buildSnapshot 在需要时克隆一份页面，把预览状态叠到克隆体的
//     ActiveState 上，画布、大纲、命中检测、布局求解全都读这份克隆；
//   - document 里的 ActiveState 保持原样（智能体通过 set_state 写进去的才算
//     文档变更），所以预览既不影响 Bridge 读取，也不会被存盘带出去。

// previewState 是一个页面的预览选择：页面级状态 + 每个节点自己的状态。
type previewState struct {
	Page  string            // 页面级状态名；"" 表示"默认（无状态）"
	Nodes map[string]string // 节点 ID → 状态名
}

// PreviewPageState 返回某页当前预览的页面级状态名（没有预览时为空串）。
func (c *Controller) PreviewPageState(pageID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.preview[pageID].Page
}

// PreviewNodeState 返回某节点当前预览的状态名（没有预览时为空串）。
func (c *Controller) PreviewNodeState(nodeID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, pv := range c.preview {
		if name, ok := pv.Nodes[nodeID]; ok {
			return name
		}
	}
	return ""
}

// SetPreviewPageState 切换页面级状态的预览。空名字表示回到"默认（无状态）"。
//
// 它只改视图：不提交事务、不进撤销栈、不标脏，只通知观察者重画。
func (c *Controller) SetPreviewPageState(pageID, name string) error {
	name = strings.TrimSpace(name)
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return ErrNoDocument
	}
	if name != "" {
		if _, found := stateIn(page.States, name); !found {
			return ErrNoState
		}
	}
	c.mu.Lock()
	pv := c.preview[pageID]
	pv.Page = name
	if c.preview == nil {
		c.preview = make(map[string]previewState)
	}
	c.preview[pageID] = pv
	c.mu.Unlock()
	c.notify()
	return nil
}

// SetPreviewNodeState 切换某个节点状态的预览（空名字 = 回到默认）。
func (c *Controller) SetPreviewNodeState(pageID, nodeID, name string) error {
	name = strings.TrimSpace(name)
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return ErrNoDocument
	}
	node, ok := page.FindNode(nodeID)
	if !ok {
		return ErrNoDocument
	}
	if name != "" {
		if _, found := stateIn(node.States, name); !found {
			return ErrNoState
		}
	}
	c.mu.Lock()
	if c.preview == nil {
		c.preview = make(map[string]previewState)
	}
	pv := c.preview[pageID]
	if pv.Nodes == nil {
		pv.Nodes = make(map[string]string)
	}
	if name == "" {
		delete(pv.Nodes, nodeID)
	} else {
		pv.Nodes[nodeID] = name
	}
	c.preview[pageID] = pv
	c.mu.Unlock()
	c.notify()
	return nil
}

// clearPreview 丢掉全部预览（换文档时调用）。
func (c *Controller) clearPreview() {
	c.mu.Lock()
	c.preview = nil
	c.mu.Unlock()
}

// previewOf 返回某页的预览选择（没有时零值）。
func (c *Controller) previewOf(pageID string) previewState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.preview[pageID]
}

// previewPage 把预览状态叠到页面上：没有预览时原样返回（零开销）。
//
// 页面级状态的语义就是"根容器在当前状态下可见哪些子节点"，所以它被叠加到
// 根节点的 ActiveState 上；节点级预览则落在各自的节点上。返回的页面可能是
// 克隆体，调用方只读。
func previewPage(page *document.Page, pv previewState) *document.Page {
	if page == nil || page.Root == nil {
		return page
	}
	if pv.Page == "" && len(pv.Nodes) == 0 {
		return page
	}
	cp := *page
	root := *page.Root
	if pv.Page != "" {
		// 页面级状态只影响根容器：把定义搬到根上，让 VisibleChildren /
		// EffectiveText 这些既有求值函数直接可用。
		root.States = page.States
		root.ActiveState = pv.Page
	}
	if len(pv.Nodes) > 0 {
		deep := *page.Root.Clone()
		if pv.Page != "" {
			deep.States = page.States
			deep.ActiveState = pv.Page
		}
		for id, name := range pv.Nodes {
			document.WalkNodes(&deep, func(n *document.Node) bool {
				if n.ID != id {
					return true
				}
				n.ActiveState = name
				return false
			})
		}
		root = deep
	}
	cp.Root = &root
	return &cp
}

// activeStateOf 返回"当前画布上正在生效"的状态定义（预览优先，其次文档），
// 供检查器显示与 U-203 的"改到状态里"使用。
func (c *Controller) activeStateOf(pageID, nodeID string) (document.NodeState, string, bool) {
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return document.NodeState{}, "", false
	}
	pv := c.previewOf(pageID)
	if nodeID == "" {
		name := pv.Page
		if name == "" {
			name = page.ActiveState
		}
		if name == "" {
			return document.NodeState{}, "", false
		}
		st, found := stateIn(page.States, name)
		return st, name, found
	}
	node, ok := page.FindNode(nodeID)
	if !ok {
		return document.NodeState{}, "", false
	}
	name := pv.Nodes[nodeID]
	if name == "" {
		name = node.ActiveState
	}
	if name == "" {
		return document.NodeState{}, "", false
	}
	st, found := stateIn(node.States, name)
	return st, name, found
}
