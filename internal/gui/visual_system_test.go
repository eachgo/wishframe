package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// ── 字号阶梯与间距网格（V-201 / V-202 / V-203 / N-201 / P-204 / N-206） ────

// TestGuardTypographyScale 字号阶梯收敛为四档且 GUI 里不再出现零散字号（V-201）。
func TestGuardTypographyScale(t *testing.T) {
	// 四档必须严格递减，且标题与正文/辅助之间有明确级差（≥ 3px）。
	if !(fontHeading > fontSection && fontSection > fontBody && fontBody > fontCaption) {
		t.Fatalf("font ladder out of order: heading=%g section=%g body=%g caption=%g",
			fontHeading, fontSection, fontBody, fontCaption)
	}
	if fontHeading-fontBody < 3 {
		t.Fatalf("heading %gpx is not at least 3px above body %gpx", fontHeading, fontBody)
	}
	if fontHeading-fontCaption < 4 {
		t.Fatalf("heading %gpx is too close to caption %gpx", fontHeading, fontCaption)
	}
	if len(FontTiers) != 4 {
		t.Fatalf("FontTiers = %v, want exactly four tiers", FontTiers)
	}

	// 除 theme.go 之外，internal/gui 里：
	//   - 不许出现 FontSize(数字) 字面量；
	//   - FontSize(...) 只允许取这四档常量（不出现别的标识符）。
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`s\.FontSize\(\s*[0-9]`)
	anyFontSize := regexp.MustCompile(`s\.FontSize\(\s*([A-Za-z_][A-Za-z0-9_]*)`)
	allowed := map[string]bool{"fontHeading": true, "fontSection": true, "fontBody": true, "fontCaption": true}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			name == "theme.go" {
			continue
		}
		src, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatal(err)
		}
		if loc := literal.FindIndex(src); loc != nil {
			line := strings.Count(string(src[:loc[0]]), "\n") + 1
			t.Errorf("%s:%d hardcodes a font size; use the theme tokens instead", name, line)
		}
		if name == "wireframe.go" {
			// 画布文字的字号来自 Scene IR（随缩放变化），不是界面字阶。
			continue
		}
		for _, m := range anyFontSize.FindAllSubmatch(src, -1) {
			if !allowed[string(m[1])] {
				line := strings.Count(string(src[:bytesIndex(src, m[0])]), "\n") + 1
				t.Errorf("%s:%d uses font size token %q outside the four-tier scale",
					name, line, string(m[1]))
			}
		}
	}
}

// bytesIndex 返回 sub 在 b 中第一次出现的位置（找不到返回 0）。
func bytesIndex(b, sub []byte) int {
	for i := 0; i+len(sub) <= len(b); i++ {
		if string(b[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return 0
}

// TestGuardSpacingGrid 间距落在 4px 网格上（P-204）：3/6/9px 这类零散值
// 会让面板之间的节奏看着不齐。
func TestGuardSpacingGrid(t *testing.T) {
	for _, v := range []struct {
		name string
		val  float64
	}{
		{"gapSection", gapSection},
		{"gapField", gapField},
		{"gapTight", gapTight},
	} {
		if r := v.val / 4; r != float64(int(r)) {
			t.Errorf("%s = %g is not on the 4px grid", v.name, v.val)
		}
	}

	// 面板与控件样式里不再出现"非 4px 倍数"的裸数字（1/2/3/5/6/9…）。
	bad := regexp.MustCompile(`s\.(Padding|Gap)\(\s*(1|2|3|5|6|7|9|10|11|13|14)\b`)
	for _, name := range []string{
		"app.go", "inspector.go", "outline.go", "canvas_view.go",
		"pagebar.go", "checkpanel.go", "kitpanel.go", "flow_view.go", "recovery.go", "export_html.go",
	} {
		src, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatal(err)
		}
		if loc := bad.FindIndex(src); loc != nil {
			line := strings.Count(string(src[:loc[0]]), "\n") + 1
			t.Errorf("%s:%d uses an off-grid spacing value", name, line)
		}
	}
}

// ── 点击目标与 Tab 顺序（U-304 / C-119 / U-303） ────────────────────────────

// TestGuardTargetSizes 可点击目标不小于 24×24（WCAG 2.5.8 的下限）。
func TestGuardTargetSizes(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 托盘项曾经是 80×21：宽度够、高度不够，触摸屏和手抖的人都点不中。
	for _, label := range []string{"容器", "按钮", "表格"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("tray item %q missing", label)
		}
		if r.H < 24 {
			t.Errorf("tray item %q is %gpx tall, want ≥ 24", label, r.H)
		}
	}

	// 检查器里的小按钮（状态行、批注行）同样按 24px 下限。
	for _, label := range []string{"保存并激活状态", "设置定位…"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("inspector button %q missing", label)
		}
		if r.H < 24 {
			t.Errorf("%q is %gpx tall, want ≥ 24", label, r.H)
		}
	}
}

// TestGuardTabOrderBudget 整个窗口一圈的 Tab 站点数受控（U-303）。
//
// 面板内部的按钮与树行用 FocusGroup 收成一个站点，Tab 只在面板之间走动。
// 这里直接数"一圈 Tab 能落在多少个不同元素上"，并把上界锁住，避免以后
// 再往工具栏里塞十几个独立站点。
func TestGuardTabOrderBudget(t *testing.T) {
	a := newTestApp(t)
	for i := 0; i < 3; i++ {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	var order []string
	for i := 0; i < 120; i++ {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		name := focusedName(tt)
		if len(order) > 0 && name == order[0] {
			break // 回到起点：一圈走完了
		}
		order = append(order, name)
	}
	// 35 → 31：工具栏两组、页面列表、页面按钮组、大纲、托盘各收成一个站点，
	// 之后又加了"体检/定位变更"与"＋ 页面状态"入口。锁在 32 留点余量。
	if len(order) > 32 {
		t.Fatalf("tab ring is %d stops, want ≤ 30: %v", len(order), order)
	}
	// 面板之间必须是"一整块一块"地走：工具栏不超过 6 站（两组按钮 +
	// 页面下拉 + 状态入口 + 智能体状态）。
	toolbar := 0
	for _, n := range order {
		switch n {
		case "新建", "页面", "撤销", "智能体状态", "页面状态", "＋ 页面状态":
			toolbar++
		}
	}
	if toolbar > 6 {
		t.Fatalf("toolbar takes %d tab stops, want ≤ 6", toolbar)
	}
	if len(order) < 10 {
		t.Fatalf("tab ring is suspiciously short (%d): %v", len(order), order)
	}
}

// focusedName 返回当前获得键盘焦点的元素的无障碍名。
func focusedName(tt *ui.Tester) string {
	for _, ai := range tt.AccessAll() {
		if ai.Focused {
			return ai.Name
		}
	}
	return ""
}

// ── 弹窗、状态栏与画布的无障碍语义（V-302 / U-301 / C-118 / V-107） ────────

// TestGuardDialogsAreNamed 五个弹窗都要有名字（U-301）：读屏落到无标签的
// 对话框上时只会说"dialog"。
func TestGuardDialogsAreNamed(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	open := []struct {
		name string
		open func()
		want string
	}{
		{"path", func() { a.openPathDialog(pathModeOpen) }, "选择文件位置"},
		{"agent", func() { a.agentOpen.Set(true) }, "智能体连接"},
		{"recent", func() { a.showRecents() }, "最近打开"},
		{"confirm", func() { a.guardUnsaved(confirmNew, func() {}) }, "有未保存的改动"},
		{"pin", func() { a.openPinDialog(a.ctl.SelectedNodeID()) }, "钉一条批注"},
		{"kit-save", func() { a.openKitSave() }, "存为自定义控件"},
		{"kit-path", func() { a.openKitPathDialog(kitPathModeImport) }, "导入控件集"},
		{"recovery", func() { a.openRecovery() }, "恢复备份与草稿"},
		{"recovery-confirm", func() { a.recoveryConfirmOpen.Set(true) }, "确认恢复草稿"},
		{"html-export", func() { a.exportHTML() }, "导出离线 HTML 演示"},
		{"more", func() { a.moreOpen.Set(true) }, "更多操作"},
	}
	for _, d := range open {
		d.open()
		tt.Frame()
		var info ui.AccessInfo
		found := false
		for _, ai := range tt.AccessAll() {
			if ai.Role == ui.RoleDialog {
				info, found = ai, true
				break
			}
		}
		if !found {
			t.Fatalf("%s dialog has no dialog role in the accessibility tree", d.name)
		}
		if info.Name != d.want {
			t.Errorf("%s dialog name = %q, want %q", d.name, info.Name, d.want)
		}
		// 关掉再开下一个。
		a.pathOpen.Set(false)
		a.agentOpen.Set(false)
		a.recentOpen.Set(false)
		a.confirmOpen.Set(false)
		a.pinOpen.Set(false)
		// 控件集的两个弹窗也在这一轮里开过：不清掉会遮住下一个。
		a.kitSaveOpen.Set(false)
		a.kitPathOpen.Set(false)
		a.recoveryOpen.Set(false)
		a.recoveryConfirmOpen.Set(false)
		a.htmlExportOpen.Set(false)
		a.moreOpen.Set(false)
		tt.Frame()
	}
}

// TestGuardStatusBarLiveRegions 只有反馈消息是实时区域：普通消息 polite，
// 错误 assertive；文件路径与智能体摘要不算（V-302 / V-107）。
func TestGuardStatusBarLiveRegions(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 普通消息：RoleStatus 的实时区域带着消息文本。
	a.notify("一条普通提示")
	tt.Frame()
	status := accessRole(tt, ui.RoleStatus)
	if len(status) != 1 {
		t.Fatalf("status live regions = %d, want exactly the message", len(status))
	}
	if !strings.Contains(status[0].Name, "一条普通提示") {
		t.Fatalf("status region does not carry the message: %q", status[0].Name)
	}
	// 整条状态栏不再是 RoleStatus：路径/缩放/智能体摘要不该被反复朗读。
	for _, ai := range status {
		if strings.Contains(ai.Name, "当前文件") || strings.Contains(ai.Name, "agent:") {
			t.Fatalf("the whole status bar is a live region: %q", ai.Name)
		}
	}

	// 错误消息：改由 RoleAlert（assertive）播报。
	a.notifyErr("写盘失败：磁盘满了")
	tt.Frame()
	alerts := accessRole(tt, ui.RoleAlert)
	if len(alerts) != 1 || !strings.Contains(alerts[0].Name, "磁盘满了") {
		t.Fatalf("alert regions = %+v, want the error message", alerts)
	}
	if got := accessRole(tt, ui.RoleStatus); len(got) > 0 && strings.Contains(got[0].Name, "磁盘满了") {
		t.Fatal("an error is still announced through the polite status region")
	}
}

// accessRole 返回树里所有该角色的元素。
func accessRole(tt *ui.Tester, role ui.AccessRole) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, ai := range tt.AccessAll() {
		if ai.Role == role {
			out = append(out, ai)
		}
	}
	return out
}

// TestGuardOutlineLevels 大纲树行给出真实层级，父节点标为已展开（U-301）。
func TestGuardOutlineLevels(t *testing.T) {
	a := newTestApp(t)
	// 三层结构：根 → 分栏容器 → 按钮，验证 1/2/3 层的 Level。
	root := mustPage(t, a.ctl).Root.ID
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatal(err)
	}
	child := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	levelOf := func(name string) ui.AccessInfo {
		for _, ai := range tt.AccessAll() {
			if ai.Role == ui.RoleTreeItem && ai.Name == name {
				return ai
			}
		}
		t.Fatalf("tree item %q missing", name)
		return ui.AccessInfo{}
	}
	// 根在第 1 层、容器在第 2 层、按钮在第 3 层。
	nodeName := func(id string) string { return mustNodeIn(t, a.ctl, id).Name }
	if got := levelOf(nodeName(root)).Level; got != 1 {
		t.Fatalf("root level = %d, want 1", got)
	}
	if got := levelOf(nodeName(child)).Level; got != 2 {
		t.Fatalf("child level = %d, want 2", got)
	}
	if got := levelOf(nodeName(a.ctl.SelectedNodeID())).Level; got != 3 {
		t.Fatalf("grandchild level = %d, want 3", got)
	}
	// 有子节点的行标为已展开（它确实一直展开着）。
	if !levelOf(nodeName(root)).Expanded {
		t.Fatal("a parent row is not marked expanded")
	}
	if levelOf(nodeName(a.ctl.SelectedNodeID())).Expanded {
		t.Fatal("a leaf row is marked expanded")
	}
}

// TestGuardCanvasRegionLabel 画布地标有名字，且工具栏的长页名不会挤走右侧按钮
// （U-301 / C-118 / U-106）。
func TestGuardCanvasRegionLabel(t *testing.T) {
	a := newTestApp(t)
	// 一个很长的页面名：渲染宽度必须被限制住。
	long := strings.Repeat("very_long_page_name_", 6)
	doc := a.ctl.Document()
	doc.Pages[0].Name = long
	a.ctl.Reset(doc)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	var canvas *ui.AccessInfo
	for _, ai := range tt.AccessAll() {
		if ai.Role == ui.RoleRegion && ai.Name == a11yCanvas {
			c := ai
			canvas = &c
		}
	}
	if canvas == nil {
		t.Fatal("the canvas region has no accessible label")
	}
	if canvas.Bounds.W <= 0 || canvas.Bounds.H <= 0 {
		t.Fatalf("canvas region bounds = %+v", canvas.Bounds)
	}
	// 右侧按钮仍在视口内：长页名把下拉框撑宽也不会把它们推出去。
	for _, label := range []string{"智能体状态", "暂停/恢复智能体写入"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%q vanished from the toolbar", label)
		}
		if r.X+r.W > AppWindowWidth {
			t.Fatalf("%q at %+v is pushed outside the window (%v wide)", label, r, AppWindowWidth)
		}
	}
	// 下拉框本身也被限制住。
	if r, ok := tt.Find("页面"); ok && r.W > 260 {
		t.Fatalf("page select is %g wide, want it capped for long names", r.W)
	}
}

// TestGuardZoomShortcuts 纯键盘也能缩放（U-303）：Ctrl+= 放大、Ctrl+- 缩小、
// Ctrl+0 适应窗口，并且每次都在状态栏播报。
func TestGuardZoomShortcuts(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	before := a.ctl.Viewport().Normalized().Zoom
	tt.Key(ui.Cmd, ui.KeyEqual)
	tt.Frame()
	zoomed := a.ctl.Viewport().Normalized().Zoom
	if zoomed <= before {
		t.Fatalf("Ctrl+= did not zoom in: %g → %g", before, zoomed)
	}
	if !strings.Contains(a.msg.Peek(), "缩放") {
		t.Fatalf("zoom was not announced: %q", a.msg.Peek())
	}

	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Frame()
	back := a.ctl.Viewport().Normalized().Zoom
	if back >= zoomed {
		t.Fatalf("Ctrl+- did not zoom out: %g → %g", zoomed, back)
	}

	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if !strings.Contains(a.msg.Peek(), "适应窗口") && !strings.Contains(a.msg.Peek(), "缩放") {
		t.Fatalf("Ctrl+0 gave no feedback: %q", a.msg.Peek())
	}
}

// TestGuardGridToggleAnnounced Ctrl+G 切换网格要在状态栏说明结果（U-204 / V-107）。
func TestGuardGridToggleAnnounced(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	on := a.ctl.GridEnabled()
	tt.Key(ui.Cmd, ui.KeyG)
	tt.Frame()
	if a.ctl.GridEnabled() == on {
		t.Fatal("Ctrl+G did not toggle the grid")
	}
	if msg := a.msg.Peek(); !strings.Contains(msg, "网格") {
		t.Fatalf("grid toggle not announced: %q", msg)
	}
	// 关闭时也要说一声。
	tt.Key(ui.Cmd, ui.KeyG)
	tt.Frame()
	if msg := a.msg.Peek(); !strings.Contains(msg, "网格") {
		t.Fatalf("grid toggle off not announced: %q", msg)
	}
}
