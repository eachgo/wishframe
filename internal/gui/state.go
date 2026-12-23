package gui

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// 交互层错误。GUI 把它们翻译成检查器里的原地提示，不弹窗、不崩溃。
var (
	// ErrNoDocument 表示当前没有可用页面。
	ErrNoDocument = errors.New("gui: no page to edit")
	// ErrNoChange 表示这次拖拽/缩放/改名没有产生实际改动，不必提交事务。
	ErrNoChange = errors.New("gui: no change to commit")
	// ErrNoSelection 表示当前没有选中的部件。
	ErrNoSelection = errors.New("gui: nothing selected")
	// ErrNoDrag 表示没有正在进行的拖拽或缩放。
	ErrNoDrag = errors.New("gui: no drag or resize in progress")
	// ErrNoPath 表示文档还没有落地路径，需要先 Save As。
	ErrNoPath = errors.New("gui: document has no file path, use Save As")
	// ErrAutoLayout 表示该部件由所在容器的 row/column/grid 排布，
	// 位置不能直接拖动（尺寸仍然可以改）。
	ErrAutoLayout = errors.New("gui: this node is placed by its container's auto layout")
	// ErrNoState 表示要激活/删除的动态状态不存在。
	ErrNoState = errors.New("gui: unknown dynamic state")
	// ErrPageRoot 表示试图拖动页面根节点：它定义页面本身，不允许整体拖走。
	ErrPageRoot = errors.New("gui: the page root cannot be dragged")
)

// 默认常量。
const (
	// DefaultGridSize 是网格吸附的步长（画布坐标）。
	DefaultGridSize = 8.0
	// SnapDistance 是吸附阈值（屏幕 DIP），会按缩放换算为画布距离。
	SnapDistance = 6.0
	// DefaultPageID / DefaultPageName / DefaultViewport 描述空白文档的初始页面。
	// 名字与视口取自 document，保证 GUI、CLI 与 wf new 造出的空白页一致。
	DefaultPageID   = "p_main"
	DefaultPageName = document.DefaultPageName
	DefaultWidth    = document.DefaultViewportW
	DefaultHeight   = document.DefaultViewportH
)

// DragMode 区分当前草稿是移动还是缩放。
type DragMode int

const (
	// DragNone 表示没有进行中的操作。
	DragNone DragMode = iota
	// DragMove 表示正在拖动移动。
	DragMove
	// DragResize 表示正在拖拽缩放手柄。
	DragResize
)

// String 返回操作名称。
func (m DragMode) String() string {
	switch m {
	case DragMove:
		return "move"
	case DragResize:
		return "resize"
	}
	return "none"
}

// DragDraft 是一次拖拽/缩放的临时草稿：过程中只更新这里的预览矩形，
// 松手时才把它作为唯一一条 OpMoveResize 事务提交给命令总线。
type DragDraft struct {
	Mode   DragMode
	NodeID string
	Handle Handle
	Orig   document.Rect // 按下瞬间节点声明的矩形（写入 AST 的基准）
	Base   document.Rect // 按下瞬间屏幕上看到的矩形（自动布局下可能不同于 Orig）
	Rect   document.Rect // 当前预览矩形（已应用吸附）
	GrabX  float64       // 按下点的画布坐标
	GrabY  float64
}

// Controller 是人类交互平面的状态机：持有命令总线、存储、当前选择、
// 拖拽草稿、吸附参考线、网格开关与视图变换。
//
// 所有文档修改都经由 apply() 提交为 command.Transaction{Author: human}，
// 绝不直接改 AST，因此人类与智能体共用同一套撤销栈与 diff。
type Controller struct {
	store storage.Store

	mu       sync.RWMutex
	bus      *command.Bus
	path     string
	dirty    bool
	pageID   string
	selected string

	drag   DragDraft
	guides []Guide

	gridEnabled bool
	// gridExtend 让网格铺满整个可见画布（含页面外的粘贴板区），默认开启。
	gridExtend bool
	// rulersOn 打开顶部/左侧标尺。
	rulersOn bool
	gridSize float64
	viewport ViewportTransform

	highlighted []string

	// 最近一次智能体活动（Bridge 或进程内外部提交事务时更新）。
	lastAgentAt      time.Time
	lastAgentSummary string

	// selfSub 是控制器对自身总线的订阅：外部（Bridge、Agent）直接向 Bus
	// 提交事务时，脏标记、选区与高亮也必须跟着走，GUI 才会实时刷新。
	selfUnsub func()

	// replaceMu 串行化 Open / Reset：换总线是多步操作（解绑旧订阅、换指针、
	// 绑定新订阅），并发互换会漏掉解绑。
	replaceMu sync.Mutex

	// pageSelection 记住每页最后一次选中的节点，切页时恢复（N-105）。
	pageSelection map[string]string

	// preview 是动态状态的"视图预览"（不写文档、不进撤销栈、不标脏，U-201）。
	preview map[string]previewState

	// agentPaused 是 Bridge 写入开关（C-204）；agentLog 是最近的智能体变更（C-207）。
	// agentMu 让"检查暂停 + 提交事务"成为一个原子动作（见 WithAgentWrite）。
	agentMu     sync.Mutex
	agentPaused bool
	agentLog    []AgentChange

	// savedAt 是最近一次成功写盘的时刻（状态栏的"已保存"指示用，C-112）。
	savedAt time.Time
	// lastBackupWarning 是上一次保存时备份降级的提示（一次即清，避免刷屏）。
	lastBackupWarning string
	// backupFallbackDir 允许测试把"备份兜底目录"指到临时目录。
	backupFallbackDir string
	// saveFailed 标记最近一次写盘失败：状态栏要显示"保存失败 · 未落盘"
	// 而不是"已保存"，关窗也要拦一下（C-202）。下一次成功写盘会清掉它。
	saveFailed bool

	busSubs  map[int]func(command.Event)
	busUnsub map[int]func()
	nextSub  int

	observers map[int]func()
	nextObs   int
}

// NewController 以给定文档创建控制器。doc 为 nil 时使用 NewDefaultDocument()，
// store 为 nil 时使用单文件 JSON 存储。
func NewController(doc *document.Document, store storage.Store) *Controller {
	if doc == nil {
		doc = NewDefaultDocument()
	}
	if store == nil {
		store = storage.NewJSONFileStore()
	}
	c := &Controller{
		store:    store,
		bus:      command.NewBus(doc),
		gridSize: DefaultGridSize,
		// 网格默认延伸到页面外：负坐标区也要有空间参照，否则拖出去的部件
		// 像是飘在虚空里。
		gridExtend:  true,
		viewport:    IdentityTransform(),
		busSubs:     make(map[int]func(command.Event)),
		busUnsub:    make(map[int]func()),
		observers:   make(map[int]func()),
		highlighted: nil,
	}
	c.pageID = firstPageID(doc)
	if page, ok := doc.FindPage(c.pageID); ok && page.Root != nil {
		c.selected = page.Root.ID
	}
	c.selfUnsub = c.bus.Subscribe(c.onBusEvent)
	return c
}

// NewDefaultController 创建一个空白 main_window 文档的控制器。
func NewDefaultController(store storage.Store) *Controller {
	return NewController(NewDefaultDocument(), store)
}

// NewDefaultDocument 返回一份可直接编辑的空白文档：一个 1280x800 的
// main_window 页面，根节点 window_root 为自由布局容器。
//
// 根节点用 free 而不是 column：线框工具的第一直觉是"拖哪放哪"，
// 自动布局必须由人类显式开启（检查器里的 layout 编辑区）。
func NewDefaultDocument() *document.Document {
	doc := document.NewDocument("Untitled Wishframe")
	doc.Pages = []document.Page{{
		ID:       DefaultPageID,
		Name:     DefaultPageName,
		Viewport: document.Viewport{W: DefaultWidth, H: DefaultHeight},
		Root: &document.Node{
			ID:   "n_0001",
			Name: "window_root",
			Kind: document.KindContainer,
			Rect: document.Rect{X: 0, Y: 0, W: DefaultWidth, H: DefaultHeight},
			Layout: &document.Layout{
				Mode: document.LayoutFree,
			},
		},
	}}
	return doc
}

func firstPageID(doc *document.Document) string {
	if doc == nil || len(doc.Pages) == 0 {
		return ""
	}
	return doc.Pages[0].ID
}

// ── 只读访问 ────────────────────────────────────────────────────────────────

// currentBus 在锁保护下读取当前命令总线。
//
// c.bus 会被 Open / Reset 换成新总线，而 Bridge 的 HTTP 协程随时可能读它，
// 因此除"已经持有 c.mu"的内部代码外，一律经这个辅助方法取总线。
func (c *Controller) currentBus() *command.Bus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.bus
}

// Bus 返回底层命令总线。
func (c *Controller) Bus() *command.Bus { return c.currentBus() }

// Store 返回创建控制器时注入的默认存储实现。
func (c *Controller) Store() storage.Store { return c.store }

// storeFor 返回某个路径应当使用的存储：`.wfp` / `.wishframe` 走 ZIP 归档，
// 其余走注入的默认实现（通常是单文件 JSON）。
//
// 因此同一个 Controller 既能打开 *.wishframe.json，也能打开 *.wfp / *.wishframe。
func (c *Controller) storeFor(path string) storage.Store {
	if storage.IsArchivePath(path) {
		return storage.NewZipStore()
	}
	if c.store != nil {
		return c.store
	}
	return storage.NewJSONFileStore()
}

// Document 返回当前文档的安全副本。
func (c *Controller) Document() *document.Document { return c.currentBus().Document() }

// Revision 返回当前修订号。
func (c *Controller) Revision() int64 { return c.currentBus().Revision() }

// Path 返回当前文件路径（未保存时为空）。
func (c *Controller) Path() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.path
}

// TakeBackupWarning 取走并清空"上次保存的备份降级提示"。
func (c *Controller) TakeBackupWarning() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.lastBackupWarning
	c.lastBackupWarning = ""
	return w
}

// SetBackupFallbackDir 覆盖备份兜底目录（测试注入；空串表示用默认）。
func (c *Controller) SetBackupFallbackDir(dir string) {
	c.mu.Lock()
	c.backupFallbackDir = dir
	c.mu.Unlock()
}

// backupFallbackDirLocked 返回兜底目录（调用方已持锁时用）。
func (c *Controller) backupFallbackDirPath() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.backupFallbackDir != "" {
		return c.backupFallbackDir
	}
	return storage.DefaultBackupDir()
}

// SaveFailed 报告最近一次写盘是否失败（C-202）。
func (c *Controller) SaveFailed() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.saveFailed
}

// SavedAt 返回最近一次成功写盘的时刻（零值表示本次会话还没保存过）。
func (c *Controller) SavedAt() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.savedAt
}

// Dirty 报告是否有未保存改动。
func (c *Controller) Dirty() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.dirty
}

// PageID 返回当前页面 ID。
func (c *Controller) PageID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.pageID
}

// SelectedNodeID 返回当前选中的部件 ID（可能为空）。
func (c *Controller) SelectedNodeID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.selected
}

// GridEnabled 报告网格吸附是否开启。
func (c *Controller) GridEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gridEnabled
}

// GridExtend 报告网格是否延伸到页面的粘贴板区域（默认开启）。
func (c *Controller) GridExtend() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gridExtend
}

// SetGridExtend 开关"网格延伸到画布外"。
func (c *Controller) SetGridExtend(on bool) {
	c.mu.Lock()
	changed := c.gridExtend != on
	c.gridExtend = on
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// ToggleGridExtend 翻转"网格延伸到画布外"，返回新状态。
func (c *Controller) ToggleGridExtend() bool {
	c.mu.Lock()
	c.gridExtend = !c.gridExtend
	on := c.gridExtend
	c.mu.Unlock()
	c.notify()
	return on
}

// RulersEnabled 报告标尺是否打开。
func (c *Controller) RulersEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.rulersOn
}

// SetRulers 开关标尺。
func (c *Controller) SetRulers(on bool) {
	c.mu.Lock()
	changed := c.rulersOn != on
	c.rulersOn = on
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// ToggleRulers 翻转标尺开关，返回新状态。
func (c *Controller) ToggleRulers() bool {
	c.mu.Lock()
	c.rulersOn = !c.rulersOn
	on := c.rulersOn
	c.mu.Unlock()
	c.notify()
	return on
}

// GridSize 返回网格步长。
func (c *Controller) GridSize() float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gridSize
}

// Viewport 返回当前视图变换。
func (c *Controller) Viewport() ViewportTransform {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.viewport
}

// Guides 返回当前吸附参考线的副本。
func (c *Controller) Guides() []Guide {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]Guide(nil), c.guides...)
}

// HighlightedNodeIDs 返回需要高亮的部件 ID（M2 智能体变更高亮预留）。
func (c *Controller) HighlightedNodeIDs() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]string(nil), c.highlighted...)
}

// LastAgentActivity 返回最近一次智能体提交事务的时间与摘要。
func (c *Controller) LastAgentActivity() (time.Time, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastAgentAt, c.lastAgentSummary
}

// Dragging 返回当前拖拽草稿，第二个返回值为 false 表示没有进行中的操作。
func (c *Controller) Dragging() (DragDraft, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.drag, c.drag.Mode != DragNone
}

// Page 返回当前页面（文档副本中的指针，只读）。
func (c *Controller) Page() (*document.Page, bool) {
	return c.Document().FindPage(c.PageID())
}

// SelectedNode 返回当前选中的部件（文档副本中的指针，只读）。
func (c *Controller) SelectedNode() (*document.Node, bool) {
	page, ok := c.Page()
	if !ok {
		return nil, false
	}
	sel := c.SelectedNodeID()
	if sel == "" {
		return nil, false
	}
	return page.FindNode(sel)
}

// AnnotationsFor 返回绑定到指定部件（nodeID 非空）或页面的批注副本。
func (c *Controller) AnnotationsFor(nodeID, pageID string) []document.Annotation {
	doc := c.Document()
	out := make([]document.Annotation, 0, len(doc.Annotations))
	for _, a := range doc.Annotations {
		switch {
		case nodeID != "" && a.Target.NodeID == nodeID:
			out = append(out, a)
		case nodeID == "" && pageID != "" && a.Target.NodeID == "" && a.Target.PageID == pageID:
			out = append(out, a)
		}
	}
	return out
}

// ── 订阅 ────────────────────────────────────────────────────────────────────

// Subscribe 订阅命令总线事件。Open 会替换底层总线，订阅会自动重新绑定，
// 因此调用方只需订阅一次。
func (c *Controller) Subscribe(fn func(command.Event)) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	c.mu.Lock()
	// 已持有写锁，直接读 c.bus（此时再调 currentBus 会自锁）。
	id := c.nextSub
	c.nextSub++
	c.busSubs[id] = fn
	c.busUnsub[id] = c.bus.Subscribe(fn)
	c.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			unsub := c.busUnsub[id]
			delete(c.busUnsub, id)
			delete(c.busSubs, id)
			c.mu.Unlock()
			if unsub != nil {
				unsub()
			}
		})
	}
}

// OnChange 注册本地状态变更回调（选中、拖拽预览、视图变换、保存状态等）。
// 总线事务同样会触发它，因此 GUI 只需关心"重绘"一件事。
func (c *Controller) OnChange(fn func()) (unsubscribe func()) {
	if fn == nil {
		return func() {}
	}
	c.mu.Lock()
	id := c.nextObs
	c.nextObs++
	c.observers[id] = fn
	c.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.observers, id)
			c.mu.Unlock()
		})
	}
}

func (c *Controller) notify() {
	c.mu.RLock()
	fns := make([]func(), 0, len(c.observers))
	for _, fn := range c.observers {
		fns = append(fns, fn)
	}
	c.mu.RUnlock()
	for _, fn := range fns {
		safely(fn)
	}
}

// safely 隔离观察者回调：GUI 里的一个 panic 不应牵连状态机。
func safely(fn func()) {
	defer func() { _ = recover() }()
	fn()
}

// ── 视图与选择 ──────────────────────────────────────────────────────────────

// Select 选中一个部件；传空字符串取消选择。未知 ID 会被忽略。
func (c *Controller) Select(nodeID string) {
	if nodeID != "" {
		page, ok := c.Page()
		if !ok {
			return
		}
		if _, ok := page.FindNode(nodeID); !ok {
			return
		}
	}
	c.mu.Lock()
	changed := c.selected != nodeID
	c.selected = nodeID
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// SetPage 切换当前页面并清空选择。
func (c *Controller) SetPage(pageID string) error {
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return fmt.Errorf("gui: unknown page %q", pageID)
	}
	c.mu.Lock()
	// 记住离开这一页时选中的是谁，切回来时恢复（N-105）。
	if c.selected != "" {
		if c.pageSelection == nil {
			c.pageSelection = make(map[string]string)
		}
		c.pageSelection[c.pageID] = c.selected
	}
	c.pageID = page.ID
	c.selected = ""
	if prev := c.pageSelection[page.ID]; prev != "" {
		if _, ok := page.FindNode(prev); ok {
			c.selected = prev
		}
	}
	if c.selected == "" && page.Root != nil {
		c.selected = page.Root.ID
	}
	c.drag = DragDraft{}
	c.guides = nil
	c.mu.Unlock()
	c.notify()
	return nil
}

// SetGridEnabled 开关网格吸附。
func (c *Controller) SetGridEnabled(on bool) {
	c.mu.Lock()
	changed := c.gridEnabled != on
	c.gridEnabled = on
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// ToggleGrid 翻转网格开关，返回新状态。
func (c *Controller) ToggleGrid() bool {
	c.mu.Lock()
	c.gridEnabled = !c.gridEnabled
	on := c.gridEnabled
	c.mu.Unlock()
	c.notify()
	return on
}

// SetGridSize 设置网格步长（非正值忽略）。
func (c *Controller) SetGridSize(size float64) {
	if size <= 0 {
		return
	}
	c.mu.Lock()
	c.gridSize = size
	c.mu.Unlock()
	c.notify()
}

// PanBy 平移视图。
func (c *Controller) PanBy(dx, dy float64) {
	c.mu.Lock()
	c.viewport.PanBy(dx, dy)
	c.mu.Unlock()
	c.notify()
}

// ZoomAt 以屏幕坐标 (x, y) 为锚点缩放。
func (c *Controller) ZoomAt(x, y, factor float64) {
	c.mu.Lock()
	c.viewport.ZoomAt(x, y, factor)
	c.mu.Unlock()
	c.notify()
}

// ResetView 复位缩放与平移。
func (c *Controller) ResetView() {
	c.mu.Lock()
	c.viewport.Reset()
	c.mu.Unlock()
	c.notify()
}

// SetViewport 直接设置视图变换（缩放会被夹紧）。
func (c *Controller) SetViewport(v ViewportTransform) {
	c.mu.Lock()
	c.viewport = v.Normalized()
	c.mu.Unlock()
	c.notify()
}

// FitResult 是"适应窗口"的结果。
type FitResult struct {
	Viewport ViewportTransform
	// Clamped 为真表示页面大到装不下，缩放已经触到 MinZoom 下限。
	Clamped bool
}

// FitToPage 把当前页整页放进 boxW×boxH 的视口并居中。
func (c *Controller) FitToPage(boxW, boxH float64) FitResult {
	page, ok := c.Page()
	if !ok {
		return FitResult{Viewport: c.Viewport()}
	}
	v := FitTransform(page, boxW, boxH, FitPadding)
	c.SetViewport(v)
	return FitResult{
		Viewport: v,
		Clamped:  RawFitZoom(page, boxW, boxH, FitPadding) < MinZoom,
	}
}

// FitPadding 是"适应窗口"时页面四周留出的边距（屏幕 DIP）。
const FitPadding = 36.0

// SetHighlighted 设置需要高亮的部件 ID（M2 智能体变更高亮），传 nil 清空。
func (c *Controller) SetHighlighted(ids []string) {
	c.mu.Lock()
	c.highlighted = append([]string(nil), ids...)
	c.mu.Unlock()
	c.notify()
}

// ClearHighlighted 清除全部变更高亮。
func (c *Controller) ClearHighlighted() { c.SetHighlighted(nil) }

// ── 事务提交 ────────────────────────────────────────────────────────────────

// apply 提交一个事务并在成功后刷新本地状态。刻意不在持锁状态下调用总线：
// 总线在释放自己的锁之后同步派发事件，订阅者会回到本控制器读状态。
func (c *Controller) apply(tx command.Transaction) (command.Event, error) {
	// 总线在返回前同步派发事件，onBusEvent 已经把脏标记、选区与高亮更新好了。
	//
	// 持 replaceMu 到提交完成：Open / Reset 换总线是多步操作（解绑、换指针、
	// 重绑），事务若在换到一半时提交到**旧**总线，调用方会拿到"成功"，而新
	// 文档里根本没有这次修改（B-02）。replaceMu 只在这一层与 replaceDocument
	// 之间竞争，onBusEvent 不碰它，因此不会自锁。
	c.replaceMu.Lock()
	defer c.replaceMu.Unlock()
	return c.currentBus().Apply(tx)
}

// onBusEvent 是控制器对自身总线的订阅。
//
// 它必须在"任何事务"上运行，而不只是 GUI 自己提交的事务：智能体通过 Bridge
// 直接向 Bus 下发 tx.apply 时，脏标记、失效选区与变更高亮都要跟着更新，
// 否则人类看到的画布会与文档脱节。
//
// 该回调可能运行在 Bridge 的 HTTP 协程上，因此这里只碰 c.mu 保护的状态；
// 通知观察者（GUI）时由 App 自己负责派发到主线程。
func (c *Controller) onBusEvent(ev command.Event) {
	doc := c.Document()

	c.mu.Lock()
	c.dirty = true
	c.drag = DragDraft{}
	c.guides = nil
	if _, ok := doc.FindPage(c.pageID); !ok {
		c.pageID = firstPageID(doc)
		c.selected = ""
	}
	if c.selected != "" {
		if page, ok := doc.FindPage(c.pageID); !ok || page.Root == nil {
			c.selected = ""
		} else if _, ok := page.FindNode(c.selected); !ok {
			c.selected = ""
		}
	}
	if ev.Author == document.AuthorAgent {
		c.lastAgentAt = time.Now()
		c.lastAgentSummary = ev.Summary
		// 智能体刚改过的部件全部高亮，人类一眼看出"哪里被改了"。
		c.highlighted = append([]string(nil), ev.ChangedNodeIDs...)
		c.recordAgentChange(ev, doc)
	}
	c.mu.Unlock()

	c.notify()
}

// Undo 撤销最近一次事务（人类与智能体的修改共用同一个撤销栈）。
func (c *Controller) Undo() (command.Event, error) {
	return c.currentBus().Undo()
}

// Redo 重做最近一次被撤销的事务。
func (c *Controller) Redo() (command.Event, error) {
	return c.currentBus().Redo()
}

// CanUndo / CanRedo 报告撤销栈与重做栈是否可用。
func (c *Controller) CanUndo() bool { return c.currentBus().CanUndo() }
func (c *Controller) CanRedo() bool { return c.currentBus().CanRedo() }

func (c *Controller) snapThreshold() float64 {
	v := c.Viewport()
	return SnapDistance / v.Zoom
}

func (c *Controller) gridStep() float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.gridEnabled {
		return 0
	}
	return c.gridSize
}

// ── 拖拽移动 ────────────────────────────────────────────────────────────────

// BeginDrag 在画布坐标 (x, y) 处开始拖动指定部件。
func (c *Controller) BeginDrag(nodeID string, x, y float64) error {
	node, page, err := c.lookupNode(nodeID)
	if err != nil {
		return err
	}
	// 页面根定义页面本身：拖它等于把整页搬走，只会让用户困惑（C-110）。
	if page.Root != nil && page.Root.ID == nodeID {
		return ErrPageRoot
	}
	// 自动布局容器决定**流式**子节点的位置：拖动它只会产生一条"被布局覆盖"
	// 的空事务，因此明确拒绝。叠层（overlay）子节点按父矩形定位，位置本来就
	// 由自己决定，可以正常拖动。
	if parent, ok := page.FindParent(nodeID); ok && document.UsesAutoLayout(parent) &&
		!node.Placement.IsOverlay() {
		return ErrAutoLayout
	}
	c.mu.Lock()
	c.selected = node.ID
	c.drag = DragDraft{
		Mode:   DragMove,
		NodeID: node.ID,
		Orig:   node.Rect,
		Base:   node.Rect,
		Rect:   node.Rect,
		GrabX:  x,
		GrabY:  y,
	}
	c.guides = nil
	c.mu.Unlock()
	c.notify()
	return nil
}

// UpdateDrag 更新拖拽预览：只改本地草稿与吸附线，不碰文档。
func (c *Controller) UpdateDrag(x, y float64) error {
	c.mu.RLock()
	d := c.drag
	c.mu.RUnlock()
	if d.Mode != DragMove {
		return ErrNoDrag
	}
	page, ok := c.Page()
	if !ok {
		return ErrNoDocument
	}

	dx, dy := x-d.GrabX, y-d.GrabY
	draft := document.Rect{X: d.Base.X + dx, Y: d.Base.Y + dy, W: d.Base.W, H: d.Base.H}
	draft, guides := ComputeSnap(d.NodeID, draft, siblingsOf(page, d.NodeID), page.Viewport, c.gridStep(), c.snapThreshold())

	d.Rect = draft
	c.mu.Lock()
	c.drag = d
	c.guides = guides
	c.mu.Unlock()
	c.notify()
	return nil
}

// CommitDrag 在松手时提交唯一一条 move 事务；没有实际位移时返回 ErrNoChange。
func (c *Controller) CommitDrag() (command.Event, error) {
	c.mu.RLock()
	d := c.drag
	pageID := c.pageID
	c.mu.RUnlock()

	if d.Mode != DragMove {
		return command.Event{}, ErrNoDrag
	}
	if rectEqual(d.Rect, d.Base) {
		c.CancelDrag()
		return command.Event{}, ErrNoChange
	}
	rect := d.Rect
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "move " + c.nodeName(d.NodeID),
		Ops: []command.Op{{
			Type:   command.OpMoveResize,
			PageID: pageID,
			NodeID: d.NodeID,
			Rect:   &rect,
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	return ev, nil
}

// ── 拖拽缩放 ────────────────────────────────────────────────────────────────

// BeginResize 开始用指定手柄缩放部件（以节点声明的 Rect 为基准）。
func (c *Controller) BeginResize(nodeID string, h Handle, x, y float64) error {
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return err
	}
	return c.BeginResizeAt(nodeID, h, x, y, node.Rect)
}

// BeginResizeAt 与 BeginResize 相同，但以 base 作为"屏幕上看到的矩形"为基准。
//
// 自动布局容器的子节点声明位置与最终落点可能不同，缩放必须从落点算起，
// 否则松手前会出现一次视觉跳变。
func (c *Controller) BeginResizeAt(nodeID string, h Handle, x, y float64, base document.Rect) error {
	if h == HandleNone {
		return ErrNoDrag
	}
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return err
	}
	if base.W <= 0 || base.H <= 0 {
		base = node.Rect
	}
	c.mu.Lock()
	c.selected = node.ID
	c.drag = DragDraft{
		Mode:   DragResize,
		NodeID: node.ID,
		Handle: h,
		Orig:   node.Rect,
		Base:   base,
		Rect:   base,
		GrabX:  x,
		GrabY:  y,
	}
	c.guides = nil
	c.mu.Unlock()
	c.notify()
	return nil
}

// UpdateResize 更新缩放预览：只吸附被拖拽的那条边。
func (c *Controller) UpdateResize(x, y float64) error {
	c.mu.RLock()
	d := c.drag
	c.mu.RUnlock()
	if d.Mode != DragResize {
		return ErrNoDrag
	}
	page, ok := c.Page()
	if !ok {
		return ErrNoDocument
	}

	draft := ApplyResize(d.Base, d.Handle, x-d.GrabX, y-d.GrabY)
	draft, guides := ComputeResizeSnap(d.NodeID, draft, d.Handle, siblingsOf(page, d.NodeID), page.Viewport, c.gridStep(), c.snapThreshold())

	d.Rect = draft
	c.mu.Lock()
	c.drag = d
	c.guides = guides
	c.mu.Unlock()
	c.notify()
	return nil
}

// CommitResize 在松手时提交唯一一条 move_resize 事务。
func (c *Controller) CommitResize() (command.Event, error) {
	c.mu.RLock()
	d := c.drag
	pageID := c.pageID
	c.mu.RUnlock()

	if d.Mode != DragResize {
		return command.Event{}, ErrNoDrag
	}
	if rectEqual(d.Rect, d.Base) {
		c.CancelDrag()
		return command.Event{}, ErrNoChange
	}
	rect := d.Rect
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "resize " + c.nodeName(d.NodeID),
		Ops: []command.Op{{
			Type:   command.OpMoveResize,
			PageID: pageID,
			NodeID: d.NodeID,
			Rect:   &rect,
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	return ev, nil
}

// CancelDrag 放弃当前预览，文档保持不变。
func (c *Controller) CancelDrag() {
	c.mu.Lock()
	c.drag = DragDraft{}
	c.guides = nil
	c.mu.Unlock()
	c.notify()
}

// ── 编辑操作 ────────────────────────────────────────────────────────────────

// AddWidget 在当前选中的容器（或页面根）里插入一个新部件，并选中它。
func (c *Controller) AddWidget(kind document.NodeKind) (command.Event, error) {
	if !kind.Valid() {
		return command.Event{}, fmt.Errorf("gui: invalid kind %q", kind)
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
		if node, ok := page.FindNode(selID); ok && KindHostsChildren(node.Kind) {
			parent = node
		}
	}

	w, h := defaultSize(kind)
	rect := placeInParent(parent, w, h)

	node := &document.Node{
		ID:    doc.NextNodeID(),
		Name:  doc.NextUniqueName(page, kind.String()),
		Kind:  kind,
		Rect:  rect,
		Props: defaultProps(kind),
	}
	if KindHostsChildren(kind) {
		node.Layout = &document.Layout{Mode: document.LayoutFree}
	}

	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "add " + kind.String(),
		Ops: []command.Op{{
			Type:     command.OpAddNode,
			PageID:   page.ID,
			ParentID: parent.ID,
			Node:     node,
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	c.Select(node.ID)
	return ev, nil
}

// RenameSelected 修改选中部件的语义名。重名会返回总线给出的明确错误，
// 检查器据此原地提示，文档保持不变。
func (c *Controller) RenameSelected(name string) (command.Event, error) {
	c.mu.RLock()
	sel := c.selected
	c.mu.RUnlock()
	if sel == "" {
		return command.Event{}, ErrNoSelection
	}
	return c.RenameNode(sel, name)
}

// RenameNode 按 ID 改名，供大纲树的内联改名使用（不必先选中）。
func (c *Controller) RenameNode(nodeID, name string) (command.Event, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return command.Event{}, errors.New("gui: name cannot be empty")
	}
	c.mu.RLock()
	pageID := c.pageID
	c.mu.RUnlock()
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return command.Event{}, err
	}
	if node.Name == name {
		return command.Event{}, ErrNoChange
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "rename " + node.Name + " to " + name,
		Ops: []command.Op{{
			Type:   command.OpRename,
			PageID: pageID,
			NodeID: nodeID,
			Name:   name,
		}},
	})
}

// DeleteSelected 删除选中部件及其子树，并一并清理指向它们的批注。
func (c *Controller) DeleteSelected() (command.Event, error) {
	c.mu.RLock()
	sel, pageID := c.selected, c.pageID
	c.mu.RUnlock()
	if sel == "" {
		return command.Event{}, ErrNoSelection
	}
	node, _, err := c.lookupNode(sel)
	if err != nil {
		return command.Event{}, err
	}
	name := node.Name
	ev, err := c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "delete " + name,
		Ops: []command.Op{{
			Type:   command.OpDeleteNode,
			PageID: pageID,
			NodeID: sel,
		}},
	})
	if err != nil {
		return command.Event{}, err
	}
	return ev, nil
}

// AddAnnotation 新增一条人类批注。target 必须指向部件或页面坐标。
func (c *Controller) AddAnnotation(target document.AnnotationTarget, kind document.AnnotationKind, body string) (command.Event, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return command.Event{}, errors.New("gui: annotation body is required")
	}
	if !kind.Valid() {
		kind = document.AnnotationIntent
	}
	if target.NodeID == "" && target.PageID == "" {
		return command.Event{}, errors.New("gui: annotation needs a node or page target")
	}
	if target.NodeID != "" {
		if page, ok := c.Page(); !ok || page.Root == nil {
			return command.Event{}, ErrNoDocument
		} else if _, ok := page.FindNode(target.NodeID); !ok {
			return command.Event{}, fmt.Errorf("gui: unknown node %q", target.NodeID)
		}
	}
	doc := c.Document()
	ann := &document.Annotation{
		ID:     doc.NextAnnotationID(),
		Target: target,
		Author: document.AuthorHuman,
		Kind:   kind,
		Body:   body,
		Status: document.StatusOpen,
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "add annotation",
		Ops: []command.Op{{
			Type:       command.OpAddAnnotation,
			PageID:     target.PageID,
			Annotation: ann,
		}},
	})
}

// AddNodeAnnotation 是在选中部件上钉批注的便捷入口。
func (c *Controller) AddNodeAnnotation(nodeID string, kind document.AnnotationKind, body string) (command.Event, error) {
	c.mu.RLock()
	pageID := c.pageID
	c.mu.RUnlock()
	return c.AddAnnotation(document.AnnotationTarget{NodeID: nodeID, PageID: pageID}, kind, body)
}

// ToggleAnnotationStatus 在 open / resolved 之间切换批注状态。
func (c *Controller) ToggleAnnotationStatus(annotationID string) (command.Event, error) {
	doc := c.Document()
	ann, ok := doc.FindAnnotation(annotationID)
	if !ok {
		return command.Event{}, fmt.Errorf("gui: unknown annotation %q", annotationID)
	}
	next := document.StatusResolved
	if ann.Status == document.StatusResolved {
		next = document.StatusOpen
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: string(next) + " annotation",
		Ops: []command.Op{{
			Type:         command.OpResolveAnnotation,
			AnnotationID: annotationID,
			Status:       next,
		}},
	})
}

// ── 自动布局与动态状态 ──────────────────────────────────────────────────────

// SetNodeLayout 设置部件的排布参数（free / row / column / grid 与 gap/padding/align）。
// 走 OpUpdateProps，因此与其它编辑共用同一条撤销栈。
func (c *Controller) SetNodeLayout(nodeID string, layout *document.Layout) (command.Event, error) {
	if layout == nil {
		return command.Event{}, errors.New("gui: layout is required")
	}
	if !layout.Mode.Valid() {
		return command.Event{}, fmt.Errorf("gui: invalid layout mode %q", layout.Mode)
	}
	if layout.Gap < 0 || layout.Padding < 0 {
		return command.Event{}, errors.New("gui: gap and padding must not be negative")
	}
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return command.Event{}, err
	}
	if sameLayout(node.Layout, layout) {
		return command.Event{}, ErrNoChange
	}
	clone := layout.Clone()
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "set layout of " + node.Name,
		Ops: []command.Op{{
			Type:   command.OpUpdateProps,
			PageID: c.PageID(),
			NodeID: nodeID,
			Layout: clone,
		}},
	})
}

// SetPlacement 设置部件的定位参数（百分比/锚点/fill 权重）。
//
// 与其它编辑一样走 OpUpdateProps，因此和改名、布局共享同一条撤销栈。
func (c *Controller) SetPlacement(nodeID string, placement *document.PlacementSpec) (command.Event, error) {
	if placement == nil {
		return c.ClearPlacement(nodeID)
	}
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return command.Event{}, err
	}
	if samePlacement(node.Placement, placement) {
		return command.Event{}, ErrNoChange
	}
	clone := placement.Clone()
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "set placement of " + node.Name,
		Ops: []command.Op{{
			Type:      command.OpUpdateProps,
			PageID:    c.PageID(),
			NodeID:    nodeID,
			Placement: clone,
		}},
	})
}

// ClearPlacement 移除部件的定位参数（回到自由坐标/流式排布）。
func (c *Controller) ClearPlacement(nodeID string) (command.Event, error) {
	node, _, err := c.lookupNode(nodeID)
	if err != nil {
		return command.Event{}, err
	}
	if node.Placement == nil {
		return command.Event{}, ErrNoChange
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "clear placement of " + node.Name,
		Ops: []command.Op{{
			Type:           command.OpUpdateProps,
			PageID:         c.PageID(),
			NodeID:         nodeID,
			ClearPlacement: true,
		}},
	})
}

// samePlacement 比较两套定位参数是否等价（nil 视为全空）。
func samePlacement(a, b *document.PlacementSpec) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	// 逐字段比较：PlacementSpec 里的百分比是指针，直接比较结构体只会比指针地址。
	return a.Position == b.Position && a.WMode == b.WMode && a.HMode == b.HMode &&
		samePtr(a.WPct, b.WPct) && samePtr(a.HPct, b.HPct) && a.Weight == b.Weight &&
		a.MinW == b.MinW && a.MinH == b.MinH && a.MaxW == b.MaxW && a.MaxH == b.MaxH &&
		a.Anchor == b.Anchor && samePtr(a.XPct, b.XPct) && samePtr(a.YPct, b.YPct) &&
		a.OffsetX == b.OffsetX && a.OffsetY == b.OffsetY
}

func samePtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// SetActiveState 切换激活的动态状态。nodeID 为空时切换页面级状态。
//
// 只是"激活"，不会改写状态定义本身（会原样带回去，避免丢 Visible / Text）。
func (c *Controller) SetActiveState(pageID, nodeID, stateName string) (command.Event, error) {
	stateName = strings.TrimSpace(stateName)
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return command.Event{}, ErrNoDocument
	}
	if stateName == "" {
		// 切回"默认（无状态）"。
		summary := "clear active state"
		if nodeID != "" {
			summary = "clear active state of " + nodeID
		}
		return c.apply(command.Transaction{
			Author:  document.AuthorHuman,
			Summary: summary,
			Ops: []command.Op{{
				Type:     command.OpSetState,
				PageID:   pageID,
				NodeID:   nodeID,
				State:    &document.NodeState{},
				Activate: true,
			}},
		})
	}
	var states []document.NodeState
	summary := "activate state " + stateName
	if nodeID != "" {
		node, ok := page.FindNode(nodeID)
		if !ok {
			return command.Event{}, fmt.Errorf("gui: unknown node %q", nodeID)
		}
		states = node.States
		summary = "activate state " + stateName + " of " + node.Name
	} else {
		states = page.States
	}
	def, ok := stateIn(states, stateName)
	if !ok {
		return command.Event{}, fmt.Errorf("%w: %q", ErrNoState, stateName)
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: summary,
		Ops: []command.Op{{
			Type:     command.OpSetState,
			PageID:   page.ID,
			NodeID:   nodeID,
			State:    &def,
			Activate: true,
		}},
	})
}

// UpsertState 新建或替换一个动态状态定义。activate 为真时同时激活它。
func (c *Controller) UpsertState(pageID, nodeID string, state document.NodeState, activate bool) (command.Event, error) {
	state.Name = strings.TrimSpace(state.Name)
	if state.Name == "" {
		return command.Event{}, errors.New("gui: state name is required")
	}
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return command.Event{}, ErrNoDocument
	}
	summary := "save state " + state.Name
	if nodeID != "" {
		node, ok := page.FindNode(nodeID)
		if !ok {
			return command.Event{}, fmt.Errorf("gui: unknown node %q", nodeID)
		}
		if err := validateVisible(node, state); err != nil {
			return command.Event{}, err
		}
		summary = "save state " + state.Name + " of " + node.Name
	}
	clone := state.Clone()
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: summary,
		Ops: []command.Op{{
			Type:     command.OpSetState,
			PageID:   page.ID,
			NodeID:   nodeID,
			State:    &clone,
			Activate: activate,
		}},
	})
}

// DeleteState 删除一个动态状态定义；激活中的状态被删掉时激活值一并清空。
func (c *Controller) DeleteState(pageID, nodeID, stateName string) (command.Event, error) {
	stateName = strings.TrimSpace(stateName)
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return command.Event{}, ErrNoDocument
	}
	summary := "delete state " + stateName
	if nodeID != "" {
		node, ok := page.FindNode(nodeID)
		if !ok {
			return command.Event{}, fmt.Errorf("gui: unknown node %q", nodeID)
		}
		summary = "delete state " + stateName + " of " + node.Name
	}
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: summary,
		Ops: []command.Op{{
			Type:   command.OpSetState,
			PageID: page.ID,
			NodeID: nodeID,
			State:  &document.NodeState{Name: stateName},
			Remove: true,
		}},
	})
}

// NodeStates 返回部件（nodeID 非空）或页面当前定义的状态与激活值。
func (c *Controller) NodeStates(pageID, nodeID string) ([]document.NodeState, string) {
	doc := c.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return nil, ""
	}
	if nodeID == "" {
		return append([]document.NodeState(nil), page.States...), page.ActiveState
	}
	if node, ok := page.FindNode(nodeID); ok {
		return append([]document.NodeState(nil), node.States...), node.ActiveState
	}
	return nil, ""
}

func stateIn(states []document.NodeState, name string) (document.NodeState, bool) {
	for _, s := range states {
		if s.Name == name {
			return s.Clone(), true
		}
	}
	return document.NodeState{}, false
}

// validateVisible 确认状态引用的可见子节点确实存在。
func validateVisible(n *document.Node, state document.NodeState) error {
	if len(state.Visible) == 0 {
		return nil
	}
	known := make(map[string]struct{}, len(n.Children))
	for _, c := range n.Children {
		known[c.ID] = struct{}{}
	}
	for _, id := range state.Visible {
		if _, ok := known[id]; !ok {
			return fmt.Errorf("gui: state %q lists unknown child %q", state.Name, id)
		}
	}
	return nil
}

// sameLayout 比较两套排布参数是否等价（nil 与空 mode 都视为 free）。
func sameLayout(a, b *document.Layout) bool {
	na, nb := normalizeLayout(a), normalizeLayout(b)
	// 空串与显式的 start 是同一个意思：界面上的下拉永远给出 "start"，
	// 不能因此把"没改过"的布局判成改动。
	return na.Mode == nb.Mode && na.Gap == nb.Gap && na.Padding == nb.Padding &&
		na.Columns == nb.Columns && // 只改列数也算变更
		alignOrStart(na.Align) == alignOrStart(nb.Align) &&
		justifyOrStart(na.Justify) == justifyOrStart(nb.Justify) && na.Clip == nb.Clip
}

func alignOrStart(v string) string {
	if v == "" {
		return document.AlignStart
	}
	return v
}

func justifyOrStart(v string) string {
	if v == "" {
		return document.JustifyStart
	}
	return v
}

// normalizeLayout 把 nil / 空 mode 归一到 free，便于比较。
func normalizeLayout(l *document.Layout) document.Layout {
	if l == nil {
		return document.Layout{Mode: document.LayoutFree}
	}
	out := *l
	if out.Mode == "" {
		out.Mode = document.LayoutFree
	}
	return out
}

// ── 文件 ────────────────────────────────────────────────────────────────────

// Open 从磁盘加载文档，替换当前文档并清空选择与撤销栈。
func (c *Controller) Open(path string) error {
	doc, err := c.storeFor(path).Load(path)
	if err != nil {
		return err
	}
	c.replaceDocument(command.NewBus(doc), path)
	return nil
}

// Reset 用一份新文档替换当前文档（新建），路径与脏标记一并清空。
func (c *Controller) Reset(doc *document.Document) {
	if doc == nil {
		doc = NewDefaultDocument()
	}
	c.replaceDocument(command.NewBus(doc), "")
}

// replaceDocument 换掉底层总线并保持事件订阅不断：Open 与 Reset 共用。
func (c *Controller) replaceDocument(bus *command.Bus, path string) {
	c.replaceMu.Lock()
	defer c.replaceMu.Unlock()

	doc := bus.Document()

	c.mu.Lock()
	oldUnsubs := make([]func(), 0, len(c.busUnsub)+1)
	if c.selfUnsub != nil {
		oldUnsubs = append(oldUnsubs, c.selfUnsub)
		c.selfUnsub = nil
	}
	for id, unsub := range c.busUnsub {
		if unsub != nil {
			oldUnsubs = append(oldUnsubs, unsub)
		}
		delete(c.busUnsub, id)
	}
	c.bus = bus
	c.path = path
	c.dirty = false
	c.pageID = firstPageID(doc)
	c.selected = ""
	if page, ok := doc.FindPage(c.pageID); ok && page.Root != nil {
		c.selected = page.Root.ID
	}
	c.drag = DragDraft{}
	c.guides = nil
	c.highlighted = nil
	c.pageSelection = nil
	c.preview = nil
	// 换文档就是换会话：上一次文档的智能体变更记录不再属于这里（C-204），
	// 写盘失败的状态也一并归零。
	c.agentLog = nil
	c.lastAgentAt = time.Time{}
	c.lastAgentSummary = ""
	c.saveFailed = false
	subs := make(map[int]func(command.Event), len(c.busSubs))
	for id, fn := range c.busSubs {
		subs[id] = fn
	}
	c.mu.Unlock()

	for _, unsub := range oldUnsubs {
		unsub()
	}

	c.mu.Lock()
	c.selfUnsub = bus.Subscribe(c.onBusEvent)
	for id, fn := range subs {
		c.busUnsub[id] = bus.Subscribe(fn)
	}
	c.mu.Unlock()

	c.notify()
}

// Save 把当前文档写回已知路径。
func (c *Controller) Save() error {
	path := c.Path()
	if path == "" {
		return ErrNoPath
	}
	return c.writeTo(path)
}

// SaveAs 把当前文档写到新路径，并把它设为当前文件。
func (c *Controller) SaveAs(path string) error {
	if strings.TrimSpace(path) == "" {
		return ErrNoPath
	}
	return c.writeTo(path)
}

func (c *Controller) writeTo(path string) error {
	// 写盘前先取修订号：Revision 内部取读锁，必须在拿写锁之前调用（否则自锁）。
	revBefore := c.Revision()
	// 先滚动 3 代 .bak 再写主文件（M6.1）：备份失败绝不阻断保存，
	// 但要把它作为提示交回给界面。
	backups, err := storage.SaveWithBackup(c.storeFor(path), path, c.Document(), c.backupFallbackDirPath())
	if err != nil {
		// 写失败要留痕：状态栏据此显示"保存失败 · 未落盘"，关窗也要拦一下
		// （C-202）。成功的写盘会把它清掉。
		c.mu.Lock()
		c.saveFailed = true
		c.mu.Unlock()
		c.notify()
		return err
	}
	revAfter := c.Revision()

	c.mu.Lock()
	c.saveFailed = false
	c.lastBackupWarning = backups.Warning
	c.path = path
	// 写盘期间若又落了一条事务，盘上的已经不是当前文档，dirty 必须保留，否则
	// 用户会以为改动已经保存（P-304）。
	if revAfter == revBefore {
		c.dirty = false
	}
	c.savedAt = time.Now()
	c.mu.Unlock()

	c.notify()
	return nil
}

// ── 内部工具 ────────────────────────────────────────────────────────────────

// lookupNode 在当前页面里定位部件，同时返回文档副本中的页面指针。
func (c *Controller) lookupNode(nodeID string) (*document.Node, *document.Page, error) {
	if nodeID == "" {
		return nil, nil, ErrNoSelection
	}
	page, ok := c.Page()
	if !ok {
		return nil, nil, ErrNoDocument
	}
	node, ok := page.FindNode(nodeID)
	if !ok {
		return nil, nil, fmt.Errorf("gui: unknown node %q", nodeID)
	}
	return node, page, nil
}

func (c *Controller) nodeName(nodeID string) string {
	if node, _, err := c.lookupNode(nodeID); err == nil {
		return node.Name
	}
	return nodeID
}

// placeInParent 在父容器里挑一个尽量不与已有兄弟重叠的位置：
// 先叠放到最下方兄弟之下，再试最右侧兄弟之右，都放不下才回到左上角
// 并按 18px 级联错开——保证新插入的部件永远看得见、抓得住。
func placeInParent(parent *document.Node, w, h float64) document.Rect {
	const pad, gap, cascade = 12.0, 8.0, 18.0
	if parent == nil {
		return document.Rect{X: pad, Y: pad, W: w, H: h}
	}
	left := parent.Rect.X + pad
	top := parent.Rect.Y + pad
	right := left
	bottom := top
	for _, c := range parent.Children {
		if r := c.Rect.X + c.Rect.W; r > right {
			right = r
		}
		if b := c.Rect.Y + c.Rect.H; b > bottom {
			bottom = b
		}
	}
	limitX := parent.Rect.X + parent.Rect.W
	limitY := parent.Rect.Y + parent.Rect.H

	// 1) 叠在已有内容下方。
	if y := bottom + gap; y+h <= limitY {
		return document.Rect{X: left, Y: y, W: w, H: h}
	}
	// 2) 摆在已有内容右侧。
	if x := right + gap; x+w <= limitX {
		return document.Rect{X: x, Y: top, W: w, H: h}
	}
	// 3) 回到左上角级联错开，并夹紧在父容器内。
	x := left + float64(len(parent.Children)%6)*cascade
	y := top + float64(len(parent.Children)%3)*cascade
	if x+w > limitX {
		x = maxFloat(limitX-w, parent.Rect.X)
	}
	if y+h > limitY {
		y = maxFloat(limitY-h, parent.Rect.Y)
	}
	return document.Rect{X: x, Y: y, W: w, H: h}
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// siblingsOf 返回与 nodeID 同级的节点（不含自身），供吸附使用。
// 页面根没有兄弟，返回 nil，此时只吸附视口与网格。
func siblingsOf(page *document.Page, nodeID string) []*document.Node {
	if page == nil || page.Root == nil {
		return nil
	}
	if parent, ok := page.FindParent(nodeID); ok && parent != nil {
		return parent.Children
	}
	return nil
}
