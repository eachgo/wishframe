package gui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// 工具栏图标。
//
// 全部是 24×24、1.75px 描边、圆头圆角的 outline 字形（iconmcp.com 的
// `editor` 图标集就是这个语言）。图标以内联 SVG 的形式放在这里，因此：
//   - GUI 不引入任何图标依赖，`wf` 侧更是完全看不到它们；
//   - 想换成图标集里的某一枚，只要替换下面一行 path 数据即可。
var (
	// 新建：纸张 + 加号。
	iconNew = mustIcon("M13 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9z" +
		"M13 3v6h6M12 12.5v5M9.5 15h5")
	// 打开：翻开的文件夹。
	iconOpen = mustIcon("M3 8V6a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v2" +
		"M3 8h18l-2.2 9.2A2 2 0 0 1 16.9 19H6.1a2 2 0 0 1-2-1.6z")
	// 保存：软盘。
	iconSave = mustIcon("M5 3h11l3 3v13a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z" +
		"M8 3v5h7V3M7 21v-7h10v7")
	// 另存为：纸张 + 铅笔。
	iconSaveAs = mustIcon("M8 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h9a2 2 0 0 0 2-2v-2" +
		"M10 3v4h8M18 8l3 3-7 7h-3v-3z")
	// 撤销：左折箭头。
	iconUndo = mustIcon("M4 9h11a5 5 0 0 1 0 10H9M4 9l4-4M4 9l4 4")
	// 重做：右折箭头。
	iconRedo = mustIcon("M20 9H9a5 5 0 0 0 0 10h6M20 9l-4-4M20 9l-4 4")
	// 网格：3×3。
	iconGrid = mustIcon("M4 4h16v16H4zM4 9.3h16M4 14.7h16M9.3 4v16M14.7 4v16")
	// 适应窗口：四角取景框。
	iconFit = mustIcon("M9 3H5a2 2 0 0 0-2 2v4M15 3h4a2 2 0 0 1 2 2v4" +
		"M9 21H5a2 2 0 0 1-2-2v-4M15 21h4a2 2 0 0 0 2-2v-4")
	// 100%：放大镜。
	iconZoom = mustIcon("M10.5 3.5a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM15.6 15.6L21 21")
	// 清除高亮：AI 变更的闪光。
	iconSparkle = mustIcon("M11 3.5l1.6 4.1 4.1 1.6-4.1 1.6L11 15l-1.6-4.2L5.3 9.2l4.1-1.6z" +
		"M17.8 14.4l.9 2.3 2.3.9-2.3.9-.9 2.3-.9-2.3-2.3-.9 2.3-.9z")
)

// mustIcon 把若干段 path 数据包成 24×24 描边 SVG。
//
// 用描边而不是填充：outline 图标在浅色/深色主题下都能靠 currentColor 走
// 主题的前景色，线框工具自己也不该出现第二位强调色。
func mustIcon(paths string) *ui.SVG {
	doc := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"`+
			` fill="none" stroke="currentColor" stroke-width="1.75"`+
			` stroke-linecap="round" stroke-linejoin="round"><path d="%s"/></svg>`, paths)
	return ui.MustParseSVG([]byte(doc))
}
