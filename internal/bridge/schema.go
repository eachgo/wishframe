package bridge

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
	"github.com/eachgo/wishframe/internal/render"
)

// Schema：自描述文档（wf schema 与 MCP wishframe_schema 的唯一来源）。
//
// 放在 bridge 而不是 cli，是为了让 CLI 与 MCP Server 共用同一份元数据：
// 两者都依赖 bridge，却互不依赖，因此不会产生循环，也不会各写一份"能写什么"。
// 这一层只读 document / command / render 的元数据，不碰 mygo。
//
// 智能体在写第一次 patch 之前就能拿到"能写什么"的完整清单，不必试错：
// 合法 kind、每个 kind 的属性键/类型/枚举、坐标空间约定、批注分类，以及
// 全部事务原语与字段形状。这里的元数据与 document / command 的校验逻辑同源，
// 因此"文档说能写"与"引擎实际接受"不会漂移。

// SchemaVersion 是自描述格式的版本，字段增减时递增。
const SchemaVersion = "1"

// schemaKind 是一种控件的描述。
type schemaKind struct {
	Kind          document.NodeKind   `json:"kind"`
	HostsChildren bool                `json:"hosts_children"`
	Props         []document.PropSpec `json:"props"`
	// ItemsSemantics 是该 kind 的 items 怎么被渲染（没有 items 的 kind 省略）。
	ItemsSemantics string `json:"items_semantics,omitempty"`
}

// schemaLayout 是一种排布模式的描述。
type schemaLayout struct {
	Mode document.LayoutMode `json:"mode"`
	Desc string              `json:"desc"`
}

// Schema 是 `wf schema` 输出的完整结构。
type Schema struct {
	SchemaVersion   string `json:"schema_version"`
	Tool            string `json:"tool"`
	BridgeVersion   string `json:"bridge_version"`
	CoordinateSpace string `json:"coordinate_space,omitempty"`
	NodeIDRule      string `json:"node_id_rule,omitempty"`
	AddNodeExample  string `json:"add_node_example,omitempty"`

	// Layout 展开 Layout 的完整字段（含 padding 是标量、columns 只对 grid 有效）。
	Layout           *schemaLayoutSpec             `json:"layout,omitempty"`
	AnnotationTarget string                        `json:"annotation_target_rule,omitempty"`
	AddAnnotationEx  string                        `json:"add_annotation_example,omitempty"`
	RectOutput       string                        `json:"rect_output_rule,omitempty"`
	Icons            []string                      `json:"icons,omitempty"`
	Kinds            []schemaKind                  `json:"kinds,omitempty"`
	Layouts          []schemaLayout                `json:"layouts,omitempty"`
	Annotations      []document.AnnotationKindInfo `json:"annotations,omitempty"`
	Placements       []schemaPlacement             `json:"placement,omitempty"`
	// OverlayExample 是一段可直接抄的 overlay 定位（含偏移方向）。
	OverlayExample string            `json:"overlay_example,omitempty"`
	Ops            []command.OpShape `json:"ops,omitempty"`

	// RenderRules / CheckRules 是渲染与体检的"隐性规则"：它们直接决定
	// 画布长什么样、wf check 会不会报错，但单纯从 props 的字段表看不出来。
	RenderRules []SchemaRule `json:"render_rules,omitempty"`
	CheckRules  []SchemaRule `json:"check_rules,omitempty"`

	// SearchRule 说明 page.tree / wishframe_tree 的 query 搜索语义。
	SearchRule string `json:"search_rule,omitempty"`

	// ExportRule 说明离线 HTML 演示导出（M6.2）。
	ExportRule string `json:"export_rule,omitempty"`

	// Flow 说明页面流转图（M5.5 Wave 2）：从 link_page 纯推导。
	FlowRule string `json:"flow_rule,omitempty"`

	// Kits 描述自定义控件集（M5.5）：全局库的位置、文件格式与 kit.* 方法。
	Kits *schemaKits `json:"kits,omitempty"`
}

// schemaKits 是自定义控件集的自描述片段。
type schemaKits struct {
	Format      string   `json:"format"`
	Ext         string   `json:"ext"`
	Dir         string   `json:"dir_rule"`
	Methods     []string `json:"methods"`
	Extract     string   `json:"extract_rule"`
	Instantiate string   `json:"instantiate_rule"`
	Example     string   `json:"example"`
}

// SchemaRule 是一条带键的规则说明，便于智能体按 key 检索。
type SchemaRule struct {
	Key  string `json:"key"`
	Rule string `json:"rule"`
}

// schemaLayoutSpec 是 layout 的完整类型说明。
type schemaLayoutSpec struct {
	Fields   []document.LayoutField `json:"fields"`
	Examples []string               `json:"examples"`
	// RootLayoutNote 说明 add_page.page.root_layout 收的是同一个 Layout 对象。
	RootLayoutNote string `json:"add_page_root_layout"`
}

// schemaPlacement 描述 placement 的字段集合（智能体最常写错的地方）。
type schemaPlacement struct {
	Field string   `json:"field"`
	Type  string   `json:"type"`
	Enum  []string `json:"enum,omitempty"`
	Desc  string   `json:"desc"`
}

// Schema 分片名：BuildSchemaSection 认这几个取值。
//
// 完整自描述单次输出超过 20 KB，上下文有限的 MCP 客户端（如 Pi）会把它截断在
// 中间，于是"文档明明写了"却拿不到那一段。分片让客户端按需拉取：
//
//	overview  版本、坐标/ID/rect/search 规则、layout、placement、icons
//	kinds     21 种控件与各自的 props
//	ops       全部事务原语与字段形状
//	rules     render_rules + check_rules + 批注分类
//	examples  可粘贴示例（add_node / add_annotation / overlay / layout）
//	all       全量（默认，与无参 wf schema 逐字节一致）
const (
	SchemaSectionAll      = "all"
	SchemaSectionOverview = "overview"
	SchemaSectionKinds    = "kinds"
	SchemaSectionOps      = "ops"
	SchemaSectionRules    = "rules"
	SchemaSectionExamples = "examples"
)

// SchemaSections 按建议顺序列出全部分片名（供 wf schema --help 与 MCP 校验）。
var SchemaSections = []string{
	SchemaSectionAll, SchemaSectionOverview, SchemaSectionKinds,
	SchemaSectionOps, SchemaSectionRules, SchemaSectionExamples,
}

// NormalizeSchemaSection 把用户输入规整成合法的分片名：空串视为 all。
// 未知分片返回 false，调用方据此报错并列出合法值。
func NormalizeSchemaSection(section string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(section))
	if name == "" {
		return SchemaSectionAll, true
	}
	for _, known := range SchemaSections {
		if name == known {
			return name, true
		}
	}
	return "", false
}

// BuildSchema 组装完整的自描述文档（等价于 section=all）。
func BuildSchema() Schema {
	kinds := make([]schemaKind, 0, len(document.AllNodeKinds))
	for _, k := range document.AllNodeKinds {
		kinds = append(kinds, schemaKind{
			Kind:           k,
			HostsChildren:  document.HostsChildren(k),
			Props:          document.PropsSchema(k),
			ItemsSemantics: document.ItemsSemanticsOf(k),
		})
	}

	layouts := make([]schemaLayout, 0, len(document.AllNodeKinds))
	for _, mode := range []document.LayoutMode{
		document.LayoutFree, document.LayoutRow, document.LayoutColumn, document.LayoutGrid,
	} {
		layouts = append(layouts, schemaLayout{Mode: mode, Desc: document.LayoutSemantics[mode]})
	}

	return Schema{
		SchemaVersion:   SchemaVersion,
		Tool:            "wishframe",
		BridgeVersion:   version,
		CoordinateSpace: document.CoordinateSpace,
		NodeIDRule:      document.NodeIDRule,
		AddNodeExample:  document.AddNodeExample,
		Layout: &schemaLayoutSpec{
			Fields:   document.LayoutFields(),
			Examples: document.LayoutExamples,
			RootLayoutNote: `add_page 的 page.root_layout 收的就是这个 Layout 对象（不是字符串）：` +
				`{"type":"add_page","page":{"name":"settings","root_layout":{"mode":"column","gap":12,"padding":16}}}`,
		},
		AnnotationTarget: document.AnnotationTargetRule,
		AddAnnotationEx:  document.AddAnnotationExample,
		RectOutput:       document.RectOutputRule,
		Icons:            render.IconNames(),
		Kinds:            kinds,
		Layouts:          layouts,
		Annotations:      document.AnnotationKinds,
		Placements: []schemaPlacement{
			{Field: "position", Type: "string", Enum: []string{"flow", "overlay"},
				Desc: "flow 参与父容器排布；overlay 脱离流式、按父矩形定位（悬浮 Dock、角标、出血图形）"},
			{Field: "w_mode", Type: "string", Enum: []string{"fixed", "fill", "percent"},
				Desc: "宽度策略；h_mode 同义"},
			{Field: "w_pct", Type: "number", Desc: "相对父容器的宽度百分比，可 >100 出血"},
			{Field: "h_pct", Type: "number", Desc: "相对父容器的高度百分比"},
			{Field: "weight", Type: "number", Desc: "fill 权重，<=0 按 1 处理"},
			{Field: "min_w", Type: "number", Desc: "宽度下限（0 不限）"},
			{Field: "min_h", Type: "number", Desc: "高度下限（0 不限）"},
			{Field: "max_w", Type: "number", Desc: "宽度上限（0 不限）"},
			{Field: "max_h", Type: "number", Desc: "高度上限（0 不限）"},
			{Field: "anchor", Type: "string", Enum: document.AllAnchors,
				Desc: "9 点锚点：先把子项对齐到父容器对应的边/角，再叠加 offset_x / offset_y。" +
					"例如 overlay + bottom-center + offset_y:-16 = 贴父容器底边上浮 16px"},
			{Field: "x_pct", Type: "number", Desc: "父容器宽度百分比定位，优先于 anchor"},
			{Field: "y_pct", Type: "number", Desc: "父容器高度百分比定位"},
			{Field: "offset_x", Type: "number",
				Desc: "锚定之后的水平偏移：向右为正、向左为负（可负值实现向左上角微调）"},
			{Field: "offset_y", Type: "number",
				Desc: "锚定之后的垂直偏移：向下为正、向上为负（负值常用于悬浮在容器下沿之外）"},
		},
		// overlay 的完整写法示例（方向约定最容易写反）。
		OverlayExample: `{"type":"update_props","page_id":"p_main","node_id":"n_dock",` +
			`"placement":{"position":"overlay","anchor":"bottom-center",` +
			`"w_mode":"percent","w_pct":60,"offset_y":-16}}`,
		Ops:  command.OpShapes(),
		Kits: schemaKitsSpec(),
		ExportRule: "doc.export_html（wf export html）把整份文档导出成单文件离线 HTML 演示：" +
			"每页内联同一份 Scene IR 的 SVG，link_page 节点叠成可点击热区，带返回栈、页面切换、" +
			"热区高亮、缩放与批注抽屉；不引任何外部资源，同一文档输出字节级确定。只读方法，不写盘。",
		FlowRule: "doc.flow（wf flow / wishframe_flow）从每个节点的 props.link_page 推导页面流转图，" +
			"不写任何持久化字段：pages 带 in_degree/out_degree 与 is_first，" +
			"edges 带 from_page/from_node/to_page/trigger（trigger 取节点文案，没有就是 click），" +
			"broken 列出指向不存在页面的跳转（与体检 broken_link 同一口径），" +
			"entries 是入度为 0 的页，orphans 是没人指向且非首屏的页。" +
			"传 page 只保留与该页相关的边（节点集合不变），format=mermaid 返回可粘贴的 flowchart 文本。",
		RenderRules: renderRules(),
		CheckRules:  checkRules(),
		SearchRule: "推荐用 doc.search（wf search / wishframe_search）做文本搜索；" +
			"page.tree 的 query 参数仍保留但已不推荐。doc.search 在 name / label / text / placeholder / items " +
			"里做大小写不敏感的子串匹配，返回 {query, count, hits[]}；每条命中带 " +
			"page_id / node_id / path（从根到该节点的名字链）/ field（命中的字段）/ match。" +
			"不传 page 就在整个文档里搜，传了就只搜那一页；items 的每一项单独算一条命中。",
	}
}

// schemaKitsSpec 描述自定义控件集：格式、目录规则、提取与实例化的坐标口径。
func schemaKitsSpec() *schemaKits {
	return &schemaKits{
		Format:  kit.Format,
		Ext:     kit.Ext,
		Dir:     "WISHFRAME_KIT_DIR（非空时直接使用），否则 <UserConfigDir>/wishframe/kits；测试与 CI 靠这个变量隔离",
		Methods: []string{"kit.list", "kit.get", "kit.save", "kit.stamp", "kit.delete"},
		Extract: "从选中节点提取模板：rect 先对齐到 ComputePageLayout 的绝对矩形，再把整棵子树整体平移，" +
			"使联合包围盒左上角落到 (0,0)；同时清空每个节点的 link_page 与动态状态" +
			"（页面 ID / 状态名是新文档里不存在的标识，带过去只会变成 broken_link / stale_state_ref）。",
		Instantiate: "放置模板：整棵子树每个节点同时平移 (x,y)，重新分配文档内唯一的 ID、页内唯一的名字；" +
			"整组作为**单笔** tx.apply 提交，因此一次 Ctrl+Z 撤回整组。",
		Example: `{"kit_id":"personal","stencil_id":"send_btn","x":240,"y":320}`,
	}
}

// BuildSchemaSection 返回自描述的一个分片。
//
// section 空串等价于 all；未知分片返回错误（错误里列出合法值），因此 CLI 与
// MCP 都不必自己维护一份清单。
func BuildSchemaSection(section string) (Schema, error) {
	name, ok := NormalizeSchemaSection(section)
	if !ok {
		return Schema{}, fmt.Errorf("unknown schema section %q: valid values are %s",
			section, strings.Join(SchemaSections, ", "))
	}
	full := BuildSchema()
	if name == SchemaSectionAll {
		return full, nil
	}
	// 只留这一片的字段：其余置空，靠 omitempty 从 JSON 里消失。
	out := Schema{SchemaVersion: full.SchemaVersion, Tool: full.Tool, BridgeVersion: full.BridgeVersion}
	switch name {
	case SchemaSectionOverview:
		out.CoordinateSpace = full.CoordinateSpace
		out.NodeIDRule = full.NodeIDRule
		out.RectOutput = full.RectOutput
		out.SearchRule = full.SearchRule
		out.Layout = full.Layout
		out.Layouts = full.Layouts
		out.Placements = full.Placements
		out.Icons = full.Icons
		out.Kits = full.Kits
		out.FlowRule = full.FlowRule
		out.ExportRule = full.ExportRule
	case SchemaSectionKinds:
		out.Kinds = full.Kinds
	case SchemaSectionOps:
		out.Ops = full.Ops
		// ops 里引用了 kind 与参数名，给一句话指向另外两片。
		out.NodeIDRule = full.NodeIDRule
	case SchemaSectionRules:
		out.RenderRules = full.RenderRules
		out.CheckRules = full.CheckRules
		out.Annotations = full.Annotations
		out.AnnotationTarget = full.AnnotationTarget
	case SchemaSectionExamples:
		out.AddNodeExample = full.AddNodeExample
		out.AddAnnotationEx = full.AddAnnotationEx
		out.OverlayExample = full.OverlayExample
		// 只带示例，不带字段表：Layout 里只填 Examples。
		out.Layout = &schemaLayoutSpec{Examples: full.Layout.Examples}
	}
	return out, nil
}

// renderRules 描述"画布实际会画成什么样"里那些看不出来的约定。
func renderRules() []SchemaRule {
	return []SchemaRule{
		{Key: "caption_band", Rule: "card 的标题带高 = min(26px, 0.3×h)（低于 8px 时不画）；" +
			"modal 的标题带 = min(28px, h)。有 props.label 才画标题，标题带是**保留区**，" +
			"子节点压在带上会被 wf check 报 caption_collision。"},
		{Key: "text_metrics", Rule: "文字宽度按每字符 em 估算：CJK/全角 1.0em、拉丁 0.55em、空格 0.28em；" +
			"text 字号 13px、行高 1.35 倍（约 17.6px/行），textarea/input 12px。" +
			"折行以字符为界，但 ASCII 词块（字母数字与 - _ .）在放不下时整体移到下一行，" +
			"因此 sensevoice-small 这类标识符不会被从中间劈开；比整行还宽的词仍按字符切。"},
		{Key: "ai_zero", Rule: "active_index / selected_row 用指针表达：显式写 0 指的是第一项，" +
			"省略则是「没有指定」（渲染时回落到第 0 项）。两者的 JSON 里 0 都会被保留。"},
		{Key: "table_metrics", Rule: "table 的行高固定 24px，表头 26px（表头 + N 行 = 26 + 24N）；" +
			"放不下的行会被截掉（wf check 会报行数不足）。列宽按 column_widths 权重分配，" +
			"每格左右各留 6px。"},
		{Key: "anchor_overrides_rect", Rule: "placement.anchor（以及 x_pct / y_pct / offset_*）会**覆盖**节点声明的 " +
			"rect.x / rect.y：写了 anchor 就以父容器的 9 点锚点 + 偏移算落点，rect 的坐标只剩" +
			"声明意义（w/h 仍参与尺寸计算，除非 w_mode/h_mode 另行指定）。要对齐子节点，请读 " +
			"abs_rect（最终落点），不要拿 rect 相加。"},
		{Key: "table_cells", Rule: "table 的行用 | 分列：第 N 段填第 N 列，多出的段被丢弃。" +
			"没有 | 时整行只画在第一列。列宽 = 表宽 / len(columns)，每格左右各留 6px。"},
		{Key: "select_text", Rule: "select 显示 props.label（选中项标题）；没有 label 时显示 placeholder。" +
			"两者都只画一行，超出按列宽截断加省略号。"},
		{Key: "icon_fallback", Rule: "props.icon 取 28 个内置名之一（清单见 icons）；其他名字不会静默变空框，" +
			"而是在图标框里画前 2–3 个字符，并由 wf check 报 unknown_icon 警告。"},
		{Key: "state_visible", Rule: "state.visible 是**白名单**：只显示列出的直接子节点，" +
			"没列出的隐藏；state.hidden 是**排除名单**：隐藏列出的，其余照常显示。" +
			"两者互斥（同时非空会整批拒绝），都空表示全部显示。" +
			"名单里必须写直接子节点的 **id**（不是 name、不是孙节点）；写错会报错并提示正确 id。" +
			"state.text 覆盖该节点当前的文案（为空则沿用 props）。"},
		{Key: "font_hierarchy", Rule: "props.font_size（xs=10 / sm=11 / md=13（默认）/ lg=18 / xl=24）" +
			"与 props.font_weight（normal / medium / bold）控制文案的字号与字重，适用于 text / card / " +
			"modal / button / placeholder；省略时保持 v0.4 的绘制（text 13px、按钮 12px、" +
			"card 标题 11–12px），体检的行高与字宽估算用同一个档位。"},
		{Key: "table_rows", Rule: "table 的 column_widths 是列宽**权重**（按比例分配表宽；省略或长度与 " +
			"columns 不符时等宽）；selected_row 是 0 起的高亮行（-1 或省略 = 没有选中行）。" +
			"奇数行画淡斑马纹，选中行画强调色淡底并加粗文字。"},
		{Key: "container_name", Rule: "纯布局容器（container）有子节点时不画内部名字，" +
			"空容器才画一个淡灰占位名；带标题带的控件（card/modal）照常画标题。"},
	}
}

// checkRules 描述 wf check 的判定口径，尤其是那些"看起来像问题但不是"的豁免。
func checkRules() []SchemaRule {
	return []SchemaRule{
		{Key: "overlay_exempt", Rule: "placement.position=「overlay」 的节点不参与 overlaps 检查：" +
			"叠层定位（悬浮 Dock、角标、出血图形）本来就是要压住兄弟节点的。" +
			"free 容器内带百分比/锚点定位的节点同样豁免。"},
		{Key: "caption_collision", Rule: "card/modal 的标题带被直接子节点压住时报 caption_collision，" +
			"并在 message 里给出需要多少顶部留白。"},
		{Key: "text_overflow", Rule: "按上面的 text_metrics 估算：单行控件比可用宽度宽就报；" +
			"多行控件比的是「折行后的总高」是否超过控件高度。" +
			"button 的 arrange=icon_only 不画文案，因此不参与文字检查。"},
		{Key: "unknown_icon", Rule: "props.icon 不在内置清单里时报 unknown_icon 警告" +
			"（渲染层仍会降级显示前几个字符）。"},
		{Key: "snapshot_formats", Rule: "page.snapshot 默认 format=svg（纯 Go，离线可用，" +
			"带 width/height/bytes）；format=png 由 GUI 进程的离屏栅格化产出，" +
			"scale 取 0.5–3（默认 1），结果带 width_px/height_px/png_base64。" +
			"无头/离线模式要 PNG 会得到 code -32004（改用 svg）。"},
		{Key: "broken_link", Rule: "props.link_page 指向的页面 ID 不在文档里时报 broken_link" +
			"（点击不会跳转）。单页体检也带着整份文档的页面 ID 集合，因此 page 参数" +
			"不会让这条诊断漏报。"},
		{Key: "table_cell_checks", Rule: "表格逐行用 | 拆格、逐格与该列可用宽度比较，" +
			"报错里带行号、列号与列头；不拿整行（含 |）和首列宽度比。"},
		{Key: "severity", Rule: "目前所有诊断都是 warning：它们描述「画出来会和预期不同」，" +
			"不是「文档非法」。wf check --strict 会把任何诊断变成退出码 1。"},
	}
}

// MarshalSchema 把自描述文档编码成一行紧凑 JSON（不带结尾换行）。
func MarshalSchema() ([]byte, error) {
	data, err := json.Marshal(BuildSchema())
	if err != nil {
		return nil, fmt.Errorf("encode schema: %w", err)
	}
	return data, nil
}

// WriteSchema 把自描述文档写成一行紧凑 JSON 加换行（CLI 与 MCP 共用）。
func WriteSchema(w io.Writer) error {
	data, err := MarshalSchema()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}
