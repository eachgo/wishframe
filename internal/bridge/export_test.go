package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// exportBackend 造一份两页、带一条跳转与一条批注的文档。
func exportBackend(t *testing.T) *stubBackend {
	t.Helper()
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Meta:          document.Meta{Title: "导出样例"},
		Pages: []document.Page{
			{ID: "p_a", Name: "首页", Viewport: document.Viewport{W: 320, H: 200},
				Root: &document.Node{ID: "n_a", Name: "a_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200},
					Children: []*document.Node{{
						ID: "n_go", Name: "go", Kind: document.KindButton,
						Rect:  document.Rect{X: 20, Y: 20, W: 100, H: 32},
						Props: &document.NodeProps{Label: "去详情", LinkPage: "p_b"},
					}}}},
			{ID: "p_b", Name: "详情", Viewport: document.Viewport{W: 320, H: 200},
				Root: &document.Node{ID: "n_b", Name: "b_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200}}},
		},
		Annotations: []document.Annotation{{
			ID: "a1", Target: document.AnnotationTarget{PageID: "p_a", NodeID: "n_go"},
			Author: document.AuthorHuman, Kind: document.AnnotationIntent,
			Body: "这是批注正文", Status: document.StatusOpen,
		}},
	}
	b := newTestBackend(t)
	b.bus = command.NewBus(doc)
	return b
}

// TestExportHTMLOverRPC doc.export_html 返回自包含 HTML 与统计。
func TestExportHTMLOverRPC(t *testing.T) {
	h := NewHandler(exportBackend(t))
	_, raw := rpc(t, h, MethodExportHTML, ExportHTMLParams{})
	var res ExportHTMLResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.PageCount != 2 || res.HotspotCount != 1 || res.Title != "导出样例" {
		t.Fatalf("result = %+v", res)
	}
	for _, want := range []string{"<!DOCTYPE html>", `data-target="p_b"`, "这是批注正文", `id="wf-ann-drawer"`} {
		if !strings.Contains(res.HTML, want) {
			t.Fatalf("html lacks %q", want)
		}
	}
}

// TestExportHTMLAnnotationsOff annotations=false 时不画角标也不出抽屉。
func TestExportHTMLAnnotationsOff(t *testing.T) {
	h := NewHandler(exportBackend(t))
	off := false
	_, raw := rpc(t, h, MethodExportHTML, ExportHTMLParams{Annotations: &off})
	var res ExportHTMLResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.HTML, `id="wf-ann-drawer"`) {
		t.Fatal("annotations=false still rendered the drawer")
	}
	if strings.Contains(res.HTML, "这是批注正文") {
		t.Fatal("annotations=false still embedded the annotation body")
	}
}

// TestExportHTMLRejectsUnknownField 严格解码：未知字段是参数错误。
func TestExportHTMLRejectsUnknownField(t *testing.T) {
	h := NewHandler(exportBackend(t))
	req := Request{JSONRPC: JSONRPCVersion, ID: []byte("1"), Method: MethodExportHTML,
		Params: []byte(`{"annotation":true}`)}
	resp := h.Handle(req)
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("unknown field = %+v, want -32602", resp.Error)
	}
}

// TestExportHTMLIsReadOnly 导出不改文档、不涨修订号。
func TestExportHTMLIsReadOnly(t *testing.T) {
	b := exportBackend(t)
	h := NewHandler(b)
	rev := b.bus.Revision()
	if resp, _ := rpc(t, h, MethodExportHTML, ExportHTMLParams{}); resp.Error != nil {
		t.Fatalf("export: %+v", resp.Error)
	}
	if got := b.bus.Revision(); got != rev {
		t.Fatalf("revision changed from %d to %d", rev, got)
	}
}

// TestSchemaDocumentsExport 自描述里有导出说明。
func TestSchemaDocumentsExport(t *testing.T) {
	s := BuildSchema()
	if !strings.Contains(s.ExportRule, "doc.export_html") {
		t.Fatalf("export_rule = %q", s.ExportRule)
	}
	ov, err := BuildSchemaSection(SchemaSectionOverview)
	if err != nil || ov.ExportRule == "" {
		t.Fatalf("overview lost the export rule: %v", err)
	}
}
