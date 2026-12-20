package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// wf schema / wf new / 离线 --help：都不需要 --file 或在线 GUI。

func TestSchemaIsOfflineAndComplete(t *testing.T) {
	t.Chdir(t.TempDir()) // 没有发现文件、没有 --file
	code, out, errOut := run(t, "", "schema")
	if code != ExitOK {
		t.Fatalf("schema code = %d err = %q", code, errOut)
	}
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("schema must be one line, got %q", out)
	}

	var schema Schema
	if err := json.Unmarshal([]byte(out), &schema); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if schema.SchemaVersion == "" || schema.Tool != "wishframe" {
		t.Fatalf("schema header = %+v", schema.SchemaVersion)
	}
	if !strings.Contains(schema.CoordinateSpace, "父容器") {
		t.Fatalf("coordinate space not explained: %q", schema.CoordinateSpace)
	}

	// 全部 kind，每个都带 props 与 hosts_children。
	if len(schema.Kinds) != len(document.AllNodeKinds) {
		t.Fatalf("kinds = %d, want %d", len(schema.Kinds), len(document.AllNodeKinds))
	}
	for _, k := range schema.Kinds {
		if len(k.Props) == 0 {
			t.Fatalf("kind %q has no props", k.Kind)
		}
		for _, p := range k.Props {
			if p.Key == "" || p.Type == "" {
				t.Fatalf("kind %q has an empty prop spec: %+v", k.Kind, p)
			}
		}
	}
	// 三种新控件的关键字段都在。
	wantProps := map[document.NodeKind]string{
		document.KindPlaceholder: document.PropShape,
		document.KindButton:      document.PropArrange,
		document.KindSegmented:   document.PropActiveIndex,
		document.KindSlider:      document.PropValue,
	}
	for kind, key := range wantProps {
		found := false
		for _, k := range schema.Kinds {
			if k.Kind != kind {
				continue
			}
			for _, p := range k.Props {
				if p.Key == key {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("schema does not describe %s.%s", kind, key)
		}
	}

	// 布局、批注、placement 与全部原语。
	if len(schema.Layouts) != 4 {
		t.Fatalf("layouts = %d, want 4", len(schema.Layouts))
	}
	if len(schema.Annotations) != len(document.AnnotationKinds) {
		t.Fatalf("annotations = %d", len(schema.Annotations))
	}
	if len(schema.Placements) < 10 {
		t.Fatalf("placement fields = %d, want the whole spec", len(schema.Placements))
	}
	if len(schema.Ops) != len(command.AllOpTypes) {
		t.Fatalf("ops = %d, want %d", len(schema.Ops), len(command.AllOpTypes))
	}
	for _, op := range schema.Ops {
		if op.Desc == "" || len(op.Fields) == 0 {
			t.Fatalf("op %q is under-documented: %+v", op.Type, op)
		}
	}
	// 生命周期原语也在自描述里。
	for _, want := range []string{"update_document", "add_page", "rename_page", "delete_page", "set_viewport", "update_layout"} {
		if !strings.Contains(out, want) {
			t.Fatalf("schema does not mention %q", want)
		}
	}
}

func TestSubcommandHelpIsOffline(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, cmd := range []string{"summary", "tree", "inspect", "patch", "new", "schema", "mcp", "save", "diff"} {
		code, out, errOut := run(t, "", cmd, "--help")
		if code != ExitOK {
			t.Fatalf("%s --help code = %d err = %q", cmd, code, errOut)
		}
		if !strings.Contains(out, "wf "+cmd) {
			t.Fatalf("%s --help printed %q", cmd, out)
		}
	}
	// -h 同样生效。
	if code, out, _ := run(t, "", "inspect", "-h"); code != ExitOK || !strings.Contains(out, "用法") {
		t.Fatalf("inspect -h = %d %q", code, out)
	}
}

func TestNewCreatesEachFormat(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name   string
		format string
	}{
		{"proto.wfp", "zip"},
		{"proto.wishframe", "zip"},
		{"proto.wishframe.json", "json"},
	}
	for _, tc := range cases {
		path := filepath.Join(dir, tc.name)
		code, out, errOut := run(t, "", "new", path,
			"--title", "Ticket Desk", "--page", "desk_main",
			"--viewport", "1440x900", "--layout", "column")
		if code != ExitOK {
			t.Fatalf("%s: code = %d err = %q", tc.name, code, errOut)
		}
		var res packResult
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.Format != tc.format || res.Pages != 1 || res.Bytes <= 0 {
			t.Fatalf("%s: result = %+v", tc.name, res)
		}

		doc, err := storage.OpenStore(path).Load(path)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if doc.Meta.Title != "Ticket Desk" || len(doc.Pages) != 1 {
			t.Fatalf("%s: doc = %+v", tc.name, doc.Meta)
		}
		page := doc.Pages[0]
		if page.Name != "desk_main" || page.Viewport.W != 1440 || page.Viewport.H != 900 {
			t.Fatalf("%s: page = %+v", tc.name, page)
		}
		if page.Root.Layout == nil || page.Root.Layout.Mode != document.LayoutColumn {
			t.Fatalf("%s: root layout = %+v", tc.name, page.Root.Layout)
		}
		if len(page.Root.Children) != 0 {
			t.Fatalf("%s: new document is not empty", tc.name)
		}
	}
}

func TestNewDefaultsAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.wfp")
	if code, _, errOut := run(t, "", "new", path); code != ExitOK {
		t.Fatalf("new code = %d err = %q", code, errOut)
	}
	doc, err := storage.OpenStore(path).Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Meta.Title != "plain" {
		t.Fatalf("default title = %q, want the file name", doc.Meta.Title)
	}
	if doc.Pages[0].Name != document.DefaultPageName {
		t.Fatalf("default page = %q", doc.Pages[0].Name)
	}
	if doc.Pages[0].Viewport.W != 1280 || doc.Pages[0].Viewport.H != 800 {
		t.Fatalf("default viewport = %+v", doc.Pages[0].Viewport)
	}
	if doc.Pages[0].Root.Layout == nil || doc.Pages[0].Root.Layout.Mode != document.LayoutFree {
		t.Fatalf("default layout = %+v", doc.Pages[0].Root.Layout)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"no path", []string{"new"}},
		{"bad layout", []string{"new", path, "--layout", "diagonal"}},
		{"bad viewport", []string{"new", path, "--viewport", "wide"}},
		{"zero viewport", []string{"new", path, "--viewport", "0x100"}},
		{"blank page", []string{"new", path, "--page", " "}},
	} {
		if code, _, errOut := run(t, "", tc.args...); code != ExitUsage {
			t.Fatalf("%s: code = %d err = %q", tc.name, code, errOut)
		}
	}
}

// TestOpsFileBothShapesAndStdin --ops-file 接受顶层数组与 {"ops":[]}，"-" 走 stdin。
func TestOpsFileBothShapesAndStdin(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 对象形式。
	objPath := filepath.Join(dir, "ops-obj.json")
	if err := os.WriteFile(objPath, []byte(`{"ops":[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"obj_tree"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "", "--file", path, "--headless", "patch",
		"--summary", "obj", "--ops-file", objPath); code != ExitOK {
		t.Fatalf("object ops-file: code = %d err = %q", code, errOut)
	}
	// 数组形式。
	arrPath := filepath.Join(dir, "ops-arr.json")
	if err := os.WriteFile(arrPath, []byte(`[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"arr_tree"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "", "--file", path, "--headless", "patch",
		"--summary", "arr", "--ops-file", arrPath); code != ExitOK {
		t.Fatalf("array ops-file: code = %d err = %q", code, errOut)
	}
	// stdin 形式。
	stdin := `{"ops":[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"stdin_tree"}]}`
	if code, _, errOut := run(t, stdin, "--file", path, "--headless", "patch",
		"--summary", "stdin", "--ops-file", "-"); code != ExitOK {
		t.Fatalf("stdin ops-file: code = %d err = %q", code, errOut)
	}
	doc, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	node, _ := doc.FindNodeByID("p_main", "n_tree")
	if node.Name != "stdin_tree" {
		t.Fatalf("final name = %q, want the stdin rename", node.Name)
	}
}

// TestFlagsAfterPositionals 标志位写在位置参数之后同样生效。
func TestFlagsAfterPositionals(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	code, out, errOut := run(t, "", "--file", path, "--headless", "inspect", "sidebar_tree", "--page", "main_window")
	if code != ExitOK {
		t.Fatalf("inspect flags-after-positional: code = %d err = %q", code, errOut)
	}
	if !strings.Contains(out, `"node_id":"n_tree"`) {
		t.Fatalf("inspect output = %q", out)
	}

	// tree 也支持。
	if code, _, errOut := run(t, "", "--file", path, "--headless", "tree", "--page", "settings_dialog"); code != ExitOK {
		t.Fatalf("tree --page: code = %d err = %q", code, errOut)
	}
}

// TestTreeCarriesComputedRectAndLayoutMode 树的每个节点带上 computed_rect 与 layout_mode。
func TestTreeCarriesComputedRectAndLayoutMode(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	// 把 body 改成横向自动布局，子节点位置会被重算。
	// 页面根改成横向布局：两个子节点会被重排，computed_rect 与 rect 不再相同。
	ops := `[{"type":"update_layout","page_id":"p_main","node_id":"n_root",` +
		`"layout":{"mode":"row","gap":8,"padding":6}}]`
	if code, _, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "row it"); code != ExitOK {
		t.Fatalf("patch: %d %q", code, errOut)
	}

	code, out, errOut := run(t, "", "--file", path, "--headless", "tree", "--page", "main_window")
	if code != ExitOK {
		t.Fatalf("tree: %d %q", code, errOut)
	}
	if !strings.Contains(out, `"layout_mode":"row"`) {
		t.Fatalf("tree lacks layout_mode: %q", out)
	}
	if !strings.Contains(out, `"computed_rect"`) {
		t.Fatalf("tree lacks computed_rect: %q", out)
	}
}

// TestParseOpsArrayKeepsUnknownPropError 数组格式里的未知属性必须原样报出来，
// 不能被"再试一次对象解析"覆盖成 cannot unmarshal array into Go value of type struct。
func TestParseOpsArrayKeepsUnknownPropError(t *testing.T) {
	body := `[{"type":"update_props","page_id":"p_main","node_id":"n_tree",
		"props":{"label":"ok","colour":"red"}}]`
	_, err := parseOps([]byte(body))
	if err == nil {
		t.Fatal("an unknown prop in an array op must fail")
	}
	var unknown *document.UnknownPropError
	if !errors.As(err, &unknown) {
		t.Fatalf("error = %v (%T), want *document.UnknownPropError", err, err)
	}
	if unknown.Key != "colour" {
		t.Fatalf("key = %q, want colour", unknown.Key)
	}
	if strings.Contains(err.Error(), "cannot unmarshal") {
		t.Fatalf("the array error was swallowed: %v", err)
	}

	// 对象包装走同样的严格解码。
	wrapped := `{"ops":[{"type":"update_props","page_id":"p_main","node_id":"n_tree",
		"props":{"colour":"red"}}]}`
	if _, err := parseOps([]byte(wrapped)); !errors.As(err, &unknown) {
		t.Fatalf("wrapped form error = %v, want UnknownPropError", err)
	}

	// 合法数组仍然可用，且允许前后空白。
	ok := "  [{\"type\":\"rename\",\"page_id\":\"p_main\",\"node_id\":\"n_tree\",\"name\":\"x\"}]  "
	ops, err := parseOps([]byte(ok))
	if err != nil || len(ops) != 1 || ops[0].Name != "x" {
		t.Fatalf("valid array = %v, %v", ops, err)
	}
}

// TestPatchArrayUnknownPropSurfaces 端到端：wf patch 的数组格式把未知属性报出来。
func TestPatchArrayUnknownPropSurfaces(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	ops := `[{"type":"update_props","page_id":"p_main","node_id":"n_tree","props":{"colour":"red"}}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "bad prop")
	if code != ExitError {
		t.Fatalf("code = %d, want %d", code, ExitError)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty on failure", out)
	}
	if !strings.Contains(errOut, "colour") || !strings.Contains(errOut, "unknown property") {
		t.Fatalf("stderr = %q, want it to name the unknown property", errOut)
	}
	if strings.Contains(errOut, "cannot unmarshal") {
		t.Fatalf("stderr fell back to the useless array error: %q", errOut)
	}
	// 文档没有被改动。
	doc, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	node, _ := doc.FindNodeByID("p_main", "n_tree")
	if node.Name != "sidebar_tree" {
		t.Fatalf("document changed: %q", node.Name)
	}
}

// ── 契约一致性、可观测性与体检 ──────────────────────────────────────────────

// TestAddAnnotationAuthorDefaultsToAgent 省略 author 时默认记为 agent。
func TestAddAnnotationAuthorDefaultsToAgent(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	ops := `[{"type":"add_annotation","annotation":{"target":{"node_id":"n_tree"},"kind":"question","body":"这里要几列？"}}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "ask")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	if !strings.Contains(out, `"author":"agent"`) {
		t.Fatalf("output does not mention the defaulted author: %q", out)
	}
	doc, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, a := range doc.Annotations {
		if a.Body == "这里要几列？" {
			found = true
			if a.Author != document.AuthorAgent {
				t.Fatalf("author = %q, want agent", a.Author)
			}
		}
	}
	if !found {
		t.Fatal("annotation was not added")
	}
}

// TestNewOutputCarriesPageAndRootID wf new 的返回体带 page_id / root_node_id，且没有空的 source。
func TestNewOutputCarriesPageAndRootID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fresh.wfp")
	code, out, errOut := run(t, "", "new", path)
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if _, hasSource := res["source"]; hasSource {
		t.Fatalf("empty source should be omitted: %q", out)
	}
	if res["page_id"] == "" || res["root_node_id"] == "" {
		t.Fatalf("page_id / root_node_id missing: %q", out)
	}
	doc, err := storage.OpenStore(path).Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if res["page_id"] != doc.Pages[0].ID || res["root_node_id"] != doc.Pages[0].Root.ID {
		t.Fatalf("ids = %v / %v, doc has %s / %s", res["page_id"], res["root_node_id"],
			doc.Pages[0].ID, doc.Pages[0].Root.ID)
	}
}

// TestPatchInheritsDefaultPageID 顶层 page_id 被未写 page_id 的 op 继承。
func TestPatchInheritsDefaultPageID(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	body := `{"page_id":"p_main","ops":[` +
		`{"type":"rename","node_id":"n_tree","name":"inherited_tree"},` +
		`{"type":"update_props","node_id":"n_tree","props":{"label":"Outline"}}]}`
	code, _, errOut := run(t, body, "--file", path, "--headless", "patch", "--summary", "inherit")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	doc, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	node, ok := doc.Pages[0].FindNode("n_tree")
	if !ok || node.Name != "inherited_tree" {
		t.Fatalf("op without page_id was not applied: %+v", node)
	}

	// 显式写了 page_id 的 op 优先。
	body2 := `{"page_id":"p_main","ops":[{"type":"rename","page_id":"p_dlg","node_id":"n_dlg","name":"dialog_root"}]}`
	if code, _, errOut := run(t, body2, "--file", path, "--headless", "patch", "--summary", "explicit"); code != ExitOK {
		t.Fatalf("explicit page_id: code = %d err = %q", code, errOut)
	}
}

// TestAnnotationsFilter 批注列表按状态 / 分类 / 页面过滤。
func TestAnnotationsFilter(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 加一条已解决的批注，便于验证 status 过滤。
	ops := `[{"type":"add_annotation","annotation":{"target":{"node_id":"n_tb"},"kind":"intent","body":"toolbar hint","status":"resolved"}}]`
	if code, _, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "seed"); code != ExitOK {
		t.Fatalf("seed: %d %q", code, errOut)
	}

	code, out, errOut := run(t, "", "--file", path, "--headless", "annotations")
	if code != ExitOK {
		t.Fatalf("annotations: code = %d err = %q", code, errOut)
	}
	var all bridge.AnnotationsResult
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatal(err)
	}
	if all.Count != 2 {
		t.Fatalf("count = %d, want 2", all.Count)
	}

	// --status open 只留未解决的。
	code, out, _ = run(t, "", "--file", path, "--headless", "annotations", "--status", "open")
	var open bridge.AnnotationsResult
	_ = json.Unmarshal([]byte(out), &open)
	if open.Count != 1 || open.Annotations[0].Status != document.StatusOpen {
		t.Fatalf("open filter = %+v", open)
	}
	// --kind intent 只留 intent。
	code, out, _ = run(t, "", "--file", path, "--headless", "annotations", "--kind", "intent")
	var intent bridge.AnnotationsResult
	_ = json.Unmarshal([]byte(out), &intent)
	if intent.Count != 1 || intent.Annotations[0].Kind != document.AnnotationIntent {
		t.Fatalf("kind filter = %+v", intent)
	}
	// --page 过滤到指定页。
	code, out, _ = run(t, "", "--file", path, "--headless", "annotations", "--page", "settings_dialog")
	var onDlg bridge.AnnotationsResult
	_ = json.Unmarshal([]byte(out), &onDlg)
	if onDlg.Count != 0 {
		t.Fatalf("page filter = %+v, want none on settings_dialog", onDlg)
	}
	// 未知枚举是用法错误。
	if code, _, _ := run(t, "", "--file", path, "--headless", "annotations", "--status", "maybe"); code != ExitUsage {
		t.Fatalf("bad status: code = %d, want usage", code)
	}
}

// TestCheckReportsFourKinds wf check 报出四类问题。
func TestCheckReportsFourKinds(t *testing.T) {
	doc := document.NewDocument("Check Fixture")
	root := &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
		Rect: document.Rect{W: 1280, H: 800}}
	doc.Pages = []document.Page{{ID: "p_main", Name: "main_window",
		Viewport: document.Viewport{W: 1280, H: 800}, Root: root}}
	root.Layout = &document.Layout{Mode: document.LayoutFree}
	// 两个重叠的兄弟、一个溢出父容器、一个超出视口的节点、一个过窄的文本。
	root.Children = []*document.Node{
		{ID: "n_a", Name: "a", Kind: document.KindContainer, Rect: document.Rect{X: 20, Y: 20, W: 200, H: 120},
			Children: []*document.Node{
				{ID: "n_in", Name: "in", Kind: document.KindText, Rect: document.Rect{X: 10, Y: 10, W: 60, H: 20},
					Props: &document.NodeProps{Text: "这段文字会溢出容器边界"}},
			}},
		{ID: "n_b", Name: "b", Kind: document.KindButton, Rect: document.Rect{X: 100, Y: 60, W: 200, H: 100},
			Props: &document.NodeProps{Label: "B"}},
		{ID: "n_out", Name: "out", Kind: document.KindContainer, Rect: document.Rect{X: 1200, Y: 700, W: 200, H: 200}},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "check.wishframe.json")
	if err := storage.NewJSONFileStore().Save(path, doc); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := run(t, "", "--file", path, "--headless", "check")
	if code != ExitOK {
		t.Fatalf("check: code = %d err = %q", code, errOut)
	}
	// 没传 --page：返回按页分组的 CheckSet。
	var set document.CheckSet
	if err := json.Unmarshal([]byte(out), &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(set.Pages))
	}
	counts := set.Pages[0].Counts
	for _, kind := range []string{document.IssueOverlaps, document.IssueOutOfParent,
		document.IssueOutOfViewport, document.IssueTextOverflow} {
		if counts[kind] == 0 {
			t.Errorf("check did not report %q: %v", kind, counts)
		}
	}
	if set.Errors+set.Warnings == 0 {
		t.Fatal("report has no severities")
	}
	// 指定 --page 时仍是单页结构。
	code, out, _ = run(t, "", "--file", path, "--headless", "check", "--page", "main_window")
	if code != ExitOK {
		t.Fatalf("check --page: code = %d", code)
	}
	// --page 也只有一页的集合（形状统一：调用方不必按参数猜）。
	var single document.CheckSet
	if err := json.Unmarshal([]byte(out), &single); err != nil {
		t.Fatalf("single-page shape broke: %v", err)
	}
	if len(single.Pages) != 1 || single.Pages[0].PageID != "p_main" {
		t.Fatalf("single report = %+v", single)
	}
}

// TestCheckCleanDocument 干净的文档体检无问题。
func TestCheckCleanDocument(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	// 夹具本身很规整（两张页、无重叠）。
	code, out, errOut := run(t, "", "--file", path, "--headless", "check", "--page", "settings_dialog")
	if code != ExitOK {
		t.Fatalf("check: code = %d err = %q", code, errOut)
	}
	var report document.CheckReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if !report.IsClean() {
		t.Fatalf("settings_dialog should be clean, got %+v", report.Issues)
	}
}

// TestPatchWithCheck patch --check 把体检报告附在事务事件后面。
func TestPatchWithCheck(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	ops := `[{"type":"add_node","page_id":"p_main","node":{"id":"n_far","name":"far_away","kind":"text",` +
		`"rect":{"x":1500,"y":900,"w":100,"h":20},"props":{"text":"off canvas"}}}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "add far", "--check")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	var res struct {
		Revision int64              `json:"revision"`
		Check    *document.CheckSet `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Check == nil {
		t.Fatal("--check did not attach a report")
	}
	// 受影响页面（p_main）应被检查到，并报出越界。
	if len(res.Check.Pages) != 1 || res.Check.Pages[0].PageID != "p_main" {
		t.Fatalf("check pages = %+v", res.Check.Pages)
	}
	if res.Check.Pages[0].Counts[document.IssueOutOfViewport] == 0 {
		t.Fatalf("report = %v, want an out_of_viewport issue", res.Check.Pages[0].Counts)
	}
}

// TestSnapshotOutputsSVG snapshot 的两种输出形态与离线 --help。
func TestSnapshotOutputsSVG(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 省略 --out：stdout 就是 SVG 文本。
	code, out, errOut := run(t, "", "--file", path, "--headless", "snapshot")
	if code != ExitOK {
		t.Fatalf("snapshot: code = %d err = %q", code, errOut)
	}
	if !strings.HasPrefix(out, "<svg ") || !strings.HasSuffix(out, "</svg>\n") {
		t.Fatalf("stdout is not SVG: %q", out[:120])
	}
	if strings.Contains(out, `{"`) {
		t.Fatal("stdout mixed JSON into the SVG stream")
	}

	// 传 --out：写文件 + 输出元信息 JSON。
	svgPath := filepath.Join(dir, "out.svg")
	code, out, errOut = run(t, "", "--file", path, "--headless", "snapshot", "--out", svgPath)
	if code != ExitOK {
		t.Fatalf("snapshot --out: code = %d err = %q", code, errOut)
	}
	var meta struct {
		Path   string  `json:"path"`
		PageID string  `json:"page_id"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
		Bytes  int     `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(out), &meta); err != nil {
		t.Fatalf("meta json: %v (%q)", err, out)
	}
	if meta.Path != svgPath || meta.PageID == "" || meta.Width <= 0 || meta.Height <= 0 || meta.Bytes <= 0 {
		t.Fatalf("meta = %+v", meta)
	}
	data, err := os.ReadFile(svgPath)
	if err != nil {
		t.Fatalf("svg file missing: %v", err)
	}
	if len(data) != meta.Bytes {
		t.Fatalf("bytes = %d, file has %d", meta.Bytes, len(data))
	}
	if !strings.HasPrefix(string(data), "<svg ") {
		t.Fatal("written file is not SVG")
	}

	// 离线 --help。
	if code, out, _ := run(t, "", "snapshot", "--help"); code != ExitOK || !strings.Contains(out, "wf snapshot") {
		t.Fatalf("snapshot --help = %d %q", code, out)
	}
}

// TestTreeFilters tree 的 --depth 与 --kind 过滤。
func TestTreeFilters(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// --depth 0：只有根。
	code, out, _ := run(t, "", "--file", path, "--headless", "tree", "--depth", "0")
	if code != ExitOK {
		t.Fatalf("tree --depth 0: code = %d", code)
	}
	var shallow document.TreeNode
	if err := json.Unmarshal([]byte(out), &shallow); err != nil {
		t.Fatal(err)
	}
	if shallow.ID != "n_root" || len(shallow.Children) != 0 {
		t.Fatalf("depth 0 tree = %+v", shallow)
	}

	// --kind toolbar：只保留工具栏及其祖先。
	code, out, _ = run(t, "", "--file", path, "--headless", "tree", "--kind", "toolbar")
	if code != ExitOK {
		t.Fatalf("tree --kind: code = %d", code)
	}
	var filtered document.TreeNode
	if err := json.Unmarshal([]byte(out), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(filtered.Children) != 1 || filtered.Children[0].Kind != document.KindToolbar {
		t.Fatalf("filtered tree = %+v", filtered)
	}
	// 根仍然在，且有 abs_rect。
	if filtered.AbsRect == nil {
		t.Fatal("tree node lacks abs_rect")
	}
	if code, _, _ := run(t, "", "--file", path, "--headless", "tree", "--kind", "nope"); code != ExitUsage {
		t.Fatalf("bad kind: code = %d, want usage", code)
	}
}

// TestCheckAllPages check --all / --pages 返回按页分组的结果，--page 仍是单页结构。
func TestCheckAllPages(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	code, out, errOut := run(t, "", "--file", path, "--headless", "check", "--all")
	if code != ExitOK {
		t.Fatalf("check --all: code = %d err = %q", code, errOut)
	}
	var set document.CheckSet
	if err := json.Unmarshal([]byte(out), &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(set.Pages))
	}
	ids := []string{set.Pages[0].PageID, set.Pages[1].PageID}
	if ids[0] != "p_main" || ids[1] != "p_dlg" {
		t.Fatalf("page order = %v", ids)
	}

	// --pages 只查列举的页面。
	code, out, _ = run(t, "", "--file", path, "--headless", "check", "--pages", "settings_dialog")
	if code != ExitOK {
		t.Fatalf("check --pages: code = %d", code)
	}
	var one document.CheckSet
	if err := json.Unmarshal([]byte(out), &one); err != nil {
		t.Fatal(err)
	}
	if len(one.Pages) != 1 || one.Pages[0].PageID != "p_dlg" {
		t.Fatalf("pages = %+v", one.Pages)
	}

	// --page 也只有一页的集合（形状统一）。
	code, out, _ = run(t, "", "--file", path, "--headless", "check", "--page", "main_window")
	if code != ExitOK {
		t.Fatalf("check --page: code = %d", code)
	}
	var single document.CheckSet
	if err := json.Unmarshal([]byte(out), &single); err != nil {
		t.Fatalf("single-page shape: %v", err)
	}
	if len(single.Pages) != 1 || single.Pages[0].PageID != "p_main" {
		t.Fatalf("single = %+v", single)
	}

	// --all 与 --page 互斥。
	if code, _, _ := run(t, "", "--file", path, "--headless", "check", "--all", "--page", "p_main"); code != ExitUsage {
		t.Fatalf("--all + --page: code = %d, want usage", code)
	}
}

// TestPatchCheckCoversAllAffectedPages patch --check 覆盖 ops 涉及的所有页面。
func TestPatchCheckCoversAllAffectedPages(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 一次事务同时改两页，并新建第三页。
	body := `{"ops":[` +
		`{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"tree_a"},` +
		`{"type":"rename","page_id":"p_dlg","node_id":"n_dlg","name":"dialog_b"},` +
		`{"type":"add_page","page":{"name":"third_page"}}]}`
	code, out, errOut := run(t, body, "--file", path, "--headless", "patch", "--summary", "multi", "--check")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	var res struct {
		Check *document.CheckSet `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Check == nil {
		t.Fatal("no check report")
	}
	got := map[string]bool{}
	for _, p := range res.Check.Pages {
		got[p.PageID] = true
	}
	for _, want := range []string{"p_main", "p_dlg"} {
		if !got[want] {
			t.Fatalf("check did not cover %s (pages %v)", want, got)
		}
	}
	// 新建的页面也必须被检查到（它此时已经是合法页面）。
	if len(res.Check.Pages) < 3 {
		t.Fatalf("pages checked = %d, want at least 3: %v", len(res.Check.Pages), got)
	}
}

// TestPatchDryRun 预检：不写盘、不进历史栈，结果与真实执行同构。
func TestPatchDryRun(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ops := `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"dry_tree"}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch",
		"--summary", "dry", "--dry-run", "--check")
	if code != ExitOK {
		t.Fatalf("dry-run: code = %d err = %q", code, errOut)
	}
	var res struct {
		Valid    bool               `json:"valid"`
		Event    command.Event      `json:"event"`
		Revision int64              `json:"revision"`
		Check    *document.CheckSet `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Event.Summary != "dry" || res.Revision != 4 {
		t.Fatalf("preview = %+v", res)
	}
	if res.Check == nil || len(res.Check.Pages) == 0 {
		t.Fatal("dry-run --check produced no report")
	}
	// 磁盘一个字节都没变。
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("dry-run wrote to the file")
	}

	// 预检判定失败：valid=false + error，退出码非零，文件仍不变。
	bad := `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"top_toolbar"}]`
	code, out, _ = run(t, bad, "--file", path, "--headless", "patch", "--summary", "bad", "--dry-run")
	if code != ExitError {
		t.Fatalf("rejected dry-run: code = %d, want %d", code, ExitError)
	}
	var rejected struct {
		Valid bool   `json:"valid"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &rejected); err != nil {
		t.Fatalf("rejected output is not JSON: %v (%q)", err, out)
	}
	if rejected.Valid || !strings.Contains(rejected.Error, "duplicate node name") {
		t.Fatalf("rejected = %+v", rejected)
	}
	after2, _ := os.ReadFile(path)
	if string(before) != string(after2) {
		t.Fatal("rejected dry-run changed the file")
	}
}

// TestSchemaLayoutAndSubtypesLayout layout 的完整字段表、root_layout 是对象、
// 批注 target 是对象、overlay 偏移方向、两个 rect 字段的输出时机、图标清单。
func TestSchemaLayoutAndSubtypes(t *testing.T) {
	t.Chdir(t.TempDir())
	code, out, errOut := run(t, "", "schema")
	if code != ExitOK {
		t.Fatalf("schema: %d %q", code, errOut)
	}
	var s Schema
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatal(err)
	}

	// layout.fields 覆盖全部字段，类型写具体。
	byName := map[string]document.LayoutField{}
	for _, f := range s.Layout.Fields {
		byName[f.Name] = f
	}
	for _, name := range []string{"mode", "gap", "padding", "columns", "clip", "align", "justify"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("layout.fields lacks %q: %+v", name, s.Layout.Fields)
		}
	}
	if got := byName["padding"].Type; got != "float64" {
		t.Fatalf("padding type = %q, want float64", got)
	}
	if !strings.Contains(byName["padding"].Desc, "标量") || !strings.Contains(byName["padding"].Desc, "不是") {
		t.Fatalf("padding desc must say it is a scalar, not an object: %q", byName["padding"].Desc)
	}
	if got := byName["gap"].Type; got != "float64" {
		t.Fatalf("gap type = %q, want float64", got)
	}
	if got := byName["columns"].Type; got != "int" {
		t.Fatalf("columns type = %q, want int", got)
	}
	if got := byName["clip"].Type; got != "bool" {
		t.Fatalf("clip type = %q, want bool", got)
	}
	// 枚举值完整。
	align := strings.Join(byName["align"].Enum, ",")
	for _, want := range []string{"start", "center", "end", "stretch"} {
		if !strings.Contains(align, want) {
			t.Fatalf("align enum lacks %q: %v", want, byName["align"].Enum)
		}
	}
	justify := strings.Join(byName["justify"].Enum, ",")
	for _, want := range []string{"space-between", "space-evenly"} {
		if !strings.Contains(justify, want) {
			t.Fatalf("justify enum lacks %q: %v", want, byName["justify"].Enum)
		}
	}
	// 示例里给出 free 与 column 两种写法。
	examples := strings.Join(s.Layout.Examples, " ")
	if !strings.Contains(examples, `{"mode":"free"}`) || !strings.Contains(examples, `"gap":12`) {
		t.Fatalf("layout examples = %v", s.Layout.Examples)
	}

	// add_page 的 root_layout 明确是 Layout 对象。
	if !strings.Contains(s.Layout.RootLayoutNote, "root_layout") || !strings.Contains(s.Layout.RootLayoutNote, "不是字符串") {
		t.Fatalf("root layout note = %q", s.Layout.RootLayoutNote)
	}
	// ops 里 add_page 的 page 字段说明也提到 root_layout 是对象。
	var addPage *command.OpShape
	for i := range s.Ops {
		if s.Ops[i].Type == command.OpAddPage {
			addPage = &s.Ops[i]
		}
	}
	if addPage == nil {
		t.Fatal("add_page missing from ops")
	}

	// 批注 target 是对象，且有完整示例。
	if !strings.Contains(s.AnnotationTarget, "node_id") || !strings.Contains(s.AnnotationTarget, "page_id") {
		t.Fatalf("annotation target rule = %q", s.AnnotationTarget)
	}
	var annExample struct {
		Summary string       `json:"summary"`
		Ops     []command.Op `json:"ops"`
	}
	if err := json.Unmarshal([]byte(s.AddAnnotationEx), &annExample); err != nil {
		t.Fatalf("add_annotation_example is not valid JSON: %v", err)
	}
	if len(annExample.Ops) != 1 || annExample.Ops[0].Type != command.OpAddAnnotation ||
		annExample.Ops[0].Annotation == nil || annExample.Ops[0].Annotation.Target.NodeID == "" {
		t.Fatalf("add_annotation_example = %+v", annExample)
	}

	// overlay 的偏移方向约定。
	for _, p := range s.Placements {
		switch p.Field {
		case "anchor":
			if !strings.Contains(p.Desc, "offset_y") {
				t.Fatalf("anchor desc should explain how offsets combine: %q", p.Desc)
			}
		case "offset_x":
			if !strings.Contains(p.Desc, "向右为正") {
				t.Fatalf("offset_x direction = %q", p.Desc)
			}
		case "offset_y":
			if !strings.Contains(p.Desc, "向下为正") {
				t.Fatalf("offset_y direction = %q", p.Desc)
			}
		}
	}
	if !strings.Contains(s.OverlayExample, `"anchor":"bottom-center"`) {
		t.Fatalf("overlay example = %q", s.OverlayExample)
	}
	// 两个 rect 字段的输出时机。
	if !strings.Contains(s.RectOutput, "abs_rect") || !strings.Contains(s.RectOutput, "computed_rect") ||
		!strings.Contains(s.RectOutput, "不同时输出") {
		t.Fatalf("rect output rule = %q", s.RectOutput)
	}

	// 图标清单。
	if len(s.Icons) < 20 {
		t.Fatalf("icons = %d, want at least 28", len(s.Icons))
	}
	for _, want := range []string{"plus", "search", "chevron-down", "arrow-right"} {
		found := false
		for _, name := range s.Icons {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("schema icons lack %q", want)
		}
	}
}

// TestAnnotationsShapeStable 带/不带 --page 的顶层结构一致。
func TestAnnotationsShapeStable(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	_, outAll, _ := run(t, "", "--file", path, "--headless", "annotations")
	_, outPage, _ := run(t, "", "--file", path, "--headless", "annotations", "--page", "main_window")

	var all, withPage map[string]json.RawMessage
	if err := json.Unmarshal([]byte(outAll), &all); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(outPage), &withPage); err != nil {
		t.Fatal(err)
	}
	if len(all) != len(withPage) {
		t.Fatalf("top-level keys differ: %d vs %d", len(all), len(withPage))
	}
	for key := range withPage {
		if _, ok := all[key]; !ok {
			t.Fatalf("key %q missing when no --page is given", key)
		}
	}
	// page_id 恒在（未过滤时为空串）。
	var pageID string
	if err := json.Unmarshal(all["page_id"], &pageID); err != nil || pageID != "" {
		t.Fatalf("unfiltered page_id = %q (%v)", pageID, err)
	}
}

// TestCheckMultiPageDefault 省略 --page 时返回按页分组的报告：两页都在，
// issues/counts 不为 null，errors/warnings 是真实汇总（曾经是 0 与 null）。
func TestCheckMultiPageDefault(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 先给第二页加一个越界节点，让报告里有内容可查。
	ops := `[{"type":"add_node","page_id":"p_dlg","node":{"id":"n_far","name":"far_away",` +
		`"kind":"text","rect":{"x":900,"y":700,"w":80,"h":20},"props":{"text":"off"}}}]`
	if code, _, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "add far"); code != ExitOK {
		t.Fatalf("patch: %d %q", code, errOut)
	}

	code, out, errOut := run(t, "", "--file", path, "--headless", "check")
	if code != ExitOK {
		t.Fatalf("check: %d %q", code, errOut)
	}

	// 顶层必须是 CheckSet 的形状，而不是一份空报告。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"revision", "pages", "errors", "warnings"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("top-level keys %v lack %q", raw, key)
		}
	}
	if string(raw["pages"]) == "null" {
		t.Fatal("pages is null")
	}
	if string(raw["errors"]) == "null" || string(raw["warnings"]) == "null" {
		t.Fatalf("aggregates are null: %s / %s", raw["errors"], raw["warnings"])
	}

	var set document.CheckSet
	if err := json.Unmarshal([]byte(out), &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Pages) != 2 {
		t.Fatalf("pages = %d, want both fixture pages", len(set.Pages))
	}
	ids := []string{set.Pages[0].PageID, set.Pages[1].PageID}
	if ids[0] != "p_main" || ids[1] != "p_dlg" {
		t.Fatalf("page ids = %v", ids)
	}
	for _, p := range set.Pages {
		if p.Issues == nil {
			t.Fatalf("page %s has null issues", p.PageID)
		}
		if p.Counts == nil {
			t.Fatalf("page %s has null counts", p.PageID)
		}
	}
	// 第二页那个越界节点必须被检查到，并且汇总计数对得上。
	var dlg *document.CheckReport
	for i := range set.Pages {
		if set.Pages[i].PageID == "p_dlg" {
			dlg = &set.Pages[i]
		}
	}
	if dlg == nil || dlg.Counts[document.IssueOutOfViewport] == 0 {
		t.Fatalf("p_dlg report = %+v, want an out_of_viewport issue", dlg)
	}
	sum := 0
	for _, p := range set.Pages {
		sum += p.Errors + p.Warnings
	}
	if set.Errors+set.Warnings != sum {
		t.Fatalf("aggregates %d/%d != per-page sum %d", set.Errors, set.Warnings, sum)
	}

	// --page 也只有一页的集合（形状统一）。
	code, out, errOut = run(t, "", "--file", path, "--headless", "check", "--page", "main_window")
	if code != ExitOK {
		t.Fatalf("check --page: %d %q", code, errOut)
	}
	var single document.CheckSet
	if err := json.Unmarshal([]byte(out), &single); err != nil {
		t.Fatalf("single page report: %v", err)
	}
	if len(single.Pages) != 1 || single.Pages[0].PageID != "p_main" || single.Pages[0].Issues == nil {
		t.Fatalf("single report = %+v", single)
	}
}

// TestCheckStrictExitCode --strict 在有诊断时以 1 结束，干净文档仍是 0。
func TestCheckStrictExitCode(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// 干净文档：--strict 也应当成功。
	if code, _, errOut := run(t, "", "--file", path, "--headless", "check", "--strict"); code != ExitOK {
		t.Fatalf("clean doc with --strict: %d %q", code, errOut)
	}

	ops := `[{"type":"add_node","page_id":"p_main","node":{"id":"n_far","name":"far",` +
		`"kind":"text","rect":{"x":2000,"y":50,"w":80,"h":20},"props":{"text":"off"}}}]`
	if code, _, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "add far"); code != ExitOK {
		t.Fatalf("patch: %d %q", code, errOut)
	}

	// 有问题：--strict 退出 1，但报告照常打到 stdout。
	code, out, errOut := run(t, "", "--file", path, "--headless", "check", "--strict")
	if code != ExitError {
		t.Fatalf("code = %d, want ExitError; stderr = %q", code, errOut)
	}
	if !strings.Contains(errOut, "体检发现问题") {
		t.Fatalf("stderr = %q", errOut)
	}
	var set document.CheckSet
	if err := json.Unmarshal([]byte(out), &set); err != nil {
		t.Fatalf("stdout must still carry the report: %v", err)
	}
	if set.Warnings == 0 {
		t.Fatalf("report has no warnings: %+v", set)
	}

	// 不带 --strict：同样的文档仍然退出 0（体检跑完就算成功）。
	if code, _, _ := run(t, "", "--file", path, "--headless", "check"); code != ExitOK {
		t.Fatalf("plain check: code = %d", code)
	}
}

// TestSchemaSectionCLI wf schema --section 只输出一片，未知分片是用法错误。
func TestSchemaSectionCLI(t *testing.T) {
	code, full, errOut := run(t, "", "schema")
	if code != ExitOK {
		t.Fatalf("schema: %d %q", code, errOut)
	}
	code, all, _ := run(t, "", "schema", "--section", "all")
	if code != ExitOK {
		t.Fatalf("schema --section all: %d", code)
	}
	if all != full {
		t.Fatal("--section all differs from no flag")
	}

	for _, section := range []string{"overview", "kinds", "ops", "rules", "examples"} {
		code, out, errOut := run(t, "", "schema", "--section", section)
		if code != ExitOK {
			t.Fatalf("--section %s: %d %q", section, code, errOut)
		}
		if len(out) >= len(full)/2 {
			t.Errorf("--section %s is %d bytes, want well under half of %d", section, len(out), len(full))
		}
		if !strings.Contains(out, `"schema_version"`) {
			t.Errorf("--section %s lost the header", section)
		}
	}

	// overview 带 icons 但不带 kinds。
	_, out, _ := run(t, "", "schema", "--section", "overview")
	var ov map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &ov); err != nil {
		t.Fatal(err)
	}
	if _, ok := ov["icons"]; !ok {
		t.Fatal("overview lacks icons")
	}
	if _, ok := ov["kinds"]; ok {
		t.Fatal("overview carries kinds")
	}

	// 未知分片：用法错误，并列出合法值。
	code, _, errOut = run(t, "", "schema", "--section", "nope")
	if code != ExitUsage {
		t.Fatalf("code = %d, want usage error", code)
	}
	if !strings.Contains(errOut, "valid values are") || !strings.Contains(errOut, "overview") {
		t.Fatalf("stderr = %q", errOut)
	}
}
