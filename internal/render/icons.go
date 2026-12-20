package render

import "github.com/eachgo/wishframe/internal/document"

// 线框图标集。
//
// 20 枚高频图标，画在 16×16 的网格里，用描边（而不是填充）呈现——与
// GUI 的按钮图标占位、以及 wf schema 里 props.icon 的预期一致。渲染时整组
// translate + scale 到目标方框，描边宽度自动按比例抵消缩放。
//
// 未知图标名不退化成空框：在方框里画前几个字符，作者一眼就能看出"图标名
// 打错了"或"这个图标还没收录"。

// iconGrid 是图标片段的坐标系边长。
const iconGrid = 16.0

// IconFragments 是图标名 → 16×16 坐标系里的 SVG 片段。
var IconFragments = map[string]string{
	"plus": `<path d="M8 3v10M3 8h10"/>`,
	"search": `<circle cx="7" cy="7" r="4"/>` +
		`<path d="M10.2 10.2 13.5 13.5"/>`,
	"close": `<path d="M4 4l8 8M12 4l-8 8"/>`,
	"check": `<path d="M3.5 8.5 6.5 11.5 12.5 4.5"/>`,
	"settings": `<circle cx="8" cy="8" r="2.2"/>` +
		`<path d="M8 2.5v1.7M8 11.8v1.7M2.5 8h1.7M11.8 8h1.7M4.1 4.1l1.2 1.2M10.7 10.7l1.2 1.2M11.9 4.1l-1.2 1.2M5.3 10.7l-1.2 1.2"/>`,
	"refresh": `<path d="M13.2 8a5.2 5.2 0 1 1-1.7-3.8"/>` +
		`<path d="M11.6 2.2v2.6h2.6"/>`,
	"trash": `<path d="M3.5 5h9M6 5V3.5h4V5M5 5l.6 8h4.8l.6-8M7 7.5v3M9 7.5v3"/>`,
	"edit":  `<path d="M10.5 3.2 12.8 5.5 5.8 12.5H3.5v-2.3z"/>`,
	"bell": `<path d="M4.5 11.5h7c-.8-1-1.2-2-1.2-4 0-2.2-1-3.5-2.8-3.5S4.7 5.3 4.7 7.5c0 2-.4 3-1.2 4z"/>` +
		`<path d="M6.6 13.2c.3.6.8.9 1.4.9s1.1-.3 1.4-.9"/>`,
	"user": `<circle cx="8" cy="5.5" r="2.5"/>` +
		`<path d="M3.5 13c.4-2.4 2.2-3.8 4.5-3.8s4.1 1.4 4.5 3.8"/>`,
	"filter":       `<path d="M2.8 4h10.4L9.2 9v4l-2.4-1.5V9z"/>`,
	"download":     `<path d="M8 3v7M5 7.5 8 10.5l3-3M3.5 12.5h9"/>`,
	"upload":       `<path d="M8 12V5M5 7.5 8 4.5l3 3M3.5 12.5h9"/>`,
	"alert":        `<path d="M8 3 14 13H2z"/><path d="M8 6.8v3.4M8 11.6v.6"/>`,
	"info":         `<circle cx="8" cy="8" r="5.3"/><path d="M8 7v4M8 5.3v.6"/>`,
	"menu":         `<path d="M3 5h10M3 8h10M3 11h10"/>`,
	"home":         `<path d="M3 8l5-4.5 5 4.5M4.5 7.5V13h7V7.5"/>`,
	"arrow-left":   `<path d="M13 8H3.5M7 4.5 3.5 8 7 11.5"/>`,
	"arrow-right":  `<path d="M3 8h9.5M9 4.5 12.5 8 9 11.5"/>`,
	"chevron-down": `<path d="M4 6.5 8 10.5 12 6.5"/>`,
	"play":         `<path d="M5.5 3.2 12.6 8 5.5 12.8z"/>`,
	"pause":        `<path d="M6 3.5v9M10 3.5v9"/>`,
	"mic":          `<rect x="6" y="2.6" width="4" height="7" rx="2"/><path d="M3.8 7.6a4.2 4.2 0 0 0 8.4 0M8 11.8V13.5M6 13.5h4"/>`,
	"folder":       `<path d="M2 5.2c0-.8.6-1.4 1.4-1.4h2.5l1.4 1.6h5.3c.8 0 1.4.6 1.4 1.4v5.6c0 .8-.6 1.4-1.4 1.4H3.4c-.8 0-1.4-.6-1.4-1.4z"/>`,
	"clock":        `<circle cx="8" cy="8" r="5.6"/><path d="M8 4.8V8l2.4 1.6"/>`,
	"calendar":     `<rect x="2.4" y="3.4" width="11.2" height="10.2" rx="1.4"/><path d="M2.4 6.6h11.2M5.4 2.2v2.2M10.6 2.2v2.2"/>`,
	"copy":         `<rect x="5.6" y="5.6" width="8" height="8" rx="1.4"/><path d="M10.4 5.6V4.4c0-.8-.6-1.4-1.4-1.4H3.8c-.8 0-1.4.6-1.4 1.4v5.2c0 .8.6 1.4 1.4 1.4h1.8"/>`,
	"link":         `<path d="M6.6 9.4 9.4 6.6M6.2 8.2 5.2 9.2a2.6 2.6 0 0 0 3.6 3.6l1-1M9.8 7.8l1-1a2.6 2.6 0 0 0-3.6-3.6l-1 1"/>`,
}

// IconNames 返回内置图标名：清单来自 document.BuiltinIcons（唯一事实来源），
// 这里只是复制一份，避免调用方改到共享切片。
func IconNames() []string {
	return append([]string(nil), document.BuiltinIcons...)
}

// HasIcon 报告图标名是否内置。
func HasIcon(name string) bool {
	if !document.IsBuiltinIcon(name) {
		return false
	}
	_, ok := IconFragments[name]
	return ok
}

// iconGlyphs 是未知图标名时要画的简短标识（最多 3 个字符）。
func iconGlyphs(name string) string {
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if len(runes) > 3 {
		runes = runes[:3]
	}
	return string(runes)
}
