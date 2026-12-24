package gui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// 智能体协作的信任控件（C-204 / C-207 / C-206 / C-112）。
//
// 人类需要能：看见智能体最近改了什么、一键跳到改动处、随时叫停。
// 前两者靠"变更记录 + 定位"，后者是 Bridge 接收开关。

// AgentChanges 保留的最近变更条数。
const AgentChanges = 8

// AgentChange 是智能体一次事务的可读记录。
type AgentChange struct {
	Revision int64     `json:"revision"`
	At       time.Time `json:"at"`
	Summary  string    `json:"summary"`
	PageID   string    `json:"page_id"`
	PageName string    `json:"page_name"`
	NodeIDs  []string  `json:"node_ids"`
}

// AgentChanges 返回智能体最近的变更（最新在前）。
func (c *Controller) AgentChanges() []AgentChange {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]AgentChange, len(c.agentLog))
	copy(out, c.agentLog)
	return out
}

// recordAgentChange 记一条变更（调用方已持锁）。
func (c *Controller) recordAgentChange(ev command.Event, doc *document.Document) {
	// 事件只带"哪个节点变了"，不带页面：按节点反查所属页面。
	pageID := c.pageID
	for _, id := range ev.ChangedNodeIDs {
		for i := range doc.Pages {
			if _, ok := doc.Pages[i].FindNode(id); ok {
				pageID = doc.Pages[i].ID
				break
			}
		}
	}
	pageName := pageID
	if page, ok := doc.FindPage(pageID); ok {
		pageName = page.Name
	}
	entry := AgentChange{
		Revision: ev.Revision,
		At:       time.Now(),
		Summary:  ev.Summary,
		PageID:   pageID,
		PageName: pageName,
		NodeIDs:  append([]string(nil), ev.ChangedNodeIDs...),
	}
	c.agentLog = append([]AgentChange{entry}, c.agentLog...)
	if len(c.agentLog) > AgentChanges {
		c.agentLog = c.agentLog[:AgentChanges]
	}
}

// AgentPaused 报告当前是否暂停接收智能体的写入。
func (c *Controller) AgentPaused() bool {
	c.agentMu.Lock()
	defer c.agentMu.Unlock()
	return c.agentPaused
}

// WithAgentWrite 在"未暂停"时执行 fn，与 SetAgentPaused 互斥。
//
// 早先的做法是先 AgentPaused() 再 Bus.Apply()：人类在这两步之间点下暂停，
// 这次写入照样会落地（TOCTOU）。现在两件事在同一把锁里，暂停会等正在提交的
// 事务结束，之后的写入才被拒。
func (c *Controller) WithAgentWrite(fn func() error) error {
	if fn == nil {
		return nil
	}
	c.agentMu.Lock()
	defer c.agentMu.Unlock()
	if c.agentPaused {
		return bridge.ErrAgentPaused
	}
	return fn()
}

var _ bridge.AgentWriteGate = (*Controller)(nil)

// SetAgentPaused 暂停/恢复 Bridge 接收智能体的写事务。
//
// 暂停只挡住**写入**（tx.apply / save）：读取接口照常，人类可以一边看
// 智能体的分析一边决定放不放它继续改。状态栏与连接面板都会显示当前状态。
func (c *Controller) SetAgentPaused(paused bool) {
	// 先拿 agentMu：若有一笔智能体写入正在提交，等它结束后再翻开关，
	// 这样"暂停"生效之后的写入一定不会溜过去。
	c.agentMu.Lock()
	changed := c.agentPaused != paused
	c.agentPaused = paused
	c.agentMu.Unlock()
	if changed {
		c.notify()
	}
}

// LocateAgentChange 跳到第 i 条最近变更：切页、选中第一个被改的部件。
//
// 返回被选中的节点 ID（没有可定位的部件时为空串，只切页）。
func (c *Controller) LocateAgentChange(i int) string {
	changes := c.AgentChanges()
	if i < 0 || i >= len(changes) {
		return ""
	}
	ch := changes[i]
	if _, ok := c.Document().FindPage(ch.PageID); !ok {
		return ""
	}
	c.mu.Lock()
	current := c.pageID
	c.mu.Unlock()
	if current != ch.PageID {
		if err := c.SetPage(ch.PageID); err != nil {
			return ""
		}
	}
	page, ok := c.Document().FindPage(ch.PageID)
	if !ok {
		return ""
	}
	for _, id := range ch.NodeIDs {
		if _, ok := page.FindNode(id); ok {
			c.Select(id)
			return id
		}
	}
	return ""
}

// LocateHighlighted 跳到当前高亮的第一个部件（可能要先切页面）。
func (c *Controller) LocateHighlighted() string {
	c.mu.RLock()
	ids := append([]string(nil), c.highlighted...)
	c.mu.RUnlock()
	for _, id := range ids {
		for i := range c.Document().Pages {
			page := &c.Document().Pages[i]
			if _, ok := page.FindNode(id); !ok {
				continue
			}
			c.mu.Lock()
			same := c.pageID == page.ID
			c.mu.Unlock()
			if !same {
				if err := c.SetPage(page.ID); err != nil {
					return ""
				}
			}
			c.Select(id)
			return id
		}
	}
	return ""
}

// ── 面板与状态栏的渲染（C-207 / C-112） ─────────────────────────────────────

// agentChangesSection 是连接面板里的"最近变更"列表：每条都能一键定位。
func (a *App) agentChangesSection() {
	changes := a.ctl.AgentChanges()
	ui.Text("最近变更").Style(descEyebrow)
	if len(changes) == 0 {
		ui.Text("本次会话还没有智能体的改动。接入后这里会列出它每次提交的摘要与位置。").
			Style(descHintProse)
		return
	}
	ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
		for i, ch := range changes {
			a.agentChangeRow(i, ch)
		}
	})
}

// agentChangeRow 是一条变更：摘要 + 页面与位置 + "定位"按钮。
func (a *App) agentChangeRow(i int, ch AgentChange) {
	index := i
	when := ch.At.Format("15:04:05")
	detail := fmt.Sprintf("%s · rev %d · %s", when, ch.Revision, ch.PageName)
	if n := len(ch.NodeIDs); n == 1 {
		detail += " · 1 个部件"
	} else if n > 1 {
		detail += fmt.Sprintf(" · %d 个部件", n)
	}
	ui.ButtonBase().
		Label(fmt.Sprintf("定位变更：%s", ch.Summary)).
		Tooltip("跳到这次改动所在的页面与部件").
		Style(s.Of(
			s.Width(s.Fill), s.MinHeight(24), s.Padding(gapTight, gapField), s.Radius(4),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Cursor(s.CursorPointer),
		)).
		OnClick(func() {
			a.agentOpen.Set(false)
			a.locateAgentChange(index)
		}).
		Children(func() {
			ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0))).Children(func() {
				ui.Text(ch.Summary).Style(s.Of(descBody, s.SingleLine(true)))
				ui.Text(detail).Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted)))
			})
			ui.Text("定位").Style(s.Of(s.FontSize(fontCaption), s.TextColor(AccentInk(s.Palette.Background))))
		})
}

// locateAgentChange 跳到第 i 条最近变更（切页 + 选中 + 居中）。
func (a *App) locateAgentChange(i int) {
	id := a.ctl.LocateAgentChange(i)
	if id == "" {
		a.notify("这次改动已经找不到了（可能已被撤销）")
		return
	}
	a.revealNode = id
	a.centerOnNode(id)
	a.notifyOK("已定位到智能体的改动")
}
