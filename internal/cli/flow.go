package cli

import (
	"io"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
)

// runFlow 打印页面流转图（`wf flow [--page <p>] [--mermaid]`）。
//
// 默认输出与 doc.flow 一致的 JSON；`--mermaid` 直接把 Mermaid 文本打到
// stdout——那是要贴进文档 / PR 的东西，包一层 JSON 反而每次都要手工剥。
func (a *app) runFlow(sess *session) error {
	fs := a.flagSet("flow")
	page := fs.String("page", "", "只保留与该页相关的边（页面 ID 或语义名）")
	mermaid := fs.Bool("mermaid", false, "输出 Mermaid flowchart 文本而不是 JSON")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("flow: %v", err)
	}
	format := "json"
	if *mermaid {
		format = "mermaid"
	}
	var res bridge.FlowResult
	if err := sess.call(bridge.MethodFlow, bridge.FlowParams{Page: *page, Format: format}, &res); err != nil {
		return err
	}
	if format == "mermaid" {
		// 纯文本输出：加一个结尾换行，方便直接重定向到文件。
		if _, err := io.WriteString(a.stdout, strings.TrimRight(res.Text, "\n")+"\n"); err != nil {
			return err
		}
		return nil
	}
	return a.printJSON(res)
}
