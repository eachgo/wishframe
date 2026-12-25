package bridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
	"github.com/eachgo/wishframe/internal/render"
)

// Backend 是 Bridge 需要的最小后端能力。
//
// Live GUI 用 gui.Controller 的适配器实现（事务走同一份内存文档与撤销栈），
// Headless CLI 用「storage 读盘 + command.Bus」实现，两者共用同一套分发逻辑，
// 因此智能体看到的语义、错误码与回滚行为完全一致。
type Backend interface {
	// Bus 返回当前命令总线。
	Bus() *command.Bus
	// FilePath 返回当前文档的落地路径，未保存时为空。
	FilePath() string
	// Save 把当前文档写到 path（path 为空表示写回当前文件）。
	Save(path string) error
}

// AgentWriteGate 是可选能力：把"检查暂停 + 提交事务"做成一个原子动作。
//
// 只查 AgentPaused() 再提交有 TOCTOU：人类恰好在两步之间点下暂停，这次写入
// 仍然落地。实现方应当与暂停开关共用一把锁，让暂停等在这笔提交之后。
type AgentWriteGate interface {
	// WithAgentWrite 在未暂停时执行 fn；暂停时返回 ErrAgentPaused。
	WithAgentWrite(fn func() error) error
}

// LiveRasterizer 是可选能力：把一页线框离屏栅格化成 PNG。
//
// 只有 GUI 后端实现它——栅格化要 mygo 的绘制与文字后端，那是 GUI 进程里才
// 有的东西。无头模式（CLI / MCP over .wfp）不实现，page.snapshot 会明确告诉
// 调用方"这里只有 SVG"。
type LiveRasterizer interface {
	// SnapshotPNG 按 scale 倍率渲染 pageID 那一页，返回 PNG 字节与像素尺寸。
	// 实现必须不改变任何用户可见状态（当前页、选区、滚轮缩放）。
	SnapshotPNG(ctx context.Context, pageID string, scale float64) (pngBytes []byte, width, height int, err error)
}

// 快照格式与倍率的取值边界。
const (
	SnapshotFormatSVG = "svg"
	SnapshotFormatPNG = "png"
	// SnapshotMinScale / SnapshotMaxScale 是 png 倍率的闭区间。
	SnapshotMinScale = 0.5
	SnapshotMaxScale = 3.0
)

// ErrRasterizerUnavailableMsg 是"要 PNG 但没有栅格化后端"时的提示。
const ErrRasterizerUnavailableMsg = "PNG 快照需要运行中的 Wishframe 窗口（离屏栅格化在 GUI 进程里）" +
	"；无头/离线模式请用 format=\"svg\"，或先 `wf --gui` 打开文档再要 PNG"

// ErrAgentPausedMsg 是暂停期间拒绝写入的错误文案（GUI 与 CLI 共用同一句）。
const ErrAgentPausedMsg = "人类已在 Wishframe 中暂停接收智能体改动（读取接口仍然可用）"

// ErrAgentPaused 是同一句话的 error 形式：供 AgentWriteGate 的实现返回、
// 调用方用 errors.Is 判断（暂停不是"提交失败"，不该走回滚错误码）。
var ErrAgentPaused = errors.New(ErrAgentPausedMsg)

// Handler 把 JSON-RPC 请求分发到 document / command 的原语上。
// 它不持有可变状态，可以安全地被多个 HTTP 处理协程并发调用。
type Handler struct {
	backend Backend
	// kits 是自定义控件集的全局库。零值时按需在 kit.DefaultDir() 上创建，
	// 因此 `WISHFRAME_KIT_DIR` 在进程启动后设置也能生效（测试与 CLI 都靠它）。
	kits *kit.Store
}

// NewHandler 以给定后端创建分发器。
func NewHandler(b Backend) *Handler { return &Handler{backend: b} }

// NewHandlerWithKits 以指定控件集库创建分发器（测试与自定义部署用）。
func NewHandlerWithKits(b Backend, kits *kit.Store) *Handler {
	return &Handler{backend: b, kits: kits}
}

// kitsStore 返回控件集库：优先注入的那个，否则按 DefaultDir 现取。
func (h *Handler) kitsStore() *kit.Store {
	if h.kits != nil {
		return h.kits
	}
	return kit.NewStore(kit.DefaultDir())
}

// Backend 返回分发器使用的后端。
func (h *Handler) Backend() Backend { return h.backend }

// Handle 处理一个请求并返回响应。它绝不 panic，也绝不返回 Result 与 Error
// 并存的对象：调用方据此可以只检查 Response.Error。
func (h *Handler) Handle(req Request) Response {
	resp := Response{JSONRPC: JSONRPCVersion, ID: req.ID}
	if req.JSONRPC != "" && req.JSONRPC != JSONRPCVersion {
		resp.Error = newError(CodeInvalidRequest, nil,
			"unsupported jsonrpc version %q, want %q", req.JSONRPC, JSONRPCVersion)
		return resp
	}
	if strings.TrimSpace(req.Method) == "" {
		resp.Error = invalidParams("method is required")
		return resp
	}
	result, rerr := h.dispatch(req)
	if rerr != nil {
		resp.Error = rerr
		return resp
	}
	resp.Result = result
	return resp
}

func (h *Handler) dispatch(req Request) (any, *RPCError) {
	switch req.Method {
	case MethodPing:
		return h.ping()
	case MethodSummary:
		return h.summary()
	case MethodTree:
		return h.tree(req.Params)
	case MethodInspect:
		return h.inspect(req.Params)
	case MethodDiff:
		return h.diff(req.Params)
	case MethodApply:
		return h.apply(req.Params)
	case MethodSave:
		return h.save(req.Params)
	case MethodAnnotations:
		return h.annotations(req.Params)
	case MethodCheck:
		return h.check(req.Params)
	case MethodSnapshot:
		return h.snapshot(req.Params)
	case MethodPreview:
		return h.preview(req.Params)
	case MethodSearch:
		return h.search(req.Params)
	case MethodUndo:
		return h.undo()
	case MethodRedo:
		return h.redo()
	case MethodKitList:
		return h.kitList(req.Params)
	case MethodKitGet:
		return h.kitGet(req.Params)
	case MethodKitSave:
		return h.kitSave(req.Params)
	case MethodKitStamp:
		return h.kitStamp(req.Params)
	case MethodKitDelete:
		return h.kitDelete(req.Params)
	case MethodFlow:
		return h.flow(req.Params)
	case MethodExportHTML:
		return h.exportHTML(req.Params)
	default:
		return nil, newError(CodeMethodNotFound, &ErrorData{Method: req.Method},
			"unknown method %q", req.Method)
	}
}

// defaultOpPage 给"没写 page_id"的 op 补上唯一的那一页。
//
// 只有文档**恰好一页**时才补：此时"哪一页"没有歧义，而智能体在空白原型上
// 写第一条 add_node 时几乎总是忘掉 page_id——让它因为一个纯格式问题失败，
// 是把人卡在第一步，学不到任何关于工具的东西。多页文档仍然必须显式指定
// （引擎的校验不变，`command` 层的 add_node requires page_id 依旧生效）。
func defaultOpPage(doc *document.Document, ops []command.Op) []command.Op {
	if doc == nil || len(doc.Pages) != 1 {
		return ops
	}
	id := doc.Pages[0].ID
	filled := make([]command.Op, len(ops))
	copy(filled, ops)
	for i := range filled {
		if filled[i].PageID == "" {
			filled[i].PageID = id
		}
	}
	return filled
}

// ── 各方法实现 ──────────────────────────────────────────────────────────────

func (h *Handler) ping() (any, *RPCError) {
	return PingResult{
		PID:      pid(),
		Revision: h.backend.Bus().Revision(),
		FilePath: h.backend.FilePath(),
		Version:  version,
	}, nil
}

func (h *Handler) summary() (any, *RPCError) {
	return document.BuildSummary(h.backend.Bus().Document()), nil
}

func (h *Handler) tree(raw json.RawMessage) (any, *RPCError) {
	var p TreeParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	doc := h.backend.Bus().Document()
	// 搜索模式：不返回树，而是跨节点/跨页的命中列表。
	if q := strings.TrimSpace(p.Query); q != "" {
		var ids []string
		if strings.TrimSpace(p.Page) != "" {
			page, rerr := resolvePage(doc, p.Page)
			if rerr != nil {
				return nil, rerr
			}
			ids = []string{page.ID}
		}
		return SearchNodes(doc, ids, q), nil
	}
	page, rerr := resolvePage(doc, p.Page)
	if rerr != nil {
		return nil, rerr
	}
	return document.BuildPageTree(page, doc.Annotations), nil
}

func (h *Handler) inspect(raw json.RawMessage) (any, *RPCError) {
	var p InspectParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Target) == "" {
		return nil, invalidParams("node.inspect requires \"target\" (a node id or name)")
	}
	doc := h.backend.Bus().Document()
	// page 为空时按工具描述"Defaults to all pages"来：遍历全部页面找 target，
	// 唯一命中就用它；多页同名时明确报错并列出候选，而不是悄悄只看第一页。
	page, node, rerr := findInspectTarget(doc, p.Page, p.Target)
	if rerr != nil {
		return nil, rerr
	}

	out := InspectResult{
		PageID:      page.ID,
		NodeID:      node.ID,
		SpatialHint: document.SpatialHint(node.Rect, page.Viewport),
		Node:        node,
		Placement:   node.Placement.Clone(),
	}
	// 自动布局容器下的部件"声明位置"与"最终落点"可以不同，把计算结果一并给出；
	// 方位标签同样基于实际落点，否则百分比/锚点定位的部件会被描述错。
	computed, ok := document.ComputePageLayout(page)[node.ID]
	if ok {
		abs := computed
		out.AbsRect = &abs
		if !computed.Equal(node.Rect) {
			out.ComputedRect = &computed
		}
		out.SpatialHint = document.SpatialHint(computed, page.Viewport)
	}
	if parent, ok := page.FindParent(node.ID); ok && parent != nil {
		out.ParentID = parent.ID
		out.ParentName = parent.Name
	}
	for i := range doc.Annotations {
		if doc.Annotations[i].Target.NodeID == node.ID {
			out.Annotations = append(out.Annotations, doc.Annotations[i])
		}
	}
	out.ActiveState = node.ActiveState
	out.States = document.StateSummaries(node.States, node.ActiveState)
	return out, nil
}

func (h *Handler) diff(raw json.RawMessage) (any, *RPCError) {
	var p DiffParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	diff, err := h.backend.Bus().DiffSince(p.SinceRevision)
	if err != nil {
		reason := err.Error()
		// 修订号超前是调用方写错了；落后于保留窗口则需要回退到全量读取。
		if strings.Contains(reason, "ahead of current revision") {
			return nil, newError(CodeInvalidParams, &ErrorData{Method: MethodDiff, Reason: reason},
				"since_revision is ahead of the current revision")
		}
		return nil, newError(CodeNotFound, &ErrorData{Method: MethodDiff, Reason: reason},
			"no snapshot for since_revision")
	}
	return diff, nil
}

func (h *Handler) apply(raw json.RawMessage) (any, *RPCError) {
	var p ApplyParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Ops) == 0 {
		return nil, invalidParams("tx.apply requires at least one op")
	}
	// 人类按下"暂停接收"时，写入直接拒绝并说明原因；读取接口不受影响。
	var result command.Event
	submit := func() error {
		// 作者强制为 agent：智能体的每一次批量修改在人类撤销栈里都是可识别的原子条目。
		ops := defaultOpPage(h.backend.Bus().Document(), p.Ops)
		ev, applyErr := h.backend.Bus().Apply(command.Transaction{
			Author:  document.AuthorAgent,
			Summary: p.Summary,
			Ops:     ops,
		})
		if applyErr != nil {
			return applyErr
		}
		result = ev
		return nil
	}

	// 只有一条门控：实现了 AgentWriteGate 的后端（GUI）把"检查暂停 + 提交"
	// 做成一个原子动作。没有这条能力就直开——没有人守着暂停开关。
	var err error
	if gate, ok := h.backend.(AgentWriteGate); ok {
		if gateErr := gate.WithAgentWrite(submit); gateErr != nil {
			if errors.Is(gateErr, ErrAgentPaused) {
				return nil, newError(CodeUnavailable, nil, ErrAgentPausedMsg)
			}
			err = gateErr
		}
	} else {
		err = submit()
	}
	if err != nil {
		return nil, applyError(err)
	}
	return result, nil
}

func (h *Handler) save(raw json.RawMessage) (any, *RPCError) {
	var p SaveParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	path := strings.TrimSpace(p.Path)
	cur := h.backend.FilePath()
	// Live 模式下只有 GUI 是"写盘的主人"：请求指定路径就等于让智能体用人类的
	// 进程写任意文件（而且发现文件里的 FilePath 会与磁盘脱节）。判定条件是
	// **只要给了 path 且它不是当前文件**，包括"当前还没有文件"（空白文档）——
	// 否则空会话里一个 path 就能让 GUI 走 SaveAs，绕过这条约束。
	// 无头模式没有 GUI 可代劳：`--file` 已经给定当前文件，省略 path 就写回它。
	if h.liveMode() && path != "" && (cur == "" || !samePath(path, cur)) {
		owned := "no file is open yet"
		if cur != "" {
			owned = fmt.Sprintf("the GUI owns %q", cur)
		}
		return nil, invalidParams("doc.save cannot write another path in Live mode: %s; "+
			"save first (no path) or use \"save as\" in the desktop app", owned)
	}
	if path == "" {
		path = cur
	}
	if path == "" {
		return nil, unavailable("no file path: pass \"path\" or save the document in the GUI first")
	}
	// 修订号在写盘之前取：这是"将要落盘的那份内容"的版本。写盘之后再读
	// Bus().Revision() 可能撞上并发提交，返回一个比文件新的数字。
	rev := h.backend.Bus().Revision()
	if err := h.backend.Save(path); err != nil {
		return nil, newError(CodeInternalError, &ErrorData{Method: MethodSave, Reason: err.Error()},
			"save failed")
	}
	return SaveResult{Path: path, Revision: rev}, nil
}

// annotations 列出文档里的批注，可按页面 / 分类 / 状态过滤。
func (h *Handler) annotations(raw json.RawMessage) (any, *RPCError) {
	var p AnnotationsParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	doc := h.backend.Bus().Document()
	out := AnnotationsResult{Annotations: []document.Annotation{}}

	pageID := ""
	if strings.TrimSpace(p.Page) != "" {
		page, rerr := resolvePage(doc, p.Page)
		if rerr != nil {
			return nil, rerr
		}
		pageID = page.ID
		out.PageID = pageID
	}
	if p.Kind != "" && !document.AnnotationKind(p.Kind).Valid() {
		return nil, invalidParams("unknown annotation kind %q", p.Kind)
	}
	if p.Status != "" && !document.AnnotationStatus(p.Status).Valid() {
		return nil, invalidParams("unknown annotation status %q", p.Status)
	}
	for _, a := range doc.Annotations {
		if pageID != "" {
			// 页面过滤：只保留钉在该页节点上或钉在该页坐标上的批注。
			onPage := a.Target.PageID == pageID
			if !onPage && a.Target.NodeID != "" {
				if page, ok := doc.FindPage(pageID); ok {
					_, onPage = page.FindNode(a.Target.NodeID)
				}
			}
			if !onPage {
				continue
			}
		}
		if p.Kind != "" && string(a.Kind) != p.Kind {
			continue
		}
		if p.Status != "" && string(a.Status) != p.Status {
			continue
		}
		out.Annotations = append(out.Annotations, a)
	}
	out.Count = len(out.Annotations)
	return out, nil
}

// check 做几何与文本体检（纯 Go，与 GUI/CLI 同一套逻辑）。
//
// 返回形态只有一种：按页分组的 CheckSet——指定单页时 Pages 里只有那一页。
func (h *Handler) check(raw json.RawMessage) (any, *RPCError) {
	var p CheckParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	doc := h.backend.Bus().Document()

	// **只有一种返回形状**：按页分组的 CheckSet。
	//
	// 早先"指定单页回 CheckReport、其余回 CheckSet"逼得每个调用方按自己的参数
	// 去猜形状，猜错就解出一份空报告（还返回退出码 0）。现在固定成集合：
	// 单页请求就是 len(Pages)==1 的集合，errors/warnings 同步汇总。
	ids := p.Pages
	if p.Page != "" {
		page, rerr := resolvePage(doc, p.Page)
		if rerr != nil {
			return nil, rerr
		}
		ids = append([]string{page.ID}, ids...)
	}
	set, err := document.CheckPages(doc, ids)
	if err != nil {
		return nil, notFound("%s", err.Error())
	}
	if set.Pages == nil {
		set.Pages = []document.CheckReport{}
	}
	return set, nil
}

// search 在 name / label / text / placeholder / items 里做子串搜索。
//
// 独立成方法（而不是 page.tree 的一个参数）：tree 只该回树，搜索只该回命中，
// 两种返回形状塞进一个方法会让调用方先猜再用。
func (h *Handler) search(raw json.RawMessage) (any, *RPCError) {
	var p SearchParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(p.Query)
	if query == "" {
		return nil, invalidParams("doc.search requires \"query\"")
	}
	doc := h.backend.Bus().Document()
	var ids []string
	if strings.TrimSpace(p.Page) != "" {
		page, rerr := resolvePage(doc, p.Page)
		if rerr != nil {
			return nil, rerr
		}
		ids = []string{page.ID}
	}
	return SearchNodes(doc, ids, query), nil
}

// undo / redo 让智能体走人类的同一个撤销栈，作者记为 agent。
//
// 与 tx.apply 共用同一道 AgentWriteGate：人类点了"暂停接收改动"时，
// 智能体的撤销/重做同样被拒——否则暂停就形同虚设。
func (h *Handler) undo() (any, *RPCError) { return h.historyOp(true) }

func (h *Handler) redo() (any, *RPCError) { return h.historyOp(false) }

func (h *Handler) historyOp(undo bool) (any, *RPCError) {
	var result command.Event
	var err error
	run := func() error {
		if undo {
			result, err = h.backend.Bus().UndoAs(document.AuthorAgent)
		} else {
			result, err = h.backend.Bus().RedoAs(document.AuthorAgent)
		}
		return err
	}

	if gate, ok := h.backend.(AgentWriteGate); ok {
		if gateErr := gate.WithAgentWrite(run); gateErr != nil {
			if errors.Is(gateErr, ErrAgentPaused) {
				return nil, newError(CodeUnavailable, nil, ErrAgentPausedMsg)
			}
			err = gateErr
		}
	} else {
		err = run()
	}

	switch {
	case err == nil:
		return result, nil
	case errors.Is(err, command.ErrNothingToUndo):
		return nil, newError(CodeUnavailable,
			&ErrorData{Method: MethodUndo, Reason: err.Error()},
			"nothing to undo: the undo stack is empty (headless mode keeps no history; "+
				"undo/redo only works against a running GUI)")
	case errors.Is(err, command.ErrNothingToRedo):
		return nil, newError(CodeUnavailable,
			&ErrorData{Method: MethodRedo, Reason: err.Error()},
			"nothing to redo: the redo stack is empty")
	default:
		return nil, newError(CodeInternalError, &ErrorData{Reason: err.Error()},
			"undo failed: %s", err)
	}
}

// preview 在文档副本上试跑事务：不写盘、不推送、不进历史栈。
func (h *Handler) preview(raw json.RawMessage) (any, *RPCError) {
	var p PreviewParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Ops) == 0 {
		return nil, invalidParams("tx.preview requires at least one op")
	}
	if strings.TrimSpace(p.Summary) == "" {
		return nil, invalidParams("tx.preview requires a summary")
	}
	doc := h.backend.Bus().Document()
	// 在副本上跑：NewBus 拿到的就是克隆后的文档，真实总线完全不受影响。
	tmp := command.NewBus(doc.Clone())
	ev, err := tmp.Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: p.Summary,
		Ops:     defaultOpPage(tmp.Document(), p.Ops),
	})
	if err != nil {
		// 预检的"失败"本身就是要报告的结果：用 Valid=false 说清楚，
		// 而不是抛 RPC 错误，这样调用方仍能拿到当前修订号。
		return PreviewResult{
			DryRun:   true,
			Valid:    false,
			Error:    applyError(err).Error(),
			Revision: doc.Revision,
		}, nil
	}
	out := PreviewResult{DryRun: true, Event: ev, Revision: ev.Revision, Valid: true}
	out.LayoutNotes = placementNotes(tmp.Document(), ev.ChangedNodeIDs)
	if p.Check {
		set := document.CheckPagesUnknown(tmp.Document(), affectedPages(ev))
		out.Check = &set
	}
	return out, nil
}

// affectedPages 返回本次事务涉及的页面 ID（去重，按出现顺序）：
// 每个 op 的 PageID，加上 add_page 新建页面的名称（它此时已是合法 page_id）。
func affectedPages(ev command.Event) []string {
	ids := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	add := func(id string) {
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, n := range ev.Diff.AddedNodes {
		add(n.PageID)
	}
	for _, n := range ev.Diff.ChangedNodes {
		add(n.PageID)
	}
	for _, n := range ev.Diff.RemovedNodes {
		add(n.PageID)
	}
	return ids
}

// snapshot 把一页渲染成自包含 SVG 线框快照（纯 Go，零 GUI 依赖）。
func (h *Handler) snapshot(raw json.RawMessage) (any, *RPCError) {
	var p SnapshotParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	doc := h.backend.Bus().Document()
	page, rerr := resolvePage(doc, p.Page)
	if rerr != nil {
		return nil, rerr
	}

	format, scale, rerr := snapshotFormat(p.Format, p.Scale)
	if rerr != nil {
		return nil, rerr
	}

	stateName := strings.TrimSpace(p.State)
	if stateName != "" {
		// 只读预览某个页面状态（P2-3）：在克隆页上改 ActiveState，不动文档。
		if format == SnapshotFormatPNG {
			return nil, invalidParams("page.snapshot format=png does not support \"state\"; use format=svg or set the state in the document")
		}
		withState, ok := pageWithState(page, stateName)
		if !ok {
			return nil, invalidParams("unknown state %q on page %q (available: %s)",
				stateName, page.Name, strings.Join(pageStateNames(page), ", "))
		}
		page = withState
	}

	if format == SnapshotFormatPNG {
		return h.snapshotPNG(page.ID, scale)
	}

	opts := render.DefaultOptions()
	opts.Annotations = p.Annotations
	svg := render.PageSVG(page, doc.Annotations, opts)
	out := SnapshotResult{
		PageID: page.ID,
		Width:  page.Viewport.W + opts.Margin*2,
		Height: page.Viewport.H + opts.Margin*2,
		Bytes:  len(svg),
		Format: SnapshotFormatSVG,
		State:  stateName,
	}
	if p.Inline {
		out.SVG = svg
	}
	return out, nil
}

// pageWithState 返回一份把页面状态临时切到 name 的页面副本。
//
// 页面级状态在 page.States 里；也接受写在根容器上的状态（兼容旧文档）。
// 找不到时返回 false，调用方给出"可用状态"清单。
func pageWithState(page *document.Page, name string) (*document.Page, bool) {
	if page == nil {
		return nil, false
	}
	for _, st := range page.States {
		if st.Name == name {
			cp := *page
			cp.ActiveState = name
			return &cp, true
		}
	}
	if page.Root != nil {
		for _, st := range page.Root.States {
			if st.Name == name {
				cp := *page
				root := *page.Root
				root.ActiveState = name
				cp.Root = &root
				return &cp, true
			}
		}
	}
	return nil, false
}

// pageStateNames 列出某页可选的页面状态名（错误提示用）。
func pageStateNames(page *document.Page) []string {
	var out []string
	if page == nil {
		return out
	}
	for _, st := range page.States {
		out = append(out, st.Name)
	}
	if page.Root != nil {
		for _, st := range page.Root.States {
			out = append(out, st.Name)
		}
	}
	if len(out) == 0 {
		return []string{"（没有定义状态）"}
	}
	return out
}

// snapshotFormat 归一化并校验 format/scale。
//
// 空串是 svg（旧调用方一个字段都不传）。PNG 的倍率必须在
// [SnapshotMinScale, SnapshotMaxScale] 里，NaN/Inf 一律当参数错误——它们
// 会一路传到像素尺寸上，最后变成"make([]image, NaN)"这种难以追查的崩溃。
func snapshotFormat(format string, scale float64) (string, float64, *RPCError) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", SnapshotFormatSVG:
		return SnapshotFormatSVG, 1, nil
	case SnapshotFormatPNG:
	default:
		return "", 0, newError(CodeInvalidParams, nil,
			"format must be \"svg\" or \"png\"")
	}
	if scale == 0 {
		scale = 1
	}
	if math.IsNaN(scale) || math.IsInf(scale, 0) ||
		scale < SnapshotMinScale || scale > SnapshotMaxScale {
		return "", 0, invalidParams("scale must be a number between %g and %g",
			SnapshotMinScale, SnapshotMaxScale)
	}
	return SnapshotFormatPNG, scale, nil
}

// snapshotPNG 走注入的栅格化后端。
func (h *Handler) snapshotPNG(pageID string, scale float64) (any, *RPCError) {
	rz, ok := h.backend.(LiveRasterizer)
	if !ok {
		return nil, unavailable("%s", ErrRasterizerUnavailableMsg)
	}
	png, w, hh, err := rz.SnapshotPNG(context.Background(), pageID, scale)
	if err != nil {
		return nil, unavailable("rasterize page: %s", err.Error())
	}
	return SnapshotResult{
		PageID:    pageID,
		Width:     float64(w),
		Height:    float64(hh),
		Bytes:     len(png),
		Format:    SnapshotFormatPNG,
		WidthPx:   w,
		HeightPx:  hh,
		Scale:     scale,
		PNGBase64: base64.StdEncoding.EncodeToString(png),
	}, nil
}

// ── 离线 HTML 演示导出（M6.2） ──────────────────────────────────────────────

// exportHTML 只读：把当前文档导出成自包含的离线 HTML（不写盘，写盘归调用方）。
func (h *Handler) exportHTML(raw json.RawMessage) (any, *RPCError) {
	var p ExportHTMLParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	annotations := true
	if p.Annotations != nil {
		annotations = *p.Annotations
	}
	doc := h.backend.Bus().Document()
	res := render.DocumentHTML(doc, render.HTMLOptions{IncludeAnnotations: annotations})
	title := doc.Meta.Title
	if title == "" {
		title = "Wishframe 原型演示"
	}
	return ExportHTMLResult{
		HTML: res.HTML, Title: title,
		PageCount: res.PageCount, HotspotCount: res.HotspotCount,
	}, nil
}

// ── 页面流（M5.5 Wave 2） ───────────────────────────────────────────────────

// flow 返回页面流转图：从 link_page 纯推导，不读也不写任何持久化字段。
func (h *Handler) flow(raw json.RawMessage) (any, *RPCError) {
	var p FlowParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(p.Format))
	switch format {
	case "", "json", "mermaid":
	default:
		return nil, invalidParams(`format must be "json" or "mermaid"`)
	}
	doc := h.backend.Bus().Document()
	graph := document.BuildFlow(doc)
	pageID := ""
	if strings.TrimSpace(p.Page) != "" {
		page, rerr := resolvePage(doc, p.Page)
		if rerr != nil {
			return nil, rerr
		}
		pageID = page.ID
		graph = graph.FilterFlow(pageID)
	}
	if format == "mermaid" {
		return FlowResult{Format: "mermaid", Page: pageID, Text: graph.Mermaid()}, nil
	}
	return FlowResult{Format: "json", Page: pageID, Graph: &graph}, nil
}

// ── 自定义控件集（M5.5） ────────────────────────────────────────────────────

// kitList 列出全局库里的控件集（可选只列一个）。
func (h *Handler) kitList(raw json.RawMessage) (any, *RPCError) {
	var p KitListParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	store := h.kitsStore()
	var kits []kit.KitSummary
	if strings.TrimSpace(p.KitID) != "" {
		k, err := store.Get(p.KitID)
		if err != nil {
			return nil, kitError(err)
		}
		kits = []kit.KitSummary{k.Summary()}
	} else {
		list, err := store.List()
		if err != nil {
			return nil, newError(CodeInternalError, nil, "list kits: %s", err.Error())
		}
		kits = list
	}
	if kits == nil {
		kits = []kit.KitSummary{}
	}
	return KitListResult{Dir: store.Dir(), Count: len(kits), Kits: kits}, nil
}

// kitGet 返回一个控件集的完整内容（含子树）。
func (h *Handler) kitGet(raw json.RawMessage) (any, *RPCError) {
	var p KitGetParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.KitID) == "" {
		return nil, invalidParams(`kit.get requires "kit_id"`)
	}
	k, err := h.kitsStore().Get(p.KitID)
	if err != nil {
		return nil, kitError(err)
	}
	return k, nil
}

// kitSave 把画布上的节点（或直接给的子树）沉淀成自定义控件。
func (h *Handler) kitSave(raw json.RawMessage) (any, *RPCError) {
	var p KitSaveParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, invalidParams(`kit.save requires "name"`)
	}
	meta := kit.StencilMeta{
		ID:          strings.TrimSpace(p.StencilID),
		Name:        name,
		Description: p.Description,
		Tags:        p.Tags,
	}

	var st kit.Stencil
	var err error
	switch {
	case len(p.Nodes) > 0:
		// 智能体自己造的组合：同样归零、同样净化。
		st, err = kit.ExtractStencilFromNodes(p.Nodes, meta)
	case len(p.NodeIDs) > 0:
		doc := h.backend.Bus().Document()
		page, rerr := resolvePage(doc, p.Page)
		if rerr != nil {
			return nil, rerr
		}
		if verr := kit.ValidateNodeOwnership(page, p.NodeIDs); verr != nil {
			return nil, notFound("%s", verr.Error())
		}
		st, err = kit.ExtractStencil(page, p.NodeIDs, meta)
	default:
		return nil, invalidParams(`kit.save needs either "node_ids" (with an optional "page") or "nodes"`)
	}
	if err != nil {
		return nil, invalidParams("%s", err.Error())
	}

	kitID := strings.TrimSpace(p.KitID)
	if kitID == "" {
		kitID = kit.DefaultKitID
	}
	kitName := strings.TrimSpace(p.KitName)
	if kitName == "" && kitID == kit.DefaultKitID {
		kitName = kit.DefaultKitName
	}
	k, err := h.kitsStore().UpsertStencil(kitID, kitName, st)
	if err != nil {
		return nil, kitError(err)
	}
	return map[string]any{
		"kit_id":     k.ID,
		"kit_name":   k.Name,
		"kit_dir":    h.kitsStore().Dir(),
		"stencil":    st.Summary(k.ID),
		"kit_count":  len(k.Items),
		"updated_at": k.UpdatedAt,
	}, nil
}

// kitStamp 把一个自定义控件整组放到画布上：单笔事务，作者强制为 agent。
func (h *Handler) kitStamp(raw json.RawMessage) (any, *RPCError) {
	var p KitStampParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.StencilID) == "" {
		return nil, invalidParams(`kit.stamp requires "stencil_id"`)
	}
	store := h.kitsStore()
	k, st, err := store.FindStencil(strings.TrimSpace(p.KitID), p.StencilID)
	if err != nil {
		return nil, kitError(err)
	}

	doc := h.backend.Bus().Document()
	page, rerr := resolvePage(doc, p.Page)
	if rerr != nil {
		return nil, rerr
	}
	parentID := strings.TrimSpace(p.ParentID)
	parent := page.Root
	if parentID != "" {
		node, ok := page.FindNode(parentID)
		if !ok {
			return nil, notFound("unknown parent %q", parentID)
		}
		if !node.Kind.Valid() || !document.HostsChildren(node.Kind) {
			return nil, invalidParams("parent %q cannot host children", parentID)
		}
		parent = node
	}
	offsetX, offsetY := p.X, p.Y
	if offsetX == 0 && offsetY == 0 {
		// 没给坐标就放在父容器里一个空位（与 GUI 的插入行为一致）。
		offsetX, offsetY = freeSpot(parent, st.Width, st.Height)
	}

	nodes, err := kit.Instantiate(doc, page, st, offsetX, offsetY)
	if err != nil {
		return nil, invalidParams("%s", err.Error())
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
	var created []string
	for _, n := range nodes {
		document.WalkNodes(n, func(node *document.Node) bool {
			created = append(created, node.ID)
			return true
		})
	}
	result := KitStampResult{KitID: k.ID, StencilID: st.ID, CreatedIDs: created}
	submit := func() error {
		ev, applyErr := h.backend.Bus().Apply(command.Transaction{
			Author:  document.AuthorAgent,
			Summary: "放置控件: " + st.Name,
			Ops:     ops,
		})
		if applyErr != nil {
			return applyErr
		}
		result.Revision = ev.Revision
		result.LayoutNotes = placementNotes(h.backend.Bus().Document(), ev.ChangedNodeIDs)
		return nil
	}
	var err2 error
	if gate, ok := h.backend.(AgentWriteGate); ok {
		if gateErr := gate.WithAgentWrite(submit); gateErr != nil {
			if errors.Is(gateErr, ErrAgentPaused) {
				return nil, newError(CodeUnavailable, nil, ErrAgentPausedMsg)
			}
			err2 = gateErr
		}
	} else {
		err2 = submit()
	}
	if err2 != nil {
		return nil, applyError(err2)
	}
	for _, n := range nodes {
		result.TopIDs = append(result.TopIDs, n.ID)
	}
	return result, nil
}

// kitDelete 删除一个控件（给了 stencil_id）或整个控件集。
func (h *Handler) kitDelete(raw json.RawMessage) (any, *RPCError) {
	var p KitDeleteParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	kitID := strings.TrimSpace(p.KitID)
	if kitID == "" {
		return nil, invalidParams(`kit.delete requires "kit_id"`)
	}
	store := h.kitsStore()
	if sid := strings.TrimSpace(p.StencilID); sid != "" {
		if err := store.DeleteStencil(kitID, sid); err != nil {
			return nil, kitError(err)
		}
		return map[string]any{"kit_id": kitID, "stencil_id": sid, "deleted": "stencil"}, nil
	}
	if err := store.DeleteKit(kitID); err != nil {
		return nil, kitError(err)
	}
	return map[string]any{"kit_id": kitID, "deleted": "kit"}, nil
}

// freeSpot 在父容器里挑一个尽量不压住已有兄弟的落点。
//
// 与 GUI 的插入行为同源（先叠在已有内容下方、再试右侧、最后左上角级联错开），
// 但这里是纯坐标计算，因此 Bridge / CLI / MCP 都能用，不必依赖 GUI。
func freeSpot(parent *document.Node, w, h float64) (float64, float64) {
	const pad, gap, cascade = 12.0, 8.0, 18.0
	if parent == nil {
		return pad, pad
	}
	left := parent.Rect.X + pad
	top := parent.Rect.Y + pad
	right, bottom := left, top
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
	if y := bottom + gap; y+h <= limitY {
		return left, y
	}
	if x := right + gap; x+w <= limitX {
		return x, top
	}
	x := left + float64(len(parent.Children)%6)*cascade
	y := top + float64(len(parent.Children)%3)*cascade
	if x+w > limitX {
		x = math.Max(limitX-w, parent.Rect.X)
	}
	if y+h > limitY {
		y = math.Max(limitY-h, parent.Rect.Y)
	}
	return x, y
}

// kitError 把控件集错误翻译成协议错误码。
func kitError(err error) *RPCError {
	switch {
	case errors.Is(err, kit.ErrKitNotFound):
		return notFound("no such kit")
	case errors.Is(err, kit.ErrStencilNotFound):
		return notFound("no such stencil in this kit")
	case errors.Is(err, kit.ErrKitExists):
		return newError(CodeRollback, &ErrorData{Reason: err.Error()},
			"a kit with this id already exists; pass force to overwrite")
	case errors.Is(err, kit.ErrTargetExists):
		return newError(CodeRollback, &ErrorData{Reason: err.Error()},
			"the target file already exists; pass force to overwrite")
	case errors.Is(err, kit.ErrKitTooLarge):
		return invalidParams("%s", err.Error())
	default:
		return newError(CodeInternalError, &ErrorData{Reason: err.Error()}, "kit operation failed")
	}
}

// ── 辅助 ────────────────────────────────────────────────────────────────────

// decodeParams 解码可选参数：缺省或 null 视为空参数。
func decodeParams(raw json.RawMessage, into any) *RPCError {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	// 严格解码：未知字段必须报错，不能静默丢弃。
	//
	// encoding/json 默认把结构体里没有的键直接忽略，于是 `{"summary":"x",
	// "colour":"red"}` 看起来"成功了"，调用方却以为它生效了。NodeProps 自己有
	// 严格的 UnmarshalJSON，但 node / op / 参数这一层没有——这里统一兜住。
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return newError(CodeInvalidParams, &ErrorData{Reason: err.Error()},
			"invalid params: %s", unknownFieldHint(err))
	}
	return nil
}

// unknownFieldHint 把 encoding/json 的"unknown field"错误说得更可操作。
//
// 原文是 `json: unknown field "colour"`，对智能体足够，但补一句"去看
// wishframe_schema"能省掉一次试错。
func unknownFieldHint(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "unknown field") {
		return msg + " (check wf schema / wishframe_schema for the valid fields)"
	}
	return msg
}

// resolvePage 按 ID 或语义名解析页面；want 为空时取文档首页。
// placementNotes 提示"声明的 rect 与最终落点不一致"的节点。
//
// 带 anchor（或 x_pct / y_pct）的节点，rect.x / rect.y 只是声明；真正的位置由
// 父容器 9 点锚点 + 偏移算出。智能体常常直接拿 rect 去推算子节点坐标，于是
// 画出"看着偏了一截"的东西。预检时把这些节点点名，并明确提示读 abs_rect。
func placementNotes(doc *document.Document, nodeIDs []string) []string {
	if doc == nil || len(nodeIDs) == 0 {
		return nil
	}
	var notes []string
	layouts := make(map[string]map[string]document.Rect)
	for _, id := range nodeIDs {
		page, node := findNodeWithPage(doc, id)
		if page == nil || node == nil {
			continue
		}
		placement := node.Placement
		if placement == nil {
			continue
		}
		reason := ""
		switch {
		case placement.Anchor != "":
			reason = "anchor=" + placement.Anchor
		case placement.XPct != nil || placement.YPct != nil:
			reason = "x_pct/y_pct"
		}
		if reason == "" {
			continue
		}
		// 同一页只算一次排版：ComputePageLayout 要遍历整棵树，逐个节点调用
		// 在"批量改了一页上很多节点"时是平方级浪费。
		rects, cached := layouts[page.ID]
		if !cached {
			rects = document.ComputePageLayout(page)
			layouts[page.ID] = rects
		}
		abs, ok := rects[node.ID]
		if !ok {
			continue
		}
		if abs.X == node.Rect.X && abs.Y == node.Rect.Y {
			continue
		}
		notes = append(notes, fmt.Sprintf(
			"%s（%s）：placement 的 %s 覆盖了声明坐标 (%.0f, %.0f)，最终落点是 abs_rect (%.0f, %.0f)；"+
				"对齐子节点请读 abs_rect，不要拿 rect 相加",
			node.Name, node.ID, reason, node.Rect.X, node.Rect.Y, abs.X, abs.Y))
	}
	return notes
}

// findNodeWithPage 在文档里定位节点及其所属页面。
func findNodeWithPage(doc *document.Document, nodeID string) (*document.Page, *document.Node) {
	for i := range doc.Pages {
		if node, ok := doc.Pages[i].FindNode(nodeID); ok {
			return &doc.Pages[i], node
		}
	}
	return nil, nil
}

// inspectHit 是一次"按 id/名字找节点"的命中。
type inspectHit struct {
	page *document.Page
	node *document.Node
}

// findInspectTarget 定位 node.inspect 的目标。
//
// 指定了 page 就只在该页找（找不到就是 unknown node，与以前一致）；
// 没指定 page 时遍历所有页面——这与工具描述里的 "Defaults to all pages" 对齐。
// 多页存在同名节点时返回一条列出候选页面的错误：猜一个会让智能体改错部件，
// 而它完全有机会自己说清楚要哪一页。
func findInspectTarget(doc *document.Document, wantPage, target string) (*document.Page, *document.Node, *RPCError) {
	if doc == nil || len(doc.Pages) == 0 {
		return nil, nil, unavailable("the document has no pages")
	}
	if strings.TrimSpace(wantPage) != "" {
		page, rerr := resolvePage(doc, wantPage)
		if rerr != nil {
			return nil, nil, rerr
		}
		node, ok := page.FindNode(target)
		if !ok {
			node, ok = page.FindNodeByName(target)
		}
		if !ok {
			return nil, nil, notFound("unknown node %q in page %q", target, page.ID)
		}
		return page, node, nil
	}

	var hits []inspectHit
	for i := range doc.Pages {
		page := &doc.Pages[i]
		if node, ok := page.FindNode(target); ok {
			hits = append(hits, inspectHit{page: page, node: node})
			continue
		}
		if node, ok := page.FindNodeByName(target); ok {
			hits = append(hits, inspectHit{page: page, node: node})
		}
	}
	switch len(hits) {
	case 0:
		return nil, nil, notFound("unknown node %q in any page", target)
	case 1:
		return hits[0].page, hits[0].node, nil
	}
	candidates := make([]string, 0, len(hits))
	for _, hit := range hits {
		candidates = append(candidates, fmt.Sprintf("%s (%s)", hit.page.ID, hit.page.Name))
	}
	return nil, nil, newError(CodeInvalidParams,
		&ErrorData{Method: MethodInspect, Reason: "ambiguous target " + target},
		"node %q exists on %d pages: %s - pass \"page\" to pick one",
		target, len(hits), strings.Join(candidates, ", "))
}

func resolvePage(doc *document.Document, want string) (*document.Page, *RPCError) {
	if doc == nil || len(doc.Pages) == 0 {
		return nil, unavailable("the document has no pages")
	}
	if want == "" {
		return &doc.Pages[0], nil
	}
	page, ok := doc.FindPage(want)
	if !ok {
		return nil, notFound("unknown page %q", want)
	}
	return page, nil
}

// liveMode 报告后端是否有"桌面前端"在替我们决定保存位置。
//
// 判定方式很直接：后端声明了 LiveSaver 接口就说明它是 GUI（参见
// gui.BridgeBackend）。无头 CLI 后端是纯 Go 的，不实现它。
func (h *Handler) liveMode() bool {
	_, ok := h.backend.(LiveSaver)
	return ok
}

// LiveSaver 标记"后端有桌面前端，保存位置由它决定"。
//
// 实现了这个接口的后端，doc.save 只允许写回当前已打开的文件；换路径属于
// GUI 的动作（另存为），不能由远程请求触发。
type LiveSaver interface {
	// OwnsSavePath 恒为真，仅用于标记身份（方法存在即表示 Live）。
	OwnsSavePath() bool
}

// samePath 判断两个路径是否指向同一个文件（尽力而为）。
//
// 只做"能确定相同"的比较：绝对化 + Clean + 大小写（Windows 不敏感）。
// 不做 EvalSymlinks——那会碰到磁盘，而且失败时反而该保守地认为"不同"。
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	aa, bb = filepath.Clean(aa), filepath.Clean(bb)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(aa, bb)
	}
	return aa == bb
}

// applyError 把命令总线的错误翻译成协议错误码：语义错误是"整批回滚"，
// 结构性缺失是"找不到"，空事务是参数错误。
func applyError(err error) *RPCError {
	reason := err.Error()
	data := &ErrorData{Method: MethodApply, Reason: reason}
	switch {
	case errors.Is(err, command.ErrTxEmpty):
		return invalidParams("tx.apply requires at least one op")
	case strings.Contains(reason, "unknown page"), strings.Contains(reason, "unknown node"),
		strings.Contains(reason, "unknown parent"):
		return newError(CodeNotFound, data, "transaction refers to something that does not exist")
	default:
		return newError(CodeRollback, data, "transaction rolled back, nothing changed")
	}
}
