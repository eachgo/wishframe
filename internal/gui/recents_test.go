package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/storage"
)

// U-102：原生文件对话框（注入假实现）与最近打开。

// waitFor 反复推帧直到条件成立（goroutine 的结果经 Context.Post 回到主线程）。
func waitFor(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not reached in time")
}

// writeSampleDoc 在 dir 下写一份可直接打开的原型，返回路径。
func writeSampleDoc(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := storage.NewJSONFileStore().Save(path, NewDefaultDocument()); err != nil {
		t.Fatalf("seed %s: %v", path, err)
	}
	return path
}

// TestGuardNativePickerOpen 系统"打开"对话框选中文件后：打开、记入最近、给成功反馈。
func TestGuardNativePickerOpen(t *testing.T) {
	dir := t.TempDir()
	target := writeSampleDoc(t, dir, "picked.wishframe.json")

	a := newTestApp(t)
	a.SetRecentPath(filepath.Join(t.TempDir(), "recent.json"))
	a.SetFilePicker(
		func() (string, error) { return target, nil },
		func(string) (string, error) { return "", nil },
	)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Click("打开…"); err != nil {
		t.Fatalf("click open: %v", err)
	}
	waitFor(t, tt, func() bool { return a.ctl.Path() == target })

	if a.ctl.Path() != target {
		t.Fatalf("path = %q, want %q", a.ctl.Path(), target)
	}
	if got := a.RecentFiles(); len(got) != 1 || got[0] != target {
		t.Fatalf("recent = %v, want [%s]", got, target)
	}
	if a.msgLevel.Peek() != msgOK {
		t.Fatalf("message level = %q", a.msgLevel.Peek())
	}
}

// TestGuardNativePickerCancelIsSilent 取消对话框：什么都不发生，也不报错。
func TestGuardNativePickerCancelIsSilent(t *testing.T) {
	a := newTestApp(t)
	a.SetRecentPath(filepath.Join(t.TempDir(), "recent.json"))
	a.SetFilePicker(
		func() (string, error) { return "", nil },
		func(string) (string, error) { return "", nil },
	)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	before := a.ctl.Path()
	if err := tt.Click("打开…"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	tt.Frame()

	if a.ctl.Path() != before {
		t.Fatalf("cancel changed the path to %q", a.ctl.Path())
	}
	if a.pathOpen.Peek() {
		t.Fatal("cancel must not open the manual path dialog")
	}
	if a.msgLevel.Peek() == msgError {
		t.Fatalf("cancel reported an error: %q", a.msg.Peek())
	}
	if len(a.RecentFiles()) != 0 {
		t.Fatalf("cancel touched recents: %v", a.RecentFiles())
	}
}

// TestGuardNativePickerSaveAppendsWFP 另存为补 .wfp 后缀、记入最近。
func TestGuardNativePickerSaveAppendsWFP(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t)
	a.SetRecentPath(filepath.Join(t.TempDir(), "recent.json"))
	target := filepath.Join(dir, "proto") // 无后缀
	a.SetFilePicker(
		func() (string, error) { return "", nil },
		func(suggested string) (string, error) {
			if !strings.HasSuffix(suggested, storage.ExtPrototype) {
				t.Fatalf("suggested = %q, want a .wfp name", suggested)
			}
			return target, nil
		},
	)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("另存为…"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return a.ctl.Path() != "" })

	if got, want := a.ctl.Path(), target+storage.ExtPrototype; got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
	if a.ctl.Dirty() {
		t.Fatal("the save should clear the dirty flag")
	}
	if got := a.RecentFiles(); len(got) != 1 || got[0] != a.ctl.Path() {
		t.Fatalf("recent = %v", got)
	}
	// .wfp 是 ZIP 归档：文件能被归档存储读回来。
	if _, err := storage.NewZipStore().Load(a.ctl.Path()); err != nil {
		t.Fatalf("saved archive is not readable: %v", err)
	}
}

// TestGuardPickerErrorFallsBackToPathDialog 系统对话框起不来时退回手动路径。
func TestGuardPickerErrorFallsBackToPathDialog(t *testing.T) {
	a := newTestApp(t)
	a.SetFilePicker(
		func() (string, error) { return "", errors.New("no display") },
		func(string) (string, error) { return "", errors.New("no display") },
	)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if err := tt.Click("打开…"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return a.pathOpen.Peek() })
	if a.msgLevel.Peek() != msgError {
		t.Fatalf("level = %q, want error", a.msgLevel.Peek())
	}
}

// TestGuardRecentStoreRoundTrip 最近列表：去重、最新在前、最多 8 条、可重载。
func TestGuardRecentStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "recent.json")
	store := newRecentStore(path)

	var list []string
	for i := 0; i < 10; i++ {
		list = store.add(list, filepath.Join(t.TempDir(), "f"+string(rune('a'+i))+".wfp"))
	}
	if len(list) != recentMax {
		t.Fatalf("list = %d entries, want %d", len(list), recentMax)
	}
	// 再打开一个已存在的项：去重并提到最前。
	last := list[len(list)-1]
	list = store.add(list, last)
	if list[0] != last {
		t.Fatalf("moved entry = %q, want it first", list[0])
	}
	if len(list) != recentMax {
		t.Fatalf("dedupe changed the size to %d", len(list))
	}
	// 重新加载得到同样的列表（绝对路径、顺序一致）。
	reloaded := newRecentStore(path).load()
	if len(reloaded) != len(list) {
		t.Fatalf("reloaded %d entries, want %d", len(reloaded), len(list))
	}
	for i := range list {
		if reloaded[i] != list[i] {
			t.Fatalf("reloaded[%d] = %q, want %q", i, reloaded[i], list[i])
		}
	}
	// 移除一项。
	list = store.remove(list, list[0])
	for _, p := range list {
		if p == reloaded[0] {
			t.Fatal("removed entry came back")
		}
	}
}

// TestGuardRecentStoreDegradesSilently 读不到/写不进时静默降级。
func TestGuardRecentStoreDegradesSilently(t *testing.T) {
	// 读：文件不存在。
	if got := newRecentStore(filepath.Join(t.TempDir(), "missing.json")).load(); len(got) != 0 {
		t.Fatalf("missing file loaded %v", got)
	}
	// 读：内容损坏。
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := newRecentStore(bad).load(); len(got) != 0 {
		t.Fatalf("corrupt file loaded %v", got)
	}
	// 写：目标目录不可写（用一个文件当目录）。
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newRecentStore(filepath.Join(blocker, "recent.json"))
	if got := store.add(nil, "/tmp/a.wfp"); len(got) != 1 {
		t.Fatalf("add with an unwritable path = %v, want it kept in memory", got)
	}
	// 空路径不参与。
	if got := newRecentStore("").add(nil, "/x.wfp"); len(got) != 1 {
		t.Fatal("an in-memory store should still work")
	}
}

// TestGuardRecentMissingFileIsRemovedFromList 点一个已被删除的最近项：
// 明确提示并把它移出列表；"清理失效项"同样能把其余失效项清掉。
func TestGuardRecentMissingFileIsRemovedFromList(t *testing.T) {
	dir := t.TempDir()
	alive := writeSampleDoc(t, dir, "alive.wishframe.json")
	gone := filepath.Join(dir, "gone.wfp")

	a := newTestApp(t)
	a.SetRecentPath(filepath.Join(t.TempDir(), "recent.json"))
	a.rememberRecent(alive)
	a.rememberRecent(gone)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	a.openRecent(gone)
	tt.Frame()
	if a.msgLevel.Peek() != msgError || !strings.Contains(a.msg.Peek(), "已不存在") {
		t.Fatalf("message = %q level=%q", a.msg.Peek(), a.msgLevel.Peek())
	}
	for _, p := range a.RecentFiles() {
		if p == gone {
			t.Fatalf("missing entry still listed: %v", a.RecentFiles())
		}
	}

	// 再放一个失效项，用"清理失效项"一并清理。
	a.rememberRecent(filepath.Join(dir, "gone2.wfp"))
	a.pruneRecents()
	tt.Frame()
	if got := a.RecentFiles(); len(got) != 1 || got[0] != alive {
		t.Fatalf("after prune = %v, want just %s", got, alive)
	}
	if !strings.Contains(a.msg.Peek(), "已清理") {
		t.Fatalf("prune message = %q", a.msg.Peek())
	}
}

// TestGuardEmptyGuideListsRecents 空白引导卡上直接列出最近打开。
func TestGuardEmptyGuideListsRecents(t *testing.T) {
	dir := t.TempDir()
	alive := writeSampleDoc(t, dir, "guide_sample.wishframe.json")

	a := newTestApp(t)
	a.SetRecentPath(filepath.Join(t.TempDir(), "recent.json"))
	a.rememberRecent(alive)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("最近打开") {
		t.Fatalf("guide has no recent section: %v", tt.Texts())
	}
	if !tt.HasText("guide_sample.wishframe.json") {
		t.Fatalf("guide does not list the recent file: %v", tt.Texts())
	}
	// 点它就能打开。
	if err := tt.Click("打开 guide_sample.wishframe.json"); err != nil {
		t.Fatalf("click recent: %v", err)
	}
	waitFor(t, tt, func() bool { return a.ctl.Path() == alive })
	if a.ctl.Path() != alive {
		t.Fatalf("path = %q, want %q", a.ctl.Path(), alive)
	}
}

// useTempConfigDir 在 TestMain 的基础上再换一个干净的配置目录（每个用例互不干扰）。
func useTempConfigDir(t *testing.T) string {
	t.Helper()
	previous := recentDirOverride
	dir := t.TempDir()
	recentDirOverride = dir
	t.Cleanup(func() { recentDirOverride = previous })
	return dir
}

// TestGuardStartupPathReachesRecents 命令行带路径启动（NewApp / NewAppWithLoad）
// 都要记进最近打开，且写进注入的配置目录。
func TestGuardStartupPathReachesRecents(t *testing.T) {
	cfg := useTempConfigDir(t)
	dir := t.TempDir()
	path := writeSampleDoc(t, dir, "startup.wishframe.json")

	// NewAppWithLoad：成功打开后记一条。
	a := NewAppWithLoad(path)
	if got := a.RecentFiles(); len(got) != 1 || got[0] != path {
		t.Fatalf("NewAppWithLoad recent = %v, want [%s]", got, path)
	}

	// 真的落盘到注入的配置目录，并按最新在前排序。
	loaded := newRecentStore(defaultRecentPath()).load()
	if len(loaded) != 1 || loaded[0] != path {
		t.Fatalf("persisted recents = %v (config dir %s)", loaded, cfg)
	}

	// NewApp 同样入列（再开一个文件，最新在前）。
	other := writeSampleDoc(t, dir, "second.wishframe.json")
	if _, err := NewApp(other); err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	loaded = newRecentStore(defaultRecentPath()).load()
	if len(loaded) != 2 || loaded[0] != other {
		t.Fatalf("recents after the second open = %v", loaded)
	}

	// 打不开的路径不留下痕迹（列表里只有之前成功打开的两个）。
	missing := filepath.Join(dir, "missing.wfp")
	broken := NewAppWithLoad(missing)
	for _, p := range broken.RecentFiles() {
		if p == missing {
			t.Fatalf("a failed open added %q to the recents", missing)
		}
	}
	if got := broken.RecentFiles(); len(got) != 2 {
		t.Fatalf("recents after a failed open = %v, want the two earlier files", got)
	}
}
