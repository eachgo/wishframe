package gui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
	"github.com/eachgo/wishframe/internal/storage"
)

// 窗口与三栏尺寸。
const (
	AppWindowWidth  = 1440
	AppWindowHeight = 900
	AppWindowMinW   = 1080
	AppWindowMinH   = 680

	paneLeftWidth  = 268.0
	paneRightWidth = 320.0
)

// 面板与控件样式。线框工具自己也要保持克制：只用主题的层级与边框，
// 让注意力留在画布上。
var (
	rootStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(s.Palette.Background))
	// 工具栏：底部 1px 边框把"工具栏"与下方三栏分开（明暗主题都有清晰层级）。
	toolbarSty = s.Of(s.Width(s.Fill), s.Padding(gapTight, gapField), s.Gap(gapTight),
		s.Align(s.Center), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	bodySty = s.Of(s.Grow(1), s.Width(s.Fill), s.Direction(s.Horizontal), s.MinHeight(0))

	paneSty      = s.Of(s.Height(s.Fill), s.Direction(s.Vertical), s.Padding(gapSection), s.Gap(gapField), s.Background(s.Palette.Surface))
	paneMutedSty = s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted))
	sectionSty   = s.Of(s.Direction(s.Vertical), s.Gap(gapField))
	fieldSty     = s.Of(s.Direction(s.Vertical), s.Gap(gapTight))
	rowSty       = s.Of(s.Direction(s.Horizontal), s.Gap(gapField), s.Align(s.Center))
	scrollSty    = s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	outlineRowOK = s.Of(s.Padding(gapTight, gapTight), s.Radius(4), s.Cursor(s.CursorPointer))
)

// WorkspaceSnapshot 是三栏工作区一次重绘所需的全部状态的不可变快照。
// 所有面板都只读它，绝不直接读状态机，从而保证同一帧内各栏看到的是同一份数据。
type WorkspaceSnapshot struct {
	Doc      *document.Document
	Revision int64
	PageID   string
	PageName string
	Page     *document.Page

	Names []string

	Selected     string
	SelectedNode *document.Node

	Draft    *DragDraft
	Guides   []Guide
	GridOn   bool
	GridSize float64
	// GridExtend 为真时网格延伸到页面外的粘贴板区（默认）。
	GridExtend bool
	// RulersOn 打开标尺；指针位置用于标尺上的位置指示线。
	RulersOn        bool
	PointerCanvasX  float64
	PointerCanvasY  float64
	PointerInCanvas bool
	VP              ViewportTransform
	Highlighted     []string

	OpenCounts          map[string]int
	PageAnnotationCount int

	// ComputedRects 是自动布局算出的实际矩形（缺失即自由布局，用声明 Rect）。
	// 画布绘制、命中检测与选中框都读它，三者因此永远一致。
	ComputedRects map[string]document.Rect
	// PageState 是页面当前激活的动态状态定义（可能为空）。
	PageState document.NodeState

	Dirty bool
	Path  string
	// SaveFailed 标记最近一次写盘失败（C-202）：状态栏显示"保存失败 · 未落盘"。
	SaveFailed bool

	// CanUndo / CanRedo 让工具栏的按钮能跟着撤销栈响应式变化
	// （直接调 Controller.CanUndo 的话，绑定无法被刷新）。
	CanUndo bool
	CanRedo bool
}

// RectOf 返回部件在画布上的实际矩形（自动布局结果优先）。
func (w *WorkspaceSnapshot) RectOf(n *document.Node) document.Rect {
	if n == nil {
		return document.Rect{}
	}
	if r, ok := w.ComputedRects[n.ID]; ok {
		return r
	}
	return n.Rect
}

// RenderState 把快照转换成画布绘制输入。
func (w *WorkspaceSnapshot) RenderState() RenderState {
	if w == nil {
		return RenderState{}
	}
	rs := RenderState{
		Page:            w.Page,
		Viewport:        w.VP,
		SelectedID:      w.Selected,
		Guides:          w.Guides,
		GridOn:          w.GridOn,
		GridSize:        w.GridSize,
		GridExtend:      w.GridExtend,
		RulersOn:        w.RulersOn,
		PointerCanvasX:  w.PointerCanvasX,
		PointerCanvasY:  w.PointerCanvasY,
		PointerInCanvas: w.PointerInCanvas,
		Highlighted:     w.Highlighted,
		OpenAnnotations: w.OpenCounts,
		PageAnnotations: w.PageAnnotationCount,
		ComputedRects:   w.ComputedRects,
	}
	if w.Draft != nil {
		draft := *w.Draft
		rs.Draft = &draft
	}
	return rs
}

// buildSnapshot 从控制器取出一次性快照。
func buildSnapshot(c *Controller) *WorkspaceSnapshot {
	doc := c.Document()
	snap := &WorkspaceSnapshot{
		Doc:         doc,
		Revision:    c.Revision(),
		PageID:      c.PageID(),
		Selected:    c.SelectedNodeID(),
		Guides:      c.Guides(),
		GridOn:      c.GridEnabled(),
		GridSize:    c.GridSize(),
		GridExtend:  c.GridExtend(),
		RulersOn:    c.RulersEnabled(),
		VP:          c.Viewport(),
		Highlighted: c.HighlightedNodeIDs(),
		OpenCounts:  make(map[string]int),
		Dirty:       c.Dirty(),
		Path:        c.Path(),
		SaveFailed:  c.SaveFailed(),
		CanUndo:     c.CanUndo(),
		CanRedo:     c.CanRedo(),
	}
	if real, ok := doc.FindPage(snap.PageID); ok {
		// 预览状态（U-201）叠在一份克隆页面上：画布、大纲、命中检测与布局
		// 读到的都是"正在看的那个分支"，而文档本身没被改动。
		//
		// 没有预览时，文档自己的 Page.ActiveState 同样要生效（U-201）：智能体
		// 经 CLI/MCP 写进去的 active_state 是文档状态，画布必须照着它求值，
		// 否则"智能体切了状态、人却看不出变化"。
		pv := c.previewOf(snap.PageID)
		if pv.Page == "" && len(pv.Nodes) == 0 && real.ActiveState != "" {
			pv.Page = real.ActiveState
		}
		page := previewPage(real, pv)
		snap.Page = page
		snap.PageName = page.Name
		snap.ComputedRects = document.ComputePageLayout(page)
		if state, ok := document.ActivePageState(real); ok {
			snap.PageState = state
		}
		if name := c.PreviewPageState(snap.PageID); name != "" {
			if state, ok := stateIn(page.States, name); ok {
				snap.PageState = state
			}
		}
		if snap.Selected != "" {
			snap.SelectedNode, _ = page.FindNode(snap.Selected)
		}
	}
	for i := range doc.Pages {
		snap.Names = append(snap.Names, doc.Pages[i].Name)
	}
	for _, a := range doc.Annotations {
		if a.Status != document.StatusOpen {
			continue
		}
		if a.Target.NodeID != "" {
			snap.OpenCounts[a.Target.NodeID]++
			continue
		}
		if snap.Page != nil && a.Target.PageID == snap.Page.ID {
			snap.PageAnnotationCount++
		}
	}
	if draft, ok := c.Dragging(); ok {
		snap.Draft = &draft
	}
	return snap
}

// App 是 mygo 窗口的三栏工作区：左侧大纲与控件托盘，中央画布，
// 右侧检查器与批注。所有文档修改都转发给 Controller，再由命令总线提交。
type App struct {
	ctl *Controller

	snap *ui.Signal[*WorkspaceSnapshot]

	// 大纲内联改名
	renaming    *ui.Signal[string]
	renameDraft *ui.Signal[string]

	// 页面列表与页面级操作（N-102 / P-106）
	pageRenaming *ui.Signal[string] // 正在改名的页面 ID
	pageDraft    *ui.Signal[string]
	// 页面状态创建入口（C-301：没有状态时给出可操作的按钮，而不是禁用下拉）
	pageStateOpen *ui.Signal[bool]
	pageStateName *ui.Signal[string]
	pageStateText *ui.Signal[string]
	pageStateVis  *ui.Signal[string]

	// 恢复计数（工具栏角标，C-205）与恢复专属确认（U-201）。
	recoveryCount          *ui.Signal[int]
	recoveryConfirmOpen    *ui.Signal[bool]
	pendingRestoreDoc      *document.Document
	pendingRestoreMsg      string
	pendingRestoreKeepPath string
	pendingRestoreCommit   func()

	// refreshCalls 记录完整 refresh() 的次数（V-305 的性能护栏用它断言
	// "鼠标悬停不得触发整树刷新"）。只在主线程读写。
	refreshCalls int
	// pageScrollY 是页面列表的滚动偏移（N-101），供测试与调试查看。
	pageScrollY float64
	// lastScrolledPage 记住"上次为哪一页调整过滚动"，避免每次 refresh 都把
	// 用户手动滚动的位置拽回去。
	lastScrolledPage string

	// saveError 保存最近一次保存失败的具体原因（C-202）：普通 notify 会被
	// 下一次操作冲掉，这个留到下次保存成功/换文档为止，供状态栏悬浮查看。
	saveError *ui.Signal[string]
	// pinErr / pageStateErr 是模态弹窗里的就地错误（P-100 / P-101 / P-200）。
	pinErr       *ui.Signal[string]
	pageStateErr *ui.Signal[string]

	// 更多操作弹窗（Wave 3：低频动作收进「更多」，给 1080px 工具栏留余量）。
	moreOpen *ui.Signal[bool]

	// 离线 HTML 导出弹窗（M6.2，回退路径）。
	htmlExportOpen    *ui.Signal[bool]
	htmlExportDraft   *ui.Signal[string]
	htmlExportErr     *ui.Signal[string]
	htmlExportConfirm *ui.Signal[string]

	// 自动草稿与恢复（M6.1）。
	draft           draftState
	recoveryDir     string
	recoveryHinted  bool
	recoveryOpen    *ui.Signal[bool]
	recoveryVersion *ui.Signal[int]
	recoveryErr     *ui.Signal[string]
	recoveryBackups []storage.BackupEntry
	recoveryDrafts  []storage.RecoveryEntry

	// 页面流视图与返回栈（M5.5 Wave 2）。
	flowMode *ui.Signal[bool]
	// navBack 是预览跳转的返回栈（Ctrl/⌘+点击走过页时压入）。
	navBack []string
	// navDepth 让「← 返回」按钮跟着栈深响应式变亮/变灰：按钮的 Disabled
	// 必须读信号，直接读切片字段只会在构建那一帧求值一次。
	navDepth *ui.Signal[int]
	// clipboard 由入口注入（复制 Mermaid 用）；为 nil 时退化为提示。
	clipboard func(string) error

	// 自定义控件集（M5.5）：面板形态、筛选、搜索、列表与就地错误。
	kitTab    *ui.Signal[string]
	kitFilter *ui.Signal[string]
	kitQuery  *ui.Signal[string]
	// kitKitsCache / kitItemsCache 是普通字段：Signal 要求可比较类型，而切片
	// 不可比较。列表变动用 kitVersion 计数器驱动界面重建（与"最近打开"同一招）。
	kitKitsCache  []kit.KitSummary
	kitItemsCache []kit.StencilSummary
	kitVersion    *ui.Signal[int]
	kitErr        *ui.Signal[string]
	kitConfirm    *ui.Signal[string]
	kitSaveOpen   *ui.Signal[bool]
	kitSaveName   *ui.Signal[string]
	kitSaveKit    *ui.Signal[string]
	// kitSaveKitName 是"新建控件集"的名称输入。
	kitSaveKitName *ui.Signal[string]
	kitSaveDesc    *ui.Signal[string]
	kitSaveTags    *ui.Signal[string]
	kitSaveErr     *ui.Signal[string]
	// kitPathOpen / kitPathDraft / kitPathErr 是没有原生对话框时的路径输入。
	kitPathOpen  *ui.Signal[bool]
	kitPathMode  *ui.Signal[string]
	kitPathDraft *ui.Signal[string]
	kitPathErr   *ui.Signal[string]

	// 体检面板（P-106）
	checkOpen *ui.Signal[bool]
	checkSet  *ui.Signal[*document.CheckSet]

	// bridgePaused / discPath 是连接面板与状态栏要跟着变的两项状态
	// （C-204 的接收开关、C-210 的发现文件路径）：信号让弹窗里的内容
	// 在切换后立刻重建，而不是停在打开那一刻的样子。
	bridgePaused *ui.Signal[bool]
	discPath     *ui.Signal[string]

	// revealNode 是"下一帧把这一行滚进大纲视野"的目标（N-101）。
	revealNode string
	// pageReveal 是"下一帧把这一页滚进页面列表视野"的目标（N-104）。
	pageReveal string

	// 指针在画布里的位置（标尺的指示线用）；hoverHandle 驱动悬停光标。
	pointerX, pointerY float64
	pointerIn          bool
	hoverHandle        *ui.Signal[int]

	// 检查器草稿
	nameDraft    *ui.Signal[string]
	geoDrafts    [4]*ui.Signal[string] // x, y, w, h
	propDrafts   map[string]*ui.Signal[string]
	propDisabled *ui.Signal[bool]
	propChecked  *ui.Signal[bool]

	// 批注输入
	annotKind *ui.Signal[string]
	annotBody *ui.Signal[string]

	// 顶部与底部状态
	// 状态栏的两条常驻实时区域（U-301）：一条固定 RoleStatus、一条固定
	// RoleAlert，运行时只改文本、永不改 Role——动态换 Role 会让读屏把
	// "报错之后的下一条成功"当成陌生区域而漏读。
	pageChoice      *ui.Signal[string]
	pageStateChoice *ui.Signal[string]
	msg             *ui.Signal[string]
	msgLevel        *ui.Signal[string] // info / ok / error，决定状态栏语义色

	// 检查器：定位（PlacementSpec）草稿
	placementPosition *ui.Signal[string]
	placementWMode    *ui.Signal[string]
	placementHMode    *ui.Signal[string]
	placementAnchor   *ui.Signal[string]
	placementDrafts   map[string]*ui.Signal[string]
	placementOpen     *ui.Signal[bool]

	// 检查器：自动布局与动态状态草稿
	layoutMode    *ui.Signal[string]
	layoutGap     *ui.Signal[string]
	layoutPadding *ui.Signal[string]
	layoutColumns *ui.Signal[string]
	layoutAlign   *ui.Signal[string]
	layoutJustify *ui.Signal[string]
	layoutClip    *ui.Signal[bool]
	stateName     *ui.Signal[string]
	stateText     *ui.Signal[string]
	stateVisible  *ui.Signal[string]

	// 打开 / 另存为 的路径对话框
	pathOpen  *ui.Signal[bool]
	pathMode  *ui.Signal[string]
	pathDraft *ui.Signal[string]
	// overwriteOK 是"目标已存在"的二次确认：第一次点确定只提示，第二次才写。
	overwriteOK *ui.Signal[bool]
	// pathErr 是路径对话框内部的红色内联错误（U-103）。
	pathErr *ui.Signal[string]

	// 未保存确认（新建 / 打开 / 关窗）
	confirmOpen *ui.Signal[bool]
	confirmKind *ui.Signal[string]
	// pending 是"用户确认后要执行的动作"，只在主线程上读写。
	pending func()
	// pendingAfterSave 在"保存并继续"还需要先选路径时挂起。
	//
	// 它只在「保存并继续 → 先选路径」这一段里有效：对话框一旦以任何方式
	// 关闭（提交成功、点取消、Esc、点遮罩），挂起动作就必须丢弃，否则之后
	// 一次普通另存为会替用户关窗或新建（U-102 / U-205）。
	pendingAfterSave func()
	// pathCommitted 标记"这次路径对话框是提交成功的"，供关闭时的清理放行。
	pathCommitted bool
	// pathWatchCtx 记住已为哪个视图上下文注册过路径对话框的观察者（P-107）。
	pathWatchCtx *ui.Context
	// confirmWatchCtx 同理，用于"未保存改动"确认框的关闭清算（P-303）。
	confirmWatchCtx *ui.Context
	// draftBase 记住上次写进检查器草稿区的文档取值（键见 draftKey*）。
	// refresh() 只在草稿仍等于基线时才覆写，人类正在敲的字因此不会被
	// 智能体提交的事务冲掉（P-303）。node 切换时整体清空。
	draftBase map[string]string
	// 智能体状态面板（C-203）：地址、发现文件、失败原因。
	agentOpen     *ui.Signal[bool]
	bridgeDisc    bridge.Discovery
	bridgeDiscAt  string
	bridgeFailure string

	// 最近一次删除的节点：撤销后把选区还回去（C-206）。
	lastDeleted string

	// 原生文件对话框（U-102）：未注入时退回手动输入路径的弹窗。
	pickOpen func() (string, error)
	pickSave func(suggested string) (string, error)
	picking  bool // 防止重复弹出系统对话框

	// 最近打开（U-102）。
	recents        *recentStore
	recentFiles    []string
	recentOpen     *ui.Signal[bool]
	recentsVersion *ui.Signal[int] // 列表变动计数器，驱动界面重建
	// recentErr 是"最近打开"弹层里就地显示的错误（U-101）：弹层外的状态栏
	// 会被遮罩压暗，用户根本看不见失败原因。
	recentErr *ui.Signal[string]

	// relocateDiscovery 由入口注入：Bridge 的发现文件迁移交给 bridge.Server
	// 自己处理（它知道 token 与退出时要清理的路径），GUI 不直接写文件。
	relocateDiscovery func(dir, filePath string) error

	// closeAllowed 记住"用户已经确认过放弃改动"：否则 win.Close() 会再次触发
	// OnClose，把确认框又弹一遍。
	closeAllowed bool

	// focusPending 是"重建大纲后要把焦点放到哪一行"（键盘换行时用）。
	focusPending string

	// fieldErrs 是检查器各字段的内联错误（键见 fieldError* 常量）。
	// 每个键一个信号，改值即刷新那一行提示，不必重建整个检查器。
	fieldErrs  map[string]*ui.Signal[string]
	lastChosen string // 上一次的选中节点，用于切选中时清空报错

	// 画布右键钉批注的对话框
	pinOpen   *ui.Signal[bool]
	pinTarget *ui.Signal[string]
	pinKind   *ui.Signal[string]
	pinBody   *ui.Signal[string]

	// 画布交互的瞬时状态（不参与渲染）
	panning bool
	lastX   float64
	lastY   float64

	// 画布尺寸（由 Draw 捕获）与首帧自适应缩放
	canvasW    float64
	canvasH    float64
	needFit    bool
	fitPending ViewportTransform
	fitTries   int

	canvas          ui.Element
	outlineScroll   ui.Element
	pageScroll      ui.Element
	inspectorScroll ui.Element
	titleHook       func(string)

	// 视图上下文：Bridge 的 HTTP 协程要用它把状态更新派发回主线程。
	viewCtx atomic.Pointer[ui.Context]

	// Bridge 状态（任意协程可写，signal 只在主线程上更新）。
	bridge     bridgeState
	bridgeInfo *ui.Signal[BridgeInfo]
}

// BridgeInfo 是顶部状态指示用的桥接状态快照。
type BridgeInfo struct {
	// Addr 为空表示没有启动 Bridge。
	Addr string
	// LastActivity 是最近一次收到 Bridge 请求的时间。
	LastActivity time.Time
	// Requests 是本次 GUI 会话累计处理的请求数。
	Requests int64
	// AgentAt / AgentSummary 是最近一次智能体事务的时间与摘要。
	AgentAt      time.Time
	AgentSummary string
	// Paused 为真表示人类点了"暂停接收智能体改动"（C-207）。
	Paused bool
}

// bridgeState 是 Bridge 的真实状态，用互斥锁保护，允许从 HTTP 协程写入。
type bridgeState struct {
	mu       sync.Mutex
	addr     string
	last     time.Time
	requests int64
}

func (b *bridgeState) setAddr(addr string) {
	b.mu.Lock()
	b.addr = addr
	b.mu.Unlock()
}

func (b *bridgeState) touch(at time.Time) {
	b.mu.Lock()
	b.last = at
	b.requests++
	b.mu.Unlock()
}

func (b *bridgeState) snapshot() (addr string, last time.Time, requests int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.addr, b.last, b.requests
}

const (
	pathModeOpen = "open"
	pathModeSave = "save"
)

// NewApp 创建三栏工作区。file 非空时直接加载该原型文件。
func NewApp(file string) (*App, error) {
	a := NewAppWithController(NewDefaultController(storage.NewJSONFileStore()))
	if file != "" {
		if err := a.ctl.Open(file); err != nil {
			return nil, err
		}
		a.rememberRecent(file)
	}
	a.checkRecoveryHint()
	return a, nil
}

// NewAppWithLoad 是入口用的容错版本：文件打不开时不退出进程，而是以空白文档
// 启动，并把原因留在状态栏（U-105）。返回值永远非 nil。
func NewAppWithLoad(file string) *App {
	a := NewAppWithController(NewDefaultController(storage.NewJSONFileStore()))
	if file == "" {
		// 无参启动也要查残留草稿：崩溃后的草稿全靠这里被看见（C-200）。
		a.checkRecoveryHint()
		return a
	}
	if err := a.ctl.Open(file); err != nil {
		// Open 失败不改动任何状态，所以这里仍然是一份干净的空白文档。
		a.notifyErr("打开 %s 失败，已从空白文档启动：%s", file, humanError(err))
		// 打开失败回退到空白文档时同样查一次草稿（C-200）。
		a.checkRecoveryHint()
		return a
	}
	// 与 NewApp 一致：命令行带路径启动也算"最近打开"。
	a.rememberRecent(file)
	a.checkRecoveryHint()
	return a
}

// NewAppWithController 以给定控制器创建应用，便于测试注入内存状态。
func NewAppWithController(c *Controller) *App {
	if c == nil {
		c = NewDefaultController(storage.NewJSONFileStore())
	}
	a := &App{
		ctl:                 c,
		snap:                ui.NewSignalFunc[*WorkspaceSnapshot](nil, nil),
		renaming:            ui.NewSignal(""),
		renameDraft:         ui.NewSignal(""),
		nameDraft:           ui.NewSignal(""),
		propDrafts:          make(map[string]*ui.Signal[string]),
		propDisabled:        ui.NewSignal(false),
		propChecked:         ui.NewSignal(false),
		annotKind:           ui.NewSignal(string(document.AnnotationIntent)),
		annotBody:           ui.NewSignal(""),
		pageChoice:          ui.NewSignal(""),
		pageStateChoice:     ui.NewSignal(""),
		pageRenaming:        ui.NewSignal(""),
		pageDraft:           ui.NewSignal(""),
		pageStateOpen:       ui.NewSignal(false),
		pageStateName:       ui.NewSignal(""),
		pageStateText:       ui.NewSignal(""),
		pageStateVis:        ui.NewSignal(""),
		kitTab:              ui.NewSignal(kitTabBasic),
		kitFilter:           ui.NewSignal(kitAllValue),
		kitQuery:            ui.NewSignal(""),
		kitVersion:          ui.NewSignal(0),
		flowMode:            ui.NewSignal(false),
		recoveryOpen:        ui.NewSignal(false),
		recoveryCount:       ui.NewSignal(0),
		recoveryConfirmOpen: ui.NewSignal(false),
		saveError:           ui.NewSignal(""),
		pinErr:              ui.NewSignal(""),
		pageStateErr:        ui.NewSignal(""),
		htmlExportOpen:      ui.NewSignal(false),
		moreOpen:            ui.NewSignal(false),
		htmlExportDraft:     ui.NewSignal(""),
		htmlExportErr:       ui.NewSignal(""),
		htmlExportConfirm:   ui.NewSignal(""),
		recoveryVersion:     ui.NewSignal(0),
		recoveryErr:         ui.NewSignal(""),
		navDepth:            ui.NewSignal(0),
		kitErr:              ui.NewSignal(""),
		kitConfirm:          ui.NewSignal(""),
		kitSaveOpen:         ui.NewSignal(false),
		kitSaveName:         ui.NewSignal(""),
		kitSaveKit:          ui.NewSignal(kit.DefaultKitID),
		kitSaveKitName:      ui.NewSignal(""),
		kitSaveDesc:         ui.NewSignal(""),
		kitSaveTags:         ui.NewSignal(""),
		kitSaveErr:          ui.NewSignal(""),
		kitPathOpen:         ui.NewSignal(false),
		kitPathMode:         ui.NewSignal(kitPathModeImport),
		kitPathDraft:        ui.NewSignal(""),
		kitPathErr:          ui.NewSignal(""),
		checkOpen:           ui.NewSignal(false),
		bridgePaused:        ui.NewSignal(false),
		discPath:            ui.NewSignal(""),
		hoverHandle:         ui.NewSignal(0),
		checkSet:            ui.NewSignalFunc[*document.CheckSet](nil, nil),
		placementPosition:   ui.NewSignal(document.PlacementFlow),
		placementWMode:      ui.NewSignal(document.SizeFixed),
		placementHMode:      ui.NewSignal(document.SizeFixed),
		placementAnchor:     ui.NewSignal(""),
		placementDrafts:     make(map[string]*ui.Signal[string]),
		placementOpen:       ui.NewSignal(false),
		layoutMode:          ui.NewSignal(string(document.LayoutFree)),
		layoutGap:           ui.NewSignal("0"),
		layoutPadding:       ui.NewSignal("0"),
		layoutColumns:       ui.NewSignal("0"),
		layoutAlign:         ui.NewSignal(document.AlignStart),
		layoutJustify:       ui.NewSignal(document.JustifyStart),
		layoutClip:          ui.NewSignal(false),
		stateName:           ui.NewSignal(""),
		stateText:           ui.NewSignal(""),
		stateVisible:        ui.NewSignal(""),
		msg:                 ui.NewSignal(""),
		msgLevel:            ui.NewSignal(msgInfo),
		agentOpen:           ui.NewSignal(false),
		recentOpen:          ui.NewSignal(false),
		recentsVersion:      ui.NewSignal(0),
		recentErr:           ui.NewSignal(""),
		pathOpen:            ui.NewSignal(false),
		pathMode:            ui.NewSignal(pathModeOpen),
		pathDraft:           ui.NewSignal(""),
		overwriteOK:         ui.NewSignal(false),
		pathErr:             ui.NewSignal(""),
		confirmOpen:         ui.NewSignal(false),
		confirmKind:         ui.NewSignal(""),
		pinOpen:             ui.NewSignal(false),
		pinTarget:           ui.NewSignal(""),
		pinKind:             ui.NewSignal(string(document.AnnotationIntent)),
		pinBody:             ui.NewSignal(""),
		bridgeInfo:          ui.NewSignal(BridgeInfo{}),
	}
	for _, f := range []string{
		pfWPct, pfHPct, pfWeight, pfXPct, pfYPct,
		pfOffsetX, pfOffsetY, pfMinW, pfMinH, pfMaxW, pfMaxH,
	} {
		a.placementDrafts[f] = ui.NewSignal("")
	}
	a.fieldErrs = make(map[string]*ui.Signal[string])
	for _, key := range []string{
		errName, errX, errY, errW, errH, errGap, errPadding, errLayout, errRename, errPage,
		errState, kitErrName, kitErrKit,
	} {
		a.fieldErrs[key] = ui.NewSignal("")
	}
	for _, f := range []string{
		propLabel, propText, propPlaceholder, propItems, propColumns,
		propRef, propActiveTab, propDirection, propRatio,
		propMin, propMax, propValue,
		propShape, propIcon, propArrange, propActiveIndex,
		propFontSize, propFontWeight, propColumnWidths, propColumnAlign, propSelectedRow,
		propLinkPage,
	} {
		a.propDrafts[f] = ui.NewSignal("")
	}
	for i := range a.geoDrafts {
		a.geoDrafts[i] = ui.NewSignal("")
	}

	a.recents = newRecentStore(defaultRecentPath())
	a.recentFiles = a.recents.load()
	a.needFit = true
	a.ctl.OnChange(a.requestRefresh)
	a.refresh()
	return a
}

// Controller 暴露状态机，供入口与测试使用。
func (a *App) Controller() *Controller { return a.ctl }

// requestRefresh 是状态机通知的唯一入口。
//
// 它会从任意协程被调用（GUI 自己的编辑在主线程，智能体的 tx.apply 在
// Bridge 的 HTTP 协程），因此统一经 ui.Context.Post 派发到主线程：
// mygo 的信号不是协程安全的，只有主线程才能写。
func (a *App) requestRefresh() { a.post(a.refresh) }

// RefreshCount 返回本次会话调用完整 refresh() 的次数（V-305 护栏用）。
func (a *App) RefreshCount() int { return a.refreshCalls }

// PageScrollOffset 返回页面列表当前的滚动偏移（N-101 护栏用）。
func (a *App) PageScrollOffset() float64 { return a.pageScrollY }

// post 把 fn 排到主线程执行；视图还没建好（启动阶段、纯逻辑测试）时直接执行。
func (a *App) post(fn func()) {
	if ctx := a.viewCtx.Load(); ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

// SetBridge 记录 Bridge 监听地址，顶部状态随即从 offline 变成 live。
// 必须在主线程（视图回调、WhenReady 回调）调用。
func (a *App) SetBridge(addr string) {
	a.bridge.setAddr(addr)
	a.publishBridge()
}

// AttachBridge 记录发现信息与路径，状态面板据此显示可复制的连接命令（C-203）。
func (a *App) AttachBridge(disc bridge.Discovery, path string) {
	a.bridgeDisc = disc
	a.bridgeDiscAt = path
	a.bridgeFailure = ""
	a.bridge.setAddr(disc.Addr)
	a.publishBridge()
}

// SetBridgeError 记录 Bridge 启动/监听失败的可读原因：状态胶囊不再静默显示
// offline，面板与状态栏都会说明为什么（C-203）。
func (a *App) SetBridgeError(err error) {
	if err == nil {
		return
	}
	a.bridgeFailure = humanError(err)
	a.bridge.setAddr("")
	a.publishBridge()
	a.notifyErr("%s", a.bridgeFailure)
}

// NoteBridgeActivity 记录一次 Bridge 请求。可由 HTTP 协程调用。
func (a *App) NoteBridgeActivity(at time.Time) {
	a.bridge.touch(at)
	a.post(a.publishBridge)
}

// publishBridge 把桥接状态渲染成信号（只在主线程写信号）。
func (a *App) publishBridge() {
	addr, last, requests := a.bridge.snapshot()
	agentAt, agentSummary := a.ctl.LastAgentActivity()
	a.bridgeInfo.Set(BridgeInfo{
		Addr:         addr,
		LastActivity: last,
		Requests:     requests,
		AgentAt:      agentAt,
		AgentSummary: agentSummary,
		Paused:       a.ctl.AgentPaused(),
	})
}

// BridgeInfo 返回当前桥接状态（非响应式，供测试与入口查询）。
func (a *App) BridgeState() BridgeInfo { return a.bridgeInfo.Peek() }

// OnTitle 注册标题变化回调。入口在窗口建好后用它同步原生标题栏
// （文件名与未保存标记会随改动变化）。
func (a *App) OnTitle(fn func(string)) { a.titleHook = fn }

// Title 返回窗口标题，未保存时标注"未命名"。
func (a *App) Title() string {
	snap := a.snap.Peek()
	if snap == nil {
		return "Wishframe"
	}
	name := "未命名"
	if snap.Path != "" {
		name = filepath.Base(snap.Path)
	}
	if snap.Dirty {
		name += " •"
	}
	return "Wishframe — " + name
}

// refresh 重建快照并同步检查器草稿。它在状态机通知时运行（不在响应式作用域内），
// 因此可以安全地写信号。
func (a *App) refresh() {
	a.refreshCalls++
	snap := buildSnapshot(a.ctl)
	// 标尺的指针指示线读的是快照里的这三个字段（V-301）：它们属于视图状态，
	// 由 App 维护，必须在发布快照之前填好，否则指示线在真实 app 里永不出现。
	snap.PointerCanvasX, snap.PointerCanvasY = a.pointerX, a.pointerY
	snap.PointerInCanvas = a.pointerIn
	a.snap.Set(snap)
	// 文档脏了就（重新）启动自动草稿的防抖计时器（M6.1）。
	a.scheduleDraft()

	if snap.Dirty && strings.HasPrefix(a.msg.Peek(), savedPrefix) {
		// C-116：文档又脏了，"已保存到 …" 立即作废，免得和工具栏的"未保存"自相矛盾。
		a.msg.Set("")
	}
	if a.titleHook != nil {
		a.titleHook(a.Title())
	}
	if snap.PageName != "" {
		a.pageChoice.Set(snap.PageName)
	} else {
		// N-209：零页文档没有任何页面，下拉框不能留着上一份文档的最后页名。
		a.pageChoice.Set("")
	}
	// 页面动态状态：只有定义了状态才让下拉框有意义。
	pageState := stateNoneValue
	if snap.Page != nil && len(snap.Page.States) > 0 {
		// 预览优先（U-201）：下拉框显示"正在看的分支"，而不是文档里那条。
		// 没有激活状态时显示"默认（无状态）"，不拿 States[0] 顶替（U-202）。
		active := a.ctl.PreviewPageState(snap.PageID)
		if active == "" && snap.Page.ActiveState != "" {
			active = snap.Page.ActiveState
		}
		if active != "" {
			pageState = active
		}
	}
	a.pageStateChoice.Set(pageState)
	a.bridgePaused.Set(a.ctl.AgentPaused())
	a.discPath.Set(a.bridgeDiscAt)
	a.publishBridge()
	if snap.Selected != a.lastChosen {
		// U-101：换选中部件时不该继续显示上一个部件的报错，但也不能静默
		// 丢掉"刚刚那条非法输入"——先说一句它被放弃了。
		if msg := a.droppedDraftWarning(); msg != "" {
			a.notify("%s", msg)
		}
		a.clearFieldErrors()
		a.lastChosen = snap.Selected
		// N-101：画布上选中一个部件时，大纲跟着滚到它那一行（展开由
		// "始终展开整棵树"保证，见 outlineRow）。
		a.revealNode = snap.Selected
		// 新部件的草稿一律以文档为准，不做"保留人类输入"的判断。
		a.draftBase = nil
	}
	if n := snap.SelectedNode; n != nil {
		a.syncDraft(draftKeyName, a.nameDraft, n.Name)
		a.syncDraft(draftKeyGeo+"x", a.geoDrafts[0], FormatNumber(n.Rect.X))
		a.syncDraft(draftKeyGeo+"y", a.geoDrafts[1], FormatNumber(n.Rect.Y))
		a.syncDraft(draftKeyGeo+"w", a.geoDrafts[2], FormatNumber(n.Rect.W))
		a.syncDraft(draftKeyGeo+"h", a.geoDrafts[3], FormatNumber(n.Rect.H))
		for f, sig := range a.propDrafts {
			a.syncDraft(draftKeyProp+f, sig, PropTextValue(n, f))
		}
		a.propDisabled.Set(n.Props != nil && n.Props.Disabled)
		a.propChecked.Set(n.Props != nil && n.Props.Checked)

		// 定位草稿：nil 时回到 flow + fixed 的空表单。
		pl := n.Placement
		if pl == nil {
			pl = &document.PlacementSpec{}
		}
		a.placementPosition.Set(firstNonEmpty(pl.Position, document.PlacementFlow))
		a.placementWMode.Set(firstNonEmpty(pl.WMode, document.SizeFixed))
		a.placementHMode.Set(firstNonEmpty(pl.HMode, document.SizeFixed))
		a.placementAnchor.Set(pl.Anchor)
		// 只有真的设了定位才展开表单，否则检查器默认保持紧凑。
		a.placementOpen.Set(n.Placement != nil)
		a.syncDraft(draftKeyPlacement+pfWPct, a.placementDrafts[pfWPct], pctText(pl.WPct))
		a.syncDraft(draftKeyPlacement+pfHPct, a.placementDrafts[pfHPct], pctText(pl.HPct))
		a.syncDraft(draftKeyPlacement+pfWeight, a.placementDrafts[pfWeight], FormatNumber(pl.Weight))
		a.syncDraft(draftKeyPlacement+pfXPct, a.placementDrafts[pfXPct], pctText(pl.XPct))
		a.syncDraft(draftKeyPlacement+pfYPct, a.placementDrafts[pfYPct], pctText(pl.YPct))
		a.syncDraft(draftKeyPlacement+pfOffsetX, a.placementDrafts[pfOffsetX], FormatNumber(pl.OffsetX))
		a.syncDraft(draftKeyPlacement+pfOffsetY, a.placementDrafts[pfOffsetY], FormatNumber(pl.OffsetY))
		a.syncDraft(draftKeyPlacement+pfMinW, a.placementDrafts[pfMinW], FormatNumber(pl.MinW))
		a.syncDraft(draftKeyPlacement+pfMinH, a.placementDrafts[pfMinH], FormatNumber(pl.MinH))
		a.syncDraft(draftKeyPlacement+pfMaxW, a.placementDrafts[pfMaxW], FormatNumber(pl.MaxW))
		a.syncDraft(draftKeyPlacement+pfMaxH, a.placementDrafts[pfMaxH], FormatNumber(pl.MaxH))

		// 布局草稿：nil 视为 free + 0。
		layout := document.Layout{Mode: document.LayoutFree}
		if n.Layout != nil {
			layout = *n.Layout
			if layout.Mode == "" {
				layout.Mode = document.LayoutFree
			}
		}
		a.layoutMode.Set(string(layout.Mode))
		a.syncDraft(draftKeyLayout+"gap", a.layoutGap, FormatNumber(layout.Gap))
		a.syncDraft(draftKeyLayout+"padding", a.layoutPadding, FormatNumber(layout.Padding))
		a.syncDraft(draftKeyLayout+"columns", a.layoutColumns, FormatNumber(float64(layout.Columns)))
		a.layoutAlign.Set(firstNonEmpty(layout.Align, document.AlignStart))
		a.layoutJustify.Set(firstNonEmpty(layout.Justify, document.JustifyStart))
		a.layoutClip.Set(layout.Clip)
	}
}

// 检查器草稿的键前缀（与 syncDraft 的基线表共用）。
const (
	draftKeyName      = "name"
	draftKeyGeo       = "geo:"
	draftKeyProp      = "prop:"
	draftKeyPlacement = "placement:"
	draftKeyLayout    = "layout:"
)

// syncDraft 把文档取值同步进草稿信号，但**不冲掉人类未提交的输入**。
//
// 规则很短：只有当草稿仍等于上次同步进去的基线（说明用户没有动过它）时才覆写。
// 一旦草稿偏离基线——用户正在敲字、还没回车/失焦提交——就保留用户输入，
// 只把基线推进到新的文档取值；等到这次编辑提交（或用户切走选中部件，
// 基线整体清空）之后，草稿才重新跟随文档（P-303）。
func (a *App) syncDraft(key string, sig *ui.Signal[string], value string) {
	prev, seen := a.draftBase[key]
	if !seen || sig.Peek() == prev {
		sig.Set(value)
	}
	if a.draftBase == nil {
		a.draftBase = make(map[string]string, 16)
	}
	a.draftBase[key] = value
}

// 状态栏消息的级别（V-107）。
const (
	msgInfo  = "info"
	msgOK    = "ok"
	msgError = "error"
)

// notify 在底部状态栏显示一条普通提示。
func (a *App) notify(format string, args ...any) { a.say(msgInfo, format, args...) }

// notifyOK 是成功反馈（绿色）。
func (a *App) notifyOK(format string, args ...any) { a.say(msgOK, format, args...) }

// notifyErr 是失败反馈（红色）。
func (a *App) notifyErr(format string, args ...any) { a.say(msgError, format, args...) }

func (a *App) say(level, format string, args ...any) {
	a.msgLevel.Set(level)
	a.msg.Set(fmt.Sprintf(format, args...))
}

// statusLiveText 是 RoleStatus 那条区域当前该念的内容（错误时为空）。
//
// 两条常驻节点各念一半（U-301）：普通/成功走 polite 的 status，错误走
// assertive 的 alert。两者都不重建、不改 Role，所以"报错 → 成功"是两次
// 内容变化，读屏不会漏掉后一条。
func (a *App) statusLiveText() string {
	if a.msgLevel.Get() == msgError {
		return ""
	}
	return a.message()
}

// alertLiveText 是 RoleAlert 那条区域当前该念的内容（非错误时为空）。
func (a *App) alertLiveText() string {
	if a.msgLevel.Get() != msgError {
		return ""
	}
	return a.message()
}

// ── 视图 ────────────────────────────────────────────────────────────────────

// View 是三栏工作区的视图函数，交给 ui.View 使用。
func (a *App) View() {
	// 记下本窗口的视图上下文：Bridge 的 HTTP 协程据此把更新派发回主线程。
	a.viewCtx.Store(ui.Current())
	// 安装愿型自己的浅色/深色主题（对比度达标，跟随系统外观）。
	installTheme()

	ui.Column().Style(rootStyle).Children(func() {
		a.toolbar()
		ui.Row().Style(bodySty).Children(func() {
			a.outlinePane()
			ui.Divider()
			// 画布区在"编辑"与"页面流"之间切换：编辑态是原来的三栏画布，
			// Flow 态是只读的页面卡片视图（单击卡片回到编辑并选中该页）。
			ui.Column().Style(s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0))).Children(func() {
				ui.Dynamic(func() {
					if a.flowMode.Get() {
						a.flowView()
						return
					}
					a.canvasPane()
				})
			})
			ui.Divider()
			a.inspectorPane()
		})
		a.statusline()
	})
	a.dialogs()

	// 全局快捷键：与工具栏按钮调用同一批动作。
	ui.Shortcut(ui.Cmd, ui.KeyZ, a.undo)
	ui.Shortcut(ui.Cmd, ui.KeyY, a.redo)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, a.redo)
	ui.Shortcut(ui.Cmd, ui.KeyS, a.save)
	ui.Shortcut(ui.Cmd, ui.KeyO, a.chooseOpen)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, a.chooseSaveAs)
	// Alt+← 返回上一页（预览跳转的返回栈）。
	ui.Shortcut(ui.Alt, ui.KeyLeft, a.navBackTo)
	ui.Shortcut(0, ui.KeyF2, a.renameSelected)
	ui.Shortcut(0, ui.KeyDelete, a.deleteSelected)
	ui.Shortcut(ui.Cmd, ui.KeyG, a.toggleGrid)
	ui.Shortcut(ui.Cmd, ui.KeyR, a.toggleRulers)
	// 键盘缩放（U-303）：Ctrl+= 放大、Ctrl+- 缩小、Ctrl+0 适应窗口。
	// 滚轮缩放只对鼠标可用，纯键盘用户此前没有缩放手段。
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { a.zoomBy(1.2) })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { a.zoomBy(1 / 1.2) })
	ui.Shortcut(ui.Cmd, ui.Key0, func() {
		a.fitNow()
		a.notifyOK("%s", a.fitMessage())
	})
}

// toolbar 是顶部工具栏：以图标为主，文字只留给"选择器"与状态指示。
//
// 每个图标按钮的无障碍名与悬浮提示都是中文标签，快捷键写在提示里；
// 图标本身走 icons.go 的 outline 字形，随主题前景色走。
func (a *App) toolbar() {
	ui.Row().
		Style(toolbarSty).
		Role(ui.RoleToolbar).
		Label(a11yToolbar).
		Children(func() {
			// 工具栏按"文件 / 编辑与视图 / 缩放与切换"分组（Wave 3）：
			//   - 高频核心动作（保存、导出、恢复、流程）用「图标 + 短中文标签」；
			//   - 低频动作（另存为、最近打开、适应窗口、100%、体检、网格延伸、
			//     定位变更、清除高亮）收进「更多」弹窗；
			//   - 整条栏在 1080px 窗口宽度下零溢出（TestAuditV301ToolbarFits1080）。
			a.toolbarGroup(func() {
				a.iconButton("新建", "新建空白 main_window 文档", iconNew, a.newDocument)
				a.iconButton("打开…", "打开原型文件 (Ctrl+O)", iconOpen, a.chooseOpen)
				a.toolbarAction("保存", "保存当前文档 (Ctrl+S)", "保存", iconSave, a.save)
				a.toolbarAction("导出 HTML", "导出单文件离线 HTML 演示", "导出", iconExport, a.exportHTML)
				a.recoveryButton()
				a.iconButton("更多", "更多操作：另存为、最近打开、体检、网格延伸、缩放…", iconMore, func() {
					a.moreOpen.Set(true)
				})
			})

			ui.Divider()

			ui.Text("页面").Style(descHint)
			// 长页名不能把右侧按钮挤出视口（U-106）：限制宽度 + 截断显示，
			// 完整名字留给悬浮提示与无障碍名。1080 宽度下 140 够放 8 个字。
			ui.SelectNamed(a.pageChoice, a.pageNames, shortPageName).
				Label("页面").
				Style(s.Of(s.MaxWidth(140))).
				OnChange(a.switchPage)

			// 页面级动态状态：没有自定义状态时不再挂一个永远禁用的下拉
			// （C-301），换成一个能点的"＋ 页面状态"入口；宽度固定为 pageStateWidth，
			// 两种形态占位一致，切页时右侧控件不会横向跳动（C-105）。
			ui.Text("状态").Style(descHint)
			ui.Show(func() bool {
				snap := a.snap.Get()
				return snap != nil && snap.Page != nil && len(snap.Page.States) > 0
			}, func() {
				ui.SelectNamed(a.pageStateChoice, a.pageStateNames, pageStateLabel).
					Label("页面状态").
					// Width 只是下限：内容（标签 + 箭头）更宽时 mygo 会把下拉撑开，
					// 在字体栈不同的机器上就是右侧按钮横跳 2px。MaxWidth 把它钉死，
					// 两种形态因此在任何字体下都占同一格（C-105）。
					Style(s.Of(s.Width(pageStateWidth), s.MaxWidth(pageStateWidth))).
					OnChange(a.switchPageState)
			})
			ui.Show(func() bool {
				snap := a.snap.Get()
				return snap == nil || snap.Page == nil || len(snap.Page.States) == 0
			}, func() {
				ui.Box().Style(s.Of(s.Width(pageStateWidth), s.MaxWidth(pageStateWidth),
					s.Overflow(s.Clip))).Children(func() {
					a.pageStateButton()
				})
			})

			ui.Divider()

			a.toolbarGroup(func() {
				undo := a.iconButton("撤销", "撤销 (Ctrl+Z)", iconUndo, a.undo)
				undo.Disabled(func() bool {
					snap := a.snap.Get()
					return snap == nil || !snap.CanUndo
				})
				redo := a.iconButton("重做", "重做 (Ctrl+Y)", iconRedo, a.redo)
				redo.Disabled(func() bool {
					snap := a.snap.Get()
					return snap == nil || !snap.CanRedo
				})
				a.flowButton()
				a.gridButton()
				a.rulersButton()
			})

			ui.Spacer()
			// 智能体胶囊 + 一键暂停/恢复：同一组（一个 Tab 站点），不把暂停
			// 藏进弹窗里（C-207）。
			ui.Row().
				Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight), s.Align(s.Center))).
				FocusGroup(ui.Horizontal).
				Children(func() {
					a.agentButton()
					a.agentPauseButton()
				})
		})
}

// toolbarAction 是"图标 + 短中文标签"的高频动作按钮（Wave 3）：
// 只画图标时第一次用要猜，加两个字的标签就认得出来；宽度仍受控。
func (a *App) toolbarAction(label, hint, text string, icon *ui.SVG, onClick func()) ui.Element {
	el := ui.ButtonBase().
		Label(label).
		Tooltip(hint).
		Style(s.Of(
			s.Padding(gapTight, gapField), s.MinHeight(28), s.Radius(6), s.Gap(gapTight),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			s.Cursor(s.CursorPointer),
		)).
		OnClick(onClick)
	el.Children(func() {
		ui.Icon(icon).Style(s.Of(s.Width(15), s.Height(15), s.TextColor(s.Palette.Text)))
		ui.Text(text).Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Text), s.SingleLine(true)))
	})
	return el
}

// moreDialog 是「更多操作」弹窗：收纳低频动作，让 1080px 工具栏不溢出。
func (a *App) moreDialog() {
	ui.Dialog(a.moreOpen, func(panel ui.Element) {
		panel.Label("更多操作").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(360)))
		ui.Text("更多操作").Style(dialogTitleSty)
		ui.Text("低频动作收在这里：另存为、最近打开、缩放、体检与视图开关。").
			Style(descHintProse)
		item := func(label, hint string, disabled func() bool, action func()) {
			el := ui.Button(label).
				Style(s.Of(s.Width(s.Fill), s.MinHeight(28), s.FontSize(fontBody))).
				Tooltip(hint).
				OnClick(func() {
					a.moreOpen.Set(false)
					action()
				})
			if disabled != nil {
				el.Disabled(disabled)
			}
		}
		item("另存为…", "另存为新的路径 (Ctrl+Shift+S)", nil, a.chooseSaveAs)
		item("最近打开", "最近打开的原型文件", nil, a.showRecents)
		item("适应窗口", "把整页缩放居中放进窗口 (Ctrl+0)", nil, func() {
			a.fitNow()
			a.notifyOK("%s", a.fitMessage())
		})
		item("缩放 100%", "缩放复位为 100%", nil, func() { a.setZoom(1) })
		item("体检", "运行几何与文本体检（wf check 同一套规则）", nil, a.runCheck)
		item("网格延伸", "网格铺满整个画布（含页面外的粘贴板区）", nil, func() {
			on := a.ctl.ToggleGridExtend()
			if on {
				a.notifyOK("网格已延伸到画布外")
				return
			}
			a.notify("网格只在页面内显示")
		})
		ui.Show(func() bool {
			snap := a.snap.Get()
			return snap != nil && len(snap.Highlighted) > 0
		}, func() {
			item("定位变更", "跳到智能体刚改过的部件", nil, a.locateAgentChanges)
			item("清除高亮", "确认智能体改动，清除画布高亮", nil, func() {
				a.ctl.ClearHighlighted()
				a.notifyOK("已清除智能体变更高亮")
			})
		})
		ui.Row().Style(rowSty).Children(func() {
			ui.Button("关闭").Style(compactButtonSty).OnClick(func() { a.moreOpen.Set(false) })
		})
	})
}

// SetDiscoveryRelocator 注入"迁移发现文件"的实现（由入口包着 bridge.Server）。
func (a *App) SetDiscoveryRelocator(fn func(dir, filePath string) error) {
	a.relocateDiscovery = fn
}

// migrateDiscovery 在"另存为"换了目录时把 .wf-bridge.json 迁到新目录（C-209）。
//
// 迁移交给 bridge.Server：只有它知道 token，也只有把 s.discPath 一起更新，
// 进程退出时的 Close 才会清理迁移后的那一份（而不是旧目录的残骸）。
func (a *App) migrateDiscovery(path string) {
	if a.relocateDiscovery == nil || a.bridgeDiscAt == "" {
		return
	}
	newDir := filepath.Dir(path)
	if newDir == filepath.Dir(a.bridgeDiscAt) {
		return
	}
	if err := a.relocateDiscovery(newDir, path); err != nil {
		a.notifyErr("发现文件迁移失败：%s", humanError(err))
		return
	}
	a.bridgeDisc.FilePath = path
	a.bridgeDiscAt = bridge.DiscoveryPath(newDir)
	a.notifyOK("Bridge 发现文件已迁到 %s", shortenPath(newDir, 40))
}

// agentStatusText 是面板里的第一行：在线地址，或离线原因（C-203）。
func (a *App) agentStatusText() string {
	// 读快照信号：面板开着时状态变化也要跟着刷新（mygo vet 也会检查这一点）。
	if info := a.bridgeInfo.Get(); info.Addr != "" {
		switch {
		case info.Paused:
			return "状态：已暂停接收智能体改动 · " + info.Addr
		case info.Requests > 0:
			return fmt.Sprintf("状态：Bridge 活跃（已收到 %d 次请求）· %s", info.Requests, info.Addr)
		}
		return "状态：Bridge 待命（尚未收到请求）· " + info.Addr
	}
	if a.bridgeFailure != "" {
		return "状态：未连接 —— " + a.bridgeFailure
	}
	return "状态：未连接 —— 本次启动没有开启 Bridge（--no-bridge 或端口监听失败）"
}

// agentDiscoveryText 显示发现文件路径，过长时截断。
func (a *App) agentDiscoveryText() string {
	if a.bridgeDiscAt == "" {
		return "（本次未写入）"
	}
	return shortenPath(a.bridgeDiscAt, 60)
}

// agentActivityText 汇总最近一次活动与调用次数。
func (a *App) agentActivityText() string {
	info := a.bridgeInfo.Get()
	if info.Requests == 0 || info.LastActivity.IsZero() {
		return "还没有收到请求"
	}
	return fmt.Sprintf("%s · 累计 %d 次调用", info.LastActivity.Format("15:04:05"), info.Requests)
}

// agentButton 是右上角的智能体状态胶囊：显示在线/离线，点开看详情（C-203）。
func (a *App) agentButton() {
	el := ui.ButtonBase().
		Label("智能体状态").
		Tooltip(func() string {
			info := a.bridgeInfo.Get()
			if info.Addr == "" {
				return "Bridge 离线：查看状态与 wf 连接命令"
			}
			if info.Requests == 0 {
				return "Bridge 待命（" + info.Addr + "，尚未收到请求）· 点开查看详情"
			}
			return fmt.Sprintf("Bridge 活跃（%s，累计 %d 次调用）· 点开查看详情", info.Addr, info.Requests)
		}).
		Style(s.Of(
			s.Padding(gapTight, gapField), s.MinHeight(24), s.Radius(6), s.Gap(gapField),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			s.Cursor(s.CursorPointer),
		)).
		OnClick(func() { a.agentOpen.Set(true) })
	el.Children(func() {
		// 在线绿点 / 离线灰点，颜色跟状态一起变。
		ui.Box().
			Style(s.Of(s.Width(7), s.Height(7), s.Radius(4), s.Dynamic(func() s.Attr {
				info := a.bridgeInfo.Get()
				switch {
				case info.Addr != "" && info.Paused:
					// 暂停接收：中性灰点，不是故障也不是活跃。
					return s.Background(s.Palette.TextMuted)
				case info.Addr != "" && info.Requests > 0:
					// 真的收到过请求：绿点。
					return s.Background(s.Palette.Success)
				case info.Addr != "":
					// 只监听还没人来：琥珀点（待命，不是"已连接"）。
					return s.Background(s.Palette.Warning)
				case a.bridgeFailure != "":
					// 只有真的失败了才亮红点（端口监听失败、启动报错）。
					return s.Background(s.Palette.Danger)
				}
				// --no-bridge 之类"主动离线"用中性灰点，不算故障。
				return s.Background(s.Palette.TextMuted)
			})))
		ui.Text(a.headline).Style(s.Of(descHint, s.SingleLine(true)))
	})
}

// agentPauseButton 是智能体胶囊旁的一键暂停/恢复（C-207）。
//
// 以前暂停开关只在连接弹窗里，得先点开弹窗才找得到；现在状态栏旁边就能切。
func (a *App) agentPauseButton() {
	ui.ButtonBase().
		Label("暂停/恢复智能体写入").
		Role(ui.RoleToggleButton).
		Checked(func() bool { return a.bridgePaused.Get() }).
		Tooltip(func() string {
			if a.bridgePaused.Get() {
				return "当前已暂停接收智能体改动；点一下恢复接收"
			}
			return "暂停接收智能体改动（读取与保存照常）"
		}).
		OnClick(a.toggleAgentPaused).
		Style(s.Of(
			s.Padding(gapTight, gapField), s.MinHeight(28), s.Radius(6),
			s.Background(s.Palette.Surface),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if a.bridgePaused.Get() {
					return s.Background(s.Palette.Selection)
				}
				return s.Background(s.Palette.Surface)
			}))).
		Children(func() {
			// 短标签（Wave 3）：完整含义在 Tooltip 与无障碍名里；"暂停/恢复"
			// 两个字的宽度给 1080px 工具栏留出余量。
			ui.Text(func() string {
				if a.bridgePaused.Get() {
					return "恢复"
				}
				return "暂停"
			}).Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Text)))
		})
}

// bridgeCommand 是"一键复制"给智能体的命令（C-203）。
func (a *App) bridgeCommand() string {
	if a.bridgeDiscAt != "" {
		return "wf --bridge " + a.bridgeDiscAt + " summary"
	}
	return "wf summary"
}

// 图标按钮的尺寸与状态外观：正方形点击区、圆角、悬停/按下各有一层底色。
//
// 高度统一 28：同一行里"主按钮"与"次按钮"混用 31/33 那种 2px 高差会让整条
// 工具栏看着像没对齐（V-117）。
var (
	iconButtonStyle = s.Of(
		s.Width(32), s.Height(28), s.MinHeight(28), s.MaxHeight(28), s.Radius(6),
		s.Background(s.Palette.Surface),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	iconGlyphStyle = s.Of(s.Width(19), s.Height(19), s.TextColor(s.Palette.Text))
)

// iconButton 返回一个"图标为主"的工具栏按钮。
func (a *App) iconButton(label, hint string, icon *ui.SVG, onClick func()) ui.Element {
	el := ui.ButtonBase().
		Label(label).
		Tooltip(hint).
		Style(iconButtonStyle).
		OnClick(onClick)
	el.Children(func() {
		ui.Icon(icon).Style(iconGlyphStyle)
	})
	return el
}

// gridButton 是网格吸附开关：开启时点亮底色，与其它图标按钮同一形态。
func (a *App) gridButton() {
	// 双态按钮：用切换按钮语义并暴露按下状态，读屏软件才会说"已按下"。
	el := ui.ButtonBase().
		Label("网格").
		Role(ui.RoleToggleButton).
		Checked(func() bool {
			snap := a.snap.Get()
			return snap != nil && snap.GridOn
		}).
		Tooltip("显示网格并启用吸附 (Ctrl+G)").
		OnClick(func() { a.ctl.ToggleGrid() }).
		Style(s.Of(iconButtonStyle, s.Dynamic(func() s.Attr {
			if snap := a.snap.Get(); snap != nil && snap.GridOn {
				return s.Background(s.Palette.Selection)
			}
			return s.Background(s.Palette.Surface)
		})))
	el.Children(func() {
		ui.Icon(iconGrid).Style(iconGlyphStyle)
	})
}

// gridExtendButton 是"网格延伸到画布外"的开关：只在网格开启时出现，
// 关掉它就退回"只在页面内画网格"的老行为。
func (a *App) gridExtendButton() {
	ui.Show(func() bool {
		snap := a.snap.Get()
		return snap != nil && snap.GridOn
	}, func() {
		el := ui.ButtonBase().
			Label("网格延伸").
			Role(ui.RoleToggleButton).
			Checked(func() bool {
				snap := a.snap.Get()
				return snap != nil && snap.GridExtend
			}).
			Tooltip("网格铺满整个画布（含页面外的粘贴板区）；关掉只画页面内").
			OnClick(func() {
				on := a.ctl.ToggleGridExtend()
				if on {
					a.notifyOK("网格已延伸到画布外")
					return
				}
				a.notify("网格只在页面内显示")
			}).
			Style(s.Of(iconButtonStyle, s.Dynamic(func() s.Attr {
				if snap := a.snap.Get(); snap != nil && snap.GridExtend {
					return s.Background(s.Palette.Selection)
				}
				return s.Background(s.Palette.Surface)
			})))
		el.Children(func() {
			ui.Icon(iconExtend).Style(iconGlyphStyle)
		})
	})
}

// rulersButton 是标尺开关（Ctrl+R）。
func (a *App) rulersButton() {
	el := ui.ButtonBase().
		Label("标尺").
		Role(ui.RoleToggleButton).
		Checked(func() bool {
			snap := a.snap.Get()
			return snap != nil && snap.RulersOn
		}).
		Tooltip("显示标尺：以页面原点为 0，负数刻度标出页面外的距离 (Ctrl+R)").
		OnClick(func() { a.toggleRulers() }).
		Style(s.Of(iconButtonStyle, s.Dynamic(func() s.Attr {
			if snap := a.snap.Get(); snap != nil && snap.RulersOn {
				return s.Background(s.Palette.Selection)
			}
			return s.Background(s.Palette.Surface)
		})))
	el.Children(func() {
		ui.Icon(iconRuler).Style(iconGlyphStyle)
	})
}

// toggleRulers 切换标尺并播报（读屏用户也要知道现在有没有标尺）。
func (a *App) toggleRulers() {
	on := a.ctl.ToggleRulers()
	a.refresh()
	if on {
		a.notifyOK("标尺已开启：以页面原点为 0，负数刻度表示页面外")
		return
	}
	a.notify("标尺已关闭")
}

// pageStateWidth 是工具栏"状态"控件的固定占位：下拉框与"＋ 页面状态"
// 按钮共用同一个宽度，两种形态互换时右侧按钮不会横向跳动（C-105）。
// 140 是 mygo 下拉框的最小宽度，写小也会被它顶回去。
const pageStateWidth float32 = 140

// checkButton 是工具栏的体检入口：有问题时直接显示条数。
func (a *App) checkButton() {
	el := a.iconButton("体检", "运行几何与文本体检（wf check 同一套规则）", iconCheck, a.runCheck)
	// 名字随问题条数变化：读屏软件听到的是"体检 4"，一眼知道现在有几处。
	el.Label(func() string { return a.checkBadgeLabel() })
}

// toggleAgentPaused 切换 Bridge 写入开关（C-204）。
func (a *App) toggleAgentPaused() {
	next := !a.ctl.AgentPaused()
	a.ctl.SetAgentPaused(next)
	// 胶囊的点色与文案跟着变（C-203/C-207）。
	a.publishBridge()
	if next {
		a.notifyOK("已暂停接收智能体改动（读取仍可用）")
		return
	}
	a.notifyOK("已恢复接收智能体改动")
}

// locateAgentChanges 跳到智能体刚改过的部件（C-207）。
func (a *App) locateAgentChanges() {
	id := a.ctl.LocateHighlighted()
	if id == "" {
		a.notify("没有可定位的变更，可能已被撤销")
		return
	}
	a.revealNode = id
	a.centerOnNode(id)
	a.notifyOK("已定位到智能体改动的部件")
}

// toolbarGroup 是工具栏里的一组按钮：一个 Tab 站点，组内左右键漫游。
func (a *App) toolbarGroup(children func()) {
	ui.Row().
		Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight), s.Align(s.Center))).
		FocusGroup(ui.Horizontal).
		Children(children)
}

// shortPageName 把过长的页面名压成"开头…结尾"，给工具栏的下拉框用（U-106）。
//
// 只是显示层：无障碍名与悬浮提示仍是完整名字，切换页面也照旧按全名匹配。
func shortPageName(name string) string {
	const limit = 18
	runes := []rune(name)
	if len(runes) <= limit {
		return name
	}
	head := limit * 2 / 3
	tail := limit - head - 1
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

// toggleGrid 切换网格并播报新状态（V-107 / U-204：快捷键也要有反馈）。
func (a *App) toggleGrid() {
	on := a.ctl.ToggleGrid()
	a.refresh()
	if on {
		a.notifyOK("网格已开启（%gpx）", a.ctl.GridSize())
		return
	}
	a.notify("网格已关闭")
}

// setZoom 把缩放设到指定倍数并播报结果（键盘快捷键与工具栏按钮共用）。
func (a *App) setZoom(zoom float64) {
	vp := a.ctl.Viewport()
	vp.Zoom = zoom
	a.ctl.SetViewport(vp.Normalized())
	msg := "缩放已复位为 100%"
	if zoom != 1 {
		msg = fmt.Sprintf("缩放 %d%%", int(zoom*100+0.5))
	}
	a.notifyOK("%s", msg)
}

// zoomBy 以画布中心为锚点步进缩放（U-303：Ctrl+= / Ctrl+-）。
func (a *App) zoomBy(factor float64) {
	vp := a.ctl.Viewport()
	vp.Zoom *= factor
	a.ctl.SetViewport(vp.Normalized())
	a.notifyOK("缩放 %d%%", int(vp.Normalized().Zoom*100+0.5))
}

// headline 是工具栏右侧智能体胶囊的短标签（Wave 3：1080px 宽度下要装得下）。
//
// 修订号与未保存标记挪到状态栏（statusText）与窗口标题里；胶囊只说
// Bridge 的状态（离线 / 待命 / 活跃 / 已暂停），完整地址与最近活动放进 Tooltip。
func (a *App) headline() string {
	info := a.bridgeInfo.Get()
	return agentLabel(info, info.LastActivity)
}

// agentLabel 生成状态文案。
//
// 三种在线形态要分清（C-203）：只监听还没人连上来是**待命**（standby），
// 收到过请求才是**活跃**（live）；暂停接收时一律显示 paused。
// 时间以绝对时刻呈现，避免为了相对时间不断重绘。
func agentLabel(info BridgeInfo, last time.Time) string {
	if info.Addr == "" {
		return "Bridge 离线"
	}
	if info.Paused {
		return "Bridge 已暂停"
	}
	if info.Requests == 0 || last.IsZero() {
		return "Bridge 待命"
	}
	return fmt.Sprintf("Bridge 活跃 · %d", info.Requests)
}

func (a *App) pageNames() []string {
	if snap := a.snap.Get(); snap != nil {
		return snap.Names
	}
	return nil
}

func (a *App) statusline() {
	// 语义拆分（V-107 / V-302）：整条状态栏不都是 aria-live。文件路径、缩放、
	// 智能体摘要这些"随时可读的上下文"只是普通文本，把整条栏标成 RoleStatus
	// 会让读屏软件在每次缩放时都念一遍路径。
	ui.Row().
		Style(s.Of(s.Width(s.Fill), s.Padding(gapField, gapTight), s.Gap(gapSection), s.Background(s.Palette.Surface))).
		Role(ui.RoleRegion).
		Label(a11yStatus).
		Children(func() {
			// 返回上一页（Alt+← 的鼠标对应物）：只在栈非空时可用。
			a.navBackButton()
			ui.Text(a.statusText).Style(s.Of(descHint, s.SingleLine(true)))
			// C-112：保存状态要**常驻可见**，不能只靠一条会消失的消息。
			ui.Text(a.savedLabel).
				Tooltip(func() string {
					if msg := a.saveError.Get(); msg != "" {
						return "上次保存失败：" + msg
					}
					return "保存状态（Ctrl+S 保存）"
				}).
				Style(s.Of(s.FontSize(fontCaption), s.SingleLine(true),
					s.Dynamic(func() s.Attr {
						switch {
						case a.snap.Get() != nil && a.snap.Get().SaveFailed:
							return s.TextColor(s.Palette.Danger)
						case a.savedClean():
							return s.TextColor(s.Palette.Success)
						}
						return s.TextColor(s.Palette.TextMuted)
					})))
			// 暂停接收时也要一直看得见（C-204）。
			ui.Show(func() bool { return a.bridgePaused.Get() }, func() {
				ui.Text("⏸ 已暂停接收智能体改动").
					Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.Warning), s.SingleLine(true)))
			})
			ui.Spacer()
			ui.Text(a.agentSummary).Style(s.Of(descHint, s.SingleLine(true)))

			// 两条**常驻**的独立实时区域（U-301）：一个固定 RoleStatus（普通/
			// 成功，polite），一个固定 RoleAlert（错误，assertive）。运行时只
			// 更新文本、另一条置空，永不改 Role、也不重建节点——这样"报错之后
			// 的下一条成功"是两条不同区域各自的内容变化，读屏不会漏读。
			ui.Text(a.statusLiveText).
				Label(a.statusLiveText).
				Role(ui.RoleStatus).
				Style(a.statusMessageStyle())
			ui.Text(a.alertLiveText).
				Label(a.alertLiveText).
				Role(ui.RoleAlert).
				Style(a.statusMessageStyle())
		})
}

// statusMessageStyle 是状态栏反馈消息的样式：级别决定颜色（V-107）。
func (a *App) statusMessageStyle() s.Attr {
	return s.Of(descBody, s.SingleLine(true), s.Dynamic(func() s.Attr {
		switch a.msgLevel.Get() {
		case msgOK:
			return s.TextColor(s.Palette.Success)
		case msgError:
			return s.TextColor(s.Palette.Danger)
		}
		return s.TextColor(s.Palette.TextMuted)
	}))
}

// savedClean 报告文档当前有没有未保存的改动。
func (a *App) savedClean() bool {
	snap := a.snap.Get()
	return snap != nil && !snap.Dirty && snap.Path != ""
}

// savedLabel 是状态栏里的持久保存指示（C-112）。
//
// 三种状态一眼可分：未命名（还没有落地路径）、已保存 HH:MM:SS、未保存。
func (a *App) savedLabel() string {
	snap := a.snap.Get()
	if snap == nil {
		return ""
	}
	if snap.SaveFailed {
		// 写盘失败：不给"已保存"的错觉，也不给灰色的"未保存改动"——明确说没落盘。
		return "保存失败 · 未落盘"
	}
	if snap.Path == "" {
		return "未命名"
	}
	if snap.Dirty {
		return "未保存改动"
	}
	at := a.ctl.SavedAt()
	if at.IsZero() {
		return "已保存"
	}
	return "已保存 " + at.Format("15:04:05")
}

func (a *App) statusText() string {
	snap := a.snap.Get()
	if snap == nil {
		return ""
	}
	path := snap.Path
	if path == "" {
		path = "（未保存）"
	}
	// 长路径压成一行：保留开头与结尾，避免折行把底部栏撑高（N-211）。
	path = shortenPath(path, 46)
	return fmt.Sprintf("当前文件：%s · 缩放 %s%% · rev %d",
		path, strconv.Itoa(int(snap.VP.Normalized().Zoom*100+0.5)), snap.Revision)
}

// shortenPath 把过长的路径截成"开头…结尾"，保证状态栏始终单行。
func shortenPath(path string, limit int) string {
	runes := []rune(path)
	if len(runes) <= limit {
		return path
	}
	head := limit / 3
	tail := limit - head - 1
	return string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
}

func (a *App) message() string { return a.msg.Get() }

// agentSummary 在底部显示最近一次智能体事务的摘要，没有则显示空串。
func (a *App) agentSummary() string {
	info := a.bridgeInfo.Get()
	if info.AgentSummary == "" {
		return ""
	}
	return "agent: " + info.AgentSummary
}

// ── 动作 ────────────────────────────────────────────────────────────────────

func (a *App) newDocument() {
	// 新建会丢掉当前文档：有未保存改动时必须先确认。
	a.guardUnsaved(confirmNew, func() {
		a.ctl.Reset(NewDefaultDocument())
		a.discardDraft()
		a.clearNavBack()
		a.flowMode.Set(false)
		a.renaming.Set("")
		a.fitNow()
		a.notifyOK("已新建空白 main_window 文档")
	})
}

// fitNow 用上一次 Layout 得到的画布尺寸把整页放进窗口。
func (a *App) fitNow() {
	if a.canvasW > 1 && a.canvasH > 1 {
		a.ctl.FitToPage(a.canvasW, a.canvasH)
		return
	}
	a.needFit = true
}

// fitMessage 描述刚才那次"适应窗口"的结果（C-306）：
// 页面大到一个屏幕放不下而触底最小比例时，要如实说明被夹住了。
func (a *App) fitMessage() string {
	zoom := a.ctl.Viewport().Normalized().Zoom
	if zoom <= MinZoom+1e-9 {
		return fmt.Sprintf("页面过大，已缩至最小比例 %d%%", int(MinZoom*100))
	}
	return fmt.Sprintf("已适应窗口（%d%%）", int(zoom*100+0.5))
}

// stateNoneValue 是"默认（无状态）"在下拉里的取值：空串没法作为选项值显示。
const stateNoneValue = "__none__"

// pageStateLabel 把下拉取值渲染成人类可读的选项名。
func pageStateLabel(v string) string {
	if v == stateNoneValue || v == "" {
		return "默认"
	}
	return v
}

// pageStateNames 返回当前页面的状态名列表，首项是"默认（无状态）"。
func (a *App) pageStateNames() []string {
	snap := a.snap.Get()
	if snap == nil || snap.Page == nil {
		return []string{stateNoneValue}
	}
	names := make([]string, 0, len(snap.Page.States)+1)
	names = append(names, stateNoneValue)
	for _, st := range snap.Page.States {
		names = append(names, st.Name)
	}
	return names
}

// switchPageState 切换页面级动态状态的**预览**。
//
// 只换视图：不提交事务、不进撤销栈、不标脏（U-201）。人类想看的只是"这个
// 分支长什么样"，那不该变成一条待撤销的文档修改。
func (a *App) switchPageState() {
	name := a.pageStateChoice.Peek()
	if name == stateNoneValue {
		name = "" // 回到默认：清空预览
	}
	if err := a.ctl.SetPreviewPageState(a.ctl.PageID(), name); err != nil && err != ErrNoChange {
		a.notifyErr("切换状态失败：%s", humanError(err))
		return
	}
	if name == "" {
		a.notify("已回到默认状态（预览，不影响文档）")
		return
	}
	a.notify("正在预览状态「%s」（不影响文档与撤销栈）", name)
}

func (a *App) switchPage() {
	name := a.pageChoice.Peek()
	snap := a.snap.Peek()
	if snap == nil {
		return
	}
	for i := range snap.Doc.Pages {
		if snap.Doc.Pages[i].Name == name || snap.Doc.Pages[i].ID == name {
			if err := a.ctl.SetPage(snap.Doc.Pages[i].ID); err != nil {
				a.notifyErr("%s", humanError(err))
				return
			}
			a.afterPageChanged(snap.Doc.Pages[i].Name)
			return
		}
	}
}

// afterPageChanged 是切页之后的三件事，**只有一个实现**（N-101 / N-104 /
// N-106 / N-107 / N-301）。
//
// 页列表点击、工具栏下拉与画布上的 Ctrl+点击都走它：新页的视口多半不同，
// 先适应窗口；大纲回到顶部（别停在上一页的滚动位置）；页面列表把当前行滚进
// 视野；最后用一句话播报"切到哪一页了"，免得只有画面变化没有交代。
func (a *App) afterPageChanged(name string) {
	a.fitNow()
	if a.outlineScroll.Valid() {
		a.outlineScroll.ScrollTo(0, 0)
	}
	a.revealNode = ""
	a.pageReveal = a.ctl.PageID()
	if strings.TrimSpace(name) != "" {
		a.notify("已切到页面「%s」", name)
	}
	a.requestRefresh()
}

func (a *App) undo() {
	if _, err := a.ctl.Undo(); err != nil {
		a.notifyErr("无可撤销：%s", humanError(err))
		return
	}
	// 撤销把删掉的节点还回来时，把选中状态也还回去（C-206）。
	if id := a.lastDeleted; id != "" {
		if page, ok := a.ctl.Page(); ok {
			if _, ok := page.FindNode(id); ok {
				a.ctl.Select(id)
				a.lastDeleted = ""
			}
		}
	}
	a.notifyOK("已撤销")
}

func (a *App) redo() {
	if _, err := a.ctl.Redo(); err != nil {
		a.notifyErr("无可重做：%s", humanError(err))
		return
	}
	a.notifyOK("已重做")
}

func (a *App) save() {
	// 检查器里可能还挂着一格没失焦的输入（改了名字/尺寸/属性但没按回车）。
	// 先把它提交掉，否则"已保存"说的是一份不含当前输入的内容（P-102）。
	if !a.flushInspectorDrafts() {
		a.notifyErr("检查器里有未通过校验的输入，已暂不保存")
		return
	}
	// U-102：文档没改、路径也已经有文件时，Ctrl+S 不该白写一遍——那会无谓
	// 轮转 .bak1/.bak2/.bak3，还会把"最近保存时间"往后推。
	if !a.ctl.Dirty() && a.ctl.Path() != "" && !a.ctl.SaveFailed() && fileExists(a.ctl.Path()) {
		a.notify("没有未保存的更改")
		return
	}
	if err := a.ctl.Save(); err != nil {
		if err == ErrNoPath {
			// 还没有路径：走系统"另存为"（没注入 picker 时自动回退手动弹窗）。
			a.chooseSaveAs()
			return
		}
		a.noteSaveError(humanSaveError(err))
		a.notifyErr("%s", a.LastSaveError())
		return
	}
	a.saveError.Set("")
	if warn := a.ctl.TakeBackupWarning(); warn != "" {
		a.notify("%s", warn)
	}
	// 已经落盘：本次会话的自动草稿没有存在意义了（M6.1）。
	a.discardDraft()
	a.notifyOK("已保存到 %s", a.ctl.Path())
}

// noteSaveError 记下保存失败的具体原因（C-202）。
func (a *App) noteSaveError(msg string) { a.saveError.Set(msg) }

// LastSaveError 返回最近一次保存失败的原因（保存成功或换文档后清空）。
func (a *App) LastSaveError() string { return a.saveError.Get() }

// droppedDraftWarning 汇总"切走时会被放弃的未通过校验的修改"（U-101）。
func (a *App) droppedDraftWarning() string {
	var bad []string
	for key, sig := range a.fieldErrs {
		if sig.Peek() != "" {
			bad = append(bad, fieldLabelForErrorKey(key))
		}
	}
	if len(bad) == 0 {
		return ""
	}
	sort.Strings(bad)
	return "已放弃未通过校验的属性修改：" + strings.Join(bad, "、")
}

// fieldLabelForErrorKey 把内部错误键翻成给人看的字段名。
func fieldLabelForErrorKey(key string) string {
	if strings.HasPrefix(key, "prop:") {
		return fieldLabel(strings.TrimPrefix(key, "prop:"))
	}
	switch key {
	case errName, errRename:
		return "图层名"
	case errX:
		return "x"
	case errY:
		return "y"
	case errW:
		return "宽"
	case errH:
		return "高"
	case errGap:
		return "间距"
	case errPadding:
		return "内边距"
	case errLayout:
		return "布局"
	case errState:
		return "状态名"
	case kitErrName:
		return "控件名称"
	case kitErrKit:
		return "控件集名称"
	case errPage:
		return "页面"
	}
	return key
}

// flushInspectorDrafts 提交检查器里挂起的编辑草稿。
//
// 返回 false 表示草稿没通过校验（此时错误已经贴在对应字段下面），保存应当
// 中止——把一份"用户以为改了、其实没提交"的文档写进磁盘是最坏的组合。
// 草稿与文档一致时各提交函数都会走 ErrNoChange 短路，因此这里不做额外判断。
func (a *App) flushInspectorDrafts() bool {
	n, ok := a.ctl.SelectedNode()
	if !ok {
		return true
	}
	if strings.TrimSpace(a.nameDraft.Peek()) != n.Name {
		a.commitName()
	}
	for i := range a.geoDrafts {
		want := FormatNumber([4]float64{n.Rect.X, n.Rect.Y, n.Rect.W, n.Rect.H}[i])
		if strings.TrimSpace(a.geoDrafts[i].Peek()) != want {
			a.commitGeometry()
			break
		}
	}
	for field, sig := range a.propDrafts {
		if strings.TrimSpace(sig.Peek()) != PropTextValue(n, field) {
			a.commitProp(field)
		}
	}
	return !a.hasFieldError(errName) && !a.hasBlockingError()
}

// hasBlockingError 报告检查器里是否有任何一格仍带着内联错误。
func (a *App) hasBlockingError() bool {
	for _, sig := range a.fieldErrs {
		if sig.Peek() != "" {
			return true
		}
	}
	return false
}

// hasFieldError 报告某个字段是否带着内联错误。
func (a *App) hasFieldError(key string) bool {
	if sig, ok := a.fieldErrs[key]; ok {
		return sig.Peek() != ""
	}
	return false
}

// openPathDialog 打开发/存路径对话框（纯 UI 状态，不动挂起动作）。
//
// 挂起动作的清理放在**用户主动发起**的入口（chooseOpen / chooseSaveAs）：
// "保存并继续"也会打开同一个对话框，那时挂起动作必须留着。
func (a *App) openPathDialog(mode string) {
	a.pathMode.Set(mode)
	a.pathDraft.Set(a.ctl.Path())
	a.overwriteOK.Set(false)
	a.pathErr.Set("")
	a.pathOpen.Set(true)
}

func (a *App) commitPathDialog() {
	path := strings.TrimSpace(a.pathDraft.Peek())
	if path == "" {
		a.pathErr.Set("请填写文件路径")
		return
	}

	if a.pathMode.Peek() == pathModeOpen {
		// 打开失败时直接收手：文档、视图变换都不许被这次失败改写（P-103）。
		// 错误留在对话框内（U-103），否则它会被弹层压暗、用户看不到。
		if err := a.openFile(path); err != nil {
			a.pathErr.Set(humanError(err))
			return
		}
		a.pathErr.Set("")
		// 打开是"保存并继续"的另一种结局：文件已经落地成另一份文档，
		// 挂起动作（新建/打开/关窗）不再有意义，丢弃。
		a.pendingAfterSave = nil
		a.pathCommitted = true
		a.pathOpen.Set(false)
		a.notifyOK("已打开 %s", path)
		return
	}

	// 另存为：补后缀（U-110），目标已存在则要求二次确认（U-201）。
	path = normalizeDocPath(path)
	a.pathDraft.Set(path)
	if !a.overwriteOK.Peek() && fileExists(path) {
		a.overwriteOK.Set(true)
		a.notify("目标已存在：再点一次“覆盖已有文件”才会写出")
		return
	}
	if err := a.ctl.SaveAs(path); err != nil {
		// 失败：这次"保存并继续"到此为止，挂起动作必须丢掉（P-301），
		// 否则下一次普通保存成功会替用户关窗/新建。
		a.pendingAfterSave = nil
		a.noteSaveError(humanSaveError(err))
		a.pathErr.Set(humanSaveError(err))
		return
	}
	a.pathErr.Set("")
	// 提交成功：先取走挂起动作再关对话框，关窗清理因此看到的是"已消费"（U-102）。
	a.pathCommitted = true
	a.runPendingAfterSave()
	a.pathOpen.Set(false)
	a.overwriteOK.Set(false)
	a.saveError.Set("")
	a.rememberRecent(path)
	a.discardDraft()
	a.notifyOK("%s %s", savedPrefix, path)
	a.migrateDiscovery(path)
}

func (a *App) renameSelected() {
	snap := a.snap.Peek()
	if snap == nil || snap.Selected == "" {
		a.notify("先选中一个部件再改名")
		return
	}
	a.startRename(snap.Selected)
}

func (a *App) startRename(nodeID string) {
	// 改名要抢占焦点：清掉待办的行聚焦，否则重建时会把它从输入框上抢走，
	// 输入框随即失焦并提交，改名立刻被取消。
	a.focusPending = ""
	snap := a.snap.Peek()
	if snap == nil {
		return
	}
	if n, ok := snap.Page.FindNode(nodeID); ok {
		a.renameDraft.Set(n.Name)
		a.renaming.Set(nodeID)
	}
}

func (a *App) commitRename(nodeID string) { a.commitRenameFrom(nodeID, false) }

// commitRenameFrom 提交内联改名。refocus 为真时（回车 / Esc 结束改名）把键盘
// 焦点送回那一行，键盘用户不必再用鼠标点一次；失焦提交时不能抢焦点。
func (a *App) commitRenameFrom(nodeID string, refocus bool) {
	name := a.renameDraft.Peek()
	if _, err := a.ctl.RenameNode(nodeID, name); err != nil {
		if err == ErrNoChange {
			a.renaming.Set("")
			a.clearFieldError(errRename)
			if refocus {
				a.focusPending = nodeID
			}
			return
		}
		// 失败时留在改名态，用户能直接改回一个合法名字（U-104）。
		a.setFieldError(errRename, humanError(err))
		return
	}
	a.renaming.Set("")
	a.clearFieldError(errRename)
	if refocus {
		a.focusPending = nodeID
	}
}

func (a *App) deleteSelected() {
	// 删除前先记住名字与子树规模：反馈里要说清楚删掉了什么（U-204）。
	// 必须用控制器里的"当前选中"，快照可能还是上一帧的（比如刚用代码改过选区）。
	name, children, id := "", 0, a.ctl.SelectedNodeID()
	if node, ok := a.ctl.SelectedNode(); ok {
		name = node.Name
		document.WalkNodes(node, func(n *document.Node) bool {
			children++
			return true
		})
		children-- // 不含被删节点自己
	}
	if _, err := a.ctl.DeleteSelected(); err != nil {
		a.notifyErr("删除失败：%s", humanError(err))
		return
	}
	a.lastDeleted = id
	if children > 0 {
		a.notifyOK("已删除「%s」及 %d 个子节点，可按 Ctrl+Z 撤销", name, children)
		return
	}
	a.notifyOK("已删除「%s」，可按 Ctrl+Z 撤销", name)
}

func (a *App) commitName() {
	if _, err := a.ctl.RenameSelected(a.nameDraft.Peek()); err != nil {
		if err == ErrNoChange {
			a.clearFieldError(errName)
			return
		}
		// 校验失败：保留草稿，把中文原因贴在字段下面（U-103）。
		a.setFieldError(errName, humanError(err))
		return
	}
	a.clearFieldError(errName)
	a.notifyOK("已改名")
}

func (a *App) commitGeometry() {
	keys := [4]string{errX, errY, errW, errH}
	var vals [4]float64
	bad := false
	for i, sig := range a.geoDrafts {
		v, err := ParseNumber(sig.Peek())
		if err != nil {
			a.setFieldError(keys[i], humanError(err))
			bad = true
			continue
		}
		a.clearFieldError(keys[i])
		vals[i] = v
	}
	if bad {
		// 有任何一格不是数字就整体不提交，但保留用户已经输入的内容。
		return
	}

	// 宽高小于画布最小可点尺寸时明确报错，而不是静默改写成 24×20。
	//
	// 两种"最小尺寸"分工不同：拖手柄是**交互**（夹紧到 MinNodeWidth/Height，
	// 见 canvas_math），检查器输入是**显式赋值**（这里给内联报错，由人决定）。
	// 命令层不再做任何静默夹紧，因此"输 10 就得到 10"要么成立、要么有红字。
	if vals[2] < MinNodeWidth {
		a.setFieldError(errW, fmt.Sprintf("宽不能小于 %g px（再小就点不中了）", MinNodeWidth))
		return
	}
	if vals[3] < MinNodeHeight {
		a.setFieldError(errH, fmt.Sprintf("高不能小于 %g px（再小就点不中了）", MinNodeHeight))
		return
	}

	rect := document.Rect{X: vals[0], Y: vals[1], W: vals[2], H: vals[3]}
	if _, err := a.ctl.UpdateSelectedGeometry(rect); err != nil {
		if err == ErrNoChange {
			return
		}
		a.setFieldError(errW, humanError(err))
		return
	}
	// 提交成功后按夹紧后的真实值回填，避免输入框与画布显示不一致。
	if n, ok := a.ctl.SelectedNode(); ok {
		a.geoDrafts[0].Set(FormatNumber(n.Rect.X))
		a.geoDrafts[1].Set(FormatNumber(n.Rect.Y))
		a.geoDrafts[2].Set(FormatNumber(n.Rect.W))
		a.geoDrafts[3].Set(FormatNumber(n.Rect.H))
	}
	a.clearFieldErrors()
}

func (a *App) commitProp(field string) {
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	// U-203：当前状态用覆盖文案时，改基础文案在画布上不可见。
	// 直接写进那条状态，并在字段旁说明（propHint）。
	if n, ok := a.ctl.SelectedNode(); ok {
		if a.commitTextToActiveState(n, field, strings.TrimSpace(sig.Peek())) {
			a.clearFieldError(propErrorKey(field))
			return
		}
	}
	key := propErrorKey(field)
	if _, err := a.ctl.SetSelectedPropText(field, sig.Peek()); err != nil {
		if err == ErrNoChange {
			a.clearFieldError(key)
			return
		}
		a.setFieldError(key, humanError(err))
		return
	}
	a.clearFieldError(key)
}

func (a *App) commitPropBool(field string, on bool) {
	if _, err := a.ctl.SetSelectedPropBool(field, on); err != nil {
		a.notifyErr("属性未更新：%s", humanError(err))
	}
}

func (a *App) addAnnotationTo(nodeID string, kind, body string) {
	if nodeID == "" {
		a.notify("先选中一个部件再钉批注")
		return
	}
	if _, err := a.ctl.AddNodeAnnotation(nodeID, document.AnnotationKind(kind), body); err != nil {
		a.notifyErr("批注未添加：%s", humanError(err))
		return
	}
	a.annotBody.Set("")
	a.pinBody.Set("")
	a.notifyOK("已钉入批注")
}

// commitPin 是弹窗里「钉入批注」的提交：校验失败留在弹窗内报错（P-100）。
func (a *App) commitPin() {
	target := a.pinTarget.Peek()
	if target == "" {
		a.pinErr.Set("先选中一个部件再钉批注")
		return
	}
	if strings.TrimSpace(a.pinBody.Peek()) == "" {
		a.pinErr.Set("请填写批注正文")
		return
	}
	if _, err := a.ctl.AddNodeAnnotation(target, document.AnnotationKind(a.pinKind.Peek()), a.pinBody.Peek()); err != nil {
		a.pinErr.Set(humanError(err))
		return
	}
	a.pinErr.Set("")
	a.annotBody.Set("")
	a.pinBody.Set("")
	a.pinOpen.Set(false)
	a.notifyOK("已钉入批注")
}

func (a *App) toggleAnnotation(id string) {
	if _, err := a.ctl.ToggleAnnotationStatus(id); err != nil {
		a.notifyErr("批注状态未更新：%s", humanError(err))
	}
}

// cancelPathDialog 放弃这次"另存为/打开"：关掉对话框并丢掉背后的挂起动作。
func (a *App) cancelPathDialog() {
	a.pendingAfterSave = nil
	a.overwriteOK.Set(false)
	a.pathErr.Set("")
	a.pathOpen.Set(false)
}

// onPathDialogClosed 是对话框关闭后的统一清算（任何关闭方式都会经过它）。
//
// 只有提交成功的路径（pathCommitted）才允许保留已消费的状态；其余关闭
// ——点取消、Esc、点遮罩——一律丢弃挂起的"新建/打开/关窗"（U-102 / U-205）。
func (a *App) onPathDialogClosed() {
	if !a.pathCommitted {
		a.pendingAfterSave = nil
	}
	a.pathCommitted = false
	a.overwriteOK.Set(false)
}

// ── 对话框 ──────────────────────────────────────────────────────────────────

func (a *App) dialogs() {
	// 盯住路径对话框的开/关：Esc 与"点遮罩"只把 pathOpen 置 false，
	// 不会经过"取消"按钮，取消清理只能靠观察信号（P-107）。
	//
	// 每个视图上下文只注册一次：Watch 跟着创建它的组件活，重复注册会叠加回调。
	if a.pathWatchCtx != ui.Current() {
		a.pathWatchCtx = ui.Current()
		ui.Watch(a.pathOpen.Get, func(open, prev bool) {
			if prev && !open {
				a.onPathDialogClosed()
			}
		})
	}
	// 确认框同样要观察关闭：Esc 与"点遮罩"不经过任何按钮，挂起动作必须丢
	// 掉，否则下一次普通打开/新建会替用户执行它（P-303）。
	if a.confirmWatchCtx != ui.Current() {
		a.confirmWatchCtx = ui.Current()
		ui.Watch(a.confirmOpen.Get, func(open, prev bool) {
			if prev && !open {
				a.onConfirmClosed()
			}
		})
	}

	ui.Dialog(a.pathOpen, func(panel ui.Element) {
		panel.Label("选择文件位置").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(520)))
		ui.Text(a.pathTitle).Style(dialogTitleSty)
		ui.Text("选择文件位置：默认存成 .wfp 原型包；也可以写 .wishframe.json 存成单个 JSON（便于 review）。").Style(descHintProse)
		pathInput := ui.TextInput(a.pathDraft)
		selectAllOnFocus(pathInput, a.pathDraft.Peek)
		pathInput.
			Placeholder("testdata/sample.wishframe.json 或 proto.wfp").
			OnChange(func() {
				a.overwriteOK.Set(false)
				a.pathErr.Set("")
			}).
			OnSubmit(a.commitPathDialog).
			Label("文件路径")
		// 失败原因贴在输入框下面，并且**与输入框绑定**（U-104）：读屏念的是
		// "文件路径，无效，<原因>"，而不是让用户自己去下面找一行小字。
		// 文案允许多行：一行只能放下半句"保存失败：上级目录不存在：..."。
		// 一行图标 + 文本常驻挂载、只切可见性，错误出现时对话框不会跳动。
		var pathErrText ui.Element
		ui.Row().
			Style(s.Of(rowSty, s.Align(s.Start), s.Width(s.Fill))).
			Hidden(func() bool { return a.pathErr.Get() == "" }).
			Children(func() {
				ui.Icon(iconError).Style(inlineIconStyle)
				pathErrText = ui.Text(func() string { return a.pathErr.Get() }).
					Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
			})
		pathInput.
			Invalid(func() bool { return a.pathErr.Get() != "" }).
			ErrorMessage(pathErrText)
		ui.Show(func() bool { return a.overwriteOK.Get() }, func() {
			ui.Text("目标文件已存在，继续会覆盖它。").Style(s.Of(descHint, s.TextColor(s.Palette.Warning)))
		})
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton(a.pathPrimaryLabel).OnClick(a.commitPathDialog)
			ui.Button("取消").OnClick(a.cancelPathDialog)
		})
	})

	ui.Dialog(a.agentOpen, func(panel ui.Element) {
		panel.Label("智能体连接").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(560)))
		ui.Text("智能体连接").Style(dialogTitleSty)
		// 这几行都随 Bridge 状态变化，交给绑定（函数）而不是在视图体里读一次。
		ui.Text(a.agentStatusText).Style(descBody)
		ui.Text(func() string { return "发现文件：" + a.agentDiscoveryText() }).Style(descHint)
		ui.Text(func() string { return "最近活动：" + a.agentActivityText() }).Style(descHint)
		ui.Text("在终端里运行：").Style(descHint)
		ui.Text(a.bridgeCommand).Style(s.Of(descBody, s.Font("Consolas")))
		// 接收开关（C-204）：暂停后写入被拒，读取照常——人可以一边看智能体
		// 的分析，一边决定放不放它继续改。状态在状态栏与胶囊上一直可见。
		ui.Row().Style(rowSty).Children(func() {
			ui.Dynamic(func() {
				if a.bridgePaused.Get() {
					ui.PrimaryButton("恢复接收改动").
						Tooltip("恢复后智能体可以继续提交事务").
						OnClick(func() { a.toggleAgentPaused() })
				} else {
					ui.PrimaryButton("暂停接收改动").
						Tooltip("暂停后智能体的 tx.apply 会被拒绝，读取与保存照常").
						OnClick(func() { a.toggleAgentPaused() })
				}
			})
			ui.Text(func() string {
				if a.bridgePaused.Get() {
					return "当前：已暂停"
				}
				return "当前：接收中"
			}).Style(descHint)
		})

		a.agentChangesSection()

		ui.Row().Style(rowSty).Children(func() {
			ui.Button("复制连接命令").OnClick(func() {
				ui.Current().WriteClipboard(a.bridgeCommand())
				a.notifyOK("已复制命令：%s", a.bridgeCommand())
			})
			// C-210：没有发现文件时禁用，不能写空串还提示"已复制"。
			ui.Button("复制发现文件路径").
				Disabled(func() bool { return a.discPath.Get() == "" }).
				Tooltip(func() string {
					if path := a.discPath.Get(); path != "" {
						return path
					}
					return "还没有发现文件：Bridge 可能未启动或已关闭"
				}).
				OnClick(func() {
					path := a.discPath.Peek()
					if path == "" {
						a.notify("发现文件还没准备好，等 Bridge 启动后再复制")
						return
					}
					ui.Current().WriteClipboard(path)
					a.notifyOK("已复制发现文件路径")
				})
			ui.Button("关闭").OnClick(func() { a.agentOpen.Set(false) })
		})
	})

	// 体检结果面板（P-106）：每条问题都能点着定位。
	a.checkPanel()
	// 页面状态的创建入口（C-301）。
	a.pageStateDialog()

	ui.Dialog(a.recentOpen, func(panel ui.Element) {
		panel.Label("最近打开").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(600)))
		ui.Text("最近打开").Style(dialogTitleSty)
		ui.Text("最多保留 8 个文件，点一项直接打开；不存在的项可以清理掉。").Style(descHint)
		// 弹层内的就地错误（U-101）：失败不关窗，原因就在列表上方。
		ui.Show(func() bool { return a.recentErr.Get() != "" }, func() {
			ui.Text(func() string { return a.recentErr.Get() }).
				Style(s.Of(inlineErrorStyle, s.MaxLines(2)))
		})
		ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
			ui.Dynamic(func() {
				a.recentsVersion.Get()
				a.recentRows(0, true)
			})
		})
		ui.Row().Style(rowSty).Children(func() {
			ui.Button("清理失效项").OnClick(a.pruneRecents)
			ui.Button("打开…").OnClick(func() {
				a.recentOpen.Set(false)
				a.chooseOpen()
			})
			ui.Button("关闭").OnClick(func() {
				a.recentErr.Set("")
				a.recentOpen.Set(false)
			})
		})
	})

	ui.Dialog(a.confirmOpen, func(panel ui.Element) {
		panel.Label("有未保存的改动").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(520)))
		ui.Text("有未保存的改动").Style(dialogTitleSty)
		ui.Text(a.confirmQuestion).Style(paneMutedSty)
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton("保存并继续").OnClick(a.confirmSaveAndContinue)
			ui.Button("放弃改动").OnClick(a.confirmDiscard)
			ui.Button("取消").OnClick(a.confirmCancel)
		})
	})

	a.kitSaveDialog()
	a.kitPathDialog()
	a.recoveryDialog()
	a.recoveryConfirmDialog()
	a.moreDialog()
	a.htmlExportDialog()

	ui.Dialog(a.pinOpen, func(panel ui.Element) {
		panel.Label("钉一条批注").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(480)))
		ui.Text("钉一条批注").Style(dialogTitleSty)
		ui.Row().Style(rowSty).Children(func() {
			ui.Text("类型").Style(descHint)
			ui.Select(a.pinKind, annotationKindValues()).Label("批注类型")
		})
		bodyInput := ui.TextArea(a.pinBody).
			Placeholder("这条部件要表达什么意图、约束或疑问？").
			Label("批注正文").
			Style(s.Of(s.Height(96), s.LineHeight(1.5)))
		bodyInput.OnChange(func() {
			if a.pinErr.Peek() != "" {
				a.pinErr.Set("")
			}
		})
		var pinErrText ui.Element
		ui.Row().
			Style(s.Of(rowSty, s.Align(s.Start), s.Width(s.Fill))).
			Hidden(func() bool { return a.pinErr.Get() == "" }).
			Children(func() {
				ui.Icon(iconError).Style(inlineIconStyle)
				pinErrText = ui.Text(func() string { return a.pinErr.Get() }).
					Style(s.Of(inlineErrorStyle, s.MaxLines(2)))
			})
		bodyInput.Invalid(func() bool { return a.pinErr.Get() != "" }).ErrorMessage(pinErrText)
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton("钉入批注").OnClick(a.commitPin)
			ui.Button("取消").OnClick(func() { a.pinOpen.Set(false) })
		})
	})
}

// pathPrimaryLabel 让主按钮在"目标已存在"时变成明确的覆盖动作。
func (a *App) pathPrimaryLabel() string {
	// 作为按钮文案的绑定使用，必须用 Get 订阅；Peek 会让按钮永远停在"确定"。
	if a.overwriteOK.Get() {
		return "覆盖已有文件"
	}
	return "确定"
}

func (a *App) pathTitle() string {
	if a.pathMode.Peek() == pathModeOpen {
		return "打开原型文件"
	}
	return "另存为"
}

func annotationKindValues() []string {
	out := make([]string, 0, len(AllAnnotationKinds))
	for _, k := range AllAnnotationKinds {
		out = append(out, string(k))
	}
	return out
}

// openPinDialog 在画布右键时钉批注：先选中目标部件，再弹出输入框。
func (a *App) openPinDialog(nodeID string) {
	a.ctl.Select(nodeID)
	a.pinTarget.Set(nodeID)
	a.pinBody.Set("")
	a.pinErr.Set("")
	a.pinOpen.Set(true)
}

// ── 未保存确认与文件路径把关 ────────────────────────────────────────────────

// 未保存确认的触发来源。
const (
	confirmNew   = "new"   // 新建会丢掉当前文档
	confirmOpen  = "open"  // 打开另一份文档
	confirmClose = "close" // 关闭窗口
)

// savedPrefix 是"已保存到"提示的前缀：C-116 靠它识别并清掉过时提示。
const savedPrefix = "已保存到"

// guardUnsaved 在"会丢改动"的操作前把关：干净就直接执行，脏就弹确认。
//
// 取消后文档、撤销栈、视图变换都不动；确认后执行挂起的动作。
func (a *App) guardUnsaved(kind string, proceed func()) {
	if !a.ctl.Dirty() {
		proceed()
		return
	}
	a.pending = proceed
	a.confirmKind.Set(kind)
	a.confirmOpen.Set(true)
}

// 确认文案里描述"接下来要做什么"。
func (a *App) confirmQuestion() string {
	switch a.confirmKind.Peek() {
	case confirmNew:
		return "当前文档有未保存改动，新建空白文档后这些改动会丢失。"
	case confirmOpen:
		return "当前文档有未保存改动，打开另一份文件后这些改动会丢失。"
	case confirmClose:
		return "当前文档有未保存改动，关闭窗口后这些改动会丢失。"
	}
	return "当前文档有未保存改动。"
}

// confirmSaveAndContinue 是"保存并继续"。
func (a *App) confirmSaveAndContinue() {
	// 先取走挂起动作再关框：关闭会触发观察者清算（P-303），顺序反了就会把
	// 用户刚确认的那一步丢掉。
	pending := a.takePending()
	a.confirmOpen.Set(false)
	if !a.flushInspectorDrafts() {
		a.notifyErr("检查器里有未通过校验的输入，已暂不保存")
		return
	}
	if err := a.ctl.Save(); err != nil {
		if err == ErrNoPath {
			// 还没有落地路径：先让用户选路径，保存成功后再执行挂起的动作。
			// 注意这里走 saveAsDialog 而不是 chooseSaveAs——后者会当作
			// "用户主动另存为"把挂起动作清掉。
			a.pendingAfterSave = pending
			a.saveAsDialog()
			return
		}
		a.notifyErr("%s", humanSaveError(err))
		return
	}
	a.discardDraft()
	a.notifyOK("%s %s", savedPrefix, a.ctl.Path())
	if pending != nil {
		pending()
	}
}

// confirmDiscard 是"放弃改动"。
func (a *App) confirmDiscard() {
	// 用户明确选择"不保存"：本次会话的草稿也不必留着了。
	a.discardDraft()
	a.pendingAfterSave = nil
	a.confirmOpen.Set(false)
	a.runPending()
}

// onConfirmClosed 是确认框关闭后的统一清算（任何关闭方式都会经过它）。
//
// "放弃改动"与"取消"自己会清 pending，这里只处理它们没覆盖到的路径（Esc、
// 点遮罩）：挂起动作必须丢弃，confirmKind 也要归位，否则下一次打开确认框时
// 文案会先说成上一次的动作。
// 它**不**碰 pendingAfterSave：那个字段属于路径对话框的生命周期（"保存并
// 继续"会把挂起动作交给它），由 onPathDialogClosed 负责清算。
func (a *App) onConfirmClosed() {
	a.pending = nil
	a.confirmKind.Set("")
}

// confirmCancel 是"取消"：什么都不做。
func (a *App) confirmCancel() {
	a.pending = nil
	a.pendingAfterSave = nil
	a.confirmOpen.Set(false)
}

func (a *App) takePending() func() {
	fn := a.pending
	a.pending = nil
	return fn
}

func (a *App) runPending() {
	if fn := a.takePending(); fn != nil {
		fn()
	}
}

func (a *App) runPendingAfterSave() {
	if fn := a.pendingAfterSave; fn != nil {
		a.pendingAfterSave = nil
		fn()
	}
}

// RequestClose 是窗口关闭前的把关口（供入口调用）：返回 true 表示可以立即关闭，
// 返回 false 表示已经拦下并弹出了未保存确认，用户确认后回调 allow。
func (a *App) RequestClose(allow func()) bool {
	// 窗口真的要关了：停掉自动草稿的计时器，别留下悬空的 goroutine。
	defer a.stopDrafts()
	// 上次保存失败也算"没落盘"：哪怕文档在写盘之后没再改过（Dirty 可能是
	// false），盘上也没有这个版本，关窗同样要先问一句（C-202）。
	if a.closeAllowed || (!a.ctl.Dirty() && !a.ctl.SaveFailed()) {
		return true
	}
	a.guardUnsaved(confirmClose, func() {
		a.closeAllowed = true
		allow()
	})
	return false
}

// normalizeDocPath 为缺少后缀的保存路径补上默认后缀（U-110）。
//
// 默认后缀是 `.wfp`（原生对话框里只列它）；`.wishframe` 与 `.wishframe.json`
// 属于既有文件，原样保留。
func normalizeDocPath(path string) string {
	if storage.IsArchivePath(path) ||
		strings.HasSuffix(strings.ToLower(path), storage.ExtJSON) {
		return path
	}
	return path + storage.ExtPrototype
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ── 内联字段错误 ────────────────────────────────────────────────────────────

// 检查器字段的内联错误键。
const (
	errName    = "name"
	errX       = "x"
	errY       = "y"
	errW       = "w"
	errH       = "h"
	errGap     = "gap"
	errPadding = "padding"
	errLayout  = "layout"
	errRename  = "rename"
	errPage    = "page"
	// errState 是"状态名"一栏的内联错误键（P-202）。
	errState = "state"
	// 自定义控件弹窗里的两个字段（M5.5）。
	kitErrName = "kit_name"
	kitErrKit  = "kit_kit"
)

// propErrorKey 是某个 props 字段的内联错误键。
func propErrorKey(field string) string { return "prop:" + field }

// errSignal 返回（必要时创建）某个字段的错误信号。
func (a *App) errSignal(key string) *ui.Signal[string] {
	if sig, ok := a.fieldErrs[key]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	a.fieldErrs[key] = sig
	return sig
}

// setFieldError 在字段旁显示一条中文错误。
func (a *App) setFieldError(key, msg string) { a.errSignal(key).Set(msg) }

// clearFieldError 清掉某个字段的错误。
func (a *App) clearFieldError(key string) { a.errSignal(key).Set("") }

// clearFieldErrors 清掉全部内联错误（切换选中部件或成功提交时）。
func (a *App) clearFieldErrors() {
	for _, sig := range a.fieldErrs {
		sig.Set("")
	}
}

// selectAllOnFocus 让输入框在获得焦点时全选已有内容（C-102）。
//
// mygo v1.0.0-beta.13 没有"聚焦即全选"的开关，但它提供 SetTextSelection，
// 在 OnFocus 回调里用当前文本长度选中全部即可。OnFocus 每个元素只有一个
// 处理器，因此需要失焦提交时用 focusThen 合并。
func selectAllOnFocus(input *ui.TextInputElement, value func() string) {
	input.OnFocus(func(focused bool) {
		if focused {
			input.SetTextSelection(0, len([]rune(value())))
		}
	})
}

// focusThen 把"聚焦全选"与"失焦提交"合成一个 OnFocus 处理器。
func focusThen(input *ui.TextInputElement, value func() string, onBlur func()) {
	input.OnFocus(func(focused bool) {
		if focused {
			input.SetTextSelection(0, len([]rune(value())))
			return
		}
		onBlur()
	})
}

// fieldError 返回某个字段当前的错误文案（空串表示没有错误）。
func (a *App) fieldError(key string) string { return a.errSignal(key).Peek() }

// inlineErrorStyle 是字段下方的报错样式：危险色、小字号、单行裁切。
var inlineErrorStyle = s.Of(
	s.FontSize(fontCaption), s.TextColor(s.Palette.Danger), s.LineHeight(1.2), s.SingleLine(true),
)

// inlineHintStyle 是常驻说明：与报错共用同一个槽位，颜色更淡。
var inlineHintStyle = s.Of(
	s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.2), s.SingleLine(true),
)

// inlineIconStyle 是报错槽里的小图标（形状线索，不只有颜色）。
var inlineIconStyle = s.Of(
	s.Width(11), s.Height(11), s.TextColor(s.Palette.Danger),
)

// inlineSlotHeight 是内联错误槽的固定高度。写成常量是为了让"字段高度不随
// 错误状态变化"这件事可被断言：出现错误前后相邻字段的 y 必须一致（P-202）。
const inlineSlotHeight float32 = 14

// inlineSlotStyle 是错误槽的布局：单行、固定高、不换行。
//
// 固定高度是关键：错误出现/消失都不改变字段总高度，因此整列不会下移
// （V-307 / U-306 / C-117 / P-202）。
var inlineSlotStyle = s.Of(
	s.Direction(s.Horizontal), s.Gap(gapTight), s.Align(s.Center),
	s.Height(inlineSlotHeight), s.Width(s.Fill),
	s.Overflow(s.Clip),
)

// errorLine 是单行内联错误（大纲里内联改名用；检查器字段走固定高度的
// fieldSlot，高度恒定不跳动）。
func (a *App) errorLine(key string) {
	sig := a.errSignal(key)
	ui.Show(func() bool { return sig.Get() != "" }, func() {
		ui.Text(func() string { return sig.Get() }).Style(inlineErrorStyle)
	})
}

// errorLooksFixed 报告"当前草稿是否已经不会再触发这条错误"（P-103）。
//
// 它只判定**输入层面**能判定的那部分（是不是数字、够不够大、是不是空的）；
// 语义校验（重名、状态引用）仍然留给提交时的命令层，失败会立刻重新写回
// 同一条内联错误。这样用户改对了字，红字就消失，不用再点一次输入框。
func (a *App) errorLooksFixed(key, draft string) bool {
	if key == "" || a.fieldError(key) == "" {
		return false
	}
	text := strings.TrimSpace(draft)
	switch key {
	case errName:
		// 空名肯定是错的；另一个部件占用了这个名字也仍然错。
		if text == "" {
			return false
		}
		snap := a.snap.Peek()
		if snap == nil || snap.Page == nil {
			return true
		}
		if other, ok := snap.Page.FindNodeByName(text); ok && other.ID != snap.Selected {
			return false
		}
		return true
	case errW, errH:
		v, err := ParseNumber(text)
		if err != nil {
			return false
		}
		if key == errW {
			return v >= MinNodeWidth
		}
		return v >= MinNodeHeight
	case errGap, errPadding:
		v, err := ParseNumber(text)
		return err == nil && v >= 0
	case errLayout:
		// 列数只能是 0（自动）或正整数：以前"能解析成数字"就当成修好了，
		// 于是 -1 也会把红字擦掉，可下一次提交照样失败。
		v, err := ParseNumber(text)
		return err == nil && v >= 0 && v == math.Trunc(v)
	case propErrorKey(propRatio):
		v, err := ParseNumber(text)
		return err == nil && v >= 0 && v <= 1
	}
	// 百分比字段（w_pct / h_pct / x_pct / y_pct）不能为负；其余（x/y、定位
	// 数值、数值属性）能解析成有限数就算改对了。
	if strings.HasSuffix(key, "_pct") {
		v, err := ParseNumber(text)
		return err == nil && v >= 0
	}
	_, err := ParseNumber(text)
	return err == nil
}

// ── 大纲键盘导航 ────────────────────────────────────────────────────────────

// onOutlineKey 处理大纲行上的键盘操作（V-304）。
func (a *App) onOutlineKey(ev ui.KeyEvent, nodeID string) bool {
	switch ev.Key {
	case ui.KeyUp:
		a.moveOutlineSelection(nodeID, -1)
		return true
	case ui.KeyDown:
		a.moveOutlineSelection(nodeID, 1)
		return true
	case ui.KeyEnter, ui.KeyF2:
		a.startRename(nodeID)
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		a.ctl.Select(nodeID)
		a.deleteSelected()
		a.focusPending = ""
		return true
	}
	return false
}

// moveOutlineSelection 按文档顺序把选中项上下移动一行，并把键盘焦点带过去。
func (a *App) moveOutlineSelection(from string, delta int) {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil || snap.Page.Root == nil {
		return
	}
	order := make([]string, 0, 32)
	var walk func(n *document.Node)
	walk = func(n *document.Node) {
		if n == nil {
			return
		}
		order = append(order, n.ID)
		for _, c := range document.VisibleChildren(n) {
			walk(c)
		}
	}
	walk(snap.Page.Root)
	if len(order) == 0 {
		return
	}

	idx := 0
	for i, id := range order {
		if id == from {
			idx = i
			break
		}
	}
	next := idx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(order) {
		next = len(order) - 1
	}
	target := order[next]
	a.ctl.Select(target)
	a.focusPending = target
}

// ── 原生文件对话框与最近打开（U-102） ───────────────────────────────────────

// SetFilePicker 注入原生文件对话框。open 返回空串表示用户取消；
// save 收到建议路径，返回空串表示取消。不注入时打开/另存为退回手动输入路径。
func (a *App) SetFilePicker(open func() (string, error), save func(string) (string, error)) {
	a.pickOpen = open
	a.pickSave = save
}

// SetRecentPath 换掉"最近打开"的存储位置（测试用）。
func (a *App) SetRecentPath(path string) {
	a.recents = newRecentStore(path)
	a.recentFiles = a.recents.load()
	a.bumpRecents()
}

// bumpRecents 让读取最近列表的界面重建一次。
func (a *App) bumpRecents() {
	if a.recentsVersion != nil {
		a.recentsVersion.Set(a.recentsVersion.Peek() + 1)
	}
}

// RecentFiles 返回最近打开列表的副本。
func (a *App) RecentFiles() []string { return append([]string(nil), a.recentFiles...) }

// chooseOpen 打开文件：优先用系统对话框，拿不到就退回手动输入路径。
//
// 与 chooseSaveAs 同理：用户主动打开文件，早先"保存并继续"留下的挂起动作
// 一律作废（U-102）。
func (a *App) chooseOpen() {
	a.pendingAfterSave = nil
	pick := a.pickOpen
	if pick == nil {
		a.guardUnsaved(confirmOpen, func() { a.openPathDialog(pathModeOpen) })
		return
	}
	if a.picking {
		return
	}
	a.picking = true
	go func() {
		path, err := pick()
		a.post(func() {
			a.picking = false
			if err != nil {
				// 系统对话框起不来（无图形环境等）：回退到手动路径，别把功能弄丢。
				a.notifyErr("无法打开文件对话框：%s", humanError(err))
				a.guardUnsaved(confirmOpen, func() { a.openPathDialog(pathModeOpen) })
				return
			}
			if path == "" {
				return // 用户取消：静默
			}
			a.guardUnsaved(confirmOpen, func() { a.openPickedFile(path) })
		})
	}()
}

// openPickedFile 打开系统对话框选中的文件。
func (a *App) openPickedFile(path string) {
	if err := a.openFile(path); err != nil {
		a.notifyErr("打开失败：%s", humanError(err))
		return
	}
	a.notifyOK("已打开 %s", filepath.Base(path))
}

// chooseSaveAs 是用户主动"另存为"（工具栏、菜单、快捷键）。
//
// 主动另存为不属于任何"保存并继续"，所以先丢掉可能残留的挂起动作：
// 否则上一次被 Esc 关掉的保存流程会借这一次保存复活（U-102 / U-205）。
func (a *App) chooseSaveAs() {
	a.pendingAfterSave = nil
	a.saveAsDialog()
}

// saveAsDialog 只负责弹"另存为"（系统对话框，失败则退回手动路径框），
// 不动挂起动作——"保存并继续"依赖这一点。
func (a *App) saveAsDialog() {
	pick := a.pickSave
	if pick == nil {
		a.openPathDialog(pathModeSave)
		return
	}
	if a.picking {
		return
	}
	suggested := a.suggestedSavePath()
	a.picking = true
	go func() {
		path, err := pick(suggested)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.notifyErr("无法打开保存对话框：%s", humanError(err))
				a.openPathDialog(pathModeSave)
				return
			}
			if path == "" {
				// 用户取消：静默，同时放弃它背后的"新建/打开/关窗"，
				// 否则之后手动另存为会意外触发早先取消的动作。
				a.pendingAfterSave = nil
				return
			}
			a.saveAsPicked(path)
		})
	}()
}

// saveAsPicked 把文档写到系统对话框选中的路径（自动补 .wfp 后缀）。
//
// 系统对话框自己会问"是否覆盖"，所以这里不再二次确认（手动路径弹窗仍有 U-201 的确认）。
func (a *App) saveAsPicked(path string) {
	path = normalizeDocPath(path)
	// P-300：原生另存为同样要先提交检查器草稿——不然属性栏里刚敲的字
	// 会被"已保存"顺手丢掉（Dirty 还被清成 false）。
	if !a.flushInspectorDrafts() {
		a.pendingAfterSave = nil
		a.notifyErr("检查器里有未通过校验的输入，已暂不保存")
		return
	}
	if err := a.ctl.SaveAs(path); err != nil {
		// 写盘失败：这次"保存并继续"到此为止，挂起动作必须丢掉，
		// 否则下一次正常保存会替用户关窗/新建（U-102 / U-205）。
		a.pendingAfterSave = nil
		a.noteSaveError(humanSaveError(err))
		a.notifyErr("%s", a.LastSaveError())
		return
	}
	a.saveError.Set("")
	a.rememberRecent(path)
	a.discardDraft()
	a.notifyOK("%s %s", savedPrefix, path)
	a.migrateDiscovery(path)
	a.runPendingAfterSave()
}

// suggestedSavePath 是系统"另存为"对话框的预填路径。
func (a *App) suggestedSavePath() string {
	if cur := a.ctl.Path(); cur != "" {
		return cur
	}
	name := "untitled" + storage.ExtPrototype
	if wd, err := os.Getwd(); err == nil {
		return filepath.Join(wd, name)
	}
	return name
}

// rememberRecent 把刚打开/保存的文件放到"最近打开"最前面。
func (a *App) rememberRecent(path string) {
	if a.recents == nil {
		return
	}
	a.recentFiles = a.recents.add(a.recentFiles, path)
	a.bumpRecents()
}

// forgetRecent 从列表里移除一项（文件被删/移走时用）。
func (a *App) forgetRecent(path string) {
	if a.recents == nil {
		return
	}
	a.recentFiles = a.recents.remove(a.recentFiles, path)
	a.bumpRecents()
}

// openRecent 打开一条最近记录；文件不在了就说清楚并把它移出列表。
func (a *App) openRecent(path string) {
	if !fileExists(path) {
		a.forgetRecent(path)
		// 就地报错（U-101）：状态栏在弹层后面，被遮罩压暗后基本看不见。
		// 状态栏仍然说一句——读屏靠它播报，弹层里的文本不会被主动念出来。
		msg := fmt.Sprintf("文件已不存在，已从最近打开里移除：%s", shortenPath(path, 46))
		a.recentErr.Set(fmt.Sprintf("文件已不存在，已从列表移除：%s", shortenPath(path, 40)))
		a.notifyErr("%s", msg)
		return
	}
	a.recentErr.Set("")
	a.guardUnsaved(confirmOpen, func() {
		if err := a.openFile(path); err != nil {
			a.recentErr.Set(fmt.Sprintf("打开失败：%s", humanError(err)))
			a.notifyErr("打开失败：%s", humanError(err))
			return
		}
		a.recentOpen.Set(false)
		a.notifyOK("已打开 %s", filepath.Base(path))
	})
}

// pruneRecents 清掉已经不存在/已移动的记录。
func (a *App) pruneRecents() {
	kept := make([]string, 0, len(a.recentFiles))
	removed := 0
	for _, p := range a.recentFiles {
		if fileExists(p) {
			kept = append(kept, p)
			continue
		}
		removed++
	}
	a.recentFiles = a.recents.removeAll(kept)
	a.bumpRecents()
	if removed == 0 {
		a.notify("最近打开里没有失效项")
		return
	}
	a.notifyOK("已清理 %d 个失效的最近打开项", removed)
}

// showRecents 打开"最近打开"面板。
func (a *App) showRecents() {
	a.recentOpen.Set(true)
}

// recentRows 渲染最近打开列表（空白引导卡与面板共用）。
// limit 为 0 表示全部；withRemove 决定是否显示逐项"移除"按钮。
func (a *App) recentRows(limit int, withRemove bool) {
	list := a.recentFiles
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	if len(list) == 0 {
		ui.Text("还没有打开过文件").Style(descHint)
		return
	}
	for _, p := range list {
		path := p
		name, dir := recentLabel(path)
		missing := !fileExists(path)
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill), s.Gap(gapField))).Children(func() {
			link := ui.ButtonBase().
				Label("打开 " + name).
				Tooltip(path).
				Style(s.Of(
					s.Grow(1), s.MinWidth(0), s.Padding(gapTight, gapField), s.MinHeight(24), s.Radius(5),
					s.Background(s.Palette.Surface),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					s.Cursor(s.CursorPointer),
				)).
				OnClick(func() { a.openRecent(path) })
			link.Children(func() {
				ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0))).Children(func() {
					ui.Text(name).Style(s.Of(descBody, s.SingleLine(true)))
					label := dir
					if missing {
						label = "文件已不存在：" + dir
					}
					ui.Text(label).Style(s.Of(descHint, s.SingleLine(true)))
				})
			})
			if withRemove {
				ui.Button("移除").
					Style(compactButtonSty).
					OnClick(func() {
						a.forgetRecent(path)
						a.notifyOK("已从最近打开移除 %s", name)
					})
			}
		})
	}
}

// ── 检查器：定位（PlacementSpec）────────────────────────────────────────────

// 定位草稿的键。
const (
	pfWPct    = "w_pct"
	pfHPct    = "h_pct"
	pfWeight  = "weight"
	pfXPct    = "x_pct"
	pfYPct    = "y_pct"
	pfOffsetX = "offset_x"
	pfOffsetY = "offset_y"
	pfMinW    = "min_w"
	pfMinH    = "min_h"
	pfMaxW    = "max_w"
	pfMaxH    = "max_h"
)

// pctText 把可选的百分比渲染成输入框文本（nil = 空）。
func pctText(v *float64) string {
	if v == nil {
		return ""
	}
	return FormatNumber(*v)
}

// parsePct 解析可选的百分比：空串表示"不使用这个字段"。
func parsePct(s string) (*float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	v, err := ParseNumber(s)
	if err != nil {
		return nil, err
	}
	if v < 0 {
		return nil, errors.New("不能填负数")
	}
	return &v, nil
}

// commitPlacement 把定位草稿合成 PlacementSpec 提交（走命令总线，可撤销）。
func (a *App) commitPlacement() {
	snap := a.snap.Peek()
	if snap == nil || snap.Selected == "" {
		return
	}
	num := func(key, label string) (float64, bool) {
		v, err := ParseNumber(a.placementDrafts[key].Peek())
		if err != nil {
			a.setFieldError(key, label+"："+humanError(err))
			return 0, false
		}
		a.clearFieldError(key)
		return v, true
	}
	pct := func(key, label string) (*float64, bool) {
		v, err := parsePct(a.placementDrafts[key].Peek())
		if err != nil {
			a.setFieldError(key, label+"："+humanError(err))
			return nil, false
		}
		a.clearFieldError(key)
		return v, true
	}

	spec := &document.PlacementSpec{
		Position: a.placementPosition.Peek(),
		WMode:    a.placementWMode.Peek(),
		HMode:    a.placementHMode.Peek(),
		Anchor:   a.placementAnchor.Peek(),
	}
	if spec.Position == document.PlacementFlow && spec.WMode == document.SizeFixed &&
		spec.HMode == document.SizeFixed && spec.Anchor == "" &&
		a.allPlacementDraftsEmpty() {
		// 全空 = 没有定位：等价于"清除"。
		if _, err := a.ctl.ClearPlacement(snap.Selected); err != nil && err != ErrNoChange {
			a.notifyErr("定位未更新：%s", humanError(err))
		}
		return
	}

	ok := true
	if spec.WPct, ok = pct(pfWPct, "宽度百分比"); !ok {
		return
	}
	if spec.HPct, ok = pct(pfHPct, "高度百分比"); !ok {
		return
	}
	if spec.XPct, ok = pct(pfXPct, "X 百分比"); !ok {
		return
	}
	if spec.YPct, ok = pct(pfYPct, "Y 百分比"); !ok {
		return
	}
	if spec.Weight, ok = num(pfWeight, "权重"); !ok {
		return
	}
	if spec.OffsetX, ok = num(pfOffsetX, "X 偏移"); !ok {
		return
	}
	if spec.OffsetY, ok = num(pfOffsetY, "Y 偏移"); !ok {
		return
	}
	if spec.MinW, ok = num(pfMinW, "最小宽"); !ok {
		return
	}
	if spec.MinH, ok = num(pfMinH, "最小高"); !ok {
		return
	}
	if spec.MaxW, ok = num(pfMaxW, "最大宽"); !ok {
		return
	}
	if spec.MaxH, ok = num(pfMaxH, "最大高"); !ok {
		return
	}

	if _, err := a.ctl.SetPlacement(snap.Selected, spec); err != nil {
		if err == ErrNoChange {
			return
		}
		a.setFieldError(pfWeight, humanError(err))
		return
	}
	a.clearFieldErrors()
}

func (a *App) allPlacementDraftsEmpty() bool {
	for _, sig := range a.placementDrafts {
		if strings.TrimSpace(sig.Peek()) != "" && sig.Peek() != "0" {
			return false
		}
	}
	return true
}

// clearPlacementFromInspector 清掉当前部件的定位。
func (a *App) clearPlacementFromInspector() {
	snap := a.snap.Peek()
	if snap == nil || snap.Selected == "" {
		return
	}
	if _, err := a.ctl.ClearPlacement(snap.Selected); err != nil && err != ErrNoChange {
		a.notifyErr("定位未清除：%s", humanError(err))
		return
	}
	a.placementOpen.Set(false)
	a.notifyOK("已清除定位")
}
