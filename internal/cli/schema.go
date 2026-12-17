package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// wf schema：离线自描述。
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
	SchemaVersion   string                        `json:"schema_version"`
	Tool            string                        `json:"tool"`
	BridgeVersion   string                        `json:"bridge_version"`
	CoordinateSpace string                        `json:"coordinate_space"`
	NodeIDRule      string                        `json:"node_id_rule"`
	AddNodeExample  string                        `json:"add_node_example"`
	Kinds           []schemaKind                  `json:"kinds"`
	Layouts         []schemaLayout                `json:"layouts"`
	Annotations     []document.AnnotationKindInfo `json:"annotations"`
	Placements      []schemaPlacement             `json:"placement"`
	Ops             []command.OpShape             `json:"ops"`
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
		BridgeVersion:   bridge.Version(),
		CoordinateSpace: document.CoordinateSpace,
		NodeIDRule:      document.NodeIDRule,
		AddNodeExample:  document.AddNodeExample,
		Kinds:           kinds,
		Layouts:         layouts,
		Annotations:     document.AnnotationKinds,
		Placements: []schemaPlacement{
			{Field: "position", Type: "string", Enum: []string{"flow", "overlay"},
				Desc: "flow 参与父容器排布；overlay 按父矩形定位"},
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
				Desc: "9 点锚点对齐父容器"},
			{Field: "x_pct", Type: "number", Desc: "父容器宽度百分比定位，优先于 anchor"},
			{Field: "y_pct", Type: "number", Desc: "父容器高度百分比定位"},
			{Field: "offset_x", Type: "number", Desc: "叠加的像素偏移，可为负"},
			{Field: "offset_y", Type: "number", Desc: "叠加的像素偏移，可为负"},
		},
		Ops: command.OpShapes(),
	}
}

// runSchema 输出单行紧凑 JSON 的自描述文档。
func (a *app) runSchema() error {
	return a.printJSON(BuildSchema())
}

// printSchemaPretty 是 --help 之外给人看的形式（目前只用紧凑输出）。
func printSchemaJSON(w io.Writer, s Schema) error {
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("编码 schema: %w", err)
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}
