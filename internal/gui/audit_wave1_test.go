package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── P-300：原生另存为先提交检查器草稿 ───────────────────────────────────────

func TestAuditP300SaveAsPickedFlushesDraft(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	// 在属性栏改了名字但没失焦/没回车。
	a.nameDraft.Set("draft_name_saved")
	dest := filepath.Join(t.TempDir(), "picked.wishframe.json")
	a.saveAsPicked(dest)

	if got := mustNodeIn(t, a.ctl, id).Name; got != "draft_name_saved" {
		t.Fatalf("in-memory name = %q, the draft was not committed", got)
	}
	doc, err := storage.OpenStore(dest).Load(dest)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if n := findNodeAnywhere(doc, id); n == nil || n.Name != "draft_name_saved" {
		t.Fatalf("on-disk name = %v, want the draft text", n)
	}
	if a.ctl.Dirty() {
		t.Fatal("Dirty() should be false after a successful SaveAs")
	}
}

// ── P-301：手动路径另存为失败要清 pendingAfterSave ──────────────────────────

func TestAuditP301PathDialogFailureClearsPending(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	called := false
	a.pendingAfterSave = func() { called = true }
	// 目标路径是一个目录：SaveAs 必然失败。
	blocked := filepath.Join(t.TempDir(), "blocked.wishframe.json")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	a.openPathDialog(pathModeSave)
	a.pathDraft.Set(blocked)
	a.commitPathDialog()
	if a.pendingAfterSave != nil {
		t.Fatal("a failed save-as kept pendingAfterSave")
	}
	if a.pathErr.Peek() == "" {
		t.Fatal("no inline error on the failed save-as")
	}
	// 之后正常保存成功也不能触发那个旧动作。
	ok := filepath.Join(t.TempDir(), "ok.wishframe.json")
	a.pathDraft.Set(ok)
	a.commitPathDialog()
	if called {
		t.Fatal("a later successful save ran the stale pending action")
	}
}

// ── C-200 / C-205：残留草稿的持久提示与计数角标 ─────────────────────────────

func TestAuditC200C205RecoveryHintAndBadge(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "recovery")
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	draft, err := storage.NewDraft("", dir, "崩溃前")
	if err != nil {
		t.Fatal(err)
	}
	doc := NewDefaultDocument()
	if _, err := draft.Write(doc); err != nil {
		t.Fatal(err)
	}

	// 无参启动：要有提示、计数 > 0。
	a := NewAppWithLoad("")
	if a.RecoveryCount() == 0 {
		t.Fatal("an untitled draft on disk was not counted on a no-arg start")
	}
	if !strings.Contains(a.message(), "自动草稿") {
		t.Fatalf("message = %q, want a recovery hint", a.message())
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !tt.HasText("恢复 (1)") {
		t.Fatalf("toolbar recovery badge missing: %v", tt.Texts())
	}
	// 普通 notify 不得冲掉持久角标。
	a.notify("随便一条别的消息")
	tt.Frame()
	if !tt.HasText("恢复 (1)") {
		t.Fatalf("the recovery badge vanished after a notify: %v", tt.Texts())
	}

	// 打开一个不存在的文件 → 回退空白，也要计数并提示。
	b := NewAppWithLoad(filepath.Join(t.TempDir(), "missing.wfp"))
	if b.RecoveryCount() == 0 {
		t.Fatal("a failed open did not count the leftover draft")
	}
}

// ── C-201：连续高频编辑也不能饿死自动保存（maxWait 上限）────────────────────

func TestAuditC201MaxWaitForcesDraft(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "recovery")
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	a := newTestApp(t)
	// 防抖 1 小时（永不先到），最大等待 40ms。
	a.InitRecoveryMaxWait(time.Hour, 40*time.Millisecond, dir)
	t.Cleanup(a.stopDrafts)

	// 每 10ms 编辑一次，持续 300ms：防抖每次都被重置，但 maxWait 必须兜住。
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		a.refresh()
		time.Sleep(10 * time.Millisecond)
	}
	// 等后台写盘完成。
	ok := false
	for i := 0; i < 100; i++ {
		if entries, err := storage.ListRecoveries(dir); err == nil && len(entries) > 0 {
			ok = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ok {
		t.Fatal("continuous edits never produced a draft despite the maxWait bound")
	}
}

// ── P-100 / P-101 / P-200 / C-104：模态弹窗就地报错、保留输入 ───────────────

func TestAuditP100PinDialogKeepsInputAndShowsInlineError(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	node := a.ctl.SelectedNodeID()
	a.openPinDialog(node)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("钉入批注"); err != nil {
		t.Fatalf("click 钉入批注: %v", err)
	}
	tt.Frame()
	if !a.pinOpen.Peek() {
		t.Fatal("an empty annotation closed the dialog")
	}
	if a.pinErr.Peek() == "" || !tt.HasText("请填写批注正文") {
		t.Fatalf("no inline error shown: %q / %v", a.pinErr.Peek(), tt.Texts())
	}
	// 输入点东西：错误立刻清掉。
	a.pinBody.Set("写点正文")
	tt.Frame()
	// 直接触发 OnChange 的等价路径：文本域聚焦后输入。
	if err := tt.Focus("批注正文"); err != nil {
		t.Fatalf("focus body: %v", err)
	}
	tt.Type("!")
	tt.Frame()
	if a.pinErr.Peek() != "" {
		t.Fatalf("the error survived typing: %q", a.pinErr.Peek())
	}
	// 有内容后提交成功并关闭。
	if err := tt.Click("钉入批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pinOpen.Peek() {
		t.Fatalf("a valid annotation did not close the dialog: %q", a.pinErr.Peek())
	}
}

func TestAuditP101PageStateDialogKeepsInputAndShowsInlineError(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	a.pageStateOpen.Set(true)
	a.pageStateName.Set("")
	a.pageStateText.Set("保留我")
	a.pageStateVis.Set("")
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("创建并预览"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pageStateOpen.Peek() {
		t.Fatal("an empty state name closed the dialog")
	}
	if !tt.HasText("请填写状态名") {
		t.Fatalf("no inline error: %v", tt.Texts())
	}
	if a.pageStateText.Peek() != "保留我" {
		t.Fatalf("the dialog cleared the user's input: %q", a.pageStateText.Peek())
	}
	// 输入变更清错。
	a.pageStateName.Set("loading")
	if err := tt.Focus("状态名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	tt.Frame()
	if a.pageStateErr.Peek() != "" {
		t.Fatalf("the error survived typing: %q", a.pageStateErr.Peek())
	}
}

// ── U-201 / P-103 / C-204：恢复确认不叠层、文案专属 ─────────────────────────

func TestAuditU201RecoveryConfirmIsDedicated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "recovery")
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	a := newTestApp(t)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if err := a.ctl.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak1"); err != nil {
		t.Fatal(err)
	}
	// 弄脏，再触发恢复。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	a.openRecovery()
	a.restoreBackup(a.recoveryBackups[0])
	if a.confirmOpen.Peek() {
		t.Fatal("recovery stacked the generic unsaved dialog on top")
	}
	if a.recoveryOpen.Peek() {
		t.Fatal("the recovery list stayed open behind the confirm")
	}
	if !a.recoveryConfirmOpen.Peek() {
		t.Fatal("no dedicated recovery confirmation appeared")
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "|")
	if strings.Contains(joined, "打开另一份文件") {
		t.Fatal("recovery reused the generic open-another-file wording")
	}
	if !strings.Contains(joined, "当前未保存更改将被丢弃") {
		t.Fatalf("the confirmation does not explain what happens: %s", joined)
	}
	a.cancelRecovery()
	if a.recoveryConfirmOpen.Peek() || !a.recoveryOpen.Peek() {
		t.Fatal("cancelling should return to the recovery list")
	}
	a.restoreBackup(a.recoveryBackups[0])
	a.confirmRecovery()
	if a.ctl.Dirty() != true {
		t.Fatal("the recovered document should be dirty")
	}
}

// ── P-102：未知可见节点名不再静默丢弃 ───────────────────────────────────────

func TestAuditP102UnknownVisibleNamesAreReported(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	ids, unknown := a.resolvePageVisibleIDs("ghost, nope")
	if len(ids) != 0 || len(unknown) != 2 {
		t.Fatalf("ids=%v unknown=%v", ids, unknown)
	}
	a.pageStateOpen.Set(true)
	a.pageStateName.Set("loading")
	a.pageStateVis.Set("ghost")
	a.commitPageState()
	if !a.pageStateOpen.Peek() {
		t.Fatal("unknown visible names were silently accepted")
	}
	if !strings.Contains(a.pageStateErr.Peek(), "ghost") {
		t.Fatalf("error = %q, want it to name the unknown item", a.pageStateErr.Peek())
	}
	if a.pageStateVis.Peek() != "ghost" {
		t.Fatal("the input was cleared after the error")
	}
}

// ── P-104：画布方向键不吞 Alt+← / Alt+→ ────────────────────────────────────

func TestAuditP104CanvasIgnoresModifiedArrows(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	before := mustNodeIn(t, a.ctl, id).Rect
	if handled := a.onCanvasKey(ui.KeyEvent{Key: ui.KeyLeft, Mods: ui.Alt}); handled {
		t.Fatal("Alt+Left was swallowed by the canvas nudge")
	}
	if handled := a.onCanvasKey(ui.KeyEvent{Key: ui.KeyRight, Mods: ui.Ctrl}); handled {
		t.Fatal("Ctrl+Right was swallowed by the canvas nudge")
	}
	if got := mustNodeIn(t, a.ctl, id).Rect; got != before {
		t.Fatalf("a modified arrow moved the node: %+v → %+v", before, got)
	}
	// 不带修饰键（或只带 Shift）仍然微调。
	if handled := a.onCanvasKey(ui.KeyEvent{Key: ui.KeyLeft}); !handled {
		t.Fatal("plain Left should still nudge")
	}
	if got := mustNodeIn(t, a.ctl, id).Rect; got.X != before.X-1 {
		t.Fatalf("plain Left did not nudge: %+v", got)
	}
}

// ── C-202：保存失败原因不被后续 notify 冲掉 ─────────────────────────────────

func TestAuditC202SaveFailureReasonPersists(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	// 把当前文件换成同名目录：再保存必失败。
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	a.save()
	if a.LastSaveError() == "" {
		t.Fatal("a failed save left no recorded reason")
	}
	reason := a.LastSaveError()
	// 之后任何普通 notify 都不得冲掉它。
	a.notify("随便一条普通消息")
	a.notifyOK("又一条")
	if a.LastSaveError() != reason {
		t.Fatalf("the failure reason was overwritten: %q → %q", reason, a.LastSaveError())
	}
	// 保存成功后清空。
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	a.save()
	if a.LastSaveError() != "" {
		t.Fatalf("a successful save kept the old failure reason: %q", a.LastSaveError())
	}
}

// ── C-203 / C-207：Bridge 待命 vs 活跃、暂停一键切换 ────────────────────────

func TestAuditC203C207BridgeStandbyLiveAndPause(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	a.SetBridge("127.0.0.1:54321")
	tt.Frame()
	if !tt.HasText("agent: standby 127.0.0.1:54321") {
		t.Fatalf("idle bridge is not shown as standby: %v", tt.Texts())
	}
	if tt.HasText("agent: live") || tt.HasText("已连接") {
		t.Fatalf("idle bridge claims to be live/connected: %v", tt.Texts())
	}
	// 有请求接入 → live。
	a.NoteBridgeActivity(time.Now())
	tt.Frame()
	if !tt.HasText("agent: live") {
		t.Fatalf("after a request the status should be live: %v", tt.Texts())
	}
	// 一键暂停（工具栏按钮，不必打开弹窗）。
	if err := tt.Click("暂停/恢复智能体写入"); err != nil {
		t.Fatalf("click pause toggle: %v", err)
	}
	tt.Frame()
	if !a.ctl.AgentPaused() {
		t.Fatal("the toolbar toggle did not pause agent writes")
	}
	if !a.BridgeState().Paused {
		t.Fatal("BridgeInfo.Paused was not updated")
	}
	if !tt.HasText("agent: paused") {
		t.Fatalf("paused state not reflected: %v", tt.Texts())
	}
	// 再点一下恢复。
	if err := tt.Click("暂停/恢复智能体写入"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.ctl.AgentPaused() || a.BridgeState().Paused {
		t.Fatal("the toggle did not resume agent writes")
	}
	if !tt.HasText("agent: live") {
		t.Fatalf("resuming did not restore the live label: %v", tt.Texts())
	}
}

// ── U-102：干净文档 Ctrl+S 不轮转 .bak ──────────────────────────────────────

func TestAuditU102CleanSaveDoesNotRotateBackups(t *testing.T) {
	a := newTestApp(t)
	path := filepath.Join(t.TempDir(), "clean.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak1"); err == nil {
		t.Fatal("the first save should not create a backup")
	}
	a.save()
	a.save()
	if _, err := os.Stat(path + ".bak1"); err == nil {
		t.Fatal("Ctrl+S on a clean document rotated a backup")
	}
	if !strings.Contains(a.message(), "没有未保存") {
		t.Fatalf("message = %q, want a 'nothing to save' hint", a.message())
	}
}

// ── P-105：属性栏「跳转」写入返回栈 ────────────────────────────────────────

func TestAuditP105InspectorJumpPushesNavBack(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	btn := a.ctl.SelectedNodeID()
	if _, err := a.ctl.AddPage("详情"); err != nil {
		t.Fatal(err)
	}
	first := a.ctl.Document().Pages[0].ID
	target := a.ctl.Document().Pages[1].ID
	if err := a.ctl.SetPage(first); err != nil {
		t.Fatal(err)
	}
	a.ctl.Select(btn)
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, target); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("跳转"); err != nil {
		t.Fatalf("click 跳转: %v", err)
	}
	tt.Frame()
	if a.ctl.PageID() != target {
		t.Fatalf("page = %q, want %q", a.ctl.PageID(), target)
	}
	if a.navDepth.Peek() != 1 || len(a.navBack) != 1 || a.navBack[0] != first {
		t.Fatalf("navBack = %v depth = %d", a.navBack, a.navDepth.Peek())
	}
}

// ── P-106：流程模式提示与单击行为一致 ──────────────────────────────────────

func TestAuditP106FlowHintMatchesSingleClick(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("流程"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if strings.Contains(a.message(), "双击") {
		t.Fatalf("flow hint still says double-click: %q", a.message())
	}
	if !strings.Contains(a.message(), "单击") {
		t.Fatalf("flow hint = %q, want it to say single click", a.message())
	}
}

// ── P-107：kitSaveKitName 输入清错 ─────────────────────────────────────────

func TestAuditP107KitNameInputClearsError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kits")
	t.Setenv("WISHFRAME_KIT_DIR", dir)
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	a.openKitSave()
	a.kitSaveKit.Set(kitNewValue)
	a.kitSaveKitName.Set("")
	a.commitKitSave()
	if a.fieldError(kitErrKit) == "" {
		t.Fatal("an empty new-kit name did not report an error")
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Focus("新控件集名称 输入"); err != nil {
		t.Fatalf("focus the new-kit name: %v", err)
	}
	tt.Type("团队库")
	tt.Frame()
	if a.fieldError(kitErrKit) != "" {
		t.Fatalf("the error survived typing: %q", a.fieldError(kitErrKit))
	}
}

// ── C-206：含断链的 HTML 导出要明确警告 ────────────────────────────────────

func TestAuditC206ExportWarnsAboutBrokenLinks(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	// 直接经命令总线写一个指向不存在页面的跳转（GUI 的输入校验会挡住它，
	// 但旧文档/智能体写入里完全可能出现这种悬空链接）。
	if _, err := a.ctl.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "dangling link",
		Ops: []command.Op{{Type: command.OpUpdateProps, NodeID: a.ctl.SelectedNodeID(),
			Props: &document.NodeProps{LinkPage: "p_ghost"}}},
	}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "broken.html")
	if !a.exportHTMLTo(dest, true) {
		t.Fatal("export failed")
	}
	if !strings.Contains(a.message(), "断链") || !strings.Contains(a.message(), "1") {
		t.Fatalf("message = %q, want a broken-link warning", a.message())
	}
	if a.msgLevel.Peek() == msgOK {
		t.Fatal("a document with broken links was reported as a clean success")
	}
	// 干净文档仍然走全绿成功提示。
	b := newTestApp(t)
	if _, err := b.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if !b.exportHTMLTo(filepath.Join(t.TempDir(), "clean.html"), true) {
		t.Fatal("clean export failed")
	}
	if strings.Contains(b.message(), "断链") || b.msgLevel.Peek() != msgOK {
		t.Fatalf("clean export message = %q (%q)", b.message(), b.msgLevel.Peek())
	}
}
