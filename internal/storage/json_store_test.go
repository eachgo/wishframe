package storage

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

func samplePath() string {
	return filepath.Join("..", "..", "testdata", "sample.wishframe.json")
}

func loadSample(t *testing.T) *document.Document {
	t.Helper()
	doc, err := NewJSONFileStore().Load(samplePath())
	if err != nil {
		t.Fatalf("loading the sample fixture failed: %v", err)
	}
	return doc
}

func TestLoadSampleFixture(t *testing.T) {
	doc := loadSample(t)

	if doc.SchemaVersion != document.SchemaVersion {
		t.Errorf("SchemaVersion = %q", doc.SchemaVersion)
	}
	if doc.Revision != 14 {
		t.Errorf("Revision = %d, want 14", doc.Revision)
	}
	if doc.Meta.Title != "Workspace Main Prototype" {
		t.Errorf("Title = %q", doc.Meta.Title)
	}
	if !reflect.DeepEqual(doc.Meta.DesignRefs, []string{"docs/design.md"}) {
		t.Errorf("DesignRefs = %v", doc.Meta.DesignRefs)
	}
	if len(doc.Pages) != 2 || len(doc.Annotations) != 5 {
		t.Fatalf("pages=%d annotations=%d, want 2/5", len(doc.Pages), len(doc.Annotations))
	}

	// 工具栏 / 分栏 / 树形大纲 / 占位区 / 动态状态 / 批注都必须出现在样例里。
	main, ok := doc.FindPage("main_window")
	if !ok {
		t.Fatal("main_window page missing")
	}
	if main.Viewport.W != 1280 || main.Viewport.H != 800 {
		t.Errorf("main viewport = %+v", main.Viewport)
	}
	if len(main.States) != 2 || main.ActiveState != "default" {
		t.Errorf("main page states = %+v active=%q", main.States, main.ActiveState)
	}

	assertNode := func(pageID, name string, kind document.NodeKind) *document.Node {
		t.Helper()
		n, ok := doc.FindNodeByName(pageID, name)
		if !ok {
			t.Fatalf("node %q missing from page %q", name, pageID)
		}
		if n.Kind != kind {
			t.Errorf("node %q kind = %q, want %q", name, n.Kind, kind)
		}
		return n
	}
	assertNode("p_main", "top_toolbar", document.KindToolbar)
	assertNode("p_main", "workspace_split", document.KindSplitPane)
	tree := assertNode("p_main", "sidebar_tree", document.KindTree)
	if len(tree.States) != 2 || tree.ActiveState != "default" {
		t.Errorf("sidebar_tree states = %+v", tree.States)
	}
	canvas := assertNode("p_main", "editor_canvas", document.KindPlaceholder)
	if canvas.Props == nil || canvas.Props.Ref != "docs/design.md#canvas" {
		t.Errorf("editor_canvas props = %+v", canvas.Props)
	}
	assertNode("p_main", "status_bar", document.KindStatusbar)
	assertNode("p_settings", "settings_modal", document.KindModal)
	tabs := assertNode("p_settings", "settings_tabs", document.KindTabs)
	if tabs.Props == nil || tabs.Props.ActiveTab != "General" {
		t.Errorf("settings_tabs props = %+v", tabs.Props)
	}

	open, resolved := 0, 0
	for _, a := range doc.Annotations {
		switch a.Status {
		case document.StatusOpen:
			open++
		case document.StatusResolved:
			resolved++
		}
	}
	if open != 4 || resolved != 1 {
		t.Errorf("annotation statuses open=%d resolved=%d, want 4/1", open, resolved)
	}
	pageAnn, ok := doc.FindAnnotation("a_0005")
	if !ok {
		t.Fatal("coordinate annotation a_0005 missing")
	}
	if pageAnn.Target.PageID != "p_settings" || pageAnn.Target.X == nil || pageAnn.Target.Y == nil {
		t.Errorf("coordinate annotation target = %+v", pageAnn.Target)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	store := NewJSONFileStore()
	original := loadSample(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "roundtrip.wishframe.json")
	if err := store.Save(path, original); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	text := string(raw)
	if !strings.HasSuffix(text, "}\n") {
		t.Error("saved file must end with a trailing newline")
	}
	if !strings.Contains(text, "\n  \"schema_version\": \"0.1\"") {
		t.Error("saved file must use two-space indentation")
	}
	if strings.Contains(text, "\t") {
		t.Error("saved file must not contain tabs")
	}

	reloaded, err := store.Load(path)
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if !reflect.DeepEqual(reloaded, original) {
		t.Fatalf("round trip changed the document:\n got %#v\nwant %#v", reloaded, original)
	}
	if err := reloaded.Validate(); err != nil {
		t.Fatalf("reloaded document invalid: %v", err)
	}
}

func TestSaveOverwritesAtomically(t *testing.T) {
	store := NewJSONFileStore()
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.wishframe.json")

	doc := loadSample(t)
	if err := store.Save(path, doc); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	doc.Meta.Title = "Second Title"
	doc.Revision = 15
	if err := store.Save(path, doc); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	reloaded, err := store.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if reloaded.Meta.Title != "Second Title" || reloaded.Revision != 15 {
		t.Fatalf("overwrite did not take effect: %+v rev=%d", reloaded.Meta, reloaded.Revision)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("atomic write left extra files behind: %v", names)
	}
}

func TestSaveRejectsInvalidDocument(t *testing.T) {
	store := NewJSONFileStore()
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.wishframe.json")

	doc := loadSample(t)
	doc.Pages[0].Root.Children[1].Name = "top_toolbar" // 同页重名
	if err := store.Save(path, doc); err == nil {
		t.Fatal("Save must reject an invalid document")
	} else if !strings.Contains(err.Error(), "invalid document") {
		t.Fatalf("error = %q", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid document must not be written to disk (stat err = %v)", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed Save left files behind: %v", entries[0].Name())
	}
}

func TestSaveRejectsNilDocument(t *testing.T) {
	err := NewJSONFileStore().Save(filepath.Join(t.TempDir(), "nil.json"), nil)
	if err == nil || !strings.Contains(err.Error(), "nil document") {
		t.Fatalf("error = %v", err)
	}
}

func TestSaveFailsCleanlyWhenDirectoryMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing", "doc.wishframe.json")
	err := NewJSONFileStore().Save(path, loadSample(t))
	if err == nil {
		t.Fatal("Save into a missing directory must fail")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("no file should exist after a failed Save (stat err = %v)", statErr)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatalf("ReadDir: %v", readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("failed Save left artifacts behind: %v", entries[0].Name())
	}
}

func TestLoadErrors(t *testing.T) {
	store := NewJSONFileStore()
	dir := t.TempDir()

	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		return path
	}

	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"empty file", "", "decode"},
		{"truncated json", `{"schema_version": "0.1",`, "decode"},
		{"not json", "this is not json at all", "decode"},
		{"trailing data", `{"schema_version":"0.1","pages":[],"annotations":[]} {"extra":1}`, "trailing data"},
		{"unsupported schema", `{"schema_version":"9.9","pages":[],"annotations":[]}`, "invalid document"},
		{"duplicate names", `{
			"schema_version": "0.1",
			"pages": [{
				"id": "p", "name": "page", "viewport": {"w": 100, "h": 100},
				"root": {"id": "n1", "name": "dup", "kind": "text", "rect": {"x":0,"y":0,"w":1,"h":1},
					"children": [{"id": "n2", "name": "dup", "kind": "text", "rect": {"x":0,"y":0,"w":1,"h":1}}]}
			}],
			"annotations": []
		}`, "invalid document"},
		{"unknown node kind", `{
			"schema_version": "0.1",
			"pages": [{
				"id": "p", "name": "page", "viewport": {"w": 100, "h": 100},
				"root": {"id": "n1", "name": "root", "kind": "chart", "rect": {"x":0,"y":0,"w":1,"h":1}}
			}],
			"annotations": []
		}`, "invalid document"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Load(write(strings.ReplaceAll(tc.name, " ", "_")+".json", tc.content))
			if err == nil {
				t.Fatalf("expected an error for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}

	if _, err := store.Load(filepath.Join(dir, "does-not-exist.json")); err == nil {
		t.Fatal("loading a missing file must fail")
	}
}

func TestInterfaceCompliance(t *testing.T) {
	var store Store = NewJSONFileStore()
	if _, ok := store.(*JSONFileStore); !ok {
		t.Fatal("NewJSONFileStore must return a *JSONFileStore")
	}
}

// TestDecodeJSONMatchesLoad DecodeJSON 与 Load 必须完全等价：
// 内嵌示例走前者，磁盘文件走后者，两条路不能有校验宽严差异。
func TestDecodeJSONMatchesLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.wishframe.json")
	doc := document.NewDocument("Decode")
	if err := NewJSONFileStore().Save(path, doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fromDisk, err := NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	fromBytes, err := DecodeJSON(data, "mem")
	if err != nil {
		t.Fatal(err)
	}
	if fromDisk.Meta.Title != fromBytes.Meta.Title || len(fromDisk.Pages) != len(fromBytes.Pages) {
		t.Fatalf("decoded docs differ: %+v vs %+v", fromDisk, fromBytes)
	}

	// 坏数据与尾随内容都必须被拒绝（错误信息里带 source）。
	if _, err := DecodeJSON([]byte("{"), "mem"); err == nil {
		t.Fatal("truncated JSON accepted")
	} else if !strings.Contains(err.Error(), "mem") {
		t.Fatalf("error lacks the source: %v", err)
	}
	if _, err := DecodeJSON(append(data, []byte("{}")...), "mem"); err == nil {
		t.Fatal("trailing data accepted")
	}
	// 校验失败：没有任何页面。
	if _, err := DecodeJSON([]byte(`{"schema_version":"1","pages":[]}`), "mem"); err == nil {
		t.Fatal("invalid document accepted")
	}
}
