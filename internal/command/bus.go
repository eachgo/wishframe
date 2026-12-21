// Package command 实现愿型（Wishframe）的统一命令总线。
//
// GUI 的每一次拖拽、缩放、改名，与智能体的每一次 tx.apply 都走同一个入口：
// 事务在文档深拷贝上依次执行全部原语并校验，全部成功才递增 revision 并替换
// 当前文档，任何一步失败都完全回滚（文档、revision、撤销栈零变化）。
// 因此人类的 Ctrl+Z 可以一键撤回智能体的批量修改。
package command

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/eachgo/wishframe/internal/document"
)

var (
	// ErrTxEmpty 表示事务里没有任何原语。
	ErrTxEmpty = errors.New("command: transaction has no ops")
	// ErrNothingToUndo 表示撤销栈为空。
	ErrNothingToUndo = errors.New("command: nothing to undo")
	// ErrNothingToRedo 表示重做栈为空。
	ErrNothingToRedo = errors.New("command: nothing to redo")
)

// historyEntry 是撤销/重做栈里的一格：该状态本身 + 产生该状态的事务摘要。
type historyEntry struct {
	doc     *document.Document
	summary string
}

// Bus 是并发安全的统一命令总线。
//
// 不变式：
//   - b.doc 只被整体替换，从不原地修改，因此历史快照可以安全共享；
//   - b.history[i] 的 revision 恒为 b.baseRev+i，DiffSince 直接依此定位；
//   - 撤销/重做不会让 revision 回退，而是以新 revision 重新发布旧内容，
//     保证"修订号单调递增"这一对外契约（Agent 的 since_revision 才可信）。
type Bus struct {
	mu      sync.RWMutex
	doc     *document.Document
	baseRev int64
	history []*document.Document
	undo    []historyEntry
	redo    []historyEntry
	summary string // 当前状态的产生摘要，用于 undo/redo 事件文案
	subs    map[int]func(Event)
	nextSub int

	// dispatchMu 保护"派发队列"与"当前是否有人在派发"。
	//
	// **顺序保护仍然靠 b.mu**：事件在持 b.mu 时入队（入队顺序 = revision
	// 顺序），出锁后再按队列顺序执行回调。b.mu 的获取顺序没有改变（入队先于
	// 解锁），dispatchMu 也只在 b.mu 之外短暂持锁——两把锁从不同时占有，
	// 不存在反转与死锁。
	dispatchMu  sync.Mutex
	queue       []pendingEvent
	dispatching bool
}

// pendingEvent 是排好队、等派发的一条事件。
type pendingEvent struct {
	ev   Event
	subs []func(Event)
}

// NewBus 以给定文档创建命令总线。传入 nil 时创建一个空文档。总线持有自己的
// 副本，调用方之后对原文档的修改不会影响总线。
func NewBus(doc *document.Document) *Bus {
	if doc == nil {
		doc = document.NewDocument("")
	}
	base := doc.Clone()
	return &Bus{
		doc:     base,
		baseRev: base.Revision,
		history: []*document.Document{base},
		subs:    make(map[int]func(Event)),
	}
}

// 历史窗口上限。
//
// 每格都是一份完整文档快照，长会话里不加限制就是内存泄漏。超过上限后淘汰
// 最旧的一份，并把 baseRev 前移——DiffSince 因此会把"太旧"的请求报成
// "older than the oldest retained revision"，调用方本来就该回退到全量读取。
const (
	// HistoryLimit 是保留的修订快照数（含当前）。
	HistoryLimit = 200
	// StackLimit 是撤销 / 重做栈各自的深度上限。
	StackLimit = 200
)

// trimLocked 把历史与撤销栈裁剪到上限内（调用方已持写锁）。
func (b *Bus) trimLocked() {
	// history[i] 的 revision 恒为 baseRev+i，因此只能从头部删、并同步前移
	// baseRev，否则 DiffSince 的下标会整体错位。
	for len(b.history) > HistoryLimit {
		b.history = b.history[1:]
		b.baseRev++
	}
	if len(b.undo) > StackLimit {
		b.undo = b.undo[len(b.undo)-StackLimit:]
	}
	if len(b.redo) > StackLimit {
		b.redo = b.redo[len(b.redo)-StackLimit:]
	}
}

// authorOrHuman 把零值作者兜成 human（撤销/重做一定有作者）。
func authorOrHuman(a document.AnnotationAuthor) document.AnnotationAuthor {
	if a == "" {
		return document.AuthorHuman
	}
	return a
}

// RetainedRange 返回"仍能做增量 diff 的修订区间"（含首尾）。
//
// 供 Bridge / CLI 判断要不要提示调用方回退到全量读取。
func (b *Bus) RetainedRange() (oldest, current int64) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.baseRev, b.doc.Revision
}

// Document 返回当前文档的安全副本。
func (b *Bus) Document() *document.Document {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.doc.Clone()
}

// Revision 返回当前修订号。
func (b *Bus) Revision() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.doc.Revision
}

// Apply 原子地应用一个事务。
//
// 全部 Ops 在一个深拷贝副本上顺序执行，随后对整个副本调用 Validate()。
// 只有所有步骤都成功时才会：递增 revision、替换当前文档、把当前状态压入
// 撤销栈、清空重做栈、记录历史快照并通知订阅者。任一步失败都会原样返回
// 错误，且文档、revision、撤销栈、重做栈完全不变。
func (b *Bus) Apply(tx Transaction) (Event, error) {
	if len(tx.Ops) == 0 {
		return Event{}, ErrTxEmpty
	}
	if tx.Author != "" && !tx.Author.Valid() {
		return Event{}, fmt.Errorf("command: invalid author %q", tx.Author)
	}
	if strings.TrimSpace(tx.Summary) == "" {
		return Event{}, errors.New("command: transaction requires a summary")
	}

	b.mu.Lock()
	work := b.doc.Clone()
	for i := range tx.Ops {
		if err := applyOp(work, tx.Ops[i]); err != nil {
			b.mu.Unlock()
			return Event{}, fmt.Errorf("command: op %d (%s): %w", i+1, tx.Ops[i].Type, err)
		}
	}
	if err := work.Validate(); err != nil {
		b.mu.Unlock()
		return Event{}, fmt.Errorf("command: transaction rejected: %w", err)
	}

	before := b.doc
	work.Revision = before.Revision + 1
	diff := document.Diff(before, work)

	b.doc = work
	b.undo = append(b.undo, historyEntry{doc: before, summary: b.summary})
	b.redo = nil
	b.summary = tx.Summary
	b.history = append(b.history, work)
	b.trimLocked()

	ev := Event{
		Revision:       work.Revision,
		Author:         tx.Author,
		Summary:        tx.Summary,
		ChangedNodeIDs: diff.ChangedNodeIDs(),
		Diff:           diff,
	}
	subs := b.subscriberSnapshotLocked()
	b.enqueueLocked(pendingEvent{ev: ev, subs: subs})
	b.mu.Unlock()

	b.drain()
	return ev, nil
}

// Undo 撤销最近一次事务（作者记为 human）。
func (b *Bus) Undo() (Event, error) { return b.UndoAs(document.AuthorHuman) }

// UndoAs 撤销最近一次事务，并把它记在 author 名下。
//
// 智能体调用 doc.undo 时用 AuthorAgent：GUI 侧因此照常打变更高亮、记"最近活动"，
// 人类也能一眼看出这次回退是智能体做的。
func (b *Bus) UndoAs(author document.AnnotationAuthor) (Event, error) {
	b.mu.Lock()
	if len(b.undo) == 0 {
		b.mu.Unlock()
		return Event{}, ErrNothingToUndo
	}
	entry := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]

	current := b.doc
	undone := b.summary
	b.redo = append(b.redo, historyEntry{doc: current, summary: undone})

	next := entry.doc.Clone()
	next.Revision = current.Revision + 1
	diff := document.Diff(current, next)
	b.doc = next
	b.summary = entry.summary
	b.history = append(b.history, next)
	b.trimLocked()

	ev := Event{
		Revision:       next.Revision,
		Author:         authorOrHuman(author),
		Summary:        withFallback("undo", undone),
		ChangedNodeIDs: diff.ChangedNodeIDs(),
		Diff:           diff,
	}
	subs := b.subscriberSnapshotLocked()
	b.enqueueLocked(pendingEvent{ev: ev, subs: subs})
	b.mu.Unlock()

	b.drain()
	return ev, nil
}

// Redo 重做最近一次被撤销的事务（作者记为 human）。
func (b *Bus) Redo() (Event, error) { return b.RedoAs(document.AuthorHuman) }

// RedoAs 重做最近一次被撤销的事务，并把它记在 author 名下。
func (b *Bus) RedoAs(author document.AnnotationAuthor) (Event, error) {
	b.mu.Lock()
	if len(b.redo) == 0 {
		b.mu.Unlock()
		return Event{}, ErrNothingToRedo
	}
	entry := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]

	current := b.doc
	b.undo = append(b.undo, historyEntry{doc: current, summary: b.summary})

	next := entry.doc.Clone()
	next.Revision = current.Revision + 1
	diff := document.Diff(current, next)
	b.doc = next
	b.summary = entry.summary
	b.history = append(b.history, next)
	b.trimLocked()

	ev := Event{
		Revision:       next.Revision,
		Author:         authorOrHuman(author),
		Summary:        withFallback("redo", entry.summary),
		ChangedNodeIDs: diff.ChangedNodeIDs(),
		Diff:           diff,
	}
	subs := b.subscriberSnapshotLocked()
	b.enqueueLocked(pendingEvent{ev: ev, subs: subs})
	b.mu.Unlock()

	b.drain()
	return ev, nil
}

// CanUndo 报告撤销栈是否非空。
func (b *Bus) CanUndo() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.undo) > 0
}

// CanRedo 报告重做栈是否非空。
func (b *Bus) CanRedo() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.redo) > 0
}

// DiffSince 返回自 sinceRev 以来的变更，供智能体高频轮询。
// 修订号越界（早于保留的最旧快照，或超前于当前修订号）时返回明确错误，
// 调用方据此回退到全量 summary/tree 读取。
func (b *Bus) DiffSince(sinceRev int64) (document.DocumentDiff, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	cur := b.doc
	if sinceRev > cur.Revision {
		return document.DocumentDiff{}, fmt.Errorf(
			"command: since revision %d is ahead of current revision %d", sinceRev, cur.Revision)
	}
	if sinceRev < b.baseRev {
		return document.DocumentDiff{}, fmt.Errorf(
			"command: since revision %d is older than the oldest retained revision %d", sinceRev, b.baseRev)
	}
	idx := sinceRev - b.baseRev
	if idx < 0 || int(idx) >= len(b.history) {
		return document.DocumentDiff{}, fmt.Errorf("command: no snapshot for revision %d", sinceRev)
	}
	return document.Diff(b.history[idx], cur), nil
}

// Subscribe 注册变更回调，返回用于退订的函数。回调在释放总线锁之后派发，
// 因此回调里可以安全地再次调用 Document()/DiffSince() 等方法。
func (b *Bus) Subscribe(fn func(Event)) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	b.mu.Lock()
	id := b.nextSub
	b.nextSub++
	b.subs[id] = fn
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, id)
			b.mu.Unlock()
		})
	}
}

func (b *Bus) subscriberSnapshotLocked() []func(Event) {
	if len(b.subs) == 0 {
		return nil
	}
	out := make([]func(Event), 0, len(b.subs))
	for _, fn := range b.subs {
		out = append(out, fn)
	}
	return out
}

// enqueueLocked 把一条事件放进派发队列（调用方已持 b.mu）。
//
// 入队发生在解锁之前，因此队列顺序与 revision 顺序一致；回调节点不参与
// b.mu，所以订阅者里再调 Document()/DiffSince() 不会自锁。
func (b *Bus) enqueueLocked(item pendingEvent) {
	b.dispatchMu.Lock()
	b.queue = append(b.queue, item)
	b.dispatchMu.Unlock()
}

// drain 把队列里的事件按入队顺序回调；若已有别的协程在派发，它会把新排
// 进来的也一并派掉，本协程直接返回即可。
func (b *Bus) drain() {
	for {
		b.dispatchMu.Lock()
		if b.dispatching || len(b.queue) == 0 {
			b.dispatchMu.Unlock()
			return
		}
		b.dispatching = true
		item := b.queue[0]
		b.queue = b.queue[1:]
		b.dispatchMu.Unlock()

		for _, fn := range item.subs {
			safely(fn, item.ev)
		}

		b.dispatchMu.Lock()
		if len(b.queue) == 0 {
			b.dispatching = false
			b.dispatchMu.Unlock()
			return
		}
		b.dispatching = false
		b.dispatchMu.Unlock()
	}
}

// safely 隔离订阅者回调：一个 GUI 回调 panic 不应牵连总线与其它订阅者。
func safely(fn func(Event), ev Event) {
	defer func() {
		// 刻意吞掉 panic：总线状态已在派发前提交完毕，回调不是事务的一部分。
		_ = recover()
	}()
	fn(ev)
}

func withFallback(prefix, summary string) string {
	if strings.TrimSpace(summary) == "" {
		return prefix + " last transaction"
	}
	return prefix + ": " + summary
}
