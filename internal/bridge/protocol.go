// Package bridge 实现愿型（Wishframe）的智能体交互平面：JSON-RPC 2.0 协议、
// 本地回环 HTTP 服务、连接发现文件，以及供 CLI 复用的同一套方法分发。
//
// 设计要点：
//   - 只依赖标准库（net/http、encoding/json、crypto/rand 等），不 import mygo，
//     因此 `wf` CLI 与无头模式可以带着同一套协议实现到处跑；
//   - 分发逻辑只认 Backend（取总线、取文件路径、保存），Live GUI 与 Headless CLI
//     共用同一份 Handler，人机两侧的语义不会漂移；
//   - 只监听 127.0.0.1 的随机端口，每次启动生成随机 token，请求必须带
//     X-Wishframe-Token，避免同机其它进程误改用户文档。
package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// JSONRPCVersion 是唯一支持的协议版本。
const JSONRPCVersion = "2.0"

// 方法名。与 doc/spec.md §6.2 / §6.3 一一对应。
const (
	MethodPing        = "bridge.ping"
	MethodSummary     = "doc.summary"
	MethodTree        = "page.tree"
	MethodInspect     = "node.inspect"
	MethodDiff        = "doc.diff"
	MethodApply       = "tx.apply"
	MethodSave        = "doc.save"
	MethodAnnotations = "doc.annotations"
	MethodCheck       = "doc.check"
	MethodSnapshot    = "page.snapshot"
	MethodPreview     = "tx.preview"
	// MethodSearch 是独立的文本搜索：比 page.tree 的 query 参数更明确，
	// 也不再让 tree 有两种返回形状。
	MethodSearch = "doc.search"
	// MethodUndo / MethodRedo 让智能体也能走共享撤销栈。
	MethodUndo = "doc.undo"
	MethodRedo = "doc.redo"

	// 自定义控件集（M5.5）：全局库在用户配置目录下，与文档无关。
	MethodKitList   = "kit.list"
	MethodKitGet    = "kit.get"
	MethodKitSave   = "kit.save"
	MethodKitStamp  = "kit.stamp"
	MethodKitDelete = "kit.delete"

	// MethodFlow 返回页面流转图（M5.5 Wave 2）：纯推导，不改文档。
	MethodFlow = "doc.flow"

	// MethodExportHTML 导出单文件离线 HTML 演示（M6.2）：只读，不写盘。
	MethodExportHTML = "doc.export_html"
)

// AllMethods 按文档顺序列出全部方法，供网关自检、CLI 帮助与测试遍历。
var AllMethods = []string{
	MethodPing, MethodSummary, MethodTree, MethodInspect, MethodDiff, MethodApply, MethodSave,
	MethodAnnotations, MethodCheck, MethodSnapshot, MethodPreview,
	MethodSearch, MethodUndo, MethodRedo,
	MethodKitList, MethodKitGet, MethodKitSave, MethodKitStamp, MethodKitDelete,
	MethodFlow,
	MethodExportHTML,
}

// JSON-RPC 2.0 标准错误码。
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// 应用级错误码，落在 JSON-RPC 预留的 -32000..-32099 区间。
const (
	// CodeUnauthorized 表示缺少或错误的认证 token（HTTP 层同时返回 401）。
	CodeUnauthorized = -32001
	// CodeNotFound 表示页面、节点或快照不存在。
	CodeNotFound = -32002
	// CodeRollback 表示事务被校验拒绝、已完全回滚，文档没有任何变化。
	CodeRollback = -32003
	// CodeUnavailable 表示当前没有可用的文档（例如尚未打开文件）。
	CodeUnavailable = -32004
)

// Request 是 JSON-RPC 2.0 请求。ID 用原始 JSON 保存，以同时支持数字与字符串
// 形式的 id，并原样回显（通知类请求的 id 为 null）。
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response 是 JSON-RPC 2.0 响应。Result 与 Error 互斥。
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// ErrorData 是错误对象里附带的结构化上下文。刻意用显式结构体而不是
// map[string]any，保证人机双方对错误载荷的理解一致。
type ErrorData struct {
	Method string `json:"method,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RPCError 是 JSON-RPC 2.0 错误对象，同时实现 error 以便直接返回给调用方。
type RPCError struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *ErrorData `json:"data,omitempty"`
}

// Error 实现 error。
func (e *RPCError) Error() string {
	if e == nil {
		return "bridge: <nil>"
	}
	if e.Data != nil && e.Data.Reason != "" {
		return fmt.Sprintf("bridge: %s (%d): %s", e.Message, e.Code, e.Data.Reason)
	}
	return fmt.Sprintf("bridge: %s (%d)", e.Message, e.Code)
}

func newError(code int, data *ErrorData, format string, args ...any) *RPCError {
	return &RPCError{Code: code, Message: fmt.Sprintf(format, args...), Data: data}
}

func invalidParams(format string, args ...any) *RPCError {
	return newError(CodeInvalidParams, nil, format, args...)
}

func notFound(format string, args ...any) *RPCError {
	return newError(CodeNotFound, nil, format, args...)
}

func unavailable(format string, args ...any) *RPCError {
	return newError(CodeUnavailable, nil, format, args...)
}

func internalError(format string, args ...any) *RPCError {
	return newError(CodeInternalError, nil, format, args...)
}

// ── 各方法的强类型参数 ──────────────────────────────────────────────────────

// TreeParams 是 page.tree 的参数；Page 省略时使用文档首页。
type TreeParams struct {
	Page string `json:"page,omitempty"`
	// Query 非空时 page.tree 改为**搜索模式**：在 name / label / placeholder /
	// items 里做大小写不敏感的子串匹配，返回 SearchResult 而不是TreeNode。
	// Page 为空表示搜索整个文档。
	Query string `json:"query,omitempty"`
}

// InspectParams 是 node.inspect 的参数。Target 可以是节点 ID 或语义名。
type InspectParams struct {
	Page   string `json:"page,omitempty"`
	Target string `json:"target"`
}

// DiffParams 是 doc.diff 的参数：从哪一版修订开始读增量。
type DiffParams struct {
	SinceRevision int64 `json:"since_revision"`
}

// ApplyParams 是 tx.apply 的参数。刻意没有 author 字段：智能体事务的作者
// 由服务端强制写成 document.AuthorAgent，人类与智能体的历史不会混淆。
type ApplyParams struct {
	Summary string       `json:"summary"`
	Ops     []command.Op `json:"ops"`
}

// SaveParams 是 doc.save 的可选参数：Path 省略时写回后端当前文件。
type SaveParams struct {
	Path string `json:"path,omitempty"`
}

// AnnotationsParams 是 doc.annotations 的过滤条件（全部可选）。
type AnnotationsParams struct {
	Page   string `json:"page,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
}

// CheckParams 是 doc.check 的参数。
//
//   - Page：只检查这一页，返回单页报告（与旧版一致）；
//   - Pages：检查列举的多页，返回按页分组的结果；
//   - All：检查全部页面；
//   - 都不给且文档有多页时，也按"全部页面"返回分组结果（单页文档则返回单页报告）。
//
// SearchParams 是 doc.search 的参数：Query 必填，Page 为空表示整个文档。
type SearchParams struct {
	Page  string `json:"page,omitempty"`
	Query string `json:"query"`
}

type CheckParams struct {
	Page  string   `json:"page,omitempty"`
	Pages []string `json:"pages,omitempty"`
	All   bool     `json:"all,omitempty"`
}

// PreviewParams 是 tx.preview 的参数：在文档副本上试跑一批事务。
// 不写盘、不推送 GUI、不进历史栈；Check 为真时顺带对受影响页面做体检。
type PreviewParams struct {
	Summary string       `json:"summary"`
	Ops     []command.Op `json:"ops"`
	Check   bool         `json:"check,omitempty"`
}

// PreviewResult 是 tx.preview 的返回体：与真实执行同构的事件 + 可选体检。
type PreviewResult struct {
	// Valid 为假表示这批事务会被拒绝（整批回滚），Error 里是原因；
	// 此时 Event 为空，Revision 仍是当前修订号。
	// DryRun 恒为 true：这是预检结果，不是已经落地的事务。
	// Event.Diff.AfterRevision 是"如果提交会变成的修订号"，没有这个标记容易被
	// 误读成"已经改了"。
	DryRun   bool               `json:"dry_run"`
	Valid    bool               `json:"valid"`
	Error    string             `json:"error,omitempty"`
	Event    command.Event      `json:"event,omitempty"`
	Revision int64              `json:"revision"`
	Check    *document.CheckSet `json:"check,omitempty"`
	// LayoutNotes 是"落点与声明坐标不一致"的提示：带 anchor / 百分比的
	// placement 会让最终 abs_rect 与声明的 rect.x/y 不同，智能体常在这里踩坑。
	LayoutNotes []string `json:"layout_notes,omitempty"`
}

// SnapshotParams 是 page.snapshot 的参数。Inline 为真（或 CLI 需要）时
// 结果里带 SVG 文本；否则只给尺寸与字节数。
type SnapshotParams struct {
	Page        string `json:"page,omitempty"`
	Annotations bool   `json:"annotations,omitempty"`
	Inline      bool   `json:"inline,omitempty"`
	// Format 是 "svg"（默认）或 "png"。png 需要注入一个 LiveRasterizer：
	// 离屏栅格化要 mygo 的文字与绘制后端，只有 GUI 进程里才有。
	Format string `json:"format,omitempty"`
	// Scale 是 png 的像素倍率（1 表示 1:1），限制在 0.5–3.0。
	Scale float64 `json:"scale,omitempty"`
	// State 指定用哪个页面状态来渲染这张快照（只读、不改文档）；
	// 空串表示页面当前的 active_state。仅支持 format=svg。
	State string `json:"state,omitempty"`
}

// KitListParams / KitGetParams / KitSaveParams / KitStampParams / KitDeleteParams
// 是自定义控件集的参数。
type KitListParams struct {
	// KitID 非空时只返回这一个控件集（含 items 摘要）。
	KitID string `json:"kit_id,omitempty"`
}

// KitGetParams 取一个控件集（含完整子树）。
type KitGetParams struct {
	KitID string `json:"kit_id"`
}

// KitSaveParams 把画布上的节点（或直接给的子树）沉淀成自定义控件。
//
// 两种来源二选一：`page` + `node_ids` 从文档提取；`nodes` 直接给（智能体
// 自己造组合时用）。两条路径都会归零坐标并清掉跨文档引用。
type KitSaveParams struct {
	KitID   string `json:"kit_id,omitempty"`
	KitName string `json:"kit_name,omitempty"`
	// Page 是来源页面（省略时用文档首页）。
	Page string `json:"page,omitempty"`
	// NodeIDs 是要提取的节点（含子孙）。
	NodeIDs []string `json:"node_ids,omitempty"`
	// Nodes 是直接给定的子树（与 NodeIDs 二选一）。
	Nodes []*document.Node `json:"nodes,omitempty"`
	// StencilID 省略时按名字生成；同名即覆盖。
	StencilID   string   `json:"stencil_id,omitempty"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

// KitStampParams 把一个自定义控件放到画布上。
type KitStampParams struct {
	Page      string  `json:"page,omitempty"`
	KitID     string  `json:"kit_id,omitempty"`
	StencilID string  `json:"stencil_id"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	// ParentID 省略时放在页面根下。
	ParentID string `json:"parent_id,omitempty"`
}

// KitDeleteParams 删除一个控件（给了 stencil_id）或整个控件集。
type KitDeleteParams struct {
	KitID     string `json:"kit_id"`
	StencilID string `json:"stencil_id,omitempty"`
}

// ── 各方法的强类型结果 ──────────────────────────────────────────────────────

// PingResult 是 bridge.ping 的返回体：探活同时顺带确认修订号与文件路径。
type PingResult struct {
	PID      int    `json:"pid"`
	Revision int64  `json:"revision"`
	FilePath string `json:"file_path,omitempty"`
	Version  string `json:"version,omitempty"`
}

// InspectResult 是 node.inspect 的返回体：部件全量信息、父子关系、
// 派生方位标签与全部关联批注。
type InspectResult struct {
	PageID      string         `json:"page_id"`
	NodeID      string         `json:"node_id"`
	ParentID    string         `json:"parent_id,omitempty"`
	ParentName  string         `json:"parent_name,omitempty"`
	SpatialHint string         `json:"spatial_hint"`
	Node        *document.Node `json:"node"`
	// AbsRect 是节点在页面坐标系里的绝对矩形（ComputePageLayout 的结果），
	// 与 page.tree 的 abs_rect 同义。
	AbsRect *document.Rect `json:"abs_rect,omitempty"`
	// ComputedRect 是自动布局（row / column / grid 与百分比/锚点定位）算出来的
	// 实际矩形。只在它与 node.rect 不同时出现：智能体据此判断"声明的位置"
	// 与"最终落点"的差异。
	ComputedRect *document.Rect `json:"computed_rect,omitempty"`
	// Placement 是该部件的定位参数（百分比、锚点、fill 权重等），没有则为 nil。
	Placement   *document.PlacementSpec `json:"placement,omitempty"`
	Annotations []document.Annotation   `json:"annotations,omitempty"`
	// ActiveState / States 让智能体写完 set_state 后能立刻读回核对：
	// 状态名、覆盖文案与 visible 白名单都在这里（语义同 wf schema）。
	ActiveState string                  `json:"active_state,omitempty"`
	States      []document.StateSummary `json:"states,omitempty"`
}

// SaveResult 是 doc.save 的返回体。
type SaveResult struct {
	Path     string `json:"path"`
	Revision int64  `json:"revision"`
}

// AnnotationsResult 是 doc.annotations 的返回体。
type AnnotationsResult struct {
	// PageID 恒在（未按页面过滤时为空串）：让带 --page 与不带 --page 的返回
	// 保持同一组键，调用方不必按情况分支。
	PageID      string                `json:"page_id"`
	Annotations []document.Annotation `json:"annotations"`
	Count       int                   `json:"count"`
}

// SnapshotResult 是 page.snapshot 的返回体。
type SnapshotResult struct {
	PageID string  `json:"page_id"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Bytes  int     `json:"bytes"`
	SVG    string  `json:"svg,omitempty"`

	// Format 回显实际产出的形态（"svg" / "png"），旧客户端可以只看 SVG。
	Format string `json:"format,omitempty"`
	// WidthPx / HeightPx 是位图的像素尺寸（Scale 之后的），SVG 模式下省略。
	WidthPx  int `json:"width_px,omitempty"`
	HeightPx int `json:"height_px,omitempty"`
	// Scale 回显实际使用的倍率（png 模式）。
	Scale float64 `json:"scale,omitempty"`
	// State 回显本次快照使用的页面状态（指定了 --state 时才出现）。
	State string `json:"state,omitempty"`
	// PNGBase64 是 base64 编码的 PNG 字节（png 模式）。
	PNGBase64 string `json:"png_base64,omitempty"`
}

// FlowParams 是 doc.flow 的参数。
type FlowParams struct {
	// Page 非空时只保留与该页相关的入边 / 出边与断链（节点集合不变）。
	Page string `json:"page,omitempty"`
	// Format 是 "json"（默认）或 "mermaid"。
	Format string `json:"format,omitempty"`
}

// FlowResult 是 doc.flow 的返回：JSON 形态给结构化数据，mermaid 形态给文本。
type FlowResult struct {
	Format string              `json:"format"`
	Page   string              `json:"page,omitempty"`
	Graph  *document.FlowGraph `json:"graph,omitempty"`
	Text   string              `json:"text,omitempty"`
}

// ExportHTMLParams 是 doc.export_html 的参数：Annotations 缺省为 true。
type ExportHTMLParams struct {
	Annotations *bool `json:"annotations,omitempty"`
}

// ExportHTMLResult 是 doc.export_html 的返回。
type ExportHTMLResult struct {
	HTML         string `json:"html"`
	Title        string `json:"title"`
	PageCount    int    `json:"page_count"`
	HotspotCount int    `json:"hotspot_count"`
}

// KitListResult 是 kit.list 的返回：控件集摘要列表。
type KitListResult struct {
	Dir   string           `json:"dir"`
	Count int              `json:"count"`
	Kits  []kit.KitSummary `json:"kits"`
}

// KitStampResult 是 kit.stamp 的返回：新建的节点 ID 与提交后的修订号。
type KitStampResult struct {
	Revision    int64    `json:"revision"`
	KitID       string   `json:"kit_id"`
	StencilID   string   `json:"stencil_id"`
	TopIDs      []string `json:"top_ids"`
	CreatedIDs  []string `json:"created_ids"`
	LayoutNotes []string `json:"layout_notes,omitempty"`
}

// Methods 返回全部方法名（已排序的副本，便于稳定输出帮助信息）。
func Methods() []string {
	out := append([]string(nil), AllMethods...)
	sort.Strings(out)
	return out
}

// version 是产品版本号（出现在 bridge.ping、发现文件、wf version 与 MCP
// serverInfo 里）。它是**可变变量**，因此发版构建可以直接覆盖：
//
//	go build -ldflags "-X github.com/<user>/wishframe/internal/bridge.version=0.6.0"
//
// 三个入口（cmd/wishframe、cmd/wf、internal/mcp）都读这一个变量，版本号
// 只有一处真源。mygo.json 的 version 与它必须一致（有测试盯着）。
var version = defaultVersion

// defaultVersion 是出厂版本号，也是 mygo.json 里 version 的副本
// （有测试比对两者，改一处就要改两处）。
const defaultVersion = "0.6.0"

// SetVersion 设置出现在 bridge.ping 与发现文件里的版本号。
func SetVersion(v string) {
	if v != "" {
		version = v
	}
}

// Version 返回当前协议/产品版本号。
func Version() string { return version }

// pid 便于测试替换。
var pid = os.Getpid
