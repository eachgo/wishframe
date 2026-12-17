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

// LightTheme 返回调优过的浅色主题。
func LightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.TextMuted = s.RGB(0x5b, 0x5b, 0x66)
	t.Border = s.RGB(0x8a, 0x8a, 0x93)
	t.BorderStrong = s.RGB(0x5f, 0x5f, 0x6b)
	return t
}

// DarkTheme 返回调优过的深色主题。
func DarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.TextMuted = s.RGB(0xb4, 0xb4, 0xc0)
	t.Border = s.RGB(0x75, 0x75, 0x8a)
	t.BorderStrong = s.RGB(0x9a, 0x9a, 0xb0)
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
