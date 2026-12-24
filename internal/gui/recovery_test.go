package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// recoveryApp 造一个带临时恢复目录、草稿间隔很短的窗口。
func recoveryApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "recovery")
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	a := newTestApp(t)
	a.InitRecovery(15*time.Millisecond, dir)
	// 用例结束时停掉计时器：否则 15ms 的草稿计时器可能在下一个用例里触发。
	t.Cleanup(a.stopDrafts)
	return a, dir
}

// waitUntil 轮询直到条件成立（或超时）。
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestAutoDraftWrittenAndDiscardedOnSave 编辑后自动草稿落盘；正常保存后草稿消失。
func TestAutoDraftWrittenAndDiscardedOnSave(t *testing.T) {
	a, dir := recoveryApp(t)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	draftPath := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+storage.DraftSuffix)
	waitUntil(t, "the autosave draft", func() bool {
		_, err := os.Stat(draftPath)
		return err == nil
	})
	// 草稿不覆盖原文件。
	if _, err := storage.OpenStore(path).Load(path); err != nil {
		t.Fatalf("the original file is unreadable after drafting: %v", err)
	}

	a.save()
	if _, err := os.Stat(draftPath); err == nil {
		t.Fatal("the draft survived a successful save")
	}
	_ = dir
}

// TestRecoveryHintOnStartup 启动/打开时发现更新的草稿要给一句提示。
func TestRecoveryHintOnStartup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "recovery")
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	a := newTestApp(t)
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	// 手工写一份"比原文件更新"的草稿。
	draft, err := storage.NewDraft(path, dir, "doc")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := draft.Write(a.ctl.Document()); err != nil {
		t.Fatal(err)
	}

	b := newTestApp(t)
	b.InitRecovery(0, dir)
	if err := b.ctl.Open(path); err != nil {
		t.Fatal(err)
	}
	b.checkRecoveryHint()
	if !contains(b.msg.Peek(), "自动草稿") {
		t.Fatalf("message = %q, want a recovery hint", b.msg.Peek())
	}
	// 恢复弹窗里能列出这份草稿。
	b.openRecovery()
	if len(b.recoveryDrafts) == 0 {
		t.Fatal("the recovery dialog listed no drafts")
	}
	_ = draft
}

// TestRestoreBackupMarksDirtyAndAsksFirst 从 .bak1 恢复：先走未保存保护，
// 恢复后保留原路径但标脏（不悄悄覆盖）。
func TestRestoreBackupMarksDirtyAndAsksFirst(t *testing.T) {
	a, _ := recoveryApp(t)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	// 造一代备份：改一次再存一次，旧内容进 .bak1。
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if err := a.ctl.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak1"); err != nil {
		t.Fatalf("no .bak1 was written: %v", err)
	}

	// 再改一次让文档变脏：恢复必须经过未保存确认。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	a.openRecovery()
	if len(a.recoveryBackups) == 0 {
		t.Fatalf("the dialog listed no backups: %+v", a.recoveryBackups)
	}
	a.restoreBackup(a.recoveryBackups[0])
	if a.confirmOpen.Peek() {
		t.Fatal("restoring must not reuse the generic unsaved dialog")
	}
	if !a.recoveryConfirmOpen.Peek() {
		t.Fatal("restoring over a dirty document did not ask for confirmation")
	}
	a.confirmRecovery()

	if !contains(a.msg.Peek(), "恢复") {
		t.Fatalf("message = %q", a.msg.Peek())
	}
	if !a.ctl.Dirty() {
		t.Fatal("the recovered document should be marked unsaved")
	}
	// 路径保留：Ctrl+S 才会覆盖原文件。
	if a.ctl.Path() != path {
		t.Fatalf("path = %q, want the original document path", a.ctl.Path())
	}
}

// TestRecoveryDialogRenders 恢复弹窗能被无障碍树看见（有名字、有内容）。
func TestRecoveryDialogRenders(t *testing.T) {
	a, _ := recoveryApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if err := tt.Click("恢复"); err != nil {
		t.Fatalf("click 恢复: %v", err)
	}
	tt.Frame()
	if !a.recoveryOpen.Peek() {
		t.Fatal("the recovery dialog did not open")
	}
	if !containsJoined(tt.Texts(), "恢复备份与草稿") {
		t.Fatalf("dialog has no title: %v", tt.Texts())
	}
	// 没有任何备份/草稿时给出空态说明。
	if !containsJoined(tt.Texts(), "没有可恢复") {
		t.Fatalf("no empty state: %v", tt.Texts())
	}
}

// TestRapidEditsAndCloseStopDrafts 快速编辑 + 关闭：调度器干净停下，
// 不再写盘（配合 -race 检查数据竞争与 goroutine 泄漏）。
func TestRapidEditsAndCloseStopDrafts(t *testing.T) {
	a, dir := recoveryApp(t)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
			t.Fatal(err)
		}
		a.refresh()
	}
	// 立刻关闭：RequestClose 会 stopDrafts()。
	if a.RequestClose(func() {}) {
		t.Fatal("a dirty document should not close silently")
	}
	entries, err := storage.ListRecoveries(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 允许已经写过草稿（防抖可能刚好触发），但关闭后不应再增长。
	n := len(entries)
	time.Sleep(120 * time.Millisecond)
	after, err := storage.ListRecoveries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) > n {
		t.Fatalf("drafts kept being written after close: %d → %d", n, len(after))
	}
}
