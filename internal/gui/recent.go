package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 最近打开（U-102）。
//
// 列表存在用户配置目录下（Windows 是 %AppData%，macOS 是 ~/Library/Application
// Support）：读写失败一律静默降级——它只是便利功能，不能挡住打开文件。

const (
	recentFileName = "recent.json"
	// recentMax 是最多保留的条目数。
	recentMax = 8
)

// recentEntry 是一条最近记录。At 只用于排序与将来展示"多久以前"。
type recentEntry struct {
	Path string    `json:"path"`
	At   time.Time `json:"at"`
}

// recentFile 是磁盘上的格式。带 Version 便于以后迁移。
type recentFile struct {
	Version int           `json:"version"`
	Files   []recentEntry `json:"files"`
}

// recentStore 读写最近打开列表。
type recentStore struct {
	path string
}

// newRecentStore 以给定文件路径创建存储；path 为空表示"只存内存"。
func newRecentStore(path string) *recentStore { return &recentStore{path: path} }

// recentDirOverride 让测试把"用户配置目录"指到临时目录；生产环境恒为空，
// 因此正常运行时仍然写 os.UserConfigDir()。
var recentDirOverride string

// defaultRecentPath 返回 os.UserConfigDir()/wishframe/recent.json。
// 取不到配置目录时返回空串（退化为内存列表）。
func defaultRecentPath() string {
	dir := recentDirOverride
	if dir == "" {
		found, err := os.UserConfigDir()
		if err != nil || found == "" {
			return ""
		}
		dir = found
	}
	return filepath.Join(dir, "wishframe", recentFileName)
}

// load 读出最近列表：去重、丢弃空项与失效文件，最新在前。
//
// 文件不存在、损坏、无权限都返回空表，不报错。
func (r *recentStore) load() []string {
	if r == nil || r.path == "" {
		return nil
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return nil
	}
	var doc recentFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := make([]string, 0, len(doc.Files))
	seen := make(map[string]struct{}, len(doc.Files))
	for _, e := range doc.Files {
		p := strings.TrimSpace(e.Path)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
		if len(out) == recentMax {
			break
		}
	}
	return out
}

// add 把 path 放到最前面（去重、最多 recentMax 条）并写回磁盘。
// 返回新的内存列表；写盘失败也照样返回，调用方不必处理错误。
func (r *recentStore) add(current []string, path string) []string {
	path = strings.TrimSpace(path)
	if path == "" {
		return current
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	out := make([]string, 0, recentMax)
	out = append(out, path)
	for _, p := range current {
		if p == path || len(out) == recentMax {
			continue
		}
		out = append(out, p)
	}
	r.save(out)
	return out
}

// remove 从列表里去掉一项并写回。
func (r *recentStore) remove(current []string, path string) []string {
	out := make([]string, 0, len(current))
	for _, p := range current {
		if p != path {
			out = append(out, p)
		}
	}
	r.save(out)
	return out
}

// save 原子写回（失败静默）。
func (r *recentStore) save(paths []string) {
	if r == nil || r.path == "" {
		return
	}
	doc := recentFile{Version: 1, Files: make([]recentEntry, 0, len(paths))}
	now := time.Now().UTC()
	for i, p := range paths {
		doc.Files = append(doc.Files, recentEntry{Path: p, At: now.Add(-time.Duration(i) * time.Second)})
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')

	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(r.path)+".tmp-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return
	}
	if err := os.Rename(name, r.path); err != nil {
		_ = os.Remove(name)
	}
}

// recentLabel 把一条最近记录拆成"文件名"和"缩短后的父目录"，供列表显示。
func recentLabel(path string) (name, dir string) {
	name = filepath.Base(path)
	dir = shortenPath(filepath.Dir(path), 34)
	return name, dir
}

// removeAll 用一个新列表整体覆盖（清理失效项时用）。
func (r *recentStore) removeAll(kept []string) []string {
	if kept == nil {
		kept = []string{}
	}
	r.save(kept)
	return kept
}
