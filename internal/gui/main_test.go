package gui

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 把"用户配置目录"整体指到临时目录。
//
// 否则每个保存/打开文件的测试都会往真实的 %AppData%\wishframe\recent.json
// （macOS 是 ~/Library/Application Support）里写条目，跑一遍测试就把开发者自己的
// "最近打开"列表填满临时路径。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "wishframe-test-config-*")
	if err != nil {
		os.Exit(m.Run())
	}
	previous := recentDirOverride
	recentDirOverride = dir
	// 控件集同样隔离到临时目录：测试绝不能读写用户真实的 ~/.../wishframe/kits
	// （一次 GUI 测试就可能把用户攒了很久的自定义控件改掉）。
	kitDir := filepath.Join(dir, "kits")
	previousKits, hadKits := os.LookupEnv("WISHFRAME_KIT_DIR")
	_ = os.Setenv("WISHFRAME_KIT_DIR", kitDir)
	code := m.Run()
	if hadKits {
		_ = os.Setenv("WISHFRAME_KIT_DIR", previousKits)
	} else {
		_ = os.Unsetenv("WISHFRAME_KIT_DIR")
	}
	recentDirOverride = previous
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
