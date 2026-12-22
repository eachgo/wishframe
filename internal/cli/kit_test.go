package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// kitEnv 把全局控件集目录指到临时目录，并返回它。
func kitEnv(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kits")
	t.Setenv("WISHFRAME_KIT_DIR", dir)
	return dir
}

// TestKitCLIListShowExportImport 离线那一半：没有 GUI 也不需要 --file。
func TestKitCLIListShowExportImport(t *testing.T) {
	dir := kitEnv(t)
	store := kit.NewStore(dir)
	if _, err := store.UpsertStencil(kit.DefaultKitID, kit.DefaultKitName, kit.Stencil{
		ID: "send", Name: "发送按钮", Width: 120, Height: 36, Description: "主行动",
		Tags: []string{"按钮"},
		Nodes: []*document.Node{{ID: "n1", Name: "send_btn", Kind: document.KindButton,
			Rect: document.Rect{W: 120, H: 36}}},
	}); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := run(t, "", "kit", "list")
	if code != ExitOK {
		t.Fatalf("kit list: code = %d err = %q", code, errOut)
	}
	var listed struct {
		Dir   string           `json:"dir"`
		Count int              `json:"count"`
		Kits  []kit.KitSummary `json:"kits"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatalf("list json: %v (%q)", err, out)
	}
	if listed.Count != 1 || listed.Dir != dir || listed.Kits[0].Items[0].Name != "发送按钮" {
		t.Fatalf("list = %+v", listed)
	}

	code, out, errOut = run(t, "", "kit", "show", kit.DefaultKitID)
	if code != ExitOK {
		t.Fatalf("kit show: code = %d err = %q", code, errOut)
	}
	var shown kit.Kit
	if err := json.Unmarshal([]byte(out), &shown); err != nil {
		t.Fatal(err)
	}
	if len(shown.Items) != 1 || len(shown.Items[0].Nodes) != 1 {
		t.Fatalf("show = %+v", shown.Summary())
	}

	// 导出：目标已存在时默认拒绝，--force 覆盖。
	dest := filepath.Join(t.TempDir(), "shared"+kit.Ext)
	if code, _, errOut = run(t, "", "kit", "export", kit.DefaultKitID, dest); code != ExitOK {
		t.Fatalf("export: code = %d err = %q", code, errOut)
	}
	code, _, errOut = run(t, "", "kit", "export", kit.DefaultKitID, dest)
	if code != ExitError {
		t.Fatalf("second export: code = %d err = %q", code, errOut)
	}
	if !strings.Contains(errOut, "already exists") && !strings.Contains(errOut, "--force") {
		t.Fatalf("stderr = %q, want it to mention the overwrite", errOut)
	}
	if code, _, errOut = run(t, "", "kit", "export", "-f", kit.DefaultKitID, dest); code != ExitOK {
		t.Fatalf("export --force: code = %d err = %q", code, errOut)
	}

	// 导入到一个空目录；同 ID 再导入要 --force。
	t.Setenv("WISHFRAME_KIT_DIR", filepath.Join(t.TempDir(), "kits2"))
	if code, _, errOut = run(t, "", "kit", "import", dest); code != ExitOK {
		t.Fatalf("import: code = %d err = %q", code, errOut)
	}
	code, _, errOut = run(t, "", "kit", "import", dest)
	if code != ExitError || !strings.Contains(errOut, "--force") {
		t.Fatalf("conflicting import: code = %d err = %q", code, errOut)
	}
	if code, _, errOut = run(t, "", "kit", "import", "--force", dest); code != ExitOK {
		t.Fatalf("import --force: code = %d err = %q", code, errOut)
	}

	// 删除控件与整个控件集。
	if code, _, errOut = run(t, "", "kit", "delete", kit.DefaultKitID, "send"); code != ExitOK {
		t.Fatalf("delete stencil: code = %d err = %q", code, errOut)
	}
	if code, _, errOut = run(t, "", "kit", "delete", kit.DefaultKitID); code != ExitOK {
		t.Fatalf("delete kit: code = %d err = %q", code, errOut)
	}
	if code, _, _ = run(t, "", "kit", "show", kit.DefaultKitID); code == ExitOK {
		t.Fatal("show after delete succeeded")
	}
}

// TestKitCLISaveStampUndo 需要文档的那一半：--file --headless 存 → 放 → 撤销。
func TestKitCLISaveStampUndo(t *testing.T) {
	kitEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.wfp")
	if code, _, errOut := run(t, "", "new", path, "--page", "p_main"); code != ExitOK {
		t.Fatalf("new: code = %d err = %q", code, errOut)
	}
	ops := `[{"type":"add_node","node":{"name":"send_btn","kind":"button",` +
		`"rect":{"x":40,"y":40,"w":120,"h":36},"props":{"label":"发送"}}}]`
	if code, _, errOut := run(t, "", "--file", path, "--headless", "patch",
		"--summary", "seed", "--ops", ops); code != ExitOK {
		t.Fatalf("patch: code = %d err = %q", code, errOut)
	}

	// 找到刚插入的节点 ID。
	code, out, errOut := run(t, "", "--file", path, "--headless", "tree", "--depth", "1")
	if code != ExitOK {
		t.Fatalf("tree: code = %d err = %q", code, errOut)
	}
	var tree document.Node
	if err := json.Unmarshal([]byte(out), &tree); err != nil {
		t.Fatal(err)
	}
	nodeID := tree.Children[0].ID

	code, out, errOut = run(t, "", "--file", path, "--headless", "kit", "save",
		"--nodes", nodeID, "--name", "发送按钮", "--tags", "按钮,主行动")
	if code != ExitOK {
		t.Fatalf("kit save: code = %d err = %q", code, errOut)
	}
	var saved struct {
		Stencil struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"stencil"`
	}
	if err := json.Unmarshal([]byte(out), &saved); err != nil {
		t.Fatal(err)
	}

	code, out, errOut = run(t, "", "--file", path, "--headless", "kit", "stamp",
		"--stencil", saved.Stencil.ID, "--x", "300", "--y", "200")
	if code != ExitOK {
		t.Fatalf("kit stamp: code = %d err = %q", code, errOut)
	}
	var stamped struct {
		Revision   int64    `json:"revision"`
		TopIDs     []string `json:"top_ids"`
		CreatedIDs []string `json:"created_ids"`
	}
	if err := json.Unmarshal([]byte(out), &stamped); err != nil {
		t.Fatal(err)
	}
	if len(stamped.TopIDs) != 1 {
		t.Fatalf("stamped = %+v", stamped)
	}

	// headless 下 stamp 会自动落盘。
	code, out, _ = run(t, "", "--file", path, "--headless", "inspect", stamped.TopIDs[0])
	if code != ExitOK {
		t.Fatalf("inspect after stamp: code = %d (%q)", code, out)
	}
	var inspected struct {
		Node struct {
			Rect document.Rect `json:"rect"`
			Name string        `json:"name"`
		} `json:"node"`
	}
	if err := json.Unmarshal([]byte(out), &inspected); err != nil {
		t.Fatal(err)
	}
	if inspected.Node.Rect.X != 300 || inspected.Node.Rect.Y != 200 {
		t.Fatalf("placed at %+v, want (300,200)", inspected.Node.Rect)
	}

	// 一次 undo 撤掉整组（headless 没有历史，必须报明确的不可用）。
	code, _, errOut = run(t, "", "--file", path, "--headless", "undo")
	if code != ExitError || !strings.Contains(errOut, "undo") {
		t.Fatalf("headless undo: code = %d err = %q", code, errOut)
	}
}

// TestKitCLIRejectsBadUsage 参数缺失时是用法错误（退出码 2）。
func TestKitCLIRejectsBadUsage(t *testing.T) {
	kitEnv(t)
	for _, args := range [][]string{
		{"kit"},
		{"kit", "nope"},
		{"kit", "show"},
		{"kit", "export", "only-one-arg"},
		{"kit", "save", "--name", "x"},
		{"kit", "stamp"},
	} {
		code, _, errOut := run(t, "", args...)
		if code != ExitUsage {
			t.Fatalf("%v: code = %d (err=%q), want %d", args, code, errOut, ExitUsage)
		}
	}
}

// TestKitCLIHelpIsOffline 每个 kit 子命令的 --help 都要在连 Bridge 之前返回。
func TestKitCLIHelpIsOffline(t *testing.T) {
	kitEnv(t)
	code, out, _ := run(t, "", "kit", "--help")
	if code != ExitOK || !strings.Contains(out, "wf kit") {
		t.Fatalf("kit --help = %d %q", code, out)
	}
}

var _ = os.Getenv
