package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDraftUntitledUsesOneFilePerSession 未命名文档：同一会话反复写同一份草稿，
// 不同会话各自一份。
func TestDraftUntitledUsesOneFilePerSession(t *testing.T) {
	dir := t.TempDir()
	d, err := NewDraft("", dir, "Untitled")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(filepath.Base(d.Path()), "untitled-") {
		t.Fatalf("draft path = %q, want an untitled-* name", d.Path())
	}
	first := d.Path()
	for i := 0; i < 3; i++ {
		res, err := d.Write(backupDoc(t, "Untitled"))
		if err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		if res.Path != first {
			t.Fatalf("write %d moved the draft to %q", i, res.Path)
		}
	}
	entries, err := ListRecoveries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("recoveries = %+v, want exactly one draft", entries)
	}
	if !entries[0].Untitled || entries[0].PageCount != 1 || entries[0].Title != "Untitled" {
		t.Fatalf("entry = %+v", entries[0])
	}

	// 另一个会话是另一份文件。
	other, err := NewDraft("", dir, "Untitled")
	if err != nil {
		t.Fatal(err)
	}
	if other.Path() == first {
		t.Fatal("two sessions share one draft file")
	}
	if _, err := other.Write(backupDoc(t, "Untitled")); err != nil {
		t.Fatal(err)
	}
	entries, _ = ListRecoveries(dir)
	if len(entries) != 2 {
		t.Fatalf("recoveries = %d, want 2", len(entries))
	}

	// Discard 清掉自己那份（含 meta）。
	d.Discard()
	entries, _ = ListRecoveries(dir)
	if len(entries) != 1 || entries[0].Path != other.Path() {
		t.Fatalf("after discard = %+v", entries)
	}
	if _, err := os.Stat(first + ".meta.json"); err == nil {
		t.Fatal("meta.json survived Discard")
	}
}

// TestDraftForSavedDocGoesNextToTheFile 已保存文档：草稿写在同目录的隐藏文件里，
// 不覆盖原文件。
func TestDraftForSavedDocGoesNextToTheFile(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "app.wfp")
	writeDoc(t, original, "v0")
	before, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}

	d, err := NewDraft(original, t.TempDir(), "app")
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.Write(backupDoc(t, "draft"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "."+filepath.Base(original)+DraftSuffix)
	if res.Path != want {
		t.Fatalf("draft path = %q, want %q", res.Path, want)
	}
	if res.UsedFallback {
		t.Fatalf("a writable directory should not fall back: %+v", res)
	}
	after, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("the draft overwrote the original file")
	}

	// 草稿比原文件新 → FindRecoveryFor 命中。
	time.Sleep(10 * time.Millisecond)
	found, err := FindRecoveryFor(original, t.TempDir())
	if err != nil {
		t.Fatalf("FindRecoveryFor: %v", err)
	}
	if found.Path != want || found.OriginalPath != original {
		t.Fatalf("entry = %+v", found)
	}

	// 正常保存后 Discard：草稿与原文件都在，只是草稿没了。
	d.Discard()
	if _, err := os.Stat(want); err == nil {
		t.Fatal("the draft survived Discard")
	}
	if _, err := FindRecoveryFor(original, t.TempDir()); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("FindRecoveryFor after discard = %v", err)
	}
}

// TestDraftFallsBackWhenOriginalDirIsGone 网络盘/移动盘: 原目录不可写时草稿
// 降级到恢复目录，并且能按原路径找回来。
func TestDraftFallsBackWhenOriginalDirIsGone(t *testing.T) {
	origDir := t.TempDir()
	original := filepath.Join(origDir, "remote.wfp")
	writeDoc(t, original, "v0")

	recoveryDir := t.TempDir()
	d, err := NewDraft(original, recoveryDir, "remote")
	if err != nil {
		t.Fatal(err)
	}
	// 把原目录整个挪走：模拟"盘被拔了 / 共享掉线"。
	if err := os.RemoveAll(origDir); err != nil {
		t.Fatal(err)
	}
	res, err := d.Write(backupDoc(t, "draft"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if !res.UsedFallback {
		t.Fatalf("result = %+v, want a fallback draft", res)
	}
	if res.Warning == "" {
		t.Fatal("the first fallback should explain itself")
	}
	if !strings.HasPrefix(filepath.Base(res.Path), "fallback-") {
		t.Fatalf("fallback path = %q", res.Path)
	}
	// 第二次降级不再重复提示（防刷屏）。
	again, err := d.Write(backupDoc(t, "draft"))
	if err != nil {
		t.Fatal(err)
	}
	if again.Warning != "" {
		t.Fatalf("the second fallback warned again: %q", again.Warning)
	}

	// 原文件不在，但降级草稿还能被找到。
	found, err := FindRecoveryFor(original, recoveryDir)
	if err != nil {
		t.Fatalf("FindRecoveryFor: %v", err)
	}
	if !found.Fallback || found.OriginalPath != original {
		t.Fatalf("entry = %+v", found)
	}
	doc, err := LoadRecovery(*found)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Meta.Title != "draft" {
		t.Fatalf("recovered title = %q", doc.Meta.Title)
	}
	if err := DiscardRecovery(*found); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListRecoveries(recoveryDir); len(list) != 0 {
		t.Fatalf("recoveries = %+v", list)
	}
}

// TestFindRecoveryForIgnoresOlderDraft 草稿比原文件旧时不提示（可能只是上次
// 保存后残留的一份）。
func TestFindRecoveryForIgnoresOlderDraft(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "app.wfp")
	writeDoc(t, original, "newer")
	draft := filepath.Join(dir, "."+filepath.Base(original)+DraftSuffix)
	if err := NewZipStore().Save(draft, backupDoc(t, "older")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(draft, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := FindRecoveryFor(original, t.TempDir()); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("FindRecoveryFor = %v, want ErrNoDraft", err)
	}
}

// TestListRecoveriesSortsByTime 未命名与降级草稿一起按时间倒序列出。
func TestListRecoveriesSortsByTime(t *testing.T) {
	dir := t.TempDir()
	first, _ := NewDraft("", dir, "first")
	if _, err := first.Write(backupDoc(t, "first")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	second, _ := NewDraft("", dir, "second")
	if _, err := second.Write(backupDoc(t, "second")); err != nil {
		t.Fatal(err)
	}
	entries, err := ListRecoveries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Title != "second" {
		t.Fatalf("order = %q, %q; want newest first", entries[0].Title, entries[1].Title)
	}
	// 不存在目录：返回空而不是报错。
	empty, err := ListRecoveries(filepath.Join(dir, "nope"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("ListRecoveries(missing) = %+v, %v", empty, err)
	}
}

// TestDefaultRecoveryDirHonoursEnv 环境变量优先，便于测试隔离。
func TestDefaultRecoveryDirHonoursEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
	if got := DefaultRecoveryDir(); got != dir {
		t.Fatalf("DefaultRecoveryDir() = %q, want %q", got, dir)
	}
	t.Setenv("WISHFRAME_BACKUP_DIR", dir)
	if got := DefaultBackupDir(); got != dir {
		t.Fatalf("DefaultBackupDir() = %q, want %q", got, dir)
	}
}
