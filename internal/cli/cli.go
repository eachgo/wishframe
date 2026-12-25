// Package cli 实现愿型（Wishframe）的 `wf` 命令行工具。
//
// 它面向终端里的 Coding Agent：默认寻找正在运行的 GUI 并通过本地 Bridge
// 实时读写同一份文档；没有在线 GUI 时用 --file 走无头模式，直接在磁盘上的
// 原型文件上执行同一套命令（同一份 Handler、同一套校验与回滚语义）。
//
// 本包只依赖标准库与 internal/{bridge,command,document,storage}，不 import mygo，
// 因此编译出来的 wf 是一个几 MB、毫秒级启动的纯命令行程序。
package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/mcp"
	"github.com/eachgo/wishframe/internal/storage"
)

// 运行模式。
const (
	// ModeLive 通过本地 Bridge 与正在运行的 GUI 交互。
	ModeLive = "live"
	// ModeHeadless 直接读写磁盘上的原型文件。
	ModeHeadless = "headless"
)

// 退出码。
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

const usage = `wf — 愿型（Wishframe）命令行工具

用法:
  wf [全局选项] <子命令> [参数]

全局选项:
  --file <path>       要读写的原型文件（无头模式必需）
  --bridge <path>     指定 .wf-bridge.json 的位置（默认在文件目录与当前目录查找）
  --headless          强制无头模式，忽略任何在线 GUI
  -v, --version       打印版本号（同 wf version）
  -h, --help          显示本帮助

子命令:
  version                               打印版本号（离线，一行）
  ping                                  探活在线 GUI
  summary                               文档概览（revision、页面、批注数）
  tree [--page <id|name>]               页面语义树（含派生方位标签）
  search <文字> [--page <id|name>]      跨节点文本搜索（name/label/text/items）
  inspect <name-or-id> [--page <p>]     单个部件详情 + 关联批注
  diff --since <rev>                    读取自某修订以来的增量
  patch --summary "<msg>" [--ops '<json>' | --ops-file <path>]
                                        提交一批事务（省略 ops 时从 stdin 读 JSON 数组）
  save [--path <path>]                  保存当前文档
  undo / redo                           在共享撤销栈上回退/重做一步（Live GUI 会话内有效）
  annotations [--page|--kind|--status]  列出批注（可过滤）
  check [--page <id|name>]              页面几何与文本体检
  snapshot [--page|--format|--scale|--out] 线框快照：SVG 离线可用，PNG 需 GUI 在线
  schema                               输出协议自描述（离线，写 patch 前先读）
  kit list|show|export|import|delete   自定义控件集（离线可用）
  kit save|stamp                       存为控件 / 放置控件（走 Live 或 --headless）
  flow [--page <p>] [--mermaid]        页面流转图（JSON 或 Mermaid 文本）
  export html --out <file.html> [--no-annotations] [--force] [--json]
                                       导出单文件离线 HTML 演示
  new <path> [--title|--page|--viewport|--layout]
                                       离线创建一份干净原型
  mcp                                  以 stdio MCP 服务器运行（供 Claude Desktop 等客户端接入）
  pack [--force] <src.json> <dst.wfp>  把单文件 JSON 打成 ZIP 归档（.wfp / .wishframe）
  unpack [--force] <src.wishframe> <dst.json>  把 ZIP 归档拆回单文件 JSON

推荐闭环（盲测智能体照此走即可自检）:
  wf new scratch/app.wfp --page p_main    创建干净原型
  wf schema                               读协议（kind / props / 坐标空间 / 原语）
  wf --file scratch/app.wfp --headless patch --dry-run --check --summary "…" --ops-file ops.json
                                          预检：不落盘，校验 + 几何体检
  wf --file scratch/app.wfp --headless patch --check --summary "…" --ops-file ops.json
                                          真正提交，并按受影响页面体检
  wf --file scratch/app.wfp --headless snapshot --out preview.svg
                                          出 SVG 快照，肉眼验收排版

示例:
  wf summary
  wf tree --page main_window --depth 2
  wf inspect sidebar_tree
  echo '[{"type":"rename","node_id":"n_0003","name":"cta"}]' | wf patch --summary "rename the CTA"
  wf --file testdata/sample.wishframe.json --headless check --all
  wf --file testdata/sample.wishframe.json --headless summary
`

// Run 执行一次调用并返回进程退出码。stdout 只输出规范 JSON，诊断信息走 stderr，
// 事务 JSON 默认从 stdin 读取。
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWith(args, os.Stdin, stdout, stderr)
}

// RunWith 是 Run 的可注入版本，测试用它替换 stdin。
func RunWith(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if args == nil {
		args = []string{}
	}

	opts, err := splitArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "wf: %v\n\n%s", err, usage)
		return ExitUsage
	}
	// --version 与 `wf version` 都只打印版本号（一行），不连 Bridge、不看 --file。
	if opts.version || opts.cmd == "version" {
		fmt.Fprintln(stdout, bridge.Version())
		return ExitOK
	}
	if opts.help || opts.cmd == "" || opts.cmd == "help" {
		fmt.Fprint(stdout, usage)
		if opts.cmd == "" && !opts.help {
			// 没有子命令时打印帮助并以用法错误退出，方便脚本判断。
			return ExitUsage
		}
		return ExitOK
	}

	a := &app{opts: opts, stdin: stdin, stdout: stdout, stderr: stderr}
	if err := a.run(); err != nil {
		var uerr *usageError
		if errors.As(err, &uerr) {
			fmt.Fprintf(stderr, "wf: %v\n", uerr)
			return ExitUsage
		}
		fmt.Fprintf(stderr, "wf: %v\n", err)
		return ExitError
	}
	return ExitOK
}

// ── 参数解析 ────────────────────────────────────────────────────────────────

type globalOptions struct {
	file       string
	bridgePath string
	headless   bool
	help       bool
	version    bool
	cmd        string
	rest       []string
}

type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

// splitArgs 先摘出全局选项，第一个非选项参数是子命令，其余原样交给子命令。
func splitArgs(args []string) (globalOptions, error) {
	var opts globalOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--headless", "-headless":
			if hasValue {
				return opts, usagef("%s 不接受取值", name)
			}
			opts.headless = true
			continue
		case "-h", "--help", "-help":
			opts.help = true
			continue
		case "--version", "-version", "-v":
			if hasValue {
				return opts, usagef("%s 不接受取值", name)
			}
			opts.version = true
			continue
		case "--file", "-file", "--bridge", "-bridge":
			if !hasValue {
				if i+1 >= len(args) {
					return opts, usagef("%s 缺少取值", name)
				}
				i++
				value = args[i]
			}
			if strings.HasPrefix(name, "--bridge") || name == "-bridge" {
				opts.bridgePath = value
			} else {
				opts.file = value
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return opts, usagef("未知的全局选项 %q", arg)
		}
		opts.cmd = arg
		rest, err := extractLateGlobals(args[i+1:], &opts)
		if err != nil {
			return opts, err
		}
		opts.rest = rest
		return opts, nil
	}
	return opts, nil
}

// extractLateGlobals 允许全局选项写在子命令之后（`wf mcp --file x`）。
//
// 人们——尤其是照着示例拼命令的智能体——很自然会把 --file 放在最后；
// 以前这样写会被静默忽略，于是 `wf mcp --file x` 转身去找在线 GUI，
// 报出一句与真实问题无关的"没有可用的在线 GUI"。这里把已知的全局选项
// 摘出来，其余原样留给子命令（子命令自己的 --page/--out 等不受影响）。
func extractLateGlobals(args []string, opts *globalOptions) ([]string, error) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		switch name {
		case "--headless", "-headless":
			if hasValue {
				return nil, usagef("%s 不接受取值", name)
			}
			opts.headless = true
			continue
		case "--file", "-file", "--bridge", "-bridge":
			if !hasValue {
				// 只有后面确实还有一个取值时才吞掉它；否则交给子命令按自己的
				// 规则报错，避免把 "wf --file" 这种残缺写法变成别的样子。
				if i+1 >= len(args) {
					out = append(out, arg)
					continue
				}
				i++
				value = args[i]
			}
			if name == "--bridge" || name == "-bridge" {
				opts.bridgePath = value
			} else {
				opts.file = value
			}
			continue
		}
		out = append(out, arg)
	}
	return out, nil
}

// ── 会话 ────────────────────────────────────────────────────────────────────

// caller 是 Live / Headless 两种传输的共同门面。
type caller interface {
	Call(ctx context.Context, method string, params, result any) error
}

// session 是一次命令执行所绑定的传输与文档上下文。
type session struct {
	mode   string
	caller caller
	path   string
	ping   bridge.PingResult
	close  func() error
}

func (s *session) call(method string, params, result any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.caller.Call(ctx, method, params, result)
}

// callCtx 用于需要沿用调用方 ctx 的场景（MCP 会话里的保存）。
func (s *session) callCtx(ctx context.Context, method string, params, result any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.caller.Call(ctx, method, params, result)
}

type app struct {
	opts   globalOptions
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

// knownCommands 是全部子命令，用于在连接任何东西之前先拒绝拼写错误。
var knownCommands = map[string]bool{
	"ping": true, "summary": true, "tree": true,
	"inspect": true, "diff": true, "patch": true, "save": true, "mcp": true,
	"pack": true, "unpack": true, "new": true, "schema": true, "export": true,
	"annotations": true, "check": true, "snapshot": true,
	"search": true, "undo": true, "redo": true,
	"version": true, "kit": true, "flow": true,
}

// commandList 是"可用子命令"提示的唯一来源（拼错时按它提示）。
const commandList = "version ping summary tree search inspect diff patch save undo redo " +
	"annotations check snapshot schema new kit flow export mcp pack unpack"

func (a *app) run() error {
	if !knownCommands[a.opts.cmd] {
		return usagef("未知子命令 %q（可用：%s）", a.opts.cmd, commandList)
	}

	// 子命令自己的 --help/-h 先处理：连 Bridge、查 --file 之前就该能看用法。
	if wantsHelp(a.opts.rest) {
		return a.printCommandHelp(a.opts.cmd)
	}

	// 以下都是纯离线操作：不需要 GUI，也不需要 --file。
	switch a.opts.cmd {
	case "schema":
		return a.runSchema()
	case "new":
		return a.runNew()
	case "pack", "unpack":
		return a.runPack()
	case "export":
		// export 的必需参数在连 Bridge 之前就查：缺 --out 是用法错误，
		// 不该报成"没有在线 GUI"。
		if err := a.validateExportArgs(); err != nil {
			return err
		}
	case "kit":
		// kit 的离线子命令（list/show/export/import/delete）不需要 GUI 或
		// --file；save/stamp 要文档，走下面的会话。
		if !kitNeedsSession(a.opts.rest) {
			return a.runKitOffline()
		}
		// save / stamp 的必需参数先查：缺参数是用法错误，不该报成"没有在线 GUI"。
		if err := a.validateKitSessionArgs(); err != nil {
			return err
		}
	}

	// ping 只对在线 GUI 有意义，因此单独走强制 Live 的解析。
	if a.opts.cmd == "ping" {
		return a.runPing()
	}

	sess, err := a.open(false)
	if err != nil {
		return err
	}
	defer func() { _ = sess.close() }()

	switch a.opts.cmd {
	case "summary":
		return a.runSummary(sess)
	case "tree":
		return a.runTree(sess)
	case "inspect":
		return a.runInspect(sess)
	case "diff":
		return a.runDiff(sess)
	case "patch":
		return a.runPatch(sess)
	case "save":
		return a.runSave(sess)
	case "annotations":
		return a.runAnnotations(sess)
	case "check":
		return a.runCheck(sess)
	case "snapshot":
		return a.runSnapshot(sess)
	case "search":
		return a.runSearch(sess)
	case "undo":
		return a.runHistory(sess, true)
	case "redo":
		return a.runHistory(sess, false)
	case "kit":
		return a.runKitSession(sess)
	case "flow":
		return a.runFlow(sess)
	case "export":
		return a.runExport(sess)
	case "mcp":
		return a.runMCP(sess)
	default:
		return usagef("未知子命令 %q（可用：%s）", a.opts.cmd, commandList)
	}
}

// open 决定这次命令走 Live 还是 Headless。
func (a *app) open(forceLive bool) (*session, error) {
	if !a.opts.headless {
		disc, live, err := a.findLive()
		if err != nil {
			return nil, err
		}
		if live {
			client := bridge.NewClient(disc)
			ping, pingErr := client.Ping(context.Background())
			if pingErr == nil {
				// GUI 正在编辑另一个文件时，除非用户没指定文件，否则以磁盘为准。
				if a.opts.file == "" || ping.FilePath == "" || samePath(a.opts.file, ping.FilePath) {
					return &session{
						mode:   ModeLive,
						caller: client,
						path:   ping.FilePath,
						ping:   ping,
						close:  func() error { return nil },
					}, nil
				}
				if a.opts.file != "" {
					fmt.Fprintf(a.stderr,
						"wf: 在线 GUI 正在编辑 %s，与 --file %s 不同，改用无头模式\n",
						ping.FilePath, a.opts.file)
				}
			} else if errors.Is(pingErr, bridge.ErrUnauthorized) {
				return nil, fmt.Errorf("在线 GUI 拒绝了认证 token（发现文件可能已过期）")
			} else {
				fmt.Fprintf(a.stderr, "wf: 在线 GUI 无响应（%v），改用无头模式\n", pingErr)
			}
		}
	}

	if forceLive {
		return nil, fmt.Errorf("没有可用的在线 GUI：先启动 wishframe，" +
			"或确认 --bridge 指向的发现文件没有过期")
	}
	if a.opts.file == "" {
		return nil, fmt.Errorf("没有可用的在线 GUI，且未指定 --file；" +
			"先启动 wishframe，或用 --file <path> 指定原型文件")
	}
	return a.openHeadless()
}

// openHeadless 直接在磁盘文件上构建与 GUI 完全相同的分发链路。
func (a *app) openHeadless() (*session, error) {
	path := a.opts.file
	doc, err := storage.OpenStore(path).Load(path)
	if err != nil {
		return nil, err
	}
	bus := command.NewBus(doc)
	backend := &headlessBackend{bus: bus, path: path}
	return &session{
		mode:   ModeHeadless,
		caller: handlerCaller{h: bridge.NewHandler(backend)},
		path:   path,
		close:  func() error { return nil },
	}, nil
}

// findLive 找到可用的发现文件。第二个返回值表示服务确实可达。
func (a *app) findLive() (bridge.Discovery, bool, error) {
	if a.opts.bridgePath != "" {
		disc, err := bridge.ReadDiscovery(a.opts.bridgePath)
		if err != nil {
			return bridge.Discovery{}, false, fmt.Errorf("读取 --bridge 发现文件: %w", err)
		}
		return disc, disc.Reachable(time.Second), nil
	}

	var dirs []string
	if a.opts.file != "" {
		if abs, err := filepath.Abs(a.opts.file); err == nil {
			dirs = append(dirs, filepath.Dir(abs))
		}
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	for _, dir := range dirs {
		disc, err := bridge.FindBridge(dir)
		if err == nil {
			return disc, true, nil
		}
		if !errors.Is(err, bridge.ErrNoBridge) {
			return bridge.Discovery{}, false, err
		}
	}
	return bridge.Discovery{}, false, nil
}

// ── 子命令 ──────────────────────────────────────────────────────────────────

func (a *app) runPing() error {
	sess, err := a.open(true)
	if err != nil {
		return err
	}
	defer func() { _ = sess.close() }()

	var out bridge.PingResult
	if err := sess.call(bridge.MethodPing, nil, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

func (a *app) runSummary(sess *session) error {
	if err := a.noExtraArgs("summary"); err != nil {
		return err
	}
	var out document.Summary
	if err := sess.call(bridge.MethodSummary, nil, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

func (a *app) runTree(sess *session) error {
	fs := a.flagSet("tree")
	page := fs.String("page", "", "页面 ID 或语义名")
	depth := fs.Int("depth", -1, "最多展开的层级（0 只给根，-1 不限）")
	kind := fs.String("kind", "", "只保留该 kind 的节点（其祖先仍保留以便定位）")
	query := fs.String("query", "", "按文字搜索节点（name/label/placeholder/items 子串，可跨页）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("tree: %v", err)
	}
	// 搜索模式：返回命中列表（含页、节点、路径与命中的字段），而不是树。
	if q := strings.TrimSpace(*query); q != "" {
		var hits bridge.SearchResult
		if err := sess.call(bridge.MethodTree, bridge.TreeParams{Page: *page, Query: q}, &hits); err != nil {
			return err
		}
		return a.printJSON(hits)
	}
	if *kind != "" && !document.NodeKind(*kind).Valid() {
		return usagef("tree: 未知 kind %q", *kind)
	}
	var out document.TreeNode
	if err := sess.call(bridge.MethodTree, bridge.TreeParams{Page: *page}, &out); err != nil {
		return err
	}
	if *depth >= 0 {
		out = trimTreeDepth(out, *depth)
	}
	if *kind != "" {
		out = filterTreeKind(out, document.NodeKind(*kind))
	}
	return a.printJSON(out)
}

// trimTreeDepth 把树截到 depth 层（0 只留根）。
// trimTreeDepth / filterTreeKind 现在是 bridge 的公共实现（MCP 共用同一套语义）。
func trimTreeDepth(n document.TreeNode, depth int) document.TreeNode {
	return bridge.TrimTreeDepth(n, depth)
}

func filterTreeKind(n document.TreeNode, kind document.NodeKind) document.TreeNode {
	return bridge.FilterTreeKind(n, kind)
}

// runSearch 按文字搜索节点（跨页，可用 --page 限定）。
func (a *app) runSearch(sess *session) error {
	fs := a.flagSet("search")
	page := fs.String("page", "", "只搜这一页（ID 或语义名）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("search: %v", err)
	}
	query := strings.TrimSpace(fs.Arg(0))
	if query == "" {
		return usagef("search 需要一个查询词：wf search <文字> [--page <p>]")
	}
	var out bridge.SearchResult
	if err := sess.call(bridge.MethodSearch, bridge.SearchParams{
		Page: *page, Query: query,
	}, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

// runHistory 执行 undo / redo 并输出事务事件。
//
// 无头模式下撤销栈是空的（每次命令都是新进程），因此这里会得到一句明确的
// "撤销栈仅在运行中的 GUI 会话里保留"。
func (a *app) runHistory(sess *session, undo bool) error {
	method := bridge.MethodRedo
	if undo {
		method = bridge.MethodUndo
	}
	var ev command.Event
	if err := sess.call(method, nil, &ev); err != nil {
		return err
	}
	return a.printJSON(ev)
}

// runAnnotations 列出批注（可按页面 / 分类 / 状态过滤）。
func (a *app) runAnnotations(sess *session) error {
	fs := a.flagSet("annotations")
	page := fs.String("page", "", "页面 ID 或语义名")
	kind := fs.String("kind", "", "批注分类：intent | behavior | constraint | design_ref | question")
	status := fs.String("status", "", "批注状态：open | resolved")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("annotations: %v", err)
	}
	if *kind != "" && !document.AnnotationKind(*kind).Valid() {
		return usagef("annotations: 未知分类 %q", *kind)
	}
	if *status != "" && !document.AnnotationStatus(*status).Valid() {
		return usagef("annotations: 未知状态 %q（open | resolved）", *status)
	}
	var out bridge.AnnotationsResult
	if err := sess.call(bridge.MethodAnnotations, bridge.AnnotationsParams{
		Page: *page, Kind: *kind, Status: *status,
	}, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

// runCheck 输出页面几何与文本体检报告。
func (a *app) runCheck(sess *session) error {
	fs := a.flagSet("check")
	page := fs.String("page", "", "页面 ID 或语义名")
	all := fs.Bool("all", false, "检查全部页面（按页分组返回）")
	pages := fs.String("pages", "", "逗号分隔的页面清单（与 --all 二选一）")
	strict := fs.Bool("strict", false, "有诊断（error 或 warning）就以退出码 1 结束（供脚本 / CI 自检）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("check: %v", err)
	}
	if *all && *page != "" {
		return usagef("check: --all 与 --page 不能同时使用")
	}
	ids := splitList(*pages)
	params := bridge.CheckParams{Page: *page, All: *all, Pages: ids}

	// 输出恒为按页分组的 CheckSet：--page 时是只有一页的集合。
	// 按原始字节接收再归约，旧版 Bridge 回单页报告时也能用。
	var raw json.RawMessage
	if err := sess.call(bridge.MethodCheck, params, &raw); err != nil {
		return err
	}
	out, err := bridge.CheckResult(raw)
	if err != nil {
		return fmt.Errorf("解析体检报告: %w", err)
	}
	if err := a.printJSON(out); err != nil {
		return err
	}
	// --strict：报告已经打印（数据优先），再按诊断数决定退出码。
	// 默认仍以 0 退出：体检"跑完了"就是成功，问题写在报告里。
	if *strict {
		if n := checkIssueCount(out); n > 0 {
			return fmt.Errorf("%w（%d 条诊断）", errCheckFailed, n)
		}
	}
	return nil
}

// checkIssueCount 取按页分组报告的诊断总数（含 info，与列出的行数一致）。
func checkIssueCount(set document.CheckSet) int { return set.Total() }

// runSnapshot 渲染快照。
//
// SVG（默认）：--out 写文件并输出元信息，否则把 SVG 文本打到 stdout（方便管道）。
// PNG：只有 --out 会写出文件——二进制倒进终端只会毁掉终端，也让 JSON 契约失真，
// 因此没有 --out 时只回一份元数据并提示怎么拿文件。
func (a *app) runSnapshot(sess *session) error {
	fs := a.flagSet("snapshot")
	page := fs.String("page", "", "页面 ID 或语义名")
	outPath := fs.String("out", "", "输出路径（省略时 SVG 打到 stdout，PNG 只回元数据）")
	annotations := fs.Bool("annotations", false, "绘制未解决批注角标")
	format := fs.String("format", "svg", "输出格式：svg 或 png")
	scale := fs.Float64("scale", 1, "PNG 像素倍率（0.5–3，默认 1）")
	state := fs.String("state", "", "按指定页面状态出图（只读，不改文档；仅 svg）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("snapshot: %v", err)
	}
	want := strings.ToLower(strings.TrimSpace(*format))
	switch want {
	case "", "svg", "png":
	default:
		return usagef("snapshot: --format 只能是 svg 或 png")
	}
	var res bridge.SnapshotResult
	if err := sess.call(bridge.MethodSnapshot, bridge.SnapshotParams{
		Page: *page, Annotations: *annotations, Inline: true,
		Format: want, Scale: *scale, State: strings.TrimSpace(*state),
	}, &res); err != nil {
		return err
	}

	if res.Format == bridge.SnapshotFormatPNG {
		raw, decErr := base64.StdEncoding.DecodeString(res.PNGBase64)
		if decErr != nil {
			return fmt.Errorf("snapshot: 解码 PNG 失败：%w", decErr)
		}
		if *outPath == "" {
			return a.printJSON(map[string]any{
				"format":    res.Format,
				"page_id":   res.PageID,
				"width":     res.WidthPx,
				"height":    res.HeightPx,
				"scale":     res.Scale,
				"bytes":     res.Bytes,
				"base64":    res.PNGBase64,
				"hint":      "加 -o <路径> 直接写 PNG 文件；不加时只能给你 base64 与元数据",
				"page_path": a.opts.file,
			})
		}
		if err := writeFileAtomic(*outPath, raw); err != nil {
			return err
		}
		return a.printJSON(map[string]any{
			"path":    *outPath,
			"format":  res.Format,
			"page_id": res.PageID,
			"width":   res.WidthPx,
			"height":  res.HeightPx,
			"scale":   res.Scale,
			"bytes":   len(raw),
		})
	}

	if *outPath == "" {
		// 直接把 SVG 文本打到 stdout，方便管道。
		_, err := io.WriteString(a.stdout, res.SVG)
		return err
	}
	if err := writeFileAtomic(*outPath, []byte(res.SVG)); err != nil {
		return err
	}
	meta := map[string]any{
		"path":    *outPath,
		"format":  bridge.SnapshotFormatSVG,
		"page_id": res.PageID,
		"width":   res.Width,
		"height":  res.Height,
		"bytes":   len(res.SVG),
	}
	if res.State != "" {
		meta["state"] = res.State
	}
	return a.printJSON(meta)
}

func (a *app) runInspect(sess *session) error {
	fs := a.flagSet("inspect")
	page := fs.String("page", "", "页面 ID 或语义名")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("inspect: %v", err)
	}
	if fs.NArg() != 1 {
		return usagef("inspect 需要且只需要一个参数：节点 ID 或语义名")
	}
	params := bridge.InspectParams{Page: *page, Target: fs.Arg(0)}
	var out bridge.InspectResult
	if err := sess.call(bridge.MethodInspect, params, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

func (a *app) runDiff(sess *session) error {
	fs := a.flagSet("diff")
	since := fs.Int64("since", -1, "起始修订号（必填）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("diff: %v", err)
	}
	if *since < 0 {
		return usagef("diff 需要 --since <rev>")
	}
	var out document.DocumentDiff
	if err := sess.call(bridge.MethodDiff, bridge.DiffParams{SinceRevision: *since}, &out); err != nil {
		return err
	}
	return a.printJSON(out)
}

func (a *app) runPatch(sess *session) error {
	fs := a.flagSet("patch")
	summary := fs.String("summary", "", "事务摘要（显示在 GUI 撤销历史里）")
	opsJSON := fs.String("ops", "", "事务 JSON 数组")
	opsFile := fs.String("ops-file", "", "包含事务 JSON 的文件（- 表示 stdin）")
	withCheck := fs.Bool("check", false, "事务成功后对受影响页面做几何体检并附在结果里")
	dryRun := fs.Bool("dry-run", false, "只在文档副本上试跑：不写盘、不推送 GUI、不进历史栈")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("patch: %v", err)
	}
	if strings.TrimSpace(*summary) == "" {
		return usagef("patch 需要 --summary \"<说明>\"")
	}

	data, err := a.readOps(*opsJSON, *opsFile)
	if err != nil {
		return err
	}
	ops, defaultPage, err := parseOpsWithPage(data)
	if err != nil {
		return err
	}
	if len(ops) == 0 {
		return usagef("patch 的操作数组为空")
	}
	// 顶层默认 page_id（{"page_id":"p_0001","ops":[…]}）：未写 page_id 的 op 继承它。
	if defaultPage != "" {
		for i := range ops {
			if ops[i].PageID == "" {
				ops[i].PageID = defaultPage
			}
		}
	}

	if *dryRun {
		// 预检：服务器在文档副本上跑完事务与校验，返回同构事件（可能 Valid=false）。
		var preview bridge.PreviewResult
		if err := sess.call(bridge.MethodPreview, bridge.PreviewParams{
			Summary: *summary, Ops: ops, Check: *withCheck,
		}, &preview); err != nil {
			return err
		}
		if err := a.printJSON(preview); err != nil {
			return err
		}
		if !preview.Valid {
			return errDryRunRejected
		}
		return nil
	}

	var ev command.Event
	if err := sess.call(bridge.MethodApply,
		bridge.ApplyParams{Summary: *summary, Ops: ops}, &ev); err != nil {
		return err
	}

	// 无头模式：事务成功后立刻原子写回磁盘，等价于 GUI 里"改完再保存"。
	if sess.mode == ModeHeadless {
		var saved bridge.SaveResult
		if err := sess.call(bridge.MethodSave, bridge.SaveParams{Path: sess.path}, &saved); err != nil {
			return fmt.Errorf("事务已生效但写盘失败: %w", err)
		}
		ev.Diff.AfterRevision = saved.Revision
	}
	if *withCheck {
		ids := affectedPages(ops, defaultPage)
		// 同理：这里一律要完整集合（可能跨多页），单页也要包成集合再挂上去。
		var raw json.RawMessage
		if err := sess.call(bridge.MethodCheck, bridge.CheckParams{Pages: ids, All: len(ids) == 0}, &raw); err != nil {
			return fmt.Errorf("事务已生效但体检失败: %w", err)
		}
		set, err := bridge.CheckResult(raw)
		if err != nil {
			return fmt.Errorf("解析体检报告: %w", err)
		}
		return a.printJSON(patchWithCheck{Event: ev, Check: &set})
	}
	return a.printJSON(ev)
}

func (a *app) runSave(sess *session) error {
	fs := a.flagSet("save")
	path := fs.String("path", "", "保存到指定路径（默认写回当前文件）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("save: %v", err)
	}
	var out bridge.SaveResult
	if err := sess.call(bridge.MethodSave, bridge.SaveParams{Path: *path}, &out); err != nil {
		return err
	}
	if sess.mode == ModeHeadless && out.Path == "" {
		out.Path = sess.path
	}
	return a.printJSON(out)
}

// runMCP 把 stdio 变成 MCP 端点：stdout 只写协议帧，日志走 stderr。
func (a *app) runMCP(sess *session) error {
	cfg := mcp.Config{
		Caller:  sess.caller,
		Log:     log.New(a.stderr, "wf mcp: ", log.LstdFlags),
		Version: bridge.Version(),
	}
	if sess.mode == ModeHeadless {
		// 无头模式没有人替我们保存：每次 patch 成功后原子写回磁盘。
		cfg.Autosave = func(ctx context.Context) error {
			var saved bridge.SaveResult
			return sess.callCtx(ctx, bridge.MethodSave, bridge.SaveParams{Path: sess.path}, &saved)
		}
	}
	srv := mcp.New(cfg)
	return srv.Serve(context.Background(), a.stdin, a.stdout)
}

// readOps 按优先级取事务 JSON：--ops > --ops-file > stdin。
func (a *app) readOps(inline, file string) ([]byte, error) {
	switch {
	case strings.TrimSpace(inline) != "":
		return []byte(inline), nil
	case file != "" && file != "-":
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("读取 --ops-file: %w", err)
		}
		return data, nil
	default:
		data, err := io.ReadAll(a.stdin)
		if err != nil {
			return nil, fmt.Errorf("读取 stdin: %w", err)
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			return nil, usagef("没有事务可提交：用 --ops、--ops-file 或 stdin 提供 JSON 数组")
		}
		return data, nil
	}
}

// parseOps 接受裸数组或 {"ops": [...]} 包装，两种写法都能被 Agent 顺手写出来。
//
// 按首字节分流：以 `[` 开头就只按数组解析并**原样返回**它的错误。早先的写法
// 在数组解析失败后会再试一次对象解析，于是 `UnknownPropError`（"unknown property
// "colour""）被覆盖成 "cannot unmarshal array into Go value of type struct"，
// 智能体拿到的是一条毫无信息量的错误。
func parseOps(data []byte) ([]command.Op, error) {
	ops, _, err := parseOpsWithPage(data)
	return ops, err
}

// parseOpsWithPage 在 parseOps 之外还会取出包装对象里的默认 page_id。
// 对象可以同时带 page_id 与 ops：{"page_id":"p_0001","ops":[…]}。
func parseOpsWithPage(data []byte) ([]command.Op, string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, "", usagef("事务 JSON 为空")
	}
	// 严格解码：op / node 上写了不存在的字段就报错，而不是当成"生效了"。
	strict := func(into any, label string) error {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(into); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		return nil
	}
	if trimmed[0] == '[' {
		var ops []command.Op
		if err := strict(&ops, "解析事务 JSON"); err != nil {
			return nil, "", err
		}
		return ops, "", nil
	}
	var wrapped struct {
		PageID string       `json:"page_id,omitempty"`
		Ops    []command.Op `json:"ops"`
	}
	if err := strict(&wrapped, "解析事务 JSON"); err != nil {
		return nil, "", err
	}
	return wrapped.Ops, strings.TrimSpace(wrapped.PageID), nil
}

// patchWithCheck 是 `wf patch --check` 的输出：事务事件 + 按页分组的体检报告。
type patchWithCheck struct {
	command.Event
	Check *document.CheckSet `json:"check,omitempty"`
}

// errCheckFailed 表示 --strict 体检发现了诊断（报告已经打印过）。
var errCheckFailed = errors.New("体检发现问题")

// errDryRunRejected 表示预检判定这批事务会被拒绝（已经打印过结构化结果）。
var errDryRunRejected = errors.New("dry run rejected the transaction")

// affectedPages 从 op 清单推出本次事务影响的页面：
// 每个 op 的 page_id，以及 add_page 新建页面用的名字（后续才成为合法 page_id）。
func affectedPages(ops []command.Op, defaultPage string) []string {
	ids := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	add(defaultPage)
	for _, op := range ops {
		add(op.PageID)
		if op.Type == command.OpAddPage && op.Page != nil {
			add(op.Page.Name)
			add(op.Page.ID)
		}
	}
	return ids
}

// noExtraArgs 拒绝多余的参数，避免"wf summary foo"这种静默忽略。
func (a *app) noExtraArgs(cmd string) error {
	if len(a.opts.rest) > 0 {
		return usagef("%s 不接受参数：%v", cmd, a.opts.rest)
	}
	return nil
}

func (a *app) printJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("编码输出: %w", err)
	}
	_, err = fmt.Fprintf(a.stdout, "%s\n", data)
	return err
}

// samePath 判断两个路径是否指向同一个文件（均按绝对路径清理后比较）。
func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
}

// ── 打包 / 解包 ────────────────────────────────────────────────────────────

// packResult 是 pack/unpack/new 的紧凑输出。
type packResult struct {
	Source     string `json:"source,omitempty"`
	Target     string `json:"target"`
	Format     string `json:"format"`
	Revision   int64  `json:"revision"`
	Pages      int    `json:"pages"`
	Bytes      int64  `json:"bytes"`
	PageID     string `json:"page_id,omitempty"`
	RootNodeID string `json:"root_node_id,omitempty"`
}

// runPack 在单文件 JSON 与 ZIP 归档之间无损互转。
func (a *app) runPack() error {
	fs := a.flagSet(a.opts.cmd)
	force := fs.Bool("force", false, "覆盖已存在的目标文件")
	fs.BoolVar(force, "f", false, "覆盖已存在的目标文件（同 --force）")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("%s: %v", a.opts.cmd, err)
	}
	if fs.NArg() != 2 {
		return usagef("%s 需要两个参数：<源文件> <目标文件>", a.opts.cmd)
	}
	src, dst := fs.Arg(0), fs.Arg(1)

	if src == dst {
		return usagef("源文件与目标文件不能相同")
	}
	// 目标已存在时默认拒绝：pack/unpack 是"转换"而不是"覆盖"，写错目标名
	// 不该悄悄把一份已经做好的文件换掉。要覆盖就显式说 --force。
	if _, err := os.Stat(dst); err == nil && !*force {
		return fmt.Errorf("%s: 目标文件已存在：%s（要覆盖请加 --force）", a.opts.cmd, dst)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if a.opts.cmd == "pack" {
		if !storage.IsArchivePath(dst) {
			return usagef("pack 的目标必须是 .wfp 或 .wishframe 归档")
		}
	} else if !strings.HasSuffix(strings.ToLower(dst), ".json") {
		return usagef("unpack 的目标必须是 .json 单文件")
	}

	doc, err := storage.OpenStore(src).Load(src)
	if err != nil {
		return err
	}
	if err := storage.OpenStore(dst).Save(dst, doc); err != nil {
		return err
	}
	info, err := os.Stat(dst)
	if err != nil {
		return err
	}

	format := "json"
	if storage.IsArchivePath(dst) {
		format = "zip"
	}
	return a.printJSON(packResult{
		Source:   src,
		Target:   dst,
		Format:   format,
		Revision: doc.Revision,
		Pages:    len(doc.Pages),
		Bytes:    info.Size(),
	})
}
