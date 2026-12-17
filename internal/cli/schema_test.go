package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
