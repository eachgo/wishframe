package bridge

import "github.com/eachgo/wishframe/internal/document"

// page.tree 的客户端侧过滤（wf tree --depth/--kind 与 MCP wishframe_tree 共用）。
//
// 过滤放在"拿到整棵树之后"而不是在服务端：读取接口只有一份实现，
// 两个外壳各自决定要不要裁剪，语义因此不会分叉。

// TrimTreeDepth 把树裁到指定深度：depth<=0 只留根节点，depth=1 留根与直接子节点。
func TrimTreeDepth(n document.TreeNode, depth int) document.TreeNode {
	if depth <= 0 {
		n.Children = nil
		return n
	}
	for i := range n.Children {
		n.Children[i] = TrimTreeDepth(n.Children[i], depth-1)
	}
	return n
}

// FilterTreeKind 只保留指定 kind 的节点：命中节点的整棵子树照常展开，
// 未命中的节点只作为通往命中后代的路径保留。
func FilterTreeKind(n document.TreeNode, kind document.NodeKind) document.TreeNode {
	if kind == "" {
		return n
	}
	if n.Kind == kind {
		return n
	}
	kept := make([]document.TreeNode, 0, len(n.Children))
	for _, c := range n.Children {
		f := FilterTreeKind(c, kind)
		if f.Kind == kind || len(f.Children) > 0 {
			kept = append(kept, f)
		}
	}
	n.Children = kept
	return n
}
