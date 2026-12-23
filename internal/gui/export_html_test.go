package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// TestExportHTMLFromDialog 回退路径：输入路径 → 写出可打开的离线 HTML。
func TestExportHTMLFromDialog(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("导出 HTML"); err != nil {
		t.Fatalf("click 导出 HTML: %v", err)
	}
	tt.Frame()
	if !a.htmlExportOpen.Peek() {
		t.Fatalf("the export dialog did not open, texts: %v", tt.Texts())
	}
	dest := filepath.Join(t.TempDir(), "demo.html")
	a.htmlExportDraft.Set(dest)
	a.commitHTMLExport()
	if a.htmlExportOpen.Peek() {
		t.Fatalf("the dialog stayed open: %q", a.htmlExportErr.Peek())
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("exported file missing: %v", err)
	}
	if !strings.HasPrefix(string(data), "<!DOCTYPE html>") {
		t.Fatalf("not HTML: %.40q", data)
	}
	if !strings.Contains(string(data), "wf-hotspot") && !strings.Contains(string(data), "wf-page") {
		t.Fatal("exported HTML has no page content")
	}
	if !contains(a.msg.Peek(), "已导出离线演示") {
		t.Fatalf("message = %q", a.msg.Peek())
	}
}

// TestExportHTMLAsksBeforeOverwrite 回退路径下目标已存在要二次确认。
func TestExportHTMLAsksBeforeOverwrite(t *testing.T) {
	a := newTestApp(t)
	dest := filepath.Join(t.TempDir(), "demo.html")
	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.htmlExportOpen.Set(true)
	a.htmlExportDraft.Set(dest)
	a.commitHTMLExport()
	if a.htmlExportOpen.Peek() != true {
		t.Fatal("the dialog closed without confirmation")
	}
	if !contains(a.htmlExportErr.Peek(), "已存在") {
		t.Fatalf("err = %q, want an overwrite warning", a.htmlExportErr.Peek())
	}
	// 原文件没被动过。
	if data, _ := os.ReadFile(dest); string(data) != "old" {
		t.Fatal("the existing file was overwritten before confirmation")
	}
	// 再点一次才覆盖。
	a.commitHTMLExport()
	if a.htmlExportOpen.Peek() {
		t.Fatalf("second confirm did not finish: %q", a.htmlExportErr.Peek())
	}
	if data, _ := os.ReadFile(dest); !strings.HasPrefix(string(data), "<!DOCTYPE html>") {
		t.Fatal("the confirmed export did not write HTML")
	}
}

// TestExportHTMLWriteFailureDoesNotCrash 写不进去（目标是个目录）只留状态栏错误。
func TestExportHTMLWriteFailureDoesNotCrash(t *testing.T) {
	a := newTestApp(t)
	dir := filepath.Join(t.TempDir(), "blocked.html")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if ok := a.exportHTMLTo(dir, true); ok {
		t.Fatal("exporting onto a directory reported success")
	}
	if a.msgLevel.Peek() != msgError || a.msg.Peek() == "" {
		t.Fatalf("message = %q level = %q", a.msg.Peek(), a.msgLevel.Peek())
	}
}

// TestExportHTMLNativePicker 注入原生保存对话框时直接写盘（不走回退弹窗）。
func TestExportHTMLNativePicker(t *testing.T) {
	a := newTestApp(t)
	dest := filepath.Join(t.TempDir(), "native.html")
	a.SetFilePicker(nil, func(suggested string) (string, error) {
		if !strings.HasSuffix(suggested, ".html") {
			t.Errorf("suggested name = %q, want *.html", suggested)
		}
		return dest, nil
	})
	a.exportHTML()
	// 原生 picker 在后台协程里跑，等文件出现（最多 2 秒）。
	deadline := 0
	for {
		if _, err := os.Stat(dest); err == nil {
			break
		}
		deadline++
		if deadline > 200 {
			t.Fatal("the native-picker export never wrote the file")
		}
		time.Sleep(5 * time.Millisecond)
	}
	data, _ := os.ReadFile(dest)
	if !strings.HasPrefix(string(data), "<!DOCTYPE html>") {
		t.Fatal("native export is not HTML")
	}
}

// TestExportHTMLDefaultName 建议文件名取当前文档名。
func TestExportHTMLDefaultName(t *testing.T) {
	a := newTestApp(t)
	if got := a.exportDefaultName(); got != "prototype.html" {
		t.Fatalf("default name = %q", got)
	}
	if err := a.ctl.SaveAs(filepath.Join(t.TempDir(), "checkout.wfp")); err != nil {
		t.Fatal(err)
	}
	if got := a.exportDefaultName(); got != "checkout.html" {
		t.Fatalf("default name = %q, want checkout.html", got)
	}
}
