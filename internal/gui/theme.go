package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 愿型的主题。
//
// mygo 的默认浅色主题里，控件边框 #D9D9DE 与面板背景 #F4F4F5 的对比度只有
// 1.28:1，次要文本 #71717A 在面板上也只剩 4.59:1 的余量——都贴着或低于无障碍
// 下限（正文与次要文本 ≥4.5:1，控件边界 ≥3:1）。这里在同一色相上把明度差拉大，
// 深色主题同理，观感保持一致而对比度达标：
//
//	浅色  TextMuted #5B5B66（6.1:1）  Border #8A8A93（3.2:1）
//	深色  TextMuted #B4B4C0（7.0:1）  Border #75758A（3.2:1）
//
// 具体比值由 theme_test.go 直接计算锁定。

// 字号阶梯（V-201 / V-202）。
//
// 之前所有标签都在 11/12px 之间打转，差 1px 看不出层级。现在分三层：
//   - 小节标题 13px 半粗主色（descTitle）
//   - 正文与输入 12px 主色（descBody）
//   - 辅助提示 11px 次色（descHint）
//
// 面板标题（大纲/检查器）与小节标题同号但更靠上，靠留白拉开层级。
var (
	descTitle   = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	descBody    = s.Of(s.FontSize(12), s.TextColor(s.Palette.Text))
	descHint    = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	descEyebrow = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
)

// 间距节奏（V-205 / P-204）：小节之间 14px，小节内字段 8px，标签与控件 4px。
const (
	gapSection = 14.0
	gapField   = 8.0
)

// LightTheme 返回调优过的浅色主题。
func LightTheme() *ui.Theme {
	t := tuneFocusRing(ui.LightTheme())
	t.TextMuted = s.RGB(0x5b, 0x5b, 0x66)
	t.Border = s.RGB(0x8a, 0x8a, 0x93)
	t.BorderStrong = s.RGB(0x5f, 0x5f, 0x6b)
	// 语义色也要当小字号文字用（状态栏反馈）：默认的 Success/Danger 在浅色
	// 面板上只有 3.0 / 4.39，压到 4.5 以下，这里各压深一档。
	t.Success = s.RGB(0x16, 0x65, 0x34)
	t.Danger = s.RGB(0xb9, 0x1c, 0x1c)
	t.Warning = s.RGB(0xb4, 0x53, 0x09)
	return t
}

// DarkTheme 返回调优过的深色主题。
func DarkTheme() *ui.Theme {
	t := tuneFocusRing(ui.DarkTheme())
	t.TextMuted = s.RGB(0xb4, 0xb4, 0xc0)
	t.Border = s.RGB(0x75, 0x75, 0x8a)
	t.BorderStrong = s.RGB(0x9a, 0x9a, 0xb0)
	// 深色下默认 Danger 只有 3.96:1，提到 5.2:1。
	t.Success = s.RGB(0x4a, 0xde, 0x80)
	t.Danger = s.RGB(0xf8, 0x71, 0x71)
	t.Warning = s.RGB(0xfb, 0xbf, 0x24)
	return t
}

// tuneFocusRing 统一焦点环的粗与偏移：键盘用户在任何可聚焦控件上都能看清。
func tuneFocusRing(t *ui.Theme) *ui.Theme {
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	return t
}

// installTheme 让当前窗口使用愿型的浅色/深色主题（跟随系统外观切换）。
func installTheme() {
	ui.Current().SetThemes(LightTheme(), DarkTheme())
}

// 三个面板与状态栏的无障碍角色/名称都是常量，避免各处写不一样的字符串。
const (
	a11yToolbar   = "工具栏"
	a11yOutline   = "大纲"
	a11yCanvas    = "画布"
	a11yInspector = "检查器"
	a11yStatus    = "状态栏"
)
