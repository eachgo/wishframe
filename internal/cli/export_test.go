package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExportHTMLHeadless --file --headless export html --out 写出完整 HTML。
func TestExportHTMLHeadless(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.wfp")
	if code, _, errOut := run(t, "", "new", path, "--page", "p_main"); code != ExitOK {
		t.Fatalf("new: %d %q", code, errOut)
	}
	ops := `[{"type":"add_node","node":{"name":"go","kind":"button",` +
		`"rect":{"x":20,"y":20,"w":100,"h":32},"props":{"label":"去详情","link_page":"p_ghost"}}}]`
	if code, _, errOut := run(t, "", "--file", path, "--headless", "patch", "--summary", "seed", "--ops", ops); code != ExitOK {
		t.Fatalf("patch: %d %q", code, errOut)
	}
	out := filepath.Join(dir, "demo.html")
	code, stdout, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", out, "--json")
	if code != ExitOK {
		t.Fatalf("export: code = %d err = %q", code, errOut)
	}
	var meta struct {
		Path     string `json:"path"`
		Title    string `json:"title"`
		Pages    int    `json:"pages"`
		Hotspots int    `json:"hotspots"`
		Bytes    int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(stdout), &meta); err != nil {
		t.Fatalf("json: %v (%q)", err, stdout)
	}
	if meta.Path != out || meta.Pages != 1 || meta.Hotspots != 1 || meta.Bytes <= 0 {
		t.Fatalf("meta = %+v", meta)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	for _, want := range []string{"<!DOCTYPE html>", `data-target="p_ghost"`, `data-broken="true"`, "去详情"} {
		if !strings.Contains(html, want) {
			t.Fatalf("html lacks %q", want)
		}
	}
}

// TestExportHTMLRefusesOverwrite 目标已存在默认拒绝（退出码 1），--force 才覆盖。
func TestExportHTMLRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.wfp")
	if code, _, errOut := run(t, "", "new", path, "--page", "p_main"); code != ExitOK {
		t.Fatalf("new: %d %q", code, errOut)
	}
	out := filepath.Join(dir, "demo.html")
	if code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", out); code != ExitOK {
		t.Fatalf("first export: %d %q", code, errOut)
	}
	first, _ := os.ReadFile(out)
	// 第二次不写 --force：拒绝。
	code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", out)
	if code != ExitError {
		t.Fatalf("second export: code = %d err = %q", code, errOut)
	}
	if !strings.Contains(errOut, "--force") {
		t.Fatalf("stderr should mention --force: %q", errOut)
	}
	again, _ := os.ReadFile(out)
	if string(again) != string(first) {
		t.Fatal("a refused export still changed the target")
	}
	// --force 覆盖成功。
	if code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", out, "--force"); code != ExitOK {
		t.Fatalf("export --force: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", out, "-f"); code != ExitOK {
		t.Fatalf("export -f: code = %d err = %q", code, errOut)
	}
}

// TestExportHTMLNoAnnotations --no-annotations 不带批注抽屉。
func TestExportHTMLNoAnnotations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.wfp")
	if code, _, errOut := run(t, "", "new", path, "--page", "p_main"); code != ExitOK {
		t.Fatalf("new: %d %q", code, errOut)
	}
	withOut := filepath.Join(dir, "with.html")
	if code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html", "--out", withOut); code != ExitOK {
		t.Fatalf("export with anns: %d %q", code, errOut)
	}
	withoutOut := filepath.Join(dir, "without.html")
	if code, _, errOut := run(t, "", "--file", path, "--headless", "export", "html",
		"--out", withoutOut, "--no-annotations"); code != ExitOK {
		t.Fatalf("export without anns: %d %q", code, errOut)
	}
	with, _ := os.ReadFile(withOut)
	without, _ := os.ReadFile(withoutOut)
	if !strings.Contains(string(with), `id="wf-ann-drawer"`) {
		t.Fatal("default export lacks the annotations drawer")
	}
	if strings.Contains(string(without), `id="wf-ann-drawer"`) {
		t.Fatal("--no-annotations still emitted the drawer")
	}
}

// TestExportHTMLUsageErrors 缺 --out / 未知子类型是用法错误（退出码 2）。
func TestExportHTMLUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"export"},
		{"export", "pdf"},
		{"export", "html"},
	} {
		code, _, _ := run(t, "", args...)
		if code != ExitUsage {
			t.Fatalf("%v: code = %d, want %d", args, code, ExitUsage)
		}
	}
}

// TestExportHTMLHelpOffline --help 在连 Bridge 之前返回。
func TestExportHTMLHelpOffline(t *testing.T) {
	code, out, _ := run(t, "", "export", "--help")
	if code != ExitOK || !strings.Contains(out, "wf export") {
		t.Fatalf("export --help = %d %q", code, out)
	}
}

// TestExportHTMLLive 通过在线 Bridge 的 doc.export_html 导出（与 Headless 同源）。
func TestExportHTMLLive(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	discPath, _ := startLiveBridge(t, backend)
	out := filepath.Join(t.TempDir(), "live.html")
	code, stdout, errOut := run(t, "", "--bridge", discPath, "export", "html", "--out", out, "--json")
	if code != ExitOK {
		t.Fatalf("live export: code = %d err = %q", code, errOut)
	}
	var meta struct {
		Path     string `json:"path"`
		Pages    int    `json:"pages"`
		Hotspots int    `json:"hotspots"`
	}
	if err := json.Unmarshal([]byte(stdout), &meta); err != nil {
		t.Fatalf("json: %v (%q)", err, stdout)
	}
	if meta.Path != out || meta.Pages == 0 {
		t.Fatalf("meta = %+v", meta)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "<!DOCTYPE html>") {
		t.Fatalf("exported file is not HTML: %.40q", data)
	}
}
