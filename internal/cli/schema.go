package cli

import (
	"strings"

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
//
// --section 按分片拉取（完整版 20 KB+，上下文受限的客户端会截断）。
func (a *app) runSchema() error {
	fs := a.flagSet("schema")
	section := fs.String("section", "", "只输出一个分片："+
		strings.Join(bridge.SchemaSections, " | "))
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("schema: %v", err)
	}
	out, err := bridge.BuildSchemaSection(*section)
	if err != nil {
		return usagef("schema: %v", err)
	}
	return a.printJSON(out)
}
