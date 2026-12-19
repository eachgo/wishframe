package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestSchemaSectionsAreSmall 每个分片都显著小于全量（客户端不会被截断）。
func TestSchemaSectionsAreSmall(t *testing.T) {
	full, err := json.Marshal(BuildSchema())
	if err != nil {
		t.Fatal(err)
	}
	if len(full) < 15000 {
		t.Fatalf("the full schema is only %d bytes; the section split may be unnecessary", len(full))
	}
	for _, section := range []string{
		SchemaSectionOverview, SchemaSectionKinds, SchemaSectionOps,
		SchemaSectionRules, SchemaSectionExamples,
	} {
		s, err := BuildSchemaSection(section)
		if err != nil {
			t.Fatalf("%s: %v", section, err)
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) >= len(full)/2 {
			t.Errorf("%s is %d bytes, want well under half of the %d-byte whole", section, len(data), len(full))
		}
		if s.SchemaVersion == "" || s.Tool != "wishframe" {
			t.Errorf("%s lost the header: %+v", section, s)
		}
	}
}

// TestSchemaSectionsCarryTheirOwnFields 每片只带它自己的字段。
func TestSchemaSectionsCarryTheirOwnFields(t *testing.T) {
	overview, err := BuildSchemaSection(SchemaSectionOverview)
	if err != nil {
		t.Fatal(err)
	}
	if overview.CoordinateSpace == "" || overview.NodeIDRule == "" || overview.RectOutput == "" ||
		overview.SearchRule == "" || overview.Layout == nil || len(overview.Placements) == 0 ||
		len(overview.Icons) != 20 {
		t.Fatalf("overview is missing fields: %+v", overview)
	}
	if len(overview.Kinds) != 0 || len(overview.Ops) != 0 || len(overview.RenderRules) != 0 {
		t.Fatal("overview carries sections it should not")
	}

	kinds, err := BuildSchemaSection(SchemaSectionKinds)
	if err != nil {
		t.Fatal(err)
	}
	if len(kinds.Kinds) != 21 {
		t.Fatalf("kinds = %d", len(kinds.Kinds))
	}
	if kinds.Layout != nil || len(kinds.Ops) != 0 {
		t.Fatal("kinds carries other sections")
	}

	ops, err := BuildSchemaSection(SchemaSectionOps)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.Ops) != 17 || len(ops.Kinds) != 0 {
		t.Fatalf("ops = %d ops, %d kinds", len(ops.Ops), len(ops.Kinds))
	}

	rules, err := BuildSchemaSection(SchemaSectionRules)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.RenderRules) == 0 || len(rules.CheckRules) == 0 || len(rules.Annotations) == 0 {
		t.Fatalf("rules = %d render / %d check / %d annotations",
			len(rules.RenderRules), len(rules.CheckRules), len(rules.Annotations))
	}

	examples, err := BuildSchemaSection(SchemaSectionExamples)
	if err != nil {
		t.Fatal(err)
	}
	if examples.AddNodeExample == "" || examples.AddAnnotationEx == "" || examples.OverlayExample == "" {
		t.Fatalf("examples incomplete: %+v", examples)
	}
	if examples.Layout == nil || len(examples.Layout.Examples) == 0 || len(examples.Layout.Fields) != 0 {
		t.Fatal("the examples section should carry only the layout examples")
	}
}

// TestSchemaSectionAllAndErrors all 与无参一致；未知分片给出合法值清单。
func TestSchemaSectionAllAndErrors(t *testing.T) {
	full, err := json.Marshal(BuildSchema())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "all", " ALL "} {
		s, err := BuildSchemaSection(name)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != string(full) {
			t.Fatalf("section %q differs from the full schema", name)
		}
	}
	if _, err := BuildSchemaSection("nope"); err == nil {
		t.Fatal("an unknown section was accepted")
	} else if !strings.Contains(err.Error(), "overview") {
		t.Fatalf("error should list the valid sections: %v", err)
	}
	if _, ok := NormalizeSchemaSection("Kinds"); !ok {
		t.Fatal("section names should be case-insensitive")
	}
}

// TestSchemaHasTheTwoNewRenderRules 两条漏写的渲染规则已经补上。
func TestSchemaHasTheTwoNewRenderRules(t *testing.T) {
	rules := map[string]string{}
	for _, r := range BuildSchema().RenderRules {
		rules[r.Key] = r.Rule
	}
	table, ok := rules["table_metrics"]
	if !ok {
		t.Fatal("table_metrics rule missing")
	}
	if !strings.Contains(table, "24px") || !strings.Contains(table, "26px") {
		t.Fatalf("table_metrics = %q, want the 24/26px row metrics", table)
	}
	anchor, ok := rules["anchor_overrides_rect"]
	if !ok {
		t.Fatal("anchor_overrides_rect rule missing")
	}
	if !strings.Contains(anchor, "abs_rect") || !strings.Contains(anchor, "rect.x") {
		t.Fatalf("anchor_overrides_rect = %q", anchor)
	}
}
