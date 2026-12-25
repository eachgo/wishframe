package render

import (
	"math"
	"sort"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// Scene 是一页线框的**与后端无关**的绘制列表（Display List / IR）。
//
// 为什么需要它：SVG 快照与 GUI 画布原本各写一套"21 种控件怎么摆"，任何一次
// 微调都要改两处，漏一处就是"画布和快照长得不一样"。现在排版只在
// BuildPageScene 里写一次，两个后端只负责把 DrawOp 翻译成各自的绘图调用。
//
// 约定：
//   - 所有坐标都是**画布绝对坐标**（页面左上角为原点），与
//     document.ComputePageLayout 的结果同一坐标空间。缩放与视口平移只由后端
//     在绘制时换算，Scene 里不出现 zoom。
//   - 颜色是语义令牌（ColorToken），后端各自映射到自己的调色板（SVG 用浅色
//     纸面色值，GUI 用 mygo 主题色，因此深浅主题切换由主题决定）。
//   - 文字已在 Scene 里按 document.WrapLines / fitText 折行与截断，后端只需
//     原样画出这些行；这样"画出来几行""有没有省略号"两端必然一致。

// ColorToken 是语义颜色令牌。空值表示"不画"。
type ColorToken string

// 颜色令牌。后端负责映射成具体色值。
const (
	ColorNone        ColorToken = ""
	ColorPaper       ColorToken = "paper"        // 页面/控件纸面
	ColorBackdrop    ColorToken = "backdrop"     // 画布底色（页面之外的粘贴板）
	ColorFillSoft    ColorToken = "fill_soft"    // 最淡的填充（容器、标题带）
	ColorFill        ColorToken = "fill"         // 中等填充（工具栏、表头）
	ColorFillFirm    ColorToken = "fill_firm"    // 更实的填充（分隔线加强）
	ColorInk         ColorToken = "ink"          // 常规边框/次要线条
	ColorInkStrong   ColorToken = "ink_strong"   // 强边框、手柄、表头分隔
	ColorText        ColorToken = "text"         // 正文
	ColorMuted       ColorToken = "muted"        // 次要文字
	ColorAccent      ColorToken = "accent"       // 强调（选中、标尺指示）
	ColorBadge       ColorToken = "badge"        // 批注角标底
	ColorRowStripe   ColorToken = "row_stripe"   // 表格斑马纹
	ColorRowSelected ColorToken = "row_selected" // 表格选中行
	ColorWarn        ColorToken = "warn"         // 警告
	ColorOnBadge     ColorToken = "on_badge"     // 角标上的文字（压在白底上）
)

// ColorHex 是 SVG 后端使用的色值（浅色纸面，便于直接打开肉眼验收）。
func ColorHex(t ColorToken) string {
	switch t {
	case ColorPaper:
		return colPaper
	case ColorBackdrop:
		return colBackdrop
	case ColorFillSoft:
		return colFillSoft
	case ColorFill:
		return colFill
	case ColorFillFirm:
		return "#dcdce2"
	case ColorInk:
		return colInk
	case ColorInkStrong:
		return colInkStrong
	case ColorText:
		return colText
	case ColorMuted:
		return colMuted
	case ColorAccent:
		return colAccent
	case ColorBadge:
		return colBadge
	case ColorRowStripe:
		return colRowStripe
	case ColorRowSelected:
		return colRowSelected
	case ColorWarn:
		return colWarn
	case ColorOnBadge:
		return "#ffffff"
	}
	return ""
}

// 排版常量（画布坐标，与两个后端共用）。
const (
	SceneTitleBarH  = 28.0 // modal 标题栏
	SceneTabH       = 26.0 // tabs 标签栏
	SceneRowH       = 24.0 // 列表/表格/树的行高
	SceneTableHeadH = 26.0 // 表格表头
	SceneCheckBox   = 14.0 // 勾选框边长
	SceneBadgeR     = 8.0  // 批注角标半径
	SceneLinkBadgeR = 5.5  // 页面跳转角标半径
)

// 与既有实现保持同名，避免内部调用点大改。
const (
	titleBarH  = SceneTitleBarH
	tabH       = SceneTabH
	rowH       = SceneRowH
	tableHeadH = SceneTableHeadH
	checkBox   = SceneCheckBox
	badgeR     = SceneBadgeR
	linkBadgeR = SceneLinkBadgeR
)

// OpKind 是绘制原语类型。
type OpKind uint8

const (
	// OpBeginNode / OpEndNode 标记一个节点的绘制范围：SVG 后端在它们之间开
	// <g id data-node-id data-kind>，GUI 后端忽略（它自己管理选中框等覆盖层）。
	OpBeginNode OpKind = iota
	OpEndNode
	OpRect
	OpLine
	OpCircle
	OpPolygon
	OpText
	OpIcon
	OpPushClip
	OpPopClip
)

// Point 是画布坐标里的一个点。
type Point struct{ X, Y float64 }

// TextAlign 是水平对齐方式。
type TextAlign uint8

const (
	AlignLeft TextAlign = iota
	AlignCenter
	AlignRight
)

// DrawOp 是一条绘制指令。字段按 Kind 取用子集，未用到的保持零值。
//
// 用单个结构体而不是接口：两个后端都是"遍历 + switch"，一个结构体让序列化与
// 消费都更直白，也避免每加一种原语就多一个类型断言。
type DrawOp struct {
	Kind OpKind

	// OpBeginNode / OpEndNode
	NodeID   string
	NodeKind document.NodeKind
	Name     string
	// NodeRect 是 BeginNode 携带的最终矩形（后端画批注角标时要用）。
	NodeRect document.Rect

	// OpRect / OpText / OpIcon / OpPushClip
	Rect document.Rect

	// OpLine
	X1, Y1, X2, Y2 float64

	// OpCircle
	CX, CY, R float64

	// OpPolygon
	Points []Point
	Closed bool

	// 样式
	Fill        ColorToken
	Stroke      ColorToken
	StrokeWidth float64
	Radius      float64
	Dashed      bool

	// OpText：Text 已由 Scene 折行/截断，后端原样画一行。
	Text   string
	Size   float64
	Weight int
	Align  TextAlign

	// OpIcon
	Icon string
}

// Scene 是一页的绘制列表。
type Scene struct {
	Width, Height float64
	Ops           []DrawOp
}

// BuildOptions 是 BuildPageScene 的输入选项。
type BuildOptions struct {
	// Rects 覆盖节点矩形（节点 ID → 画布绝对坐标）。为空时内部调用
	// document.ComputePageLayout。GUI 用它传入"自动布局结果 + 拖拽草稿覆盖"。
	Rects map[string]document.Rect
	// IncludePageBg 为真时在开头画纸面底色与页面边框（SVG 需要；GUI 自己画）。
	IncludePageBg bool
	// Annotations / ShowAnnotations 是批注角标输入。Scene 本身不画角标
	// （两个后端的角标规则不同：快照按批注列表顺序编号，画布显示未解决计数），
	// 但会把这个节点是否有未解决批注带上，供后端决定。
	Annotations     []document.Annotation
	ShowAnnotations bool
}

// sceneBuilder 累积绘制指令，并屏蔽尺寸非法的图元。
type sceneBuilder struct {
	ops []DrawOp
}

func (b *sceneBuilder) add(op DrawOp) { b.ops = append(b.ops, op) }

// BuildPageScene 把一页排布成绘制列表。page 为 nil 时返回空 Scene。
func BuildPageScene(page *document.Page, opts BuildOptions) *Scene {
	if page == nil || page.Root == nil {
		return &Scene{}
	}
	rects := opts.Rects
	if len(rects) == 0 {
		rects = document.ComputePageLayout(page)
	}
	sb := &sceneBuilder{ops: make([]DrawOp, 0, 64)}
	if opts.IncludePageBg {
		sb.add(DrawOp{Kind: OpRect,
			Rect: document.Rect{W: page.Viewport.W, H: page.Viewport.H},
			Fill: ColorPaper, Stroke: ColorInk, StrokeWidth: 1})
	}
	// 页面级 active_state 语义上作用在根容器上：统一经 EffectivePageRoot 求值，
	// 与 GUI 预览、体检共用同一套可见性 / 文本覆盖规则（P1-1）。
	buildNode(sb, document.EffectivePageRoot(page), rects)
	return &Scene{Width: page.Viewport.W, Height: page.Viewport.H, Ops: sb.ops}
}

// buildNode 先发 BeginNode，再画本体与子节点，最后发 EndNode。
func buildNode(sb *sceneBuilder, n *document.Node, rects map[string]document.Rect) {
	if n == nil {
		return
	}
	r := n.Rect
	if c, ok := rects[n.ID]; ok {
		r = c
	}
	sb.add(DrawOp{Kind: OpBeginNode, NodeID: n.ID, NodeKind: n.Kind, Name: n.Name, NodeRect: r})
	if r.W > 0.5 && r.H > 0.5 {
		drawKindOps(sb, n, r)
	}
	children := document.VisibleChildren(n)
	clipped := n.Layout != nil && n.Layout.Clip && r.W > 0.5 && r.H > 0.5
	if clipped {
		sb.add(DrawOp{Kind: OpPushClip, NodeID: n.ID, Rect: r})
	}
	for _, c := range children {
		buildNode(sb, c, rects)
	}
	if clipped {
		sb.add(DrawOp{Kind: OpPopClip})
	}
	// 页面跳转角标画在子节点之后：它是"这个部件可点"的提示，不该被自己的
	// 内容盖住。只有真的写了 link_page 才画，没有跳转的文档输出零漂移。
	if r.W > 2*SceneLinkBadgeR && r.H > 2*SceneLinkBadgeR {
		if _, ok := nodeLinkPage(n); ok {
			drawLinkBadge(sb, r)
		}
	}
	sb.add(DrawOp{Kind: OpEndNode, NodeID: n.ID, NodeKind: n.Kind, Name: n.Name, NodeRect: r})
}

// nodeLinkPage 返回节点的跳转目标页面 ID（没写就是 false）。
func nodeLinkPage(n *document.Node) (string, bool) {
	if n == nil || n.Props == nil {
		return "", false
	}
	link := strings.TrimSpace(n.Props.LinkPage)
	return link, link != ""
}

// drawLinkBadge 在节点右上角画一枚克制的跳转角标：accent 实心圆 + 白色小箭头。
//
// 刻意不做成"鼠标手型 + 下划线"那种重提示：线框稿里满屏的跳转会让画面变吵，
// 一枚 11px 的角标既能被看见，也不遮挡正文（正文从 r.X+内边距 起笔）。
func drawLinkBadge(sb *sceneBuilder, r document.Rect) {
	cx := r.X + r.W - linkBadgeR - 3
	cy := r.Y + linkBadgeR + 3
	sb.circle(cx, cy, linkBadgeR, ColorAccent, ColorNone, 0)
	// 箭头 ">"：两段折线，笔画宽度 1.4，白色，压在同一枚圆心上。
	sb.polyline([]Point{
		{X: cx - 1.6, Y: cy - 2.4},
		{X: cx + 1.4, Y: cy},
		{X: cx - 1.6, Y: cy + 2.4},
	}, ColorNone, ColorOnBadge, 1.4)
}

// ── 21 种控件的排版 ─────────────────────────────────────────────────────────

func drawKindOps(sb *sceneBuilder, n *document.Node, r document.Rect) {
	props := n.Props
	if props == nil {
		props = &document.NodeProps{}
	}
	name := n.Name
	override := document.EffectiveText(n)

	switch n.Kind {
	case document.KindContainer:
		sb.rect(r, ColorFillSoft, ColorInk, 1, 0, false)
		// 有子节点的纯布局容器不画内部名字（那 9px 小字会和内容抢空间）；
		// 空容器留一个淡灰占位名，方便在画布上认出它。
		// 状态覆盖文案优先：它说的就是"这个容器此刻该显示什么"。
		if override != "" {
			nameTag(sb, override, r)
		} else if len(document.VisibleChildren(n)) == 0 {
			nameTag(sb, name, r)
		}

	case document.KindSplitPane:
		sb.rect(r, ColorFillSoft, ColorInk, 1, 0, false)
		splitPaneOps(sb, props, r)
		// 分栏本身没有文字：状态覆盖文案落在左上角的分栏标签上。
		if override != "" {
			nameTag(sb, override, r)
		}

	case document.KindTabs:
		tabsOps(sb, props, name, r, override)

	case document.KindModal:
		sb.rect(r, ColorPaper, ColorInkStrong, 2, 0, false)
		modalOps(sb, n, props, name, r, override)

	case document.KindButton:
		if props.Disabled {
			sb.rect(r, ColorFillSoft, ColorInk, 1, 2, true)
		} else {
			sb.rect(r, ColorFill, ColorInkStrong, 1, 2, false)
		}
		buttonContentOps(sb, props, r, firstNonEmpty(override, props.Label, name))

	case document.KindInput:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		sb.text(firstNonEmpty(override, props.Placeholder, props.Text, props.Label),
			document.Rect{X: r.X + 8, Y: r.Y, W: r.W - 16, H: r.H}, 12, 400, ColorMuted, AlignLeft)

	case document.KindTextarea:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		sb.wrapped(firstNonEmpty(override, props.Placeholder, props.Text, props.Label),
			document.Rect{X: r.X + 8, Y: r.Y + 5, W: r.W - 16, H: r.H - 10}, 12, 400, ColorMuted, AlignLeft)
		// 右下角的缩放斜纹，暗示这是可拖拽的文本域。
		g := checkBox / 2
		for i := 0; i < 3; i++ {
			sb.line(r.X+r.W-g*float64(i+1), r.Y+r.H-1.5, r.X+r.W-1.5, r.Y+r.H-g*float64(i+1), 1, ColorInk, false)
		}

	case document.KindCheckbox:
		box := math.Min(checkBox, r.H)
		br := document.Rect{X: r.X, Y: r.Y + (r.H-box)/2, W: box, H: box}
		sb.rect(br, ColorPaper, ColorInkStrong, 1, 0, false)
		if props.Checked {
			sb.polyline([]Point{
				{X: br.X + box*0.18, Y: br.Y + box*0.55},
				{X: br.X + box*0.42, Y: br.Y + box*0.80},
				{X: br.X + box*0.85, Y: br.Y + box*0.20},
			}, ColorNone, ColorInkStrong, 1.8)
		}
		sb.text(firstNonEmpty(override, props.Label, name),
			document.Rect{X: r.X + box + 6, Y: r.Y, W: r.W - box - 6, H: r.H}, 12, 400, ColorText, AlignLeft)

	case document.KindToggle:
		th := math.Min(20, r.H)
		tw := math.Min(th*1.75, r.W)
		tr := document.Rect{X: r.X, Y: r.Y + (r.H-th)/2, W: tw, H: th}
		fill := ColorFill
		if props.Checked {
			fill = ColorInkStrong
		}
		sb.rect(tr, fill, ColorInkStrong, 1, th/2, false)
		kd := math.Max(1, th-4)
		kx := tr.X + 2
		if props.Checked {
			kx = tr.X + tr.W - kd - 2
		}
		sb.rect(document.Rect{X: kx, Y: tr.Y + 2, W: kd, H: kd}, ColorPaper, ColorInkStrong, 1, kd/2, false)
		if label := firstNonEmpty(override, props.Label, name); label != "" {
			sb.text(label, document.Rect{X: tr.X + tr.W + 8, Y: r.Y, W: r.W - tr.W - 8, H: r.H},
				12, 400, ColorText, AlignLeft)
		}

	case document.KindSelect:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		sb.text(firstNonEmpty(override, props.Label, props.Placeholder),
			document.Rect{X: r.X + 8, Y: r.Y, W: r.W - 16, H: r.H}, 12, 400, ColorText, AlignLeft)
		cx, cy := r.X+r.W-14, r.Y+r.H/2
		sb.line(cx-4, cy-2, cx, cy+2, 1.4, ColorInkStrong, false)
		sb.line(cx, cy+2, cx+4, cy-2, 1.4, ColorInkStrong, false)

	case document.KindText:
		sb.wrapped(firstNonEmpty(override, props.Text, props.Label, name), r,
			document.ResolvedFontSize(n.Kind, props), document.ResolvedFontWeight(props), ColorText, AlignLeft)

	case document.KindToolbar:
		sb.rect(r, ColorFill, ColorInk, 1, 0, false)
		toolbarOps(sb, props, r, override)

	case document.KindStatusbar:
		sb.rect(r, ColorFill, ColorInk, 1, 0, false)
		statusbarOps(sb, props, r, override)

	case document.KindBreadcrumb:
		breadcrumbOps(sb, props, r, override)

	case document.KindList:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		listOps(sb, props, r, override)

	case document.KindTable:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		tableOps(sb, props, r, override)

	case document.KindTree:
		sb.rect(r, ColorPaper, ColorInk, 1, 0, false)
		treeOps(sb, props, r, override)

	case document.KindSegmented:
		segmentedOps(sb, props, r, override)

	case document.KindSlider:
		sliderOps(sb, props, r, override)

	case document.KindCard:
		cardOps(sb, n, r, firstNonEmpty(override, props.Label, name))

	case document.KindPlaceholder:
		placeholderOps(sb, props, r, firstNonEmpty(override, props.Label, name))

	default:
		// 未知 kind 走"通用占位"：虚线框 + 名字，保证画得出来。
		sb.rect(r, ColorFillSoft, ColorInk, 1, 0, true)
		sb.text(firstNonEmpty(override, props.Label, name),
			document.Rect{X: r.X + 6, Y: r.Y, W: r.W - 12, H: r.H}, 11, 400, ColorMuted, AlignLeft)
	}
}

// withFirstOverride 把覆盖文案换进列表的第一项（不修改调用方切片）。
func withFirstOverride(items []string, override string) []string {
	if override == "" || len(items) == 0 {
		return items
	}
	out := append([]string(nil), items...)
	out[0] = override
	return out
}

// ── 各控件的细节 ────────────────────────────────────────────────────────────

func nameTag(sb *sceneBuilder, name string, r document.Rect) {
	if name == "" || r.W < 40 {
		return
	}
	sb.text(name, document.Rect{X: r.X + 3, Y: r.Y + 1, W: r.W - 6, H: 11}, 9, 400, ColorMuted, AlignLeft)
}

func splitPaneOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect) {
	ratio := props.Ratio
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.3
	}
	var x, y float64
	horizontal := props.Direction == "vertical"
	if horizontal {
		y = r.Y + r.H*ratio
		x = r.X + r.W/2
		sb.line(r.X, y, r.X+r.W, y, 1, ColorInkStrong, false)
	} else {
		x = r.X + r.W*ratio
		y = r.Y + r.H/2
		sb.line(x, r.Y, x, r.Y+r.H, 1, ColorInkStrong, false)
	}
	grip := document.Rect{X: x - 8, Y: y - 8, W: 16, H: 16}
	sb.rect(grip, ColorPaper, ColorInkStrong, 1, 2, false)
	for i := -1.0; i <= 1; i++ {
		if horizontal {
			sb.line(x-3, y+i*2.5, x+3, y+i*2.5, 1, ColorInkStrong, false)
		} else {
			sb.line(x+i*2.5, y-3, x+i*2.5, y+3, 1, ColorInkStrong, false)
		}
	}
}

func tabsOps(sb *sceneBuilder, props *document.NodeProps, name string, r document.Rect, override string) {
	tabs := props.Items
	if len(tabs) == 0 {
		tabs = []string{firstNonEmpty(props.ActiveTab, "Tab 1"), "Tab 2"}
	}
	barH := math.Min(tabH, r.H)
	sb.rect(document.Rect{X: r.X, Y: r.Y + barH, W: r.W, H: r.H - barH}, ColorFillSoft, ColorInk, 1, 0, false)
	active := props.ActiveTab
	if active == "" {
		active = tabs[0]
	}
	x := r.X + 1
	drew := false
	for _, label := range tabs {
		on := label == active
		// 覆盖文案落在**激活**的那个标签上（状态切换时人看到的是当前页签）。
		if on && override != "" {
			label = override
		}
		w := document.TextWidthPx(label, 11) + 20
		if x+w > r.X+r.W-1 {
			break
		}
		tabRect := document.Rect{X: x, Y: r.Y + 1, W: w, H: barH - 1}
		if on {
			sb.rect(tabRect, ColorPaper, ColorInk, 1, 0, false)
			// 抹掉激活标签的下边框，让它与内容区连通。
			sb.line(tabRect.X+1, tabRect.Y+tabRect.H, tabRect.X+tabRect.W-1, tabRect.Y+tabRect.H, 1.5, ColorPaper, false)
		} else {
			sb.rect(tabRect, ColorFillSoft, ColorNone, 0, 0, false)
			sb.line(tabRect.X+tabRect.W, tabRect.Y, tabRect.X+tabRect.W, tabRect.Y+tabRect.H, 1, ColorInk, false)
		}
		weight := 400
		if on {
			weight = 600
		}
		sb.textAligned(label, tabRect, 11, weight, ColorText, AlignCenter)
		x += w
		drew = true
	}
	if !drew && name != "" {
		sb.textAligned(name, r, 11, 400, ColorMuted, AlignCenter)
	}
}

func modalOps(sb *sceneBuilder, n *document.Node, props *document.NodeProps, name string, r document.Rect, override string) {
	barH := document.CaptionHeight(n)
	if barH <= 0 {
		barH = math.Min(titleBarH, r.H)
	}
	bar := document.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	sb.rect(bar, ColorFill, ColorNone, 0, 0, false)
	sb.line(r.X, r.Y+barH, r.X+r.W, r.Y+barH, 1, ColorInkStrong, false)
	title := firstNonEmpty(override, props.Label, name, "Dialog")
	weight := 600
	if props.FontWeight != "" {
		weight = document.FontWeightValue(props.FontWeight)
	}
	sb.text(title, document.Rect{X: bar.X + 10, Y: bar.Y, W: bar.W - 40, H: barH},
		document.ResolvedFontSize(n.Kind, props), weight, ColorText, AlignLeft)
	// 右上角的关闭叉。
	cx, cy := r.X+r.W-14, r.Y+barH/2
	d := math.Min(4, barH/3)
	sb.line(cx-d, cy-d, cx+d, cy+d, 1.4, ColorInkStrong, false)
	sb.line(cx+d, cy-d, cx-d, cy+d, 1.4, ColorInkStrong, false)
}

func buttonContentOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, label string) {
	arrange := props.Arrange
	if arrange == "" {
		arrange = document.ArrangeTextOnly
	}
	inner := document.Rect{X: r.X + 6, Y: r.Y + 3, W: r.W - 12, H: r.H - 6}
	iconSize := math.Min(math.Min(inner.H, inner.W), 16)
	if iconSize < 4 {
		iconSize = math.Min(inner.H, inner.W)
	}
	icon := func(box document.Rect) { sb.icon(props.Icon, box) }
	size := document.ResolvedFontSize(document.KindButton, props)
	weight := buttonWeight(props)
	switch arrange {
	case document.ArrangeIconOnly:
		icon(document.Rect{X: inner.X + (inner.W-iconSize)/2, Y: inner.Y + (inner.H-iconSize)/2, W: iconSize, H: iconSize})
	case document.ArrangeIconLeft:
		box := document.Rect{X: inner.X, Y: inner.Y + (inner.H-iconSize)/2, W: iconSize, H: iconSize}
		icon(box)
		sb.text(label, document.Rect{X: box.X + iconSize + 4, Y: inner.Y, W: inner.W - iconSize - 4, H: inner.H},
			size, weight, ColorText, AlignLeft)
	case document.ArrangeIconTop:
		stack := iconSize + 3 + 14
		top := inner.Y + (inner.H-stack)/2
		box := document.Rect{X: inner.X + (inner.W-iconSize)/2, Y: top, W: iconSize, H: iconSize}
		icon(box)
		sb.textAligned(label, document.Rect{X: inner.X, Y: box.Y + iconSize + 3, W: inner.W, H: 14},
			math.Max(9, size-1), weight, ColorText, AlignCenter)
	default:
		sb.textAligned(label, document.Rect{X: r.X + 6, Y: r.Y, W: r.W - 12, H: r.H}, size, weight, ColorText, AlignCenter)
	}
}

// buttonWeight 是按钮文案的字重：默认 500（比正文略重），可由 font_weight 覆盖。
func buttonWeight(props *document.NodeProps) int {
	if props != nil && props.FontWeight != "" {
		return document.FontWeightValue(props.FontWeight)
	}
	return 500
}

func toolbarOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Action"}
	}
	// 覆盖文案落在第一个按钮上（工具栏的"第一个动作"是它的语义主位）。
	items = withFirstOverride(items, override)
	x := r.X + 6
	h := math.Max(10, r.H-10)
	y := r.Y + (r.H-h)/2
	for _, label := range items {
		w := document.TextWidthPx(label, 11) + 14
		if x+w > r.X+r.W-4 {
			break
		}
		btn := document.Rect{X: x, Y: y, W: w, H: h}
		sb.rect(btn, ColorPaper, ColorInk, 1, 2, false)
		sb.textAligned(label, btn, 11, 400, ColorText, AlignCenter)
		x += w + 6
	}
}

func statusbarOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Ready"}
	}
	// 覆盖文案替换左侧的主状态文本（右侧是计数等次要信息）。
	items = withFirstOverride(items, override)
	right := r.X + r.W - 8
	for i := len(items) - 1; i >= 1; i-- {
		w := document.TextWidthPx(items[i], 10)
		if right-w < r.X+8 {
			break
		}
		sb.text(items[i], document.Rect{X: right - w, Y: r.Y, W: w, H: r.H}, 10, 400, ColorMuted, AlignLeft)
		right -= w + 12
	}
	sb.text(items[0], document.Rect{X: r.X + 8, Y: r.Y, W: right - r.X - 8, H: r.H}, 10, 400, ColorText, AlignLeft)
}

func breadcrumbOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Home", "Section"}
	}
	// 覆盖文案替换最后一节（当前位置）——它的语义主位就是"当前页"。
	if override != "" && len(items) > 0 {
		items = append([]string(nil), items...)
		items[len(items)-1] = override
	}
	x := r.X
	for i, item := range items {
		if i > 0 {
			sb.textAligned("›", document.Rect{X: x, Y: r.Y, W: 14, H: r.H}, 11, 400, ColorMuted, AlignCenter)
			x += 14
		}
		w := document.TextWidthPx(item, 12) + 12
		if x+w > r.X+r.W {
			w = r.X + r.W - x
		}
		if w <= 4 {
			return
		}
		c := ColorMuted
		weight := 400
		if i == len(items)-1 {
			c, weight = ColorText, 600
		}
		sb.text(item, document.Rect{X: x + 4, Y: r.Y, W: w - 8, H: r.H}, 12, weight, c, AlignLeft)
		x += w + 4
	}
}

func listOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Item 1", "Item 2", "Item 3"}
	}
	// 覆盖文案替换第一行。
	items = withFirstOverride(items, override)
	y := r.Y
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		if i%2 == 1 {
			sb.rect(document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, ColorFillSoft, ColorNone, 0, 0, false)
		}
		if i > 0 {
			sb.line(r.X, y, r.X+r.W, y, 1, ColorFill, false)
		}
		sb.text(item, document.Rect{X: r.X + 8, Y: y, W: r.W - 16, H: rowH}, 11, 400, ColorText, AlignLeft)
		y += rowH
	}
}

func tableOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	cols := props.Columns
	if len(cols) == 0 {
		cols = []string{"Column A", "Column B", "Column C"}
	}
	// 覆盖文案落在第一行第一格；没有数据行时落到第一列表头。
	rowOverride := override
	if override != "" && len(props.Items) == 0 {
		cols = append([]string(nil), cols...)
		cols[0] = override
		rowOverride = ""
	}
	widths := document.TableColumnWidths(r.W, len(cols), props.ColumnWidths)
	headH := math.Min(tableHeadH, r.H)
	header := document.Rect{X: r.X, Y: r.Y, W: r.W, H: headH}
	sb.rect(header, ColorFill, ColorNone, 0, 0, false)
	sb.line(r.X, r.Y+headH, r.X+r.W, r.Y+headH, 1, ColorInkStrong, false)
	colX := func(i int) float64 {
		x := r.X
		for j := 0; j < i && j < len(widths); j++ {
			x += widths[j]
		}
		return x
	}
	aligns := columnAligns(props, len(cols))
	for i, name := range cols {
		x, w := colX(i), widths[i]
		sb.text(name, document.Rect{X: x + 6, Y: header.Y, W: w - 12, H: headH}, 11, 600, ColorText, aligns[i])
		if i > 0 {
			sb.line(x, header.Y, x, r.Y+r.H, 1, ColorFill, false)
		}
		sb.line(x, header.Y, x, header.Y+headH, 1, ColorFill, false)
	}

	selected := document.TableSelectedRow(props, len(props.Items))
	y := r.Y + headH
	for row, item := range props.Items {
		if y+rowH > r.Y+r.H {
			break
		}
		switch {
		case row == selected:
			sb.rect(document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, ColorRowSelected, ColorNone, 0, 0, false)
		case row%2 == 1:
			sb.rect(document.Rect{X: r.X, Y: y, W: r.W, H: rowH}, ColorRowStripe, ColorNone, 0, 0, false)
		}
		sb.line(r.X, y, r.X+r.W, y, 1, ColorFill, false)
		weight := 400
		if row == selected {
			weight = 600
		}
		// "|" 分隔单元格；没有分隔符时整行只画在第一列（旧写法兼容）。
		for i, text := range document.TableRowCells(item, len(cols)) {
			if row == 0 && i == 0 && rowOverride != "" {
				text = rowOverride
			}
			sb.text(text, document.Rect{X: colX(i) + 6, Y: y, W: widths[i] - 12, H: rowH},
				11, weight, ColorText, aligns[i])
		}
		y += rowH
	}
	for y+rowH <= r.Y+r.H {
		sb.line(r.X, y, r.X+r.W, y, 1, ColorFill, false)
		y += rowH
	}
}

func treeOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"Root", "Child", "Leaf"}
	}
	// 覆盖文案替换树根那一行。
	items = withFirstOverride(items, override)
	y := r.Y + 2
	for i, item := range items {
		if y+rowH > r.Y+r.H {
			break
		}
		depth := float64(i % 3)
		indent := depth * 14
		if depth > 0 {
			sb.line(r.X+8+indent-7, y, r.X+8+indent-7, y+rowH, 1, ColorFill, false)
		}
		cx, cy := r.X+8+indent, y+rowH/2
		if depth < 2 {
			sb.line(cx, cy-2.5, cx+4, cy, 1.2, ColorInkStrong, false)
			sb.line(cx+4, cy, cx, cy+2.5, 1.2, ColorInkStrong, false)
		}
		sb.text(item, document.Rect{X: cx + 10, Y: y, W: r.X + r.W - (cx + 10) - 6, H: rowH}, 11, 400, ColorText, AlignLeft)
		y += rowH
	}
}

func segmentedOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	items := props.Items
	if len(items) == 0 {
		items = []string{"One", "Two"}
	}
	active := document.ActiveIndexOr(props, len(items), 0)
	radius := math.Min(6, math.Min(r.W, r.H)/2)
	sb.rect(r, ColorFillSoft, ColorInk, 1, radius, false)
	n := float64(len(items))
	vertical := props.Direction == "vertical"
	for i, item := range items {
		var seg document.Rect
		if vertical {
			h := r.H / n
			seg = document.Rect{X: r.X, Y: r.Y + h*float64(i), W: r.W, H: h}
		} else {
			w := r.W / n
			seg = document.Rect{X: r.X + w*float64(i), Y: r.Y, W: w, H: r.H}
		}
		if i == active {
			sb.rect(seg, ColorPaper, ColorInkStrong, 1, radius, false)
		} else if i > 0 {
			if vertical {
				sb.line(seg.X+2, seg.Y, seg.X+seg.W-2, seg.Y, 1, ColorFill, false)
			} else {
				sb.line(seg.X, seg.Y+2, seg.X, seg.Y+seg.H-2, 1, ColorFill, false)
			}
		}
		text := item
		if i == active && override != "" {
			text = override
		}
		weight := 400
		if i == active {
			weight = 600
		}
		sb.textAligned(text, document.Rect{X: seg.X + 4, Y: seg.Y, W: seg.W - 8, H: seg.H}, 11, weight, ColorText, AlignCenter)
	}
}

func sliderOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, override string) {
	minV, maxV := props.Min, props.Max
	if maxV <= minV {
		maxV = minV + 100
	}
	t := (props.Value - minV) / (maxV - minV)
	t = math.Min(math.Max(t, 0), 1)
	label := firstNonEmpty(override, props.Label)
	labelH := 0.0
	if label != "" {
		labelH = 14
		sb.text(label, document.Rect{X: r.X, Y: r.Y, W: r.W, H: labelH}, 11, 400, ColorMuted, AlignLeft)
	}
	if props.Direction == "vertical" {
		tw := math.Min(6, r.W)
		track := document.Rect{X: r.X + (r.W-tw)/2, Y: r.Y + labelH + 4, W: tw, H: math.Max(0, r.H-labelH-8)}
		radius := track.W / 2
		sb.rect(track, ColorFill, ColorInk, 1, radius, false)
		sb.rect(document.Rect{X: track.X, Y: track.Y + track.H*(1-t), W: track.W, H: track.H * t},
			ColorInkStrong, ColorNone, 0, radius, false)
		kd := math.Min(math.Max(track.W+8, 12), math.Max(r.W, 12))
		sb.rect(document.Rect{X: r.X + (r.W-kd)/2, Y: track.Y + track.H*(1-t) - kd/2, W: kd, H: kd},
			ColorPaper, ColorInkStrong, 1, kd/2, false)
		return
	}
	th := math.Min(6, math.Max(2, r.H-labelH))
	track := document.Rect{X: r.X + 2, Y: r.Y + labelH + (r.H-labelH)/2 - 3, W: r.W - 4, H: th}
	radius := track.H / 2
	sb.rect(track, ColorFill, ColorInk, 1, radius, false)
	sb.rect(document.Rect{X: track.X, Y: track.Y, W: track.W * t, H: track.H}, ColorInkStrong, ColorNone, 0, radius, false)
	kd := math.Min(math.Max(track.H+8, 12), math.Max(r.H-labelH, 12))
	sb.rect(document.Rect{X: track.X + track.W*t - kd/2, Y: track.Y + track.H/2 - kd/2, W: kd, H: kd},
		ColorPaper, ColorInkStrong, 1, kd/2, false)
}

func cardOps(sb *sceneBuilder, n *document.Node, r document.Rect, title string) {
	radius := math.Min(6, math.Min(r.W, r.H)/2)
	sb.rect(r, ColorPaper, ColorInkStrong, 1, radius, false)
	barH := document.CaptionHeight(n)
	if title == "" {
		return
	}
	if barH <= 0 {
		// 卡片矮到画不下标题带：不画分隔线，标题内嵌在卡片顶部（V-205）。
		// 与体检同一口径——CaptionHeight 为 0 时它也不检查标题带碰撞。
		inline := math.Min(r.H, 20)
		if inline < 12 {
			return
		}
		weight := 600
		if n.Props != nil && n.Props.FontWeight != "" {
			weight = document.FontWeightValue(n.Props.FontWeight)
		}
		sb.text(title, document.Rect{X: r.X + 8, Y: r.Y + 2, W: math.Max(0, r.W-16), H: inline},
			document.ResolvedFontSize(n.Kind, n.Props), weight, ColorText, AlignLeft)
		return
	}
	bar := document.Rect{X: r.X, Y: r.Y, W: r.W, H: barH}
	sb.rect(bar, ColorFillSoft, ColorNone, 0, radius, false)
	sb.line(r.X+1, r.Y+barH, r.X+r.W-1, r.Y+barH, 1, ColorInk, false)
	weight := 600
	if n.Props != nil && n.Props.FontWeight != "" {
		weight = document.FontWeightValue(n.Props.FontWeight)
	}
	sb.text(title, document.Rect{X: bar.X + 8, Y: bar.Y, W: bar.W - 16, H: barH},
		document.ResolvedFontSize(n.Kind, n.Props), weight, ColorText, AlignLeft)
}

func placeholderOps(sb *sceneBuilder, props *document.NodeProps, r document.Rect, label string) {
	shape := props.Shape
	if shape == "" {
		shape = document.ShapeRect
	}
	chipH := math.Min(18, r.H)
	chip := document.Rect{X: r.X + 4, Y: r.Y + r.H - chipH - 2, W: math.Max(0, r.W-8), H: chipH}
	switch shape {
	case document.ShapeCircle:
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := math.Min(r.W, r.H) / 2
		sb.circle(cx, cy, rad, ColorFillSoft, ColorInk, 1)
		inner := rad * 0.72
		sb.line(cx-inner, cy, cx+inner, cy, 1, ColorInk, false)
		sb.line(cx, cy-inner, cx, cy+inner, 1, ColorInk, false)
	case document.ShapeCapsule:
		rad := math.Min(r.W, r.H) / 2
		sb.rect(r, ColorFillSoft, ColorInk, 1, rad, true)
		sb.line(r.X+rad, r.Y+r.H/2, r.X+r.W-rad, r.Y+r.H/2, 1, ColorInk, false)
	case document.ShapeIrregular:
		sb.polygon(irregularPointList(r), ColorFillSoft, ColorInk, 1)
	default:
		sb.rect(r, ColorFillSoft, ColorInk, 1, 0, true)
		sb.line(r.X, r.Y, r.X+r.W, r.Y+r.H, 1, ColorInk, false)
		sb.line(r.X+r.W, r.Y, r.X, r.Y+r.H, 1, ColorInk, false)
	}
	sb.rect(chip, ColorPaper, ColorNone, 0, 0, false)
	sb.textAligned(label, chip, math.Max(9, document.ResolvedFontSize(document.KindPlaceholder, props)-1),
		500, ColorText, AlignCenter)
	if props.Ref != "" {
		refH := math.Min(16, r.H)
		refChip := document.Rect{X: r.X + 4, Y: r.Y + 2, W: math.Max(0, r.W-8), H: refH}
		sb.rect(refChip, ColorPaper, ColorNone, 0, 0, false)
		sb.text("ref: "+props.Ref, refChip, 10, 400, ColorMuted, AlignLeft)
	}
}

// irregularPointList 生成不规则占位符的顶点（波浪轮廓，表达自绘图形）。
func irregularPointList(r document.Rect) []Point {
	const steps = 24
	amp := math.Min(r.W, r.H) * 0.06
	pts := make([]Point, 0, steps)
	for i := 0; i < steps; i++ {
		angle := 2 * math.Pi * float64(i) / steps
		ex := r.W / 2 * math.Cos(angle)
		ey := r.H / 2 * math.Sin(angle)
		wobble := 1 + 0.18*math.Sin(angle*3)
		pts = append(pts, Point{
			X: r.X + r.W/2 + ex*wobble + amp*math.Cos(angle*5)*0.5,
			Y: r.Y + r.H/2 + ey*wobble + amp*math.Sin(angle*5)*0.5,
		})
	}
	return pts
}

// irregularPoints 是 irregularPointList 的 SVG points 属性形式（保留给测试与调试）。
func irregularPoints(r document.Rect) string {
	pts := irregularPointList(r)
	parts := make([]string, 0, len(pts))
	for _, p := range pts {
		parts = append(parts, num(p.X)+","+num(p.Y))
	}
	return strings.Join(parts, " ")
}

// columnAligns 把 props.column_align 解成每一列的对齐方式。
//
// 比列数短、或写成空串/未知值时按 left：表格列对齐是"锦上添花"，
// 不该因为少写一项就整张表画不出来。
func columnAligns(props *document.NodeProps, cols int) []TextAlign {
	out := make([]TextAlign, cols)
	for i := 0; i < cols; i++ {
		if props == nil || i >= len(props.ColumnAlign) {
			continue
		}
		switch props.ColumnAlign[i] {
		case "center":
			out[i] = AlignCenter
		case "right":
			out[i] = AlignRight
		}
	}
	return out
}

// ── builder 的图元发出口 ────────────────────────────────────────────────────

func (b *sceneBuilder) rect(r document.Rect, fill, stroke ColorToken, strokeW, radius float64, dashed bool) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if fill == ColorNone && (stroke == ColorNone || strokeW <= 0) {
		return
	}
	b.add(DrawOp{Kind: OpRect, Rect: r, Fill: fill, Stroke: stroke,
		StrokeWidth: strokeW, Radius: radius, Dashed: dashed})
}

func (b *sceneBuilder) line(x1, y1, x2, y2, width float64, c ColorToken, dashed bool) {
	if c == ColorNone || width <= 0 {
		return
	}
	b.add(DrawOp{Kind: OpLine, X1: x1, Y1: y1, X2: x2, Y2: y2,
		Stroke: c, StrokeWidth: width, Dashed: dashed})
}

func (b *sceneBuilder) circle(cx, cy, r float64, fill, stroke ColorToken, strokeW float64) {
	if r <= 0 {
		return
	}
	b.add(DrawOp{Kind: OpCircle, CX: cx, CY: cy, R: r, Fill: fill, Stroke: stroke, StrokeWidth: strokeW})
}

func (b *sceneBuilder) polygon(points []Point, fill, stroke ColorToken, strokeW float64) {
	if len(points) < 3 {
		return
	}
	b.add(DrawOp{Kind: OpPolygon, Points: points, Closed: true,
		Fill: fill, Stroke: stroke, StrokeWidth: strokeW})
}

func (b *sceneBuilder) polyline(points []Point, fill, stroke ColorToken, strokeW float64) {
	if len(points) < 2 {
		return
	}
	b.add(DrawOp{Kind: OpPolygon, Points: points, Closed: false,
		Fill: fill, Stroke: stroke, StrokeWidth: strokeW})
}

func (b *sceneBuilder) icon(name string, r document.Rect) {
	if name == "" || r.W < 3 || r.H < 3 {
		return
	}
	b.add(DrawOp{Kind: OpIcon, Icon: name, Rect: r, Stroke: ColorInkStrong, StrokeWidth: 1.4})
}

// text 发一行文字（左对齐、垂直居中，放不下就省略）。
func (b *sceneBuilder) text(s string, r document.Rect, size float64, weight int, c ColorToken, align TextAlign) {
	b.textOp(s, r, size, weight, c, align, true, false)
}

// textAligned 是同一件事，只是显式说明对齐方式（避免调用点写一串 false/true）。
func (b *sceneBuilder) textAligned(s string, r document.Rect, size float64, weight int, c ColorToken, align TextAlign) {
	b.textOp(s, r, size, weight, c, align, true, false)
}

// wrapped 按可用宽度折行，发多行文字（超出高度截断，最后一行加省略号）。
func (b *sceneBuilder) wrapped(s string, r document.Rect, size float64, weight int, c ColorToken, align TextAlign) {
	b.textOp(s, r, size, weight, c, align, false, true)
}

func (b *sceneBuilder) textOp(s string, r document.Rect, size float64, weight int, c ColorToken, align TextAlign, centerV, wrap bool) {
	if s == "" || size <= 0 || c == ColorNone || r.W < 2 || r.H < 2 {
		return
	}
	if !wrap {
		// 单行：先按宽度截断，两个后端画出同一串字符。
		fitted := fitText(s, size, r.W)
		if fitted == "" {
			return
		}
		b.add(DrawOp{Kind: OpText, Text: fitted, Rect: r, Size: size, Weight: weight,
			Align: align, Fill: c})
		return
	}
	lines := document.WrapLines(s, size, r.W)
	lineH := size * document.LineHeightFactor
	// P2-1：与体检同一口径（容差 +0.5px）。18px 文字的行高是 24.3px，放进
	// 24px 的框里时 int(24/24.3) == 0 会把整段文字静默丢掉，而体检按
	// `need > r.H+0.5` 判为通过——两边不一致就是"check 说没问题、图里没字"。
	maxLines := int((r.H + 0.5) / lineH)
	if maxLines < 1 {
		return
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[len(lines)-1] = ellipsize(lines[len(lines)-1], size, r.W)
	}
	for i, ln := range lines {
		if ln == "" {
			continue
		}
		b.add(DrawOp{Kind: OpText, Text: ln, Size: size, Weight: weight, Align: align, Fill: c,
			Rect: document.Rect{X: r.X, Y: r.Y + lineH*float64(i), W: r.W, H: lineH}})
	}
}

// ── 供后端与测试使用的小工具 ────────────────────────────────────────────────

// NodeOps 返回某个节点自身范围内的绘制指令（不含它的 BeginNode/EndNode，
// 也不含子节点的指令）。后端与测试用它检查"这个部件画了什么"。
func (s *Scene) NodeOps(nodeID string) []DrawOp {
	var out []DrawOp
	depth := 0
	for _, op := range s.Ops {
		if depth == 0 {
			// 还没进到这个节点：只等它的 BeginNode。
			if op.Kind == OpBeginNode && op.NodeID == nodeID {
				depth = 1
			}
			continue
		}
		switch op.Kind {
		case OpBeginNode:
			depth++
		case OpEndNode:
			depth--
			if depth == 0 {
				return out
			}
		default:
			if depth == 1 {
				out = append(out, op)
			}
		}
	}
	return out
}

// KindSet 返回 Scene 里出现过的节点类型（排序后，供测试断言覆盖面）。
func (s *Scene) KindSet() []document.NodeKind {
	seen := make(map[document.NodeKind]struct{}, 24)
	for _, op := range s.Ops {
		if op.Kind == OpBeginNode {
			seen[op.NodeKind] = struct{}{}
		}
	}
	out := make([]document.NodeKind, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
