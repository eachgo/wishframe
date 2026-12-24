package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── V-208 / U-103 / N-105：控件托盘可滚动、有提示、21 种全可达 ──────────────

func TestAuditV208TrayScrollsWithHint(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 托盘有名字的滚动容器（滚动反馈的落点）。
	if _, ok := tt.Find("控件托盘滚动区"); !ok {
		t.Fatalf("the tray has no labeled scroll container: %v", tt.Texts())
	}
	// 底部有常驻计数提示（窗口矮时用户知道下面还有）。
	if !tt.HasText("滚动查看全部") || !tt.HasText("共 21 种控件") {
		t.Fatalf("no scroll hint under the tray: %v", tt.Texts())
	}
	// 21 种控件的格子全部在托盘树里（可滚动到达，不因裁切而消失）。
	for _, kind := range document.AllNodeKinds {
		if !tt.HasText(KindLabel(kind)) {
			t.Fatalf("control %q is missing from the tray", KindLabel(kind))
		}
	}
}

// ── N-101：10+ 页时切换页要滚进视口 ────────────────────────────────────────

func TestAuditN101PageListScrollsToSelected(t *testing.T) {
	a := newTestApp(t)
	first := mustPage(t, a.ctl).ID
	for i := 0; i < 9; i++ {
		if _, err := a.ctl.AddPage(fmt.Sprintf("page_%d", i+2)); err != nil {
			t.Fatal(err)
		}
	}
	pages := a.ctl.Pages()
	if len(pages) != 10 {
		t.Fatalf("pages = %d", len(pages))
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	target := pages[9].ID
	if err := a.ctl.SetPage(target); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	tt.Frame()
	if a.PageScrollOffset() <= 0 {
		t.Fatalf("the page list did not scroll for the 10th page (offset %g)", a.PageScrollOffset())
	}
	// 回到第一页：滚动位置也回到顶部。
	if err := a.ctl.SetPage(first); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	tt.Frame()
	if a.PageScrollOffset() != 0 {
		t.Fatalf("the page list did not scroll back to the top: %g", a.PageScrollOffset())
	}

	// 键盘焦点移动同样把目标页滚进视口。
	if err := tt.Focus("page_9"); err != nil {
		t.Fatalf("focus the 9th page row: %v", err)
	}
	// 焦点事件 → requestRefresh 是异步派发的，多跑几帧让它落地。
	for i := 0; i < 10 && a.PageScrollOffset() == 0; i++ {
		tt.Frame()
	}
	if a.PageScrollOffset() <= 0 {
		t.Fatalf("focusing a lower page did not scroll it into view (%g)", a.PageScrollOffset())
	}
}

// ── U-101：切换选中时放弃的非法草稿要出提示 ────────────────────────────────

func TestAuditU101SelectionChangeWarnsAboutDroppedDraft(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	bad := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	other := a.ctl.SelectedNodeID()
	a.ctl.Select(bad)
	a.refresh()

	// 在宽里输入非法值（小于交互下限）触发内联错误。
	a.geoDrafts[2].Set("10")
	a.commitGeometry()
	if a.fieldError(errW) == "" {
		t.Fatal("the invalid width produced no inline error")
	}

	a.ctl.Select(other)
	a.refresh()
	if !strings.Contains(a.message(), "已放弃未通过校验") {
		t.Fatalf("selection change dropped the error silently: %q", a.message())
	}
	if !strings.Contains(a.message(), "宽") {
		t.Fatalf("the warning does not name the field: %q", a.message())
	}
	if a.fieldError(errW) != "" {
		t.Fatalf("the old field error survived the selection change: %q", a.fieldError(errW))
	}
}

// ── U-301：两条常驻 live region，Role 永不变化 ──────────────────────────────

func TestAuditU301TwoPermanentLiveRegions(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	a.notify("普通提示")
	tt.Frame()
	status := accessRole(tt, ui.RoleStatus)
	alerts := accessRole(tt, ui.RoleAlert)
	if len(status) != 1 || len(alerts) != 1 {
		t.Fatalf("live regions = %d status / %d alert, want exactly one each",
			len(status), len(alerts))
	}
	if !strings.Contains(status[0].Name, "普通提示") {
		t.Fatalf("status region = %q", status[0].Name)
	}

	a.notifyErr("写盘失败：磁盘满了")
	tt.Frame()
	status = accessRole(tt, ui.RoleStatus)
	alerts = accessRole(tt, ui.RoleAlert)
	if len(status) != 1 || len(alerts) != 1 {
		t.Fatalf("live regions changed shape: %d / %d", len(status), len(alerts))
	}
	// 两条区域的 Role 结构不变：只有文本换到了 alert 那条。
	if !strings.Contains(alerts[0].Name, "磁盘满了") {
		t.Fatalf("alert region = %q", alerts[0].Name)
	}
	if strings.Contains(status[0].Name, "磁盘满了") {
		t.Fatal("the error is still announced through the polite region")
	}
	// 再一条成功消息：alert 清空、status 接手，两边 Role 依旧各一个。
	a.notifyOK("保存成功")
	tt.Frame()
	status = accessRole(tt, ui.RoleStatus)
	alerts = accessRole(tt, ui.RoleAlert)
	if len(status) != 1 || len(alerts) != 1 {
		t.Fatalf("live regions changed shape after a success: %d / %d", len(status), len(alerts))
	}
	if !strings.Contains(status[0].Name, "保存成功") || alerts[0].Name != "" {
		t.Fatalf("status = %q alert = %q", status[0].Name, alerts[0].Name)
	}
}

// ── U-302 / U-306：FocusGroup 与状态栏有语义 Role 与名字 ────────────────────

func TestAuditU302U306FocusGroupsAreNamed(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	want := []struct {
		role  ui.AccessRole
		label string
	}{
		{ui.RoleToolbar, "控件托盘"},
		{ui.RoleGroup, "页面操作"},
		{ui.RoleRegion, "状态栏"},
	}
	for _, w := range want {
		found := false
		for _, ai := range tt.AccessAll() {
			if ai.Role == w.role && ai.Name == w.label {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("no %v labeled %q in the accessibility tree", w.role, w.label)
		}
	}
}

// ── V-304：滚动容器里的可聚焦项留出焦点环空间 ──────────────────────────────

func TestAuditV304FocusRingPadding(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	tray, ok := tt.Find("控件托盘滚动区")
	if !ok {
		t.Fatal("no tray scroll view")
	}
	first, ok := tt.Find(KindLabel(document.KindContainer))
	if !ok {
		t.Fatal("no first tray button")
	}
	if first.X < tray.X+2 || first.X > tray.X+20 {
		t.Fatalf("tray button x = %g vs scroll view x = %g: no inset for the focus ring",
			first.X, tray.X)
	}

	outline, ok := tt.Find("大纲滚动区")
	if !ok {
		t.Fatal("no outline scroll view")
	}
	row, ok := tt.Find("window_root")
	if !ok {
		t.Fatal("no outline row")
	}
	if row.X < outline.X+2 || row.X > outline.X+24 {
		t.Fatalf("outline row x = %g vs scroll view x = %g: no inset for the focus ring",
			row.X, outline.X)
	}
}

// ── V-305：标尺悬停不跑完整 refresh() ──────────────────────────────────────

func TestAuditV305HoverDoesNotRefresh(t *testing.T) {
	a := newTestApp(t)
	for i := 0; i < 30; i++ {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
	}
	a.ctl.SetRulers(true)
	a.refresh()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	before := a.RefreshCount()
	for i := 0; i < 50; i++ {
		a.trackPointer(0, 0, float64(20+i*3), float64(10+i), 1)
	}
	if got := a.RefreshCount(); got != before {
		t.Fatalf("pointer hover ran %d full refreshes, want 0", got-before)
	}
	snap := a.snap.Peek()
	if snap == nil || !snap.PointerInCanvas || snap.PointerCanvasX != 20+49*3 {
		t.Fatalf("the snapshot pointer was not updated cheaply: %+v", snap)
	}
}

// ── N-300：流程视图所有卡片只占 1 个 Tab 站 ────────────────────────────────

func TestAuditN300FlowCardsAreOneTabStop(t *testing.T) {
	a := newTestApp(t)
	for i := 0; i < 8; i++ {
		if _, err := a.ctl.AddPage(fmt.Sprintf("flow_page_%d", i+2)); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	ring := func() []string {
		var order []string
		for i := 0; i < 200; i++ {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			name := focusedName(tt)
			if len(order) > 0 && name == order[0] {
				break
			}
			order = append(order, name)
		}
		return order
	}
	editRing := ring()

	a.flowMode.Set(true)
	tt.Frame()
	flowRing := ring()

	// 9 张卡片只加 1 站（它们是一个 FocusGroup），总量远低于旧版的 73 站。
	if len(flowRing) > len(editRing)+2 {
		t.Fatalf("flow view added %d tab stops over the edit view: %v",
			len(flowRing)-len(editRing), flowRing)
	}
	if len(flowRing) >= 45 {
		t.Fatalf("flow ring is %d stops, want the cards collapsed: %v", len(flowRing), flowRing)
	}
	found := false
	for _, ai := range tt.AccessAll() {
		if ai.Role == ui.RoleGroup && ai.Name == "页面流卡片" {
			found = true
		}
	}
	if !found {
		t.Fatal("the flow cards have no labeled FocusGroup")
	}
}

// ── 确保 storage 引用不被误删（恢复目录隔离在 TestMain 里做） ──────────────

var _ = storage.DefaultRecoveryDir
