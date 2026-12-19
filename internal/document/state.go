package document

// 动态面板状态解析。
//
// 一个容器或页面可以定义多个命名状态（default / empty / loading / error …）。
// 状态只描述"与默认相比的差异"：`Visible` 列出该状态下可见的直接子节点，
// `Text` 覆盖当前文案。因此切换状态不需要复制整棵子树，画布与协议读取时
// 统一经本文件的辅助函数求值，避免各处各写一套判断。

// NodeView 是"考虑当前动态状态之后"的节点视图。
//
// Node 是原始节点（只读）；Children 是当前状态可见的直接子节点；
// Text 是覆盖文案（为空表示沿用 Props）；State 命中的状态定义（可能为零值）。
type NodeView struct {
	Node     *Node
	Children []*Node
	Text     string
	State    NodeState
	Stateful bool
}

// EffectiveNodeView 求出节点在当前激活状态下的可见子节点与覆盖文案。
func EffectiveNodeView(n *Node) NodeView {
	view := NodeView{Node: n}
	if n == nil {
		return view
	}
	state, ok := nodeActiveState(n)
	view.State = state
	view.Stateful = ok
	if ok && state.Text != "" {
		view.Text = state.Text
	}
	view.Children = visibleChildren(n, state, ok)
	return view
}

// VisibleChildren 返回节点在当前状态下可见的直接子节点。
//
// 状态未命中、或状态的 Visible 为空时，返回全部直接子节点（沿用默认）。
func VisibleChildren(n *Node) []*Node {
	if n == nil {
		return nil
	}
	state, ok := nodeActiveState(n)
	return visibleChildren(n, state, ok)
}

// EffectiveText 返回节点在当前状态下覆盖的文案；没有覆盖时返回空串。
//
// 调用方应把它当作"优先级最高的文案"：空串表示"没有覆盖，沿用默认"。
func EffectiveText(n *Node) string {
	if n == nil {
		return ""
	}
	state, ok := nodeActiveState(n)
	if !ok {
		return ""
	}
	return state.Text
}

// ActivePageState 返回页面当前激活的状态定义。
func ActivePageState(p *Page) (NodeState, bool) {
	if p == nil || p.ActiveState == "" {
		return NodeState{}, false
	}
	return findState(p.States, p.ActiveState)
}

// ActiveNodeState 返回节点当前激活的状态定义。
func ActiveNodeState(n *Node) (NodeState, bool) {
	if n == nil {
		return NodeState{}, false
	}
	return nodeActiveState(n)
}

// ── 内部 ────────────────────────────────────────────────────────────────────

func nodeActiveState(n *Node) (NodeState, bool) {
	if n == nil || n.ActiveState == "" {
		return NodeState{}, false
	}
	return findState(n.States, n.ActiveState)
}

func findState(states []NodeState, name string) (NodeState, bool) {
	if name == "" {
		return NodeState{}, false
	}
	for _, s := range states {
		if s.Name == name {
			return s, true
		}
	}
	return NodeState{}, false
}

// visibleChildren 按状态过滤直接子节点，顺序沿用原文档顺序。
//
// 两种过滤互为镜像，且 Visible 优先（命令层保证两者不同时非空）：
//   - Visible 非空：**白名单**，只显示列出的；
//   - Hidden 非空：**黑名单**，隐藏列出的，其余照常显示；
//   - 两者都空：全部显示（沿用默认）。
func visibleChildren(n *Node, state NodeState, stateful bool) []*Node {
	if n == nil {
		return nil
	}
	if !stateful || (len(state.Visible) == 0 && len(state.Hidden) == 0) {
		return n.Children
	}
	if len(state.Visible) > 0 {
		allow := make(map[string]struct{}, len(state.Visible))
		for _, id := range state.Visible {
			allow[id] = struct{}{}
		}
		out := make([]*Node, 0, len(state.Visible))
		for _, c := range n.Children {
			if _, ok := allow[c.ID]; ok {
				out = append(out, c)
			}
		}
		return out
	}
	deny := make(map[string]struct{}, len(state.Hidden))
	for _, id := range state.Hidden {
		deny[id] = struct{}{}
	}
	out := make([]*Node, 0, len(n.Children))
	for _, c := range n.Children {
		if _, hidden := deny[c.ID]; hidden {
			continue
		}
		out = append(out, c)
	}
	return out
}
