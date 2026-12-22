package mcp

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestToolInputSchemasMatchArguments 每个工具的 InputSchema.properties 必须与
// 它 decodeArgs 读的字段（参数结构的 json tag）一字不差。
//
// 这是防漂移用的：桥接层加了参数、MCP 的 schema 忘了改，模型就看不到这个
// 字段；反过来 schema 里写了参数但结构体没有，客户端传进来会被 DisallowUnknownFields
// 直接拒掉。两边只能有一份清单，这里把它们钉在一起。
func TestToolInputSchemasMatchArguments(t *testing.T) {
	want := map[string][]string{
		ToolPing:        {},
		ToolSummary:     {},
		ToolTree:        {"depth", "kind", "page", "query"},
		ToolSearch:      {"page", "query"},
		ToolInspect:     {"page", "target"},
		ToolDiff:        {"since_revision"},
		ToolPatch:       {"check", "dry_run", "ops", "page_id", "summary"},
		ToolSave:        {"path"},
		ToolUndo:        {},
		ToolRedo:        {},
		ToolAnnotations: {"kind", "page", "status"},
		ToolCheck:       {"all", "page", "pages"},
		ToolSnapshot:    {"annotations", "format", "page", "scale"},
		ToolSchema:      {"section"},
		ToolKitList:     {"kit_id"},
		ToolKitStamp:    {"kit_id", "page", "parent_id", "stencil_id", "x", "y"},
		ToolKitSave:     {"description", "kit_id", "kit_name", "name", "node_ids", "nodes", "page", "stencil_id", "tags"},
		ToolFlow:        {"format", "page"},
	}

	srv := New(Config{})
	tools := srv.defineTools()
	if len(tools) != len(want) {
		t.Fatalf("defineTools returned %d tools, want %d", len(tools), len(want))
	}
	for _, tool := range tools {
		props, ok := want[tool.Name]
		if !ok {
			t.Fatalf("tool %q has no contract entry", tool.Name)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			AddProps   *bool                      `json:"additionalProperties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatalf("%s: invalid schema: %v", tool.Name, err)
		}
		got := sortedKeys(schema.Properties)
		wantKeys := append([]string(nil), props...)
		sort.Strings(wantKeys)
		if !reflect.DeepEqual(got, wantKeys) && !(len(got) == 0 && len(wantKeys) == 0) {
			t.Fatalf("%s schema properties = %v, want %v", tool.Name, got, wantKeys)
		}
		if schema.AddProps != nil && *schema.AddProps {
			t.Fatalf("%s allows additional properties; decodeArgs rejects unknown fields", tool.Name)
		}
	}
}

func sortedKeys(m map[string]json.RawMessage) []string {
	if len(m) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestSnapshotSchemaDocumentsFormatAndScale 快照工具必须在 schema 里写明
// format 的枚举与 scale 的含义——它是模型唯一能看到的接口说明。
func TestSnapshotSchemaDocumentsFormatAndScale(t *testing.T) {
	srv := New(Config{})
	for _, tool := range srv.defineTools() {
		if tool.Name != ToolSnapshot {
			continue
		}
		raw := string(tool.InputSchema)
		for _, needle := range []string{`"format"`, `"scale"`, `"svg"`, `"png"`, `image`} {
			if !strings.Contains(raw, needle) {
				t.Fatalf("snapshot schema lacks %s:\n%s", needle, raw)
			}
		}
		return
	}
	t.Fatal("wishframe_snapshot is not defined")
}
