package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
)

// `wf export html`：把整份原型导出成单文件离线 HTML 演示（M6.2）。
//
// 两条路：
//   - Live：走只读 RPC `doc.export_html`（拿到的 HTML 与 GUI 导出完全一致）；
//   - Headless：直接本地调 render.DocumentHTML，不连 Bridge。
//
// 写盘规则与 wf pack/unpack 一致：目标已存在默认拒绝（退出码 1，提示 --force），
// --force / -f 才原子覆盖。

// validateExportArgs 在连 Bridge 之前校验 export 的参数与子类型。
func (a *app) validateExportArgs() error {
	if len(a.opts.rest) == 0 {
		return usagef("export 需要子类型：html（wf export html --out demo.html）")
	}
	if a.opts.rest[0] != "html" {
		return usagef("export 只支持 html 子类型（收到 %q）", a.opts.rest[0])
	}
	fs := a.flagSet("export html")
	outPath := fs.String("out", "", "")
	fs.Bool("no-annotations", false, "")
	fs.Bool("force", false, "")
	fs.Bool("f", false, "")
	fs.Bool("json", false, "")
	if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
		return usagef("export html: %v", err)
	}
	if strings.TrimSpace(*outPath) == "" {
		return usagef("export html 需要 --out <file.html>")
	}
	return nil
}

func (a *app) runExport(sess *session) error {
	if len(a.opts.rest) == 0 || a.opts.rest[0] != "html" {
		return usagef("export 需要子类型：html（wf export html --out demo.html）")
	}
	fs := a.flagSet("export html")
	outPath := fs.String("out", "", "输出 .html 路径（必填）")
	noAnnotations := fs.Bool("no-annotations", false, "不画批注角标、不显示批注抽屉")
	force := fs.Bool("force", false, "覆盖已存在的输出文件")
	fs.BoolVar(force, "f", false, "覆盖（同 --force）")
	asJSON := fs.Bool("json", false, "输出结构化 JSON 摘要（默认是一行中文摘要）")
	if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
		return usagef("export html: %v", err)
	}
	dest := strings.TrimSpace(*outPath)
	if dest == "" {
		return usagef("export html 需要 --out <file.html>")
	}
	if !*force {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("export html: 目标文件已存在：%s（要覆盖请加 --force）", dest)
		} else if !os.IsNotExist(err) {
			return err
		}
	}

	// 两条路（Live 的 HTTP RPC 与 Headless 的本地 handler）共用同一个
	// bridge.Handler 方法：Headless 也是在本进程里直接调 render.DocumentHTML，
	// 只是外面包了一层协议，语义与 GUI 导出完全一致。
	var res bridge.ExportHTMLResult
	if err := sess.call(bridge.MethodExportHTML, bridge.ExportHTMLParams{
		Annotations: boolPtr(!*noAnnotations),
	}, &res); err != nil {
		return err
	}
	html, title, pages, hotspots := res.HTML, res.Title, res.PageCount, res.HotspotCount
	if err := writeHTMLAtomic(dest, []byte(html)); err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(map[string]any{
			"path": dest, "title": title, "pages": pages,
			"hotspots": hotspots, "bytes": len(html),
		})
	}
	_, err := fmt.Fprintf(a.stdout, "已导出 %s：%d 页 · %d 个热区 · %d 字节\n", dest, pages, hotspots, len(html))
	return err
}

// boolPtr 取地址（ExportHTMLParams.Annotations 是 *bool，缺省为 true）。
func boolPtr(b bool) *bool { return &b }

// writeHTMLAtomic 原子写 HTML：同目录临时文件 → 写 → 重命名。
//
// 直接复用存储层的原子写盘原语会带 doc 校验，这里只要"写文件"，因此自己写一份。
func writeHTMLAtomic(dest string, data []byte) error {
	dir := dest
	if i := strings.LastIndexAny(dest, `/\`); i >= 0 {
		dir = dest[:i]
	}
	if dir == "" {
		dir = "."
	}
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
	if err := os.Rename(name, dest); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
