package cli

import (
	"github.com/eachgo/wishframe/internal/bridge"
)

// `wf schema` 的自描述文档现在由 internal/bridge 提供：MCP 的
// wishframe_schema 与这里的输出必须是同一份，否则"文档说能写"和
// "MCP 说能写"迟早会漂移。这里只留薄壳与类型别名，输出结构保持不变。

// SchemaVersion 是自描述格式的版本（见 bridge.SchemaVersion）。
const SchemaVersion = bridge.SchemaVersion

// Schema 是 `wf schema` 输出的完整结构。
type Schema = bridge.Schema

// BuildSchema 组装自描述文档。
func BuildSchema() Schema { return bridge.BuildSchema() }

// runSchema 输出单行紧凑 JSON 的自描述文档。
func (a *app) runSchema() error {
	return a.printJSON(bridge.BuildSchema())
}
