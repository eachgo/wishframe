package gui

import (
	"os"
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
	code := m.Run()
	recentDirOverride = previous
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
