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
		Ops: command.OpShapes(),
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
