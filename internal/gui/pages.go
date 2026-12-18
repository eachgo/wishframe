package gui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// GUI 侧的页面管理（N-102 / P-106 / C-301）。
//
// 页面与文档同属"文档内容"：新建、改名、删除都必须走命令总线的事务，
// 这样人类按 Ctrl+Z 能撤回、智能体通过 Bridge 看到的是同一份历史，
// 而不是 GUI 私下改 AST。

// PageInfo 是页面列表里的一行（只读快照）。
type PageInfo struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Width    float64 `json:"w"`
	Height   float64 `json:"h"`
	Nodes    int     `json:"nodes"`
	Current  bool    `json:"current"`
	Stateful bool    `json:"states"`
}

// Pages 返回文档里的全部页面（按文档顺序）。
func (c *Controller) Pages() []PageInfo {
	doc := c.Document()
	c.mu.RLock()
	current := c.pageID
	c.mu.RUnlock()

	out := make([]PageInfo, 0, len(doc.Pages))
	for i := range doc.Pages {
		p := &doc.Pages[i]
		count := 0
		document.WalkNodes(p.Root, func(*document.Node) bool {
			count++
			return true
		})
		out = append(out, PageInfo{
			ID: p.ID, Name: p.Name, Width: p.Viewport.W, Height: p.Viewport.H,
			Nodes: count, Current: p.ID == current, Stateful: len(p.States) > 0,
		})
	}
	return out
}

// AddPage 新建一页并切换过去。
//
// 视口沿用当前页（同一张原型里的页面通常是同一个目标设备），根容器铺满视口。
func (c *Controller) AddPage(name string) (command.Event, error) {
	name = strings.TrimSpace(name)
	doc := c.Document()
	viewport := document.Viewport{W: 1280, H: 800}
	if cur, ok := doc.FindPage(c.PageID()); ok && cur.Viewport.W > 0 && cur.Viewport.H > 0 {
		viewport = cur.Viewport
	}
	if name == "" {
		name = suggestPageName(doc)
	}
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "add page " + name,
		Ops: []command.Op{{
			Type: command.OpAddPage,
			Page: &command.PageSpec{Name: name, Viewport: &viewport},
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	// 事务已经生效：**重新取一份文档**再找新页（Apply 会换掉文档实例），
	// 然后切过去。找不到就保持原样，至少文档是合法的。
	if created, ok := c.Document().FindPage(name); ok {
		_ = c.SetPage(created.ID)
	}
	return ev, nil
}

// RenamePage 改页面名；重名与否由命令层校验。
func (c *Controller) RenamePage(pageID, name string) (command.Event, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return command.Event{}, errors.New("gui: name cannot be empty")
	}
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return command.Event{}, fmt.Errorf("gui: unknown page %q", pageID)
	}
	if page.Name == name {
		return command.Event{}, ErrNoChange
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "rename page " + page.Name + " to " + name,
		Ops: []command.Op{{
			Type: command.OpRenamePage, PageID: page.ID, Name: name,
		}},
	})
}

// DeletePage 删除一页（最后一页由命令层拒绝）。删除后切到相邻页。
func (c *Controller) DeletePage(pageID string) (command.Event, error) {
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return command.Event{}, fmt.Errorf("gui: unknown page %q", pageID)
	}
	if len(doc.Pages) <= 1 {
		return command.Event{}, errors.New("gui: cannot delete the last page")
	}
	// 记住下一站的顺序：删完按"原来那一页的下一个，没有就上一个"。
	next := ""
	for i := range doc.Pages {
		if doc.Pages[i].ID != page.ID {
			continue
		}
		if i+1 < len(doc.Pages) {
			next = doc.Pages[i+1].ID
		} else if i > 0 {
			next = doc.Pages[i-1].ID
		}
		break
	}
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "delete page " + page.Name,
		Ops: []command.Op{{
			Type: command.OpDeletePage, PageID: page.ID,
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	c.mu.Lock()
	currentGone := c.pageID == pageID
	if currentGone {
		delete(c.pageSelection, pageID)
	}
	c.mu.Unlock()
	if currentGone && next != "" {
		_ = c.SetPage(next)
	}
	return ev, nil
}

// suggestPageName 生成一个未被占用的默认页名（page_2、page_3 …）。
func suggestPageName(doc *document.Document) string {
	for i := 2; i < 1000; i++ {
		name := fmt.Sprintf("page_%d", i)
		if _, ok := doc.FindPage(name); !ok {
			return name
		}
	}
	return "page"
}
