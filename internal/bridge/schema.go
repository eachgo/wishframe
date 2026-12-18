package bridge

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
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
	CoordinateSpace string `json:"coordinate_space"`
	NodeIDRule      string `json:"node_id_rule"`
	AddNodeExample  string `json:"add_node_example"`

	// Layout 展开 Layout 的完整字段（含 padding 是标量、columns 只对 grid 有效）。
	Layout           schemaLayoutSpec              `json:"layout"`
	AnnotationTarget string                        `json:"annotation_target_rule"`
	AddAnnotationEx  string                        `json:"add_annotation_example"`
	RectOutput       string                        `json:"rect_output_rule"`
	Icons            []string                      `json:"icons"`
	Kinds            []schemaKind                  `json:"kinds"`
	Layouts          []schemaLayout                `json:"layouts"`
	Annotations      []document.AnnotationKindInfo `json:"annotations"`
	Placements       []schemaPlacement             `json:"placement"`
	// OverlayExample 是一段可直接抄的 overlay 定位（含偏移方向）。
	OverlayExample string            `json:"overlay_example"`
	Ops            []command.OpShape `json:"ops"`

	// RenderRules / CheckRules 是渲染与体检的"隐性规则"：它们直接决定
	// 画布长什么样、wf check 会不会报错，但单纯从 props 的字段表看不出来。
	RenderRules []SchemaRule `json:"render_rules"`
	CheckRules  []SchemaRule `json:"check_rules"`

	// SearchRule 说明 page.tree / wishframe_tree 的 query 搜索语义。
	SearchRule string `json:"search_rule"`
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

// BuildSchema 组装自描述文档。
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
		Layout: schemaLayoutSpec{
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
		Ops:         command.OpShapes(),
		RenderRules: renderRules(),
		CheckRules:  checkRules(),
		SearchRule: "page.tree 传 query 时改为搜索模式：在 name / label / text / placeholder / items " +
			"里做大小写不敏感的子串匹配，返回 {query, count, hits[]}；每条命中带 " +
			"page_id / node_id / path（从根到该节点的名字链）/ field（命中的字段）/ match。" +
			"不传 page 就在整个文档里搜，传了就只搜那一页；items 的每一项单独算一条命中。",
	}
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
		{Key: "table_cells", Rule: "table 的行用 | 分列：第 N 段填第 N 列，多出的段被丢弃。" +
			"没有 | 时整行只画在第一列。列宽 = 表宽 / len(columns)，每格左右各留 6px。"},
		{Key: "select_text", Rule: "select 显示 props.label（选中项标题）；没有 label 时显示 placeholder。" +
			"两者都只画一行，超出按列宽截断加省略号。"},
		{Key: "icon_fallback", Rule: "props.icon 取 20 个内置名之一；其他名字不会静默变空框，" +
			"而是在图标框里画前 2–3 个字符，并由 wf check 报 unknown_icon 警告。"},
		{Key: "state_visible", Rule: "state.visible 是**白名单**：列出了哪些直接子节点可见，" +
			"没列出的隐藏；空数组表示不限制（全部可见），不是全部隐藏。" +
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
