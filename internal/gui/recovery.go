package gui

import (
	"fmt"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// 防崩溃自动草稿与"恢复备份/草稿"（M6.1）。
//
// 设计约束：
//   - 写盘在**后台协程**里做（网络盘慢写不能卡 UI），主线程只提供一份深拷贝；
//   - 调度器只用一个 time.Timer，脏了就重置计时器（防抖），不堆积 goroutine；
//   - 正常保存 / 打开新文档 / 明确放弃时清掉本次会话的草稿；崩溃时草稿自然留盘。

// defaultDraftInterval 是自动草稿的防抖间隔。
const defaultDraftInterval = 30 * time.Second

// draftState 是自动草稿调度器的内部状态（只在 App 上，主线程写字段）。
type draftState struct {
	mu       sync.Mutex
	timer    *time.Timer
	running  bool
	stopped  bool
	handle   *storage.Draft
	session  string
	warned   bool
	interval time.Duration
}

// InitRecovery 配置自动草稿（测试注入短间隔与临时恢复目录）。
//
// 传 0 表示用默认值。入口不需要调用——App 构造时已经按默认值初始化。
func (a *App) InitRecovery(interval time.Duration, recoveryDir string) {
	if interval <= 0 {
		interval = defaultDraftInterval
	}
	a.draft.interval = interval
	a.recoveryDir = recoveryDir
	a.ctl.SetBackupFallbackDir(recoveryDir)
}

// scheduleDraft 在文档变脏后启动/重置防抖计时器。
func (a *App) scheduleDraft() {
	if !a.ctl.Dirty() {
		return
	}
	d := &a.draft
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	interval := d.interval
	if interval <= 0 {
		interval = defaultDraftInterval
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(interval, func() { a.post(a.writeDraftNow) })
	d.mu.Unlock()
}

// writeDraftNow 立即写一份草稿（计时器触发或测试直接调用）。
//
// 深拷贝在主线程取（Document() 自己就会 clone），落盘交给后台协程；同一时刻
// 只有一个写在跑（running 标志），避免网络盘慢写堆积。
func (a *App) writeDraftNow() {
	d := &a.draft
	d.mu.Lock()
	if d.stopped || d.running || !a.ctl.Dirty() {
		d.mu.Unlock()
		return
	}
	d.running = true
	handle := d.handle
	if handle == nil {
		path := a.ctl.Path()
		h, err := storage.NewDraft(path, a.recoveryDirPath(), a.ctl.Document().Meta.Title)
		if err != nil {
			d.running = false
			d.mu.Unlock()
			a.notifyErr("自动草稿不可用：%s", humanError(err))
			return
		}
		d.handle = h
		handle = h
	}
	d.mu.Unlock()

	doc := a.ctl.Document()
	go func() {
		defer func() {
			a.draft.mu.Lock()
			a.draft.running = false
			a.draft.mu.Unlock()
		}()
		res, err := handle.Write(doc)
		if err != nil {
			// 草稿失败只提示一次，不打断编辑。
			a.postFromBackground(func() { a.notifyErr("自动草稿写入失败：%s", humanError(err)) })
			return
		}
		if res.Warning != "" {
			a.draft.mu.Lock()
			already := a.draft.warned
			a.draft.warned = true
			a.draft.mu.Unlock()
			if !already {
				a.postFromBackground(func() { a.notify("%s", res.Warning) })
			}
		}
	}()
}

// postFromBackground 把后台协程里的"通知 UI"排到主线程。
//
// 与 post 的区别：**没有视图上下文时直接丢弃**。mygo 的信号只能在主线程写；
// 纯逻辑测试（没有 Tester）里若像 post 那样"没有 ctx 就同步执行"，后台协程
// 会直接改信号，与测试协程里的绘制竞争。
func (a *App) postFromBackground(fn func()) {
	if ctx := a.viewCtx.Load(); ctx != nil {
		ctx.Post(fn)
	}
}

// discardDraft 丢弃本次会话的草稿（保存成功、打开新文档、明确放弃时）。
func (a *App) discardDraft() {
	d := &a.draft
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	handle := d.handle
	d.handle = nil
	d.warned = false
	d.mu.Unlock()
	// 等在飞的那次写盘结束：否则它会在这行之后把刚删掉的草稿又写回来。
	for i := 0; i < 400; i++ {
		d.mu.Lock()
		running := d.running
		d.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if handle != nil {
		handle.Discard()
	}
}

// stopDrafts 在窗口关闭时干净地停下调度器（不泄漏计时器/goroutine）。
func (a *App) stopDrafts() {
	d := &a.draft
	d.mu.Lock()
	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.mu.Unlock()
}

// recoveryDirPath 返回托管恢复目录（测试注入优先）。
func (a *App) recoveryDirPath() string {
	if a.recoveryDir != "" {
		return a.recoveryDir
	}
	return storage.DefaultRecoveryDir()
}

// checkRecoveryHint 检测可恢复的草稿/孤儿草稿，给一句温和提示（不弹窗）。
func (a *App) checkRecoveryHint() {
	if a.recoveryHinted {
		return
	}
	a.recoveryHinted = true
	if path := a.ctl.Path(); path != "" {
		if entry, err := storage.FindRecoveryFor(path, a.recoveryDirPath()); err == nil && entry != nil {
			a.notify("发现比当前文件更新的自动草稿（%s）：点工具栏「恢复」可查看",
				entry.ModTime.Format("01-02 15:04"))
			return
		}
	}
	entries, err := storage.ListRecoveries(a.recoveryDirPath())
	if err != nil {
		return
	}
	untitled := 0
	for _, e := range entries {
		if e.Untitled {
			untitled++
		}
	}
	if untitled > 0 {
		a.notify("有 %d 份未保存的自动草稿（上次可能异常退出）：点工具栏「恢复」可找回", untitled)
	}
}

// ── 恢复弹窗 ────────────────────────────────────────────────────────────────

// openRecovery 打开「恢复备份与草稿」弹窗并刷新列表。
func (a *App) openRecovery() {
	a.refreshRecovery()
	a.recoveryErr.Set("")
	a.recoveryOpen.Set(true)
}

// refreshRecovery 重新读一遍备份与草稿。
func (a *App) refreshRecovery() {
	defer func() {
		a.recoveryVersion.Set(a.recoveryVersion.Peek() + 1)
	}()
	a.recoveryBackups = nil
	a.recoveryDrafts = nil
	if path := a.ctl.Path(); path != "" {
		if entries, err := storage.ListBackups(path, storage.DefaultBackupDir()); err == nil {
			a.recoveryBackups = entries
		}
	}
	if entries, err := storage.ListRecoveries(a.recoveryDirPath()); err == nil {
		a.recoveryDrafts = entries
	}
	// 当前文档自己的同目录草稿也算一份（ListRecoveries 只扫恢复目录）。
	if path := a.ctl.Path(); path != "" {
		if entry, err := storage.FindRecoveryFor(path, a.recoveryDirPath()); err == nil && entry != nil {
			a.recoveryDrafts = append([]storage.RecoveryEntry{*entry}, a.recoveryDrafts...)
		}
	}
}

// recoveryDialog 是「恢复备份与草稿」弹窗。
func (a *App) recoveryDialog() {
	ui.Dialog(a.recoveryOpen, func(panel ui.Element) {
		panel.Label("恢复备份与草稿").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(620)))
		ui.Text("恢复备份与草稿").Style(dialogTitleSty)
		ui.Text("每次保存都会轮转三代备份（.bak1 最新）；自动草稿每 30 秒落一份，" +
			"崩溃后能在这里找回。恢复会先走未保存保护，不会悄悄覆盖当前文档。").
			Style(descHintProse)
		ui.Show(func() bool { return a.recoveryErr.Get() != "" }, func() {
			ui.Text(func() string { return a.recoveryErr.Get() }).
				Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
		})
		ui.Dynamic(func() {
			a.recoveryVersion.Get()
			if len(a.recoveryBackups) == 0 && len(a.recoveryDrafts) == 0 {
				ui.Text("没有可恢复的备份或草稿。").Style(descHintProse)
			}
			if len(a.recoveryBackups) > 0 {
				ui.Text("历史备份（同目录 .bak1–.bak3 / 本地兜底）").Style(descEyebrow)
				for _, e := range a.recoveryBackups {
					a.recoveryBackupRow(e)
				}
			}
			if len(a.recoveryDrafts) > 0 {
				ui.Text("自动草稿").Style(descEyebrow)
				for _, e := range a.recoveryDrafts {
					a.recoveryDraftRow(e)
				}
			}
		})
		ui.Row().Style(rowSty).Children(func() {
			ui.Button("刷新").Style(compactButtonSty).OnClick(a.refreshRecovery)
			ui.Button("关闭").OnClick(func() { a.recoveryOpen.Set(false) })
		})
	})
}

// recoveryBackupRow 是一条备份：时间、大小、出处，点一下恢复。
func (a *App) recoveryBackupRow(e storage.BackupEntry) {
	entry := e
	source := fmt.Sprintf(".bak%d", entry.Generation)
	if entry.IsFallback {
		source += "（本地兜底）"
	}
	ui.ButtonBase().
		Label(fmt.Sprintf("恢复 %s", source)).
		Tooltip(entry.Path).
		Style(s.Of(outlineRowOK, s.Width(s.Fill), s.MinHeight(24))).
		OnClick(func() { a.restoreBackup(entry) }).
		Children(func() {
			ui.Text(source).Style(s.Of(descBody, s.SingleLine(true)))
			ui.Spacer()
			ui.Text(fmt.Sprintf("%s · %d KB", entry.ModTime.Format("01-02 15:04:05"), entry.Size>>10)).
				Style(s.Of(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted)))
		})
}

// recoveryDraftRow 是一条草稿：标题、页数、时间。
func (a *App) recoveryDraftRow(e storage.RecoveryEntry) {
	entry := e
	title := entry.Title
	if title == "" {
		title = "未命名草稿"
	}
	if entry.Untitled {
		title = "未保存文档 · " + title
	}
	ui.ButtonBase().
		Label(fmt.Sprintf("恢复草稿 %s", title)).
		Tooltip(entry.Path).
		Style(s.Of(outlineRowOK, s.Width(s.Fill), s.MinHeight(24))).
		OnClick(func() { a.restoreDraft(entry) }).
		Children(func() {
			ui.Text(title).Style(s.Of(descBody, s.SingleLine(true)))
			ui.Spacer()
			ui.Text(fmt.Sprintf("%d 页 · %s", entry.PageCount, entry.ModTime.Format("01-02 15:04:05"))).
				Style(s.Of(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted)))
		})
}

// restoreBackup 从一份 .bak 恢复：加载 → 未保存保护 → 标脏（不自动覆盖原文件）。
func (a *App) restoreBackup(e storage.BackupEntry) {
	doc, err := storage.OpenStore(e.Path).Load(e.Path)
	if err != nil {
		a.recoveryErr.Set(fmt.Sprintf("这份备份读不出来：%s", humanError(err)))
		return
	}
	source := fmt.Sprintf(".bak%d", e.Generation)
	a.applyRecoveredDocument(doc, fmt.Sprintf("已恢复 %s 备份（%s）", source, e.ModTime.Format("01-02 15:04")))
}

// restoreDraft 从一份自动草稿恢复。
func (a *App) restoreDraft(e storage.RecoveryEntry) {
	doc, err := storage.LoadRecovery(e)
	if err != nil {
		a.recoveryErr.Set(fmt.Sprintf("这份草稿读不出来：%s", humanError(err)))
		return
	}
	label := "自动草稿"
	if e.Untitled {
		label = "未保存文档的自动草稿"
	}
	a.applyRecoveredDocument(doc, fmt.Sprintf("已恢复%s（%s）", label, e.ModTime.Format("01-02 15:04")))
}

// applyRecoveredDocument 把恢复出来的文档放进画布。
//
// 关键：**保留原文件路径但把文档标为未保存**——恢复出来的内容不等于磁盘上的
// 那份，自动保存会把"记忆里的版本"覆盖上去。要不要覆盖由人按 Ctrl+S 决定。
func (a *App) applyRecoveredDocument(doc *document.Document, message string) {
	if doc == nil {
		a.recoveryErr.Set("这份内容是空的")
		return
	}
	// 恢复出来的内容属于**当前这份文件**：记住原路径，Reset 之后放回去，
	// 这样 Ctrl+S 是覆盖它，而不是让用户重新选一遍路径。
	keepPath := a.ctl.Path()
	// 与"打开另一份文件"同样的未保存保护：当前改动还要不要，由人决定。
	a.guardUnsaved(confirmOpen, func() {
		a.openLoadedDocument(doc, "恢复的内容")
		if keepPath != "" {
			a.ctl.SetPathForRestore(keepPath)
		}
		// 恢复的内容尚未落盘：标脏，让状态栏与关窗保护都说实话。
		a.ctl.MarkDirty()
		a.recoveryOpen.Set(false)
		a.recoveryErr.Set("")
		a.notifyOK("%s；确认无误后按 Ctrl+S 覆盖原文件", message)
	})
}

// MarkDirty 把文档标成"有未保存改动"（恢复草稿/备份后调用）。
//
// 它不提交事务、不进撤销栈：恢复出来的内容本来就不在磁盘上，标脏只是让
// 状态栏与关窗保护说实话。
func (c *Controller) MarkDirty() {
	c.mu.Lock()
	c.dirty = true
	c.mu.Unlock()
	c.notify()
}

// SetPathForRestore 把"这份内容是哪个文件的"告诉控制器（恢复备份/草稿用）。
//
// 与 SaveAs 的区别：它只改路径，不写盘、不清脏标记——恢复出来的内容还没有
// 落到磁盘上，用户按 Ctrl+S 才算确认覆盖。
func (c *Controller) SetPathForRestore(path string) {
	c.mu.Lock()
	c.path = path
	c.mu.Unlock()
	c.notify()
}
