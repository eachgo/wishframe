package gui

import (
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/render"
)

// 「导出 HTML」：把当前文档导出成单文件离线演示（M6.2）。
//
// 与 CLI 的 `wf export html` 用同一个 render.DocumentHTML，因此 GUI 导出的
// 文件与命令行导出逐字节相同。保存对话框优先走系统原生对话框（过滤器 .html），
// 没有注入时退回路径输入弹窗；回退路径下目标已存在要二次确认。

// exportDefaultName 是建议文件名：<当前文档名>.html，没有就 prototype.html。
func (a *App) exportDefaultName() string {
	base := "prototype"
	if path := a.ctl.Path(); path != "" {
		name := filepath.Base(path)
		for _, ext := range []string{".wishframe.json", ".wishframe", ".wfp", ".json"} {
			if strings.HasSuffix(strings.ToLower(name), ext) {
				name = name[:len(name)-len(ext)]
				break
			}
		}
		if strings.TrimSpace(name) != "" {
			base = name
		}
	}
	return base + ".html"
}

// exportHTML 入口：选路径 → 渲染 → 原子写盘。
func (a *App) exportHTML() {
	suggested := a.exportDefaultName()
	if a.pickSave != nil && !a.picking {
		a.picking = true
		pick := a.pickSave
		finish := func(path string, err error) {
			a.picking = false
			if err != nil {
				a.notifyErr("无法打开保存对话框：%s", humanError(err))
				return
			}
			if strings.TrimSpace(path) == "" {
				return // 用户取消
			}
			// 原生保存对话框由系统负责"覆盖吗"，这里直接写。
			a.exportHTMLTo(normalizeHTMLPath(path), true)
		}
		if a.viewCtx.Load() == nil {
			// 没有视图上下文（纯逻辑测试）：同步走完，别在后台协程里写信号
			// ——那会与其它用例的信号操作竞争。
			path, err := pick(suggested)
			finish(path, err)
			return
		}
		go func() {
			path, err := pick(suggested)
			a.post(func() { finish(path, err) })
		}()
		return
	}
	// 回退：路径输入弹窗（遵守二次确认）。
	a.htmlExportDraft.Set(suggested)
	a.htmlExportErr.Set("")
	a.htmlExportOpen.Set(true)
}

// normalizeHTMLPath 给没写后缀的路径补 .html。
func normalizeHTMLPath(path string) string {
	if strings.HasSuffix(strings.ToLower(path), ".html") || strings.HasSuffix(strings.ToLower(path), ".htm") {
		return path
	}
	return path + ".html"
}

// exportHTMLTo 渲染并写盘。force 为假且目标存在时返回 ErrTargetExists 语义的提示。
func (a *App) exportHTMLTo(path string, force bool) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	if !force {
		if _, err := os.Stat(path); err == nil {
			return false
		} else if !os.IsNotExist(err) {
			a.notifyErr("导出 HTML 失败：%s", humanError(err))
			return false
		}
	}
	doc := a.ctl.Document()
	res := render.DocumentHTML(doc, render.HTMLOptions{IncludeAnnotations: true})
	if err := writeExportFile(path, []byte(res.HTML)); err != nil {
		a.notifyErr("导出 HTML 失败：%s", humanError(err))
		return false
	}
	// C-206：存在断链时不要给"全绿"成功提示——点着走会撞上"目标页不存在"。
	if broken := countBrokenLinks(doc); broken > 0 {
		a.notify("已导出 HTML（含 %d 处断链，建议在诊断面板检查）：%s（%d 页 · %d 个热区）",
			broken, path, res.PageCount, res.HotspotCount)
		return true
	}
	a.notifyOK("已导出离线演示：%s（%d 页 · %d 个热区）", path, res.PageCount, res.HotspotCount)
	return true
}

// countBrokenLinks 数一遍文档里的 broken_link 诊断（与体检同一口径）。
func countBrokenLinks(doc *document.Document) int {
	set, err := document.CheckPages(doc, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, page := range set.Pages {
		n += page.Counts[document.IssueBrokenLink]
	}
	return n
}

// writeExportFile 原子写文件（同目录临时文件 → Sync → Rename）。
func writeExportFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wf-export-*.html")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// htmlExportDialog 是回退路径下的「导出 HTML」弹窗。
func (a *App) htmlExportDialog() {
	ui.Dialog(a.htmlExportOpen, func(panel ui.Element) {
		panel.Label("导出离线 HTML 演示").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(520)))
		ui.Text("导出离线 HTML 演示").Style(dialogTitleSty)
		ui.Text("生成一个自包含的 .html：双击即可在浏览器里点着走，不依赖网络。").
			Style(descHintProse)
		input := ui.TextInput(a.htmlExportDraft)
		input.OnSubmit(a.commitHTMLExport)
		input.OnChange(func() { a.htmlExportErr.Set("") })
		input.Placeholder("demo.html").Label("导出路径").Style(s.Of(s.Width(s.Fill)))
		var errText ui.Element
		ui.Row().
			Style(s.Of(rowSty, s.Align(s.Start), s.Width(s.Fill))).
			Hidden(func() bool { return a.htmlExportErr.Get() == "" }).
			Children(func() {
				ui.Icon(iconError).Style(inlineIconStyle)
				errText = ui.Text(func() string { return a.htmlExportErr.Get() }).
					Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
			})
		input.Invalid(func() bool { return a.htmlExportErr.Get() != "" }).ErrorMessage(errText)
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton("导出").OnClick(a.commitHTMLExport)
			ui.Button("取消").OnClick(func() { a.htmlExportOpen.Set(false) })
		})
	})
}

// commitHTMLExport 提交回退弹窗：目标存在时二次确认。
func (a *App) commitHTMLExport() {
	path := normalizeHTMLPath(strings.TrimSpace(a.htmlExportDraft.Peek()))
	if strings.TrimSpace(path) == "" || path == ".html" {
		a.htmlExportErr.Set("请填写导出路径")
		return
	}
	a.htmlExportDraft.Set(path)
	force := false
	if _, err := os.Stat(path); err == nil {
		if a.htmlExportConfirm.Peek() != path {
			a.htmlExportConfirm.Set(path)
			a.htmlExportErr.Set("目标已存在：再点一次「导出」确认覆盖")
			return
		}
		force = true
	}
	a.htmlExportConfirm.Set("")
	if !a.exportHTMLTo(path, force) {
		a.htmlExportErr.Set("导出失败：写不进去（详情见状态栏）")
		return
	}
	a.htmlExportErr.Set("")
	a.htmlExportOpen.Set(false)
}
