package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// 自定义控件集（M5.5）：把画布上的一组部件沉淀成可复用的模板。
//
// 人类这一侧要的三件事：**存**（检查器里的「存为控件」）、**放**（左侧面板
// 里点一下就放到画布）、**管**（导入/导出/删除）。放置与存盘都走命令总线，
// 因此整组放置是一笔事务——一次 Ctrl+Z 撤回整组。

// kitStore 返回 GUI 使用的控件集库。每次现取，这样 `WISHFRAME_KIT_DIR`
// 在进程内被改（测试）也能立刻生效。
func (c *Controller) kitStore() *kit.Store { return kit.NewStore(kit.DefaultDir()) }

// StampStencil 把指定控件放到当前选中容器（或页面根）里。
//
// 它是**人类**动作：作者记为 human，摘要写在撤销历史里，一次 Ctrl+Z 撤回整组。
func (c *Controller) StampStencil(kitID, stencilID string) (command.Event, error) {
	store := c.kitStore()
	_, st, err := store.FindStencil(kitID, stencilID)
	if err != nil {
		return command.Event{}, err
	}
	doc := c.Document()
	c.mu.RLock()
	pageID, selID := c.pageID, c.selected
	c.mu.RUnlock()
	page, ok := doc.FindPage(pageID)
	if !ok || page.Root == nil {
		return command.Event{}, ErrNoDocument
	}
	parent := page.Root
	if selID != "" {
		if node, ok := page.FindNode(selID); ok && document.HostsChildren(node.Kind) {
			parent = node
		}
	}
	// 落点：复用插入控件的空位算法（先下方、再右侧、最后级联错开）。
	rect := placeInParent(parent, st.Width, st.Height)
	nodes, err := kit.Instantiate(doc, page, st, rect.X, rect.Y)
	if err != nil {
		return command.Event{}, err
	}
	ops := make([]command.Op, 0, len(nodes))
	for _, n := range nodes {
		ops = append(ops, command.Op{
			Type:     command.OpAddNode,
			PageID:   page.ID,
			ParentID: parent.ID,
			Node:     n,
		})
	}
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "放置控件: " + st.Name,
		Ops:     ops,
	})
	if err != nil {
		return command.Event{}, err
	}
	if len(nodes) > 0 {
		c.Select(nodes[0].ID)
	}
	return ev, nil
}

// SaveNodeAsStencil 把当前页里某个节点（含整棵子树）存成自定义控件。
func (c *Controller) SaveNodeAsStencil(nodeID, kitID, kitName string, meta kit.StencilMeta) (kit.Stencil, error) {
	doc := c.Document()
	c.mu.RLock()
	pageID := c.pageID
	c.mu.RUnlock()
	page, ok := doc.FindPage(pageID)
	if !ok || page.Root == nil {
		return kit.Stencil{}, ErrNoDocument
	}
	if strings.TrimSpace(nodeID) == "" {
		return kit.Stencil{}, ErrNoSelection
	}
	if nodeID == page.Root.ID {
		return kit.Stencil{}, errors.New("页面根代表整页，不能存成控件；请选中具体的部件或容器")
	}
	if _, ok := page.FindNode(nodeID); !ok {
		return kit.Stencil{}, fmt.Errorf("gui: unknown node %q", nodeID)
	}
	st, err := kit.ExtractStencil(page, []string{nodeID}, meta)
	if err != nil {
		return kit.Stencil{}, err
	}
	if strings.TrimSpace(kitID) == "" {
		kitID = kit.DefaultKitID
	}
	if strings.TrimSpace(kitName) == "" && kitID == kit.DefaultKitID {
		kitName = kit.DefaultKitName
	}
	// 同 ID 已存在时给个后缀，避免"又存一次就把上一个覆盖了"。
	store := c.kitStore()
	if k, err := store.Get(kitID); err == nil {
		for _, it := range k.Items {
			if it.ID == st.ID {
				st.ID = nextFreeStencilID(k, st.ID)
				break
			}
		}
	}
	if _, err := store.UpsertStencil(kitID, kitName, st); err != nil {
		return kit.Stencil{}, err
	}
	return st, nil
}

// nextFreeStencilID 给重复的控件 ID 找一个空闲后缀。
func nextFreeStencilID(k kit.Kit, base string) string {
	taken := make(map[string]struct{}, len(k.Items))
	for _, it := range k.Items {
		taken[it.ID] = struct{}{}
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, clash := taken[candidate]; !clash {
			return candidate
		}
	}
}

// KitSummaries 返回全局库里的控件集（面板用它渲染筛选下拉）。
func (c *Controller) KitSummaries() []kit.KitSummary {
	list, err := c.kitStore().List()
	if err != nil || list == nil {
		return []kit.KitSummary{}
	}
	return list
}

// KitStencils 返回"全部控件"或某个控件集里的控件摘要，按名字排序。
//
// query 非空时按名称 / 说明 / 标签做子串过滤（大小写不敏感）。
func (c *Controller) KitStencils(kitID, query string) []kit.StencilSummary {
	store := c.kitStore()
	out := make([]kit.StencilSummary, 0, 16)
	add := func(sum kit.KitSummary) {
		k, err := store.Get(sum.ID)
		if err != nil {
			return
		}
		for _, it := range k.Items {
			if query != "" && !stencilMatches(it, query) {
				continue
			}
			out = append(out, it.Summary(k.ID))
		}
	}
	if kitID != "" {
		k, err := store.Get(kitID)
		if err != nil {
			return out
		}
		add(k.Summary())
	} else {
		for _, sum := range c.KitSummaries() {
			add(sum)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// stencilMatches 是控件列表的搜索口径：名称、说明、标签、ID 都算命中。
func stencilMatches(it kit.Stencil, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, field := range []string{it.Name, it.Description, it.ID} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	for _, tag := range it.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

// DeleteStencil 从全局库里删掉一个控件。
func (c *Controller) DeleteStencil(kitID, stencilID string) error {
	if err := c.kitStore().DeleteStencil(kitID, stencilID); err != nil {
		return err
	}
	return nil
}

// ImportKit 导入一个 `.wfkit.json`；force 为假时冲突返回 kit.ErrKitExists。
func (c *Controller) ImportKit(path string, force bool) (kit.Kit, error) {
	return c.kitStore().Import(path, force)
}

// ExportKit 导出控件集到指定路径。
func (c *Controller) ExportKit(kitID, destPath string, force bool) error {
	return c.kitStore().Export(kitID, destPath, force)
}

// KitDir 返回全局库目录（面板里显示出处、导入报错时贴路径）。
func (c *Controller) KitDir() string { return c.kitStore().Dir() }

// kitFileExists 报告文件是否存在（导入/导出时判断要不要确认覆盖）。
func kitFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ── 系统双击 / 拖拽打开 ────────────────────────────────────────────────────

// OpenExternalFile 是"从桌面打开一个文件"的统一入口（系统双击、拖到 Dock、
// 命令行带文件、以及应用内最近列表之外的所有来路）。
//
// 有未保存改动时**绝不静默覆盖**：走与菜单「打开」完全相同的未保存确认，
// 用户确认/保存之后才加载；干净时直接打开。失败只留状态栏，不崩。
func (a *App) OpenExternalFile(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	// 同一份文件被再次"打开"（macOS 的 Dock 拖放常见）时不做任何事，
	// 否则会平白丢掉当前的视图位置与未保存改动标记。
	if sameDocumentPath(path, a.ctl.Path()) {
		a.notify("这份文件已经打开了：%s", filepath.Base(path))
		return
	}
	open := func() {
		if err := a.openFile(path); err != nil {
			// 打不开不是崩溃：把原因留在状态栏，文档保持原样。
			a.notifyErr("打开失败：%s", humanError(err))
			return
		}
		a.notifyOK("已打开 %s", filepath.Base(path))
	}
	a.guardUnsaved(confirmOpen, open)
}

// SameDocumentPath 是 sameDocumentPath 的导出形式：入口（cmd/wishframe）判断
// "系统发来的文件是不是已经打开的那份"要用同一套口径。
func SameDocumentPath(a, b string) bool { return sameDocumentPath(a, b) }

// sameDocumentPath 比较两份路径是否指向同一个文件（大小写与分隔符各不相同）。
//
// 与 bridge.samePath 同一口径：绝对化 + Clean +（Windows/macOS）大小写归一化，
// 不解析符号链接。
func sameDocumentPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	absA, absB = filepath.Clean(absA), filepath.Clean(absB)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(absA, absB)
	}
	return absA == absB
}
