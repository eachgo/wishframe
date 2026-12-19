package document

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// 属性解码的严格校验：未知字段必须报错，不能静默丢弃。

func TestNodePropsRejectsUnknownKey(t *testing.T) {
	var p NodeProps
	err := json.Unmarshal([]byte(`{"label":"ok","colour":"red"}`), &p)
	if err == nil {
		t.Fatal("an unknown prop key must be rejected")
	}
	var unknown *UnknownPropError
	if !errors.As(err, &unknown) {
		t.Fatalf("error type = %T, want *UnknownPropError", err)
	}
	if unknown.Key != "colour" {
		t.Fatalf("key = %q, want colour", unknown.Key)
	}
	if len(unknown.Known) < 10 {
		t.Fatalf("known keys = %v, want the full schema", unknown.Known)
	}
	if !strings.Contains(err.Error(), "color") && !strings.Contains(err.Error(), "label") {
		t.Fatalf("message should list valid keys: %v", err)
	}
}

func TestNodePropsAcceptsKnownKeys(t *testing.T) {
	var p NodeProps
	if err := json.Unmarshal([]byte(`{
		"label":"Save","text":"body","placeholder":"type…","items":["a","b"],
		"columns":["c1"],"direction":"horizontal","ratio":0.3,"active_tab":"Tab 1",
		"ref":"design.md#x","disabled":true,"checked":true,"shape":"capsule",
		"icon":"play","arrange":"icon_left","active_index":1,"value":40,"min":0,"max":100
	}`), &p); err != nil {
		t.Fatalf("known keys rejected: %v", err)
	}
	if p.Shape != ShapeCapsule || p.Icon != "play" || p.ActiveIndex == nil || *p.ActiveIndex != 1 || p.Max != 100 {
		t.Fatalf("decoded props = %+v", p)
	}
}

func TestNodePropsPresentKeys(t *testing.T) {
	p := &NodeProps{Label: "x", Shape: ShapeCircle, Value: 0, Disabled: true}
	got := p.PresentKeys()
	want := map[string]bool{PropLabel: true, PropShape: true, PropDisabled: true}
	if len(got) != len(want) {
		t.Fatalf("PresentKeys = %v", got)
	}
	for _, k := range got {
		if !want[k] {
			t.Fatalf("unexpected key %q in %v", k, got)
		}
	}
	// 零值属性不算"写了"。
	if keys := (&NodeProps{}).PresentKeys(); len(keys) != 0 {
		t.Fatalf("empty props reported %v", keys)
	}
	if keys := (*NodeProps)(nil).PresentKeys(); len(keys) != 0 {
		t.Fatalf("nil props reported %v", keys)
	}
}

// 文档整体加载时同样严格：任何未知属性都会让 Load 失败（而不是悄悄丢掉）。
func TestDocumentRejectsUnknownProp(t *testing.T) {
	raw := `{
		"schema_version":"0.1","revision":0,
		"meta":{"title":"t"},
		"pages":[{"id":"p_x","name":"main_window","viewport":{"w":800,"h":600},
			"root":{"id":"n_1","name":"root","kind":"button","rect":{"w":10,"h":10},
				"props":{"color":"red"}}}],
		"annotations":[]
	}`
	fresh := &Document{}
	err := json.Unmarshal([]byte(raw), fresh)
	if err == nil {
		t.Fatalf("document with an unknown prop loaded fine: %+v", fresh)
	}
	if !strings.Contains(err.Error(), "color") {
		t.Fatalf("error should name the field: %v", err)
	}
}

func TestPropsSchemaShape(t *testing.T) {
	// 每个 kind 都自带 label/ref，且键不重复。
	for _, k := range AllNodeKinds {
		keys := PropKeys(k)
		seen := make(map[string]bool, len(keys))
		for _, key := range keys {
			if seen[key] {
				t.Fatalf("%s lists %q twice", k, key)
			}
			seen[key] = true
			if !KnownProp(key) {
				t.Fatalf("%s lists unknown prop %q", k, key)
			}
		}
		if !seen[PropLabel] || !seen[PropRef] {
			t.Fatalf("%s lacks the generic label/ref: %v", k, keys)
		}
	}
	// 专属字段确实只出现在该 kind 上。
	if KindSupportsProp(KindButton, PropShape) {
		t.Fatal("button should not accept placeholder shape")
	}
	if !KindSupportsProp(KindPlaceholder, PropShape) {
		t.Fatal("placeholder must accept shape")
	}
	if !KindSupportsProp(KindSegmented, PropActiveIndex) {
		t.Fatal("segmented must accept active_index")
	}
	if !KindSupportsProp(KindSlider, PropValue) {
		t.Fatal("slider must accept value")
	}
	// 枚举字段带取值清单。
	for _, spec := range PropsSchema(KindPlaceholder) {
		if spec.Key == PropShape && len(spec.Enum) != len(AllShapes) {
			t.Fatalf("shape enum = %v", spec.Enum)
		}
	}
}

func TestHostsChildren(t *testing.T) {
	for _, k := range []NodeKind{KindContainer, KindSplitPane, KindTabs, KindModal, KindCard, KindToolbar, KindStatusbar} {
		if !HostsChildren(k) {
			t.Fatalf("%s should host children", k)
		}
	}
	for _, k := range []NodeKind{KindButton, KindInput, KindText, KindPlaceholder, KindTable} {
		if HostsChildren(k) {
			t.Fatalf("%s should not host children", k)
		}
	}
}

func TestNextPageID(t *testing.T) {
	doc := NewDocument("t")
	if got := doc.NextPageID(); got != "p_0001" {
		t.Fatalf("empty doc NextPageID = %q", got)
	}
	doc.Pages = []Page{{ID: "p_0007", Name: "a"}}
	if got := doc.NextPageID(); got != "p_0008" {
		t.Fatalf("NextPageID = %q, want p_0008", got)
	}
}
