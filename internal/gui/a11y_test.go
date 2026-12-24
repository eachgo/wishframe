package gui

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// Wave 2-B：对比度、键盘导航与无障碍语义。

// relLuminance 是 WCAG 2.1 的相对亮度。
func relLuminance(c s.Color) float64 {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// contrastRatio 是两个颜色的对比度（1:1 到 21:1）。
func contrastRatio(a, b s.Color) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestGuardThemeContrast 浅色/深色主题的文本与控件边框都必须过无障碍下限。
func TestGuardThemeContrast(t *testing.T) {
	for _, tc := range []struct {
		name string
		th   *ui.Theme
	}{
		{"light", LightTheme()},
		{"dark", DarkTheme()},
	} {
		th := tc.th
		// 正文与次要文本（11px 标签）≥ 4.5:1，面板背景与窗口背景都要满足。
		for _, bg := range []struct {
			name string
			c    s.Color
		}{{"background", th.Background}, {"surface", th.Surface}} {
			if r := contrastRatio(th.Text, bg.c); r < 4.5 {
				t.Errorf("%s: Text on %s = %.2f:1, want ≥ 4.5", tc.name, bg.name, r)
			}
			if r := contrastRatio(th.TextMuted, bg.c); r < 4.5 {
				t.Errorf("%s: TextMuted on %s = %.2f:1, want ≥ 4.5", tc.name, bg.name, r)
			}
		}
		// 控件边界 ≥ 3:1。
		if r := contrastRatio(th.Border, th.Surface); r < 3 {
			t.Errorf("%s: Border on Surface = %.2f:1, want ≥ 3", tc.name, r)
		}
		// 选中行的文字压在同一块 Selection 底色上（V-110）：正文与次要信息
		// 都必须 ≥ 4.5:1，否则选中的那一页看上去比没选中的更糊。
		if r := contrastRatio(th.Text, th.Selection); r < 4.5 {
			t.Errorf("%s: Text on Selection = %.2f:1, want ≥ 4.5", tc.name, r)
		}
		// 主按钮（V-100 / U-308）：强调色上的文字是**正文**，必须 4.5:1。
		// 深色主题默认的 #3B82F6 只有 3.68:1，这里锁住我们调深后的值，
		// 顺带管住悬停/按下两档（它们同样是白字）。
		for _, fg := range []struct {
			name string
			c    s.Color
		}{
			{"Accent", th.Accent},
			{"AccentHover", th.AccentHover},
			{"AccentPressed", th.AccentPressed},
		} {
			if r := contrastRatio(th.AccentText, fg.c); r < 4.5 {
				t.Errorf("%s: AccentText on %s = %.2f:1, want ≥ 4.5", tc.name, fg.name, r)
			}
		}
		// 焦点环（V-101 / U-308）：非文本对比度 ≥ 3:1，且必须对**两种**底色
		// 都成立——环会落在面板上，也会落在画布底上。
		for _, bg := range []struct {
			name string
			c    s.Color
		}{{"background", th.Background}, {"surface", th.Surface}} {
			if r := contrastRatio(th.Focus, bg.c); r < 3 {
				t.Errorf("%s: Focus on %s = %.2f:1, want ≥ 3", tc.name, bg.name, r)
			}
		}
		// 强调色当**文字**用（N-301）：深色主题的 Accent 是按钮底色，
		// 压在深底上只有 2.88:1，因此文字走单独的 AccentInk 档。
		if r := contrastRatio(AccentInk(th.Background), th.Background); r < 4.5 {
			t.Errorf("%s: AccentInk on Background = %.2f:1, want ≥ 4.5", tc.name, r)
		}
		if r := contrastRatio(AccentInk(th.Background), th.Surface); r < 4.5 {
			t.Errorf("%s: AccentInk on Surface = %.2f:1, want ≥ 4.5", tc.name, r)
		}
		// 强调色作为**填充**（主按钮底色、选中态）也要从底色里跳出来，
		// 否则按钮的边界就只剩文字本身（WCAG 1.4.11 的 3:1）。
		if r := contrastRatio(th.Accent, th.Background); r < 3 {
			t.Errorf("%s: Accent on Background = %.2f:1, want ≥ 3", tc.name, r)
		}
	}
}

// TestGuardThemeInstalled 工作区真的把这两套主题装进了窗口。
func TestGuardThemeInstalled(t *testing.T) {
	a := newTestApp(t)
	var captured *ui.Theme
	tt := ui.NewTester(func() {
		a.View()
		ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(10))).Draw(func(p *ui.Painter, r ui.Rect) {
			captured = p.Theme()
		})
	}, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if captured == nil {
		t.Fatal("no theme captured")
	}
	want := LightTheme()
	if !captured.Dark && (captured.Border != want.Border || captured.TextMuted != want.TextMuted) {
		t.Fatalf("window theme = border %v muted %v, want %v / %v",
			captured.Border, captured.TextMuted, want.Border, want.TextMuted)
	}
}

// TestGuardOutlineKeyboardNavigation ↑/↓ 换选中项并把焦点带过去。
func TestGuardOutlineKeyboardNavigation(t *testing.T) {
	a := newTestApp(t)
	root := mustPage(t, a.ctl).Root.ID
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	second := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 从根节点开始，按 ↓ 走到下一个节点。
	if err := tt.Focus("window_root"); err != nil {
		t.Fatalf("focus root row: %v", err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != second {
		t.Fatalf("selection = %q, want the next row %q", got, second)
	}
	// 焦点真的落在新行上：此时按 F2 应当给"新选中"的那个节点改名。
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if a.renaming.Peek() != second {
		t.Fatalf("F2 renamed %q, want the row the selection moved to (%q)",
			a.renaming.Peek(), second)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 再按 ↑ 回到根节点。
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != root {
		t.Fatalf("selection = %q, want back at the root", got)
	}
	// 已经在最上面，再按 ↑ 不动。
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != root {
		t.Fatalf("selection = %q, want it clamped at the top", got)
	}
}

// TestGuardOutlineKeyboardRenameAndDelete F2/Enter 进入改名，Delete 删除。
func TestGuardOutlineKeyboardRenameAndDelete(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Focus("button"); err != nil {
		t.Fatalf("focus row: %v", err)
	}
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if a.renaming.Peek() != id {
		t.Fatal("F2 on a focused row did not start the inline rename")
	}
	// 全选后输入新名字并回车。
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("kbd_row")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, id).Name; got != "kbd_row" {
		t.Fatalf("name = %q, want kbd_row", got)
	}

	// Delete 删除选中行。
	if err := tt.Focus("kbd_row"); err != nil {
		t.Fatalf("focus renamed row: %v", err)
	}
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if _, ok := mustPage(t, a.ctl).FindNode(id); ok {
		t.Fatal("Delete on a focused row did not delete the node")
	}
}

// TestGuardCanvasArrowNudge 画布方向键微调：1px、Shift 10px，并且都能撤销。
func TestGuardCanvasArrowNudge(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	orig := mustNodeIn(t, a.ctl, id).Rect

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Focus("画布"); err != nil {
		t.Fatalf("focus canvas: %v", err)
	}

	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, id).Rect.X; !nearly(got, orig.X+1) {
		t.Fatalf("x = %g, want %g after one step", got, orig.X+1)
	}

	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, id).Rect.X; !nearly(got, orig.X) {
		t.Fatalf("x = %g, want it back at %g", got, orig.X)
	}

	tt.Key(ui.Shift, ui.KeyDown)
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, id).Rect.Y; !nearly(got, orig.Y+10) {
		t.Fatalf("y = %g, want %g after a shift step", got, orig.Y+10)
	}

	// 两次微调 = 两个事务，各自可撤销。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Rect.Y; !nearly(got, orig.Y) {
		t.Fatalf("after undo y = %g, want %g", got, orig.Y)
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo step: %v", err)
	}
	// 第二笔事务是"左移一格"，撤销它把 x 还原成右移之后的 orig.X+1。
	if got := mustNodeIn(t, a.ctl, id).Rect.X; !nearly(got, orig.X+1) {
		t.Fatalf("after second undo x = %g, want %g", got, orig.X+1)
	}
}

// TestGuardToggleAndPaneSemantics 网格开关是切换按钮并暴露按下状态，
// 三个面板与状态栏都有可读名字。
func TestGuardToggleAndPaneSemantics(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if tt.Checked("网格") {
		t.Fatal("grid toggle should start unpressed")
	}
	if err := tt.Click("网格"); err != nil {
		t.Fatalf("click grid: %v", err)
	}
	tt.Frame()
	if !a.ctl.GridEnabled() {
		t.Fatal("grid did not turn on")
	}
	if !tt.Checked("网格") {
		t.Fatal("the toggle does not expose its pressed state")
	}

	for _, label := range []string{a11yToolbar, a11yOutline, a11yCanvas, a11yInspector, a11yStatus} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("region %q is missing from the view", label)
		}
	}
}
