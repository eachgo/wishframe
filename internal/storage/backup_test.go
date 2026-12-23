package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// backupDoc 造一份能通过校验的最小文档。
func backupDoc(t *testing.T, title string) *document.Document {
	t.Helper()
	doc := document.NewDocument(title)
	doc.Pages = []document.Page{{
		ID: "p_main", Name: "main_window", Viewport: document.Viewport{W: 640, H: 480},
		Root: &document.Node{ID: "n_root", Name: "window_root", Kind: document.KindContainer,
			Rect: document.Rect{W: 640, H: 480}},
	}}
	return doc
}

func writeDoc(t *testing.T, path string, title string) {
	t.Helper()
	if err := NewZipStore().Save(path, backupDoc(t, title)); err != nil {
		t.Fatalf("save %s: %v", path, err)
	}
}

// TestRotateBackupsKeepsThreeGenerations 三代滚动：每次保存后 bak1 是上一版，
// 第 4 次保存把最旧的一代挤掉。
func TestRotateBackupsKeepsThreeGenerations(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "doc.wfp")
	fallback := filepath.Join(dir, "fallback")
	store := NewZipStore()

	writeDoc(t, target, "v0")
	for i := 0; i < 4; i++ {
		res, err := SaveWithBackup(store, target, backupDoc(t, "v"+string(rune('1'+i))), fallback)
		if err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
		if res.UsedFallback {
			t.Fatalf("save %d fell back to %q (%s)", i, fallback, res.Warning)
		}
	}
	for n := 1; n <= MaxBackupGenerations; n++ {
		if _, err := os.Stat(bakPath(target, n)); err != nil {
			t.Fatalf("bak%d missing: %v", n, err)
		}
	}
	// bak1 是最后一次保存前的内容（v3），bak3 是最早被挤到最后的（v1）。
	bak1, err := NewZipStore().Load(bakPath(target, 1))
	if err != nil {
		t.Fatal(err)
	}
	if bak1.Meta.Title != "v3" {
		t.Fatalf("bak1 title = %q, want v3", bak1.Meta.Title)
	}
	bak3, err := NewZipStore().Load(bakPath(target, 3))
	if err != nil {
		t.Fatal(err)
	}
	if bak3.Meta.Title != "v1" {
		t.Fatalf("bak3 title = %q, want v1 (the oldest kept generation)", bak3.Meta.Title)
	}
	// 主文件仍是保存后的最新内容。
	main, err := NewZipStore().Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if main.Meta.Title != "v4" {
		t.Fatalf("main title = %q, want v4", main.Meta.Title)
	}
}

// TestRotateBackupsSkipsMissingTarget 首次保存没有旧文件可备份。
func TestRotateBackupsSkipsMissingTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "new.wfp")
	res, err := SaveWithBackup(NewZipStore(), target, backupDoc(t, "first"), filepath.Join(dir, "fb"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Backups) != 0 || res.Warning != "" {
		t.Fatalf("result = %+v, want an empty rotation", res)
	}
	if _, err := os.Stat(bakPath(target, 1)); err == nil {
		t.Fatal("a backup was written although the target did not exist")
	}
}

// TestRotateBackupsFallsBackWhenDirIsNotWritable 同目录写不进备份时降级到
// fallbackDir，并在结果里给出提示；主保存照常成功。
//
// 真实只读目录在 Windows 上不一定挡得住写入（管理员权限），因此用
// rotateSameDirFn 这个测试缝确定性地模拟"盘写不进去"。
func TestRotateBackupsFallsBackWhenDirIsNotWritable(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "share")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "doc.wfp")
	writeDoc(t, target, "v0")

	original := rotateSameDirFn
	rotateSameDirFn = func(string) error { return os.ErrPermission }
	t.Cleanup(func() { rotateSameDirFn = original })

	fallback := filepath.Join(root, "fallback")
	res := RotateBackups(target, fallback)
	if !res.UsedFallback {
		t.Fatalf("no fallback happened: %+v", res)
	}
	if res.Warning == "" {
		t.Fatal("a fallback rotation must explain itself")
	}
	if len(res.Backups) == 0 {
		t.Fatalf("no fallback backups were written: %+v", res)
	}
	entries, err := ListBackups(target, fallback)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.IsFallback {
			found = true
			if e.Size == 0 {
				t.Fatalf("fallback backup %s is empty", e.Path)
			}
		}
	}
	if !found {
		t.Fatalf("ListBackups did not report the fallback backup: %+v", entries)
	}
	// 兜底目录里要留下 original_path 说明，恢复弹窗靠它归属。
	dirPath := fallbackSubdir(target, fallback)
	meta, err := os.ReadFile(filepath.Join(dirPath, "meta.json"))
	if err != nil {
		t.Fatalf("meta.json missing: %v", err)
	}
	if !strings.Contains(string(meta), "doc.wfp") {
		t.Fatalf("meta.json does not record the original path: %s", meta)
	}
}

// TestListBackupsOrdersNewestFirst 列表按修改时间倒序，并区分同目录/兜底。
func TestListBackupsOrdersNewestFirst(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "doc.wfp")
	store := NewZipStore()
	writeDoc(t, target, "v0")
	for i := 1; i <= 3; i++ {
		if _, err := SaveWithBackup(store, target, backupDoc(t, "v"+string(rune('0'+i))), filepath.Join(dir, "fb")); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := ListBackups(target, filepath.Join(dir, "fb"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != MaxBackupGenerations {
		t.Fatalf("entries = %d, want %d", len(entries), MaxBackupGenerations)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].ModTime.After(entries[i-1].ModTime) {
			t.Fatalf("entries are not newest-first: %+v", entries)
		}
	}
	if entries[0].Generation != 1 {
		t.Fatalf("newest entry = %+v, want generation 1", entries[0])
	}
}
