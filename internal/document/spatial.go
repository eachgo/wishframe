package document

// 方位标签常量。这些标签是智能体与人类共享的"相对位置语言"：与其倾倒绝对
// 坐标，不如直接说"顶部工具栏""左侧边栏"，既省 token 又不会因缩放失真。
const (
	SpatialFullPage     = "full-page"
	SpatialTopBar       = "top-bar"
	SpatialBottomBar    = "bottom-bar"
	SpatialLeftSidebar  = "left-sidebar"
	SpatialRightSidebar = "right-sidebar"
	SpatialUnknown      = "unknown"

	SpatialTopLeft      = "top-left"
	SpatialTopCenter    = "top-center"
	SpatialTopRight     = "top-right"
	SpatialCenterLeft   = "center-left"
	SpatialCenter       = "center"
	SpatialCenterRight  = "center-right"
	SpatialBottomLeft   = "bottom-left"
	SpatialBottomCenter = "bottom-center"
	SpatialBottomRight  = "bottom-right"
)

// 方位判定阈值。宽/高比例都相对 viewport 计算，因此与缩放无关。
const (
	hintFullPageInset = 0.05 // 距页面边缘小于 5% 视为贴边
	hintBarEdgeSnap   = 0.1  // 横条/侧栏贴边容差
	hintBarSpanMax    = 0.25 // 横条在高度方向最多占 25%
	hintBarWidthMin   = 0.6  // 横条在宽度方向至少占 60%
	hintSideSpanMax   = 0.3  // 侧栏在宽度方向最多占 30%
	hintSideHeightMin = 0.6  // 侧栏在高度方向至少占 60%
	hintThird         = 1.0 / 3.0
)

// SpatialHint 根据矩形在视口中的几何占比与中心点，输出稳定的方位标签。
//
// 判定顺序：整页 → 顶部/底部横条 → 左/右侧栏 → 3x3 网格
// （top-left / top-center / top-right / center-left / center / center-right /
// bottom-left / bottom-center / bottom-right）。视口尺寸非法时返回 "unknown"。
func SpatialHint(rect Rect, vp Viewport) string {
	if vp.W <= 0 || vp.H <= 0 {
		return SpatialUnknown
	}
	fx := rect.X / vp.W
	fy := rect.Y / vp.H
	fw := rect.W / vp.W
	fh := rect.H / vp.H

	if fx <= hintFullPageInset && fy <= hintFullPageInset && fw >= 1-2*hintFullPageInset && fh >= 1-2*hintFullPageInset {
		return SpatialFullPage
	}
	if fy <= hintBarEdgeSnap && fh <= hintBarSpanMax && fw >= hintBarWidthMin {
		return SpatialTopBar
	}
	if fy+fh >= 1-hintBarEdgeSnap && fh <= hintBarSpanMax && fw >= hintBarWidthMin {
		return SpatialBottomBar
	}
	if fx <= hintBarEdgeSnap && fw <= hintSideSpanMax && fh >= hintSideHeightMin {
		return SpatialLeftSidebar
	}
	if fx+fw >= 1-hintBarEdgeSnap && fw <= hintSideSpanMax && fh >= hintSideHeightMin {
		return SpatialRightSidebar
	}

	cx := clamp01(fx + fw/2)
	cy := clamp01(fy + fh/2)
	col := SpatialCenter
	switch {
	case cx < hintThird:
		col = "left"
	case cx > 2*hintThird:
		col = "right"
	}
	switch {
	case cy < hintThird:
		return "top-" + col
	case cy > 2*hintThird:
		return "bottom-" + col
	}
	switch col {
	case "left":
		return SpatialCenterLeft
	case "right":
		return SpatialCenterRight
	}
	return SpatialCenter
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}

// PageSummary 是 Context-Efficient 概览里的一页。
type PageSummary struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Viewport        Viewport `json:"viewport"`
	NodeCount       int      `json:"node_count"`
	AnnotationCount int      `json:"annotation_count"`
	ActiveState     string   `json:"active_state,omitempty"`
	// States 是该页定义过的动态状态明细（写入 set_state 后可读回核对）。
	States []StateSummary `json:"states,omitempty"`
}

// StateSummary 是一个动态状态的只读明细（让智能体写入后能读回验证）。
//
//	Visible 是该状态下**可见的直接子节点 ID 白名单**：为空表示"不限制，全部可见"，
//	不是"全部隐藏"——这正是 wf schema 里 state.visible 的语义。
type StateSummary struct {
	Name    string   `json:"name"`
	Text    string   `json:"text,omitempty"`
	Visible []string `json:"visible,omitempty"`
	// Hidden 是排除名单（与 Visible 互斥，二者都空表示全部显示）。
	Hidden []string `json:"hidden,omitempty"`
	// Active 标记它是不是当前激活（或 GUI 正在预览）的那一条。
	Active bool `json:"active,omitempty"`
}

// StateSummaries 把一个节点（或页面，传 nil）的状态列成只读明细。
func StateSummaries(states []NodeState, active string) []StateSummary {
	if len(states) == 0 {
		return nil
	}
	out := make([]StateSummary, 0, len(states))
	for _, st := range states {
		out = append(out, StateSummary{
			Name:    st.Name,
			Text:    st.Text,
			Visible: append([]string(nil), st.Visible...),
			Hidden:  append([]string(nil), st.Hidden...),
			Active:  active != "" && st.Name == active,
		})
	}
	return out
}

// Summary 是 doc.summary 原语的返回体：全局概览而非全量坐标。
type Summary struct {
	SchemaVersion       string        `json:"schema_version"`
	Revision            int64         `json:"revision"`
	Title               string        `json:"title"`
	DesignRefs          []string      `json:"design_refs,omitempty"`
	PageCount           int           `json:"page_count"`
	NodeCount           int           `json:"node_count"`
	AnnotationCount     int           `json:"annotation_count"`
	OpenAnnotationCount int           `json:"open_annotation_count"`
	Pages               []PageSummary `json:"pages"`
}

// BuildSummary 汇总文档级信息（修订号、页面清单、视口、外部设计引用、
// 未解决批注数），供智能体在一次调用里掌握整体结构。
func BuildSummary(doc *Document) Summary {
	if doc == nil {
		return Summary{SchemaVersion: SchemaVersion}
	}
	sum := Summary{
		SchemaVersion:   doc.SchemaVersion,
		Revision:        doc.Revision,
		Title:           doc.Meta.Title,
		DesignRefs:      append([]string(nil), doc.Meta.DesignRefs...),
		PageCount:       len(doc.Pages),
		AnnotationCount: len(doc.Annotations),
		Pages:           make([]PageSummary, 0, len(doc.Pages)),
	}
	perNode := make(map[string]int, len(doc.Annotations))
	for _, a := range doc.Annotations {
		if a.Status == StatusOpen {
			sum.OpenAnnotationCount++
		}
		if a.Target.NodeID != "" {
			perNode[a.Target.NodeID]++
		}
	}
	for i := range doc.Pages {
		page := &doc.Pages[i]
		ps := PageSummary{
			ID:          page.ID,
			Name:        page.Name,
			Viewport:    page.Viewport,
			ActiveState: page.ActiveState,
			States:      StateSummaries(page.States, page.ActiveState),
		}
		WalkNodes(page.Root, func(n *Node) bool {
			ps.NodeCount++
			ps.AnnotationCount += perNode[n.ID]
			return true
		})
		sum.NodeCount += ps.NodeCount
		sum.Pages = append(sum.Pages, ps)
	}
	return sum
}

// TreeNode 是 page.tree 原语输出的精简节点：只带一层级、几何与派生的方位标签，
// 不倾倒完整 props，避免上下文被细节淹没。
type TreeNode struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Kind NodeKind `json:"kind"`
	// Rect 是声明的几何。
	Rect Rect `json:"rect"`
	// AbsRect 是节点在页面坐标系里的绝对矩形（ComputePageLayout 的结果），
	// 与父相对声明坐标 rect 区分清楚。
	AbsRect *Rect `json:"abs_rect,omitempty"`
	// ComputedRect 是布局求解后的实际落点，只在它与声明值不同时出现，
	// 让智能体一次读取就能确认"写的位置"与"画出来的位置"。
	ComputedRect *Rect `json:"computed_rect,omitempty"`
	// LayoutMode 是该节点声明过的排布模式（free/row/column/grid），
	// 没有 layout 时省略。
	LayoutMode      LayoutMode `json:"layout_mode,omitempty"`
	SpatialHint     string     `json:"spatial_hint"`
	AnnotationCount int        `json:"annotation_count,omitempty"`
	// ActiveState 是该节点当前激活的状态名；States 是它定义过的状态明细。
	ActiveState string         `json:"active_state,omitempty"`
	States      []StateSummary `json:"states,omitempty"`
	Children    []TreeNode     `json:"children,omitempty"`
}

// BuildPageTree 把页面渲染成带方位标签的精简语义树。
//
// 方位标签基于自动布局（含百分比/锚点定位）的计算结果，因此 row/column/grid
// 或 overlay 子节点的"top-left / bottom-bar"描述与画布上看到的位置一致；
// rect 字段仍然是声明的几何，缺省时与计算结果相同。
// 批注计数统计所有绑定到该节点的批注（含已 resolved）；
// 未解决数量见 Summary.OpenAnnotationCount。
func BuildPageTree(page *Page, anns []Annotation) TreeNode {
	if page == nil {
		return TreeNode{Kind: KindContainer, SpatialHint: SpatialUnknown}
	}
	rects := ComputePageLayout(page)
	perNode := make(map[string]int, len(anns))
	for _, a := range anns {
		if a.Target.NodeID != "" {
			perNode[a.Target.NodeID]++
		}
	}
	var convert func(n *Node) TreeNode
	convert = func(n *Node) TreeNode {
		hintRect := n.Rect
		var computedRect *Rect
		if computed, ok := rects[n.ID]; ok {
			hintRect = computed
			if !computed.Equal(n.Rect) {
				c := computed
				computedRect = &c
			}
		}
		mode := LayoutMode("")
		if n.Layout != nil {
			mode = n.Layout.Mode
		}
		abs := hintRect
		tn := TreeNode{
			ID:              n.ID,
			Name:            n.Name,
			Kind:            n.Kind,
			Rect:            n.Rect,
			AbsRect:         &abs,
			ComputedRect:    computedRect,
			LayoutMode:      mode,
			SpatialHint:     SpatialHint(hintRect, page.Viewport),
			AnnotationCount: perNode[n.ID],
			ActiveState:     n.ActiveState,
			States:          StateSummaries(n.States, n.ActiveState),
		}
		if len(n.Children) > 0 {
			tn.Children = make([]TreeNode, len(n.Children))
			for i, c := range n.Children {
				tn.Children[i] = convert(c)
			}
		}
		return tn
	}
	if page.Root == nil {
		return TreeNode{
			ID:          page.ID,
			Name:        page.Name,
			Kind:        KindContainer,
			Rect:        Rect{W: page.Viewport.W, H: page.Viewport.H},
			SpatialHint: SpatialHint(Rect{W: page.Viewport.W, H: page.Viewport.H}, page.Viewport),
		}
	}
	return convert(page.Root)
}
