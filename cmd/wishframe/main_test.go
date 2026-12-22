package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/gui"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantNoBr bool
		wantHelp bool
		wantErr  bool
	}{
		{name: "no args opens a blank document", args: nil},
		{name: "one path", args: []string{"testdata/sample.wishframe.json"},
			wantPath: "testdata/sample.wishframe.json"},
		{name: "path is cleaned", args: []string{"./docs/../a.wishframe.json"}, wantPath: "a.wishframe.json"},
		{name: "no-bridge flag alone", args: []string{"--no-bridge"}, wantNoBr: true},
		{name: "no-bridge before path", args: []string{"--no-bridge", "a.wishframe.json"},
			wantNoBr: true, wantPath: "a.wishframe.json"},
		{name: "no-bridge after path", args: []string{"a.wishframe.json", "--no-bridge"},
			wantNoBr: true, wantPath: "a.wishframe.json"},
		{name: "help", args: []string{"--help"}, wantHelp: true},
		{name: "flag is rejected", args: []string{"--nope"}, wantErr: true},
		{name: "two paths are rejected", args: []string{"a.json", "b.json"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseArgs(%v) = %+v, want an error", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%v): %v", tc.args, err)
			}
			// Windows 上 Clean 会换成反斜杠，比较时跟随平台。
			wantPath := tc.wantPath
			if wantPath != "" {
				wantPath = filepath.Clean(wantPath)
			}
			if got.path != wantPath {
				t.Fatalf("path = %q, want %q", got.path, wantPath)
			}
			if got.noBridge != tc.wantNoBr {
				t.Fatalf("noBridge = %v, want %v", got.noBridge, tc.wantNoBr)
			}
			if got.help != tc.wantHelp {
				t.Fatalf("help = %v, want %v", got.help, tc.wantHelp)
			}
		})
	}
}

// ── M4.1：启动路径与视图冒烟测试 ────────────────────────────────────────────

// TestAppViewSmoke 用无头窗口真的把三栏工作区渲染一遍：
// 工具栏、大纲、画布、检查器都要在，且画布/窗口有可见内容。
func TestAppViewSmoke(t *testing.T) {
	app := gui.NewAppWithLoad("")
	if app == nil {
		t.Fatal("NewAppWithLoad returned nil")
	}
	tt := ui.NewTester(app.View, gui.AppWindowWidth, gui.AppWindowHeight)
	tt.Frame()

	for _, label := range []string{"大纲", "控件", "检查器"} {
		if !tt.HasText(label) {
			t.Fatalf("pane %q missing: %v", label, tt.Texts())
		}
	}
	if _, ok := tt.Find("画布"); !ok {
		t.Fatal("canvas element missing")
	}
	if !tt.HasText("agent: offline") {
		t.Fatalf("status line missing: %v", tt.Texts())
	}

	// 空白文档也能直接插入部件（视图与命令总线是活的）。
	if err := tt.Click("按钮"); err != nil {
		t.Fatalf("click tray: %v", err)
	}
	tt.Frame()
	if app.Controller().Revision() != 1 {
		t.Fatalf("revision = %d, want 1", app.Controller().Revision())
	}
}

// TestStartupWithUnreadableFileKeepsRunning U-105：坏路径不再让进程退出，
// 而是以空白文档启动、把原因留在状态栏，界面照常可渲染。
func TestStartupWithUnreadableFileKeepsRunning(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.wishframe.json")

	app := gui.NewAppWithLoad(missing)
	if app == nil {
		t.Fatal("a missing file must not produce a nil app")
	}
	ctl := app.Controller()
	if ctl.Path() != "" {
		t.Fatalf("path = %q, want a blank document", ctl.Path())
	}
	page, ok := ctl.Page()
	if !ok || page.Root == nil {
		t.Fatal("blank document is not editable")
	}

	tt := ui.NewTester(app.View, gui.AppWindowWidth, gui.AppWindowHeight)
	tt.Frame()
	if !tt.HasText("已从空白文档启动") {
		t.Fatalf("startup error not shown: %v", tt.Texts())
	}

	// 损坏的文件同样不致命。
	broken := filepath.Join(dir, "broken.wishframe.json")
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	app2 := gui.NewAppWithLoad(broken)
	if app2 == nil {
		t.Fatal("a corrupt file must not produce a nil app")
	}
	if _, ok := app2.Controller().Page(); !ok {
		t.Fatal("corrupt file left no usable page")
	}
}

// TestMygoManifestForDesktopDistribution 打包清单必须能支撑"双击打开"与
// 纯原生 Linux 安装包：两种原型后缀都注册、Linux 不依赖 WebKitGTK。
func TestMygoManifestForDesktopDistribution(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var m struct {
		Name             string `json:"name"`
		Slug             string `json:"slug"`
		Identifier       string `json:"identifier"`
		Version          string `json:"version"`
		Copyright        string `json:"copyright"`
		Publisher        string `json:"publisher"`
		License          string `json:"license"`
		Icon             string `json:"icon"`
		Main             string `json:"main"`
		FileAssociations []struct {
			Ext      []string `json:"ext"`
			Name     string   `json:"name"`
			MimeType string   `json:"mimeType"`
		} `json:"fileAssociations"`
		Linux struct {
			WebView *bool    `json:"webview"`
			Formats []string `json:"formats"`
		} `json:"linux"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}

	for _, field := range []struct{ name, value string }{
		{"name", m.Name}, {"slug", m.Slug}, {"identifier", m.Identifier},
		{"version", m.Version}, {"copyright", m.Copyright},
		{"publisher", m.Publisher}, {"license", m.License},
		{"icon", m.Icon}, {"main", m.Main},
	} {
		if strings.TrimSpace(field.value) == "" {
			t.Errorf("mygo.json: %s is empty", field.name)
		}
	}
	if m.License != "MIT" {
		t.Errorf("license = %q, want MIT (the repo ships LICENSE)", m.License)
	}
	if !strings.HasPrefix(m.Main, "./cmd/") {
		t.Errorf("main = %q, want ./cmd/<entry>", m.Main)
	}

	// 文件关联：只注册原型后缀，不能抢 .json（那会接管所有 JSON 文件）。
	exts := map[string]bool{}
	for _, fa := range m.FileAssociations {
		for _, e := range fa.Ext {
			exts[e] = true
		}
		if strings.TrimSpace(fa.Name) == "" {
			t.Errorf("a file association has no name: %+v", fa)
		}
	}
	for _, want := range []string{"wfp", "wishframe"} {
		if !exts[want] {
			t.Errorf("fileAssociations lacks .%s", want)
		}
	}
	for _, forbidden := range []string{"json", "wfkit"} {
		if exts[forbidden] {
			t.Errorf("fileAssociations must not claim .%s", forbidden)
		}
	}

	// Linux 纯原生：不依赖 WebKitGTK，产出 deb + rpm。
	if m.Linux.WebView == nil || *m.Linux.WebView {
		t.Error("linux.webview must be explicitly false (native UI needs no WebKitGTK)")
	}
	has := map[string]bool{}
	for _, f := range m.Linux.Formats {
		has[f] = true
	}
	for _, want := range []string{"deb", "rpm"} {
		if !has[want] {
			t.Errorf("linux.formats lacks %q: %v", want, m.Linux.Formats)
		}
	}
}
