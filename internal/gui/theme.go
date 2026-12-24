package gui

import (
	"math"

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
// 具体比值由 a11y_test.go 的 TestGuardThemeContrast 直接计算锁定。

// 字号阶梯（V-201 / V-202 / P-204）。
//
// 一屏里只允许这**四档**字号，全部从这里取；internal/gui 里不再出现零散的
// FontSize(11/12) 字面量。层级是"越大越粗越靠上"：
//
//	fontHeading  16px 粗体  弹窗标题、主视图标题
//	fontSection  14px 半粗  侧栏与面板的区段标题
//	fontBody     13px 常规  正文、输入、列表项名称
//	fontCaption  11px 常规  辅助元信息、小按钮文字、内联报错
//
// 早先五档挤在 10.5–14px 之间，弹窗标题与面板标题同号、正文只差 1px，
// 视觉上几乎分不出层级；收敛成四档并拉开标题与正文的级差（≥3px）。
const (
	fontHeading float32 = 16
	fontSection float32 = 14
	fontBody    float32 = 13
	fontCaption float32 = 11
)

// FontTiers 按从大到小列出四档字号（Guard 与测试用）。
var FontTiers = []float32{fontHeading, fontSection, fontBody, fontCaption}

// 正文行高：1.5 倍。默认行高约 1.08em，中文多行文本会挤成一坨（N-201）。
const lineBody float32 = 1.5

var (
	// 面板标题与弹窗标题同一号（V-202 / N-206）：两者都是"这一块的标题"，
	// 没有理由一大一小。
	paneHeadSty    = s.Of(s.FontSize(fontSection), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	dialogTitleSty = s.Of(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	descTitle      = s.Of(s.FontSize(fontSection), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	descBody       = s.Of(s.FontSize(fontBody), s.TextColor(s.Palette.Text))
	descProse      = s.Of(descBody, s.LineHeight(lineBody))
	descHint       = s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted))
	descHintProse  = s.Of(descHint, s.LineHeight(lineBody))
	descEyebrow    = s.Of(s.FontSize(fontCaption), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))

	// compactButtonSty 是小尺寸操作按钮（批注行、状态行、定位按钮）：
	// 文字可以小，但点击目标按无障碍下限 ≥24×24 保证（U-304 / C-119）。
	compactButtonSty = s.Of(
		s.Padding(gapTight), s.MinHeight(24), s.MinWidth(24),
		s.FontSize(fontCaption), s.Radius(4),
	)
)

// 间距节奏（V-205 / P-204）：全部落在 4px 网格上。
//
//	小节之间 12px，小节内字段 8px，标签与控件 4px，控件内边距 4/8px。
const (
	gapSection = 12.0
	gapField   = 8.0
	gapTight   = 4.0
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
	// 选中行的底色（V-110）：默认的浅蓝只有 3.4:1，配正文色不够 4.5:1。
	// 压淡到能当"底"用、正文仍然读得清：Text(#1c1c1e) 对它是 6.4:1，
	// 次要文字也能到 4.5 以上。
	t.Selection = s.RGB(0xd6, 0xe0, 0xf7)
	// 焦点环（V-101 / U-308）：默认是 55% 透明度的强调色，压在面板上合成出
	// #82A4F0，对 #F4F4F5 只有 2.24:1——键盘用户几乎看不见。改成不透明的
	// 强调色：对面板 4.70:1、对纸面 5.17:1、对画布底 4.04:1（WCAG 3:1）。
	t.Focus = t.Accent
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
	// 主按钮与强调色（V-100 / U-308）：默认 #3B82F6 上的白字只有 3.68:1，
	// 不够正文 4.5:1。压深到 #2563EB（白字 5.17:1），悬停/按下仍保持 ≥4.5。
	t.Accent = s.RGB(0x25, 0x63, 0xeb)
	t.AccentHover = s.RGB(0x2f, 0x6c, 0xf0)
	t.AccentPressed = s.RGB(0x1d, 0x4e, 0xd8)
	// 选中行：深色下用低饱和的深蓝，正文（#e8e8ec）对它是 7:1 上下。
	t.Selection = s.RGB(0x2b, 0x3a, 0x55)
	// 焦点环同样换成不透明色：合成后的浅蓝在深底上只剩 3.0 上下。
	t.Focus = s.RGB(0x60, 0xa5, 0xfa)
	return t
}

// AccentInk 是"用强调色当**文字**"时的颜色（N-301）。
//
// 强调色本身要同时当按钮底色用：白字压在上面需要它够深，而深色主题的深蓝
// 拿来当文字压在深底上只有 2.88:1。一个颜色满足不了两件事，所以文字用单独
// 的一档：深色主题用亮蓝 #60A5FA（对深底 ≥ 4.5:1），浅色主题用深蓝 #1D4ED8。
func AccentInk(background s.Color) s.Color {
	// 相对亮度判断深浅：0.5 是黑白的中点附近，足够区分两套主题。
	if luminance(background) < 0.5 {
		return s.RGB(0x60, 0xa5, 0xfa)
	}
	return s.RGB(0x1d, 0x4e, 0xd8)
}

// luminance 是 sRGB 的相对亮度（WCAG 的 0.2126/0.7152/0.0722 加权）。
func luminance(c s.Color) float64 {
	ch := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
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
