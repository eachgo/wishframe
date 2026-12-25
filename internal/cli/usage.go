package cli

import "fmt"

// 每个子命令的专属用法。`wf <cmd> --help` 在连接 Bridge、检查 --file 之前
// 就打印它并退出 0——离线也该能查用法。

var commandUsage = map[string]string{
	"export": `wf export — 导出演示（当前支持 html）

用法: wf export html --out <file.html> [--no-annotations] [--force|-f] [--json]

把整份原型导出成**单个离线 HTML 文件**：双击即可在浏览器里点着走。
  - 每页画面与画布 / SVG 快照同源（同一份 Scene IR）；
  - props.link_page 的节点叠成可点击热区（悬停提示、键盘 Enter 可点）；
  - 顶部有页面切换、← 返回（Alt+←）、高亮热区 (H)、适应窗口 / 100% 缩放、
    批注抽屉（--no-annotations 可关）；
  - 断链热区点击只在顶部提示"目标页不存在"，不跳转；
  - 不引用任何外部资源（无 CDN / 字体 / 脚本），file:// 直接可开；
  - 同一份文档两次导出字节完全相同。

  --out              输出 .html 路径（必填）
  --no-annotations   不画批注角标、不显示批注抽屉
  --force, -f        覆盖已存在的输出文件（默认拒绝）
  --json             输出结构化 JSON 摘要（默认是一行中文摘要）

Live 模式走 doc.export_html RPC；--file --headless 本地渲染，语义相同。

推荐闭环：
  wf --file app.wfp --headless export html --out demo.html
  wf export html --out demo.html --force        # 连在线 GUI，导出当前文档
`,
	"flow": `wf flow — 页面流转图（Flow）

用法: wf flow [--page <id|name>] [--mermaid]

从每个节点的 props.link_page 纯推导，不写任何持久化字段：

  pages   每页的 widget_count / in_degree / out_degree / is_first
  edges   每条 from_page → to_page，带 from_node 与 trigger（节点文案，没有就是 click）
  broken  指向不存在页面的跳转（与体检 broken_link 同一口径）
  entries 入度为 0 的页面（入口候选）
  orphans 没人指向、也不是首屏的页面（原型里最容易漏画入口的地方）

  --page     只保留与该页相关的边与断链；节点集合不变（"这页没人指向"要能看出来）
  --mermaid  直接打印可粘贴的 flowchart LR 文本，而不是 JSON

推荐闭环：
  wf flow                       # 看整体结构（JSON）
  wf flow --mermaid > flow.md   # 粘进文档或 PR
  wf flow --page 回滚确认       # 只看这一页进出的关系
`,
	"kit": `wf kit — 自定义控件集（PS 画笔模式：全局库 + .wfkit.json 分享）

用法:
  wf kit list                                 列出全局库里的控件集（离线）
  wf kit show <kit_id> [stencil_id]           查看控件集 / 单个控件（离线，含完整子树）
  wf kit export <kit_id> <out.wfkit.json> [--force|-f]   导出（离线）
  wf kit import <in.wfkit.json> [--force|-f]  导入（离线；同 ID 存在需 --force）
  wf kit delete <kit_id> [stencil_id]         删除整个控件集或其中一个控件（离线）
  wf kit save --nodes <id1,id2> --name <名> [--page <p>] [--kit personal]
              [--kit-name <显示名>] [--desc <说明>] [--tags a,b]
                                              把画布上的节点沉淀成控件（要文档）
  wf kit stamp --stencil <id> [--kit <kit_id>] [--page <p>] [--x <x> --y <y>]
              [--parent <容器 id>]            放置控件（要文档；省略坐标自动找空位）

控件集存放位置：WISHFRAME_KIT_DIR（非空时直接使用），否则 <用户配置目录>/wishframe/kits。
每个控件集一个 文件：<dir>/<kit_id>.wfkit.json（纯文本、2 空格缩进，适合进 Git）。
默认控件集是 "personal"（「我的控件」），首次保存时按需创建。

坐标口径：模板里的节点是归零后的页面绝对坐标；放置时整棵子树一起平移，
并重新分配文档内唯一的 ID 与页内唯一的名字——整组是一笔事务，一次 Ctrl+Z
就能撤回整组。提取时会清掉 link_page 与动态状态（跨项目会变成悬空引用）。
`,
	"version": `wf version — 打印版本号

用法: wf version
      wf --version

输出一行版本号（构建期由 -ldflags 覆盖 internal/bridge.version 注入）。
离线可用：不连 Bridge、也不看 --file，因此 CI 与打包脚本可以随时问一句。

推荐闭环：
  wf version                       # 0.6.0
  wf --version                     # 同上
`,
	"ping": `wf ping — 探活在线 GUI

用法: wf ping

输出: {"pid":…,"revision":…,"file_path":…,"version":…}
需要正在运行的 wishframe GUI（读 --bridge 或当前目录的 .wf-bridge.json）。
`,
	"summary": `wf summary — 文档概览

用法: wf summary

输出: revision、页面清单与视口、节点/批注总数、未解决批注数、design_refs。
`,
	"tree": `wf tree — 页面语义树

用法: wf tree [--page <id|name>] [--depth N] [--kind <k>]

每个节点带 id/name/kind/rect（页面绝对坐标）/abs_rect（求解后的页面绝对矩形）/
computed_rect（与声明不同时）/layout.mode/spatial_hint（派生方位）/annotation_count。

  --depth N   最多展开 N 层（0 只给根，省略则不限）
  --kind K    只保留该类型的节点（祖先仍保留，便于定位）
  --query Q   按文字搜索（同 wf search，保留兼容；新脚本建议用 wf search）
`,
	"inspect": `wf inspect — 单个部件详情

用法: wf inspect <name-or-id> [--page <id|name>]

输出完整 rect、computed_rect、父子关系、placement、props、states 与全部关联批注。
省略 --page 时遍历所有页面：唯一命中直接返回；多页同名会报错并列出候选页面。
`,
	"diff": `wf diff — 自某修订以来的增量

用法: wf diff --since <rev>

输出 added_nodes / removed_nodes / changed_nodes 与批注变化。
`,
	"patch": `wf patch — 提交一批原子事务

用法: wf patch --summary "<说明>" [--ops '<json>' | --ops-file <path|->] [--check] [--dry-run]

--ops-file 接受顶层数组 [ ... ] 或对象 {"ops":[...], "page_id":"p_xxx"}；"-" 从 stdin 读。
原语清单见 wf schema（add_node / move_resize / update_props / update_layout /
add_page / set_viewport / update_document …）。整批要么全部生效要么回滚。

  --check    事务成功后对受影响页面做几何体检，结果附在 "check" 里
  --dry-run  只在文档副本上试跑：不写盘、不推送 GUI、不进历史栈；
             结果里 valid=false 表示这批事务会被拒绝（整批回滚）

推荐闭环：wf schema → wf patch --dry-run --check → wf patch --check → wf snapshot
`,
	"save": `wf save — 保存当前文档

用法: wf save [--path <path>]

无头模式下写回磁盘；Live 模式让在线 GUI 保存。
`,
	"pack": `wf pack — 单文件 JSON 打成 ZIP 归档

用法: wf pack [--force] <src.json> <dst.wfp|dst.wishframe>

  --force, -f  覆盖已存在的目标文件（默认拒绝，提示使用 --force）
`,
	"unpack": `wf unpack — ZIP 归档拆回单文件 JSON

用法: wf unpack [--force] <src.wfp|src.wishframe> <dst.json>

  --force, -f  覆盖已存在的目标文件（默认拒绝，提示使用 --force）
`,
	"new": `wf new — 离线创建一份干净原型

用法: wf new <path> [--title T] [--page NAME] [--viewport WxH] [--layout MODE]

  --title     文档标题（默认取文件名）
  --page      首页名称，默认 main_window
  --viewport  首页视口，默认 1280x800
  --layout    首页根容器排布：free(默认) | column | row | grid

按后缀决定形态：.wfp / .wishframe → ZIP 归档，其余 → 单文件 JSON。
`,
	"schema": `wf schema — 输出协议自描述（离线，无需 --file 或 GUI）

用法: wf schema [--section <name>]

单行紧凑 JSON：合法 kind 与其 props（键/类型/枚举/说明）、坐标空间约定、
layout 语义、批注分类、placement 字段、全部事务原语与字段形状。
写 patch 之前先读它，比试错省时间。

完整输出 20 KB+，上下文受限的客户端可以按节拉取：
  --section overview  版本、坐标/ID/rect/search 规则、layout、placement、icons
  --section kinds     21 种控件与各自的 props
  --section ops       全部事务原语与字段形状
  --section rules     render_rules + check_rules + 批注分类
  --section examples  add_node / add_annotation / overlay / layout 示例
  省略 --section 等价于 all（全量，与旧输出一致）
`,
	"annotations": `wf annotations — 列出批注

用法: wf annotations [--page <id|name>] [--kind <k>] [--status <open|resolved>]

--kind 取 intent | behavior | constraint | design_ref | question。
输出完整批注（id、target、author、kind、body、status）与总数。
`,
	"search": `wf search — 跨节点文本搜索

用法: wf search <文字> [--page <id|name>]

在 name / label / text / placeholder / items 里做大小写不敏感的子串匹配，
输出 {"query","count","hits":[…]}；每条命中带 page_id / node_id / path（从根到
该节点的名字链）/ field（命中字段）/ match / spatial_hint。

省略 --page 搜整个文档；items 的每一项单独算一条命中。
（page.tree 的 --query 仍然保留，两者等价；新脚本建议直接用 search。）
`,
	"undo": `wf undo — 在共享撤销栈上回退一步

用法: wf undo

走的就是人类 Ctrl+Z 的那个撤销栈，作者记为 agent（GUI 会据此打高亮）。
只能在运行中的 GUI 会话里用：无头模式每次都是新进程，没有历史可撤销，
此时返回明确错误而不是假装成功。
`,
	"redo": `wf redo — 在共享撤销栈上重做一步

用法: wf redo

与 undo 对称：重做人类或智能体最近一次被撤销的事务，作者记为 agent。
同样只在运行中的 GUI 会话里有效。
`,
	"check": `wf check — 页面几何与文本体检

用法: wf check [--page <id|name>] [--all] [--pages a,b] [--strict]

输出八类诊断（每条带 node_id、severity、说明）：
  overlaps           同级兄弟重叠（排除 overlay/百分比锚点定位的浮动节点）
  out_of_parent      子节点超出父容器
  out_of_viewport    节点超出页面视口
  text_overflow      按中英文字宽估算的文本裁剪 / 行数或高度不足
                     （button 的 arrange=icon_only 不画文案，因此不参与文字检查）
  caption_collision  子节点压住了容器的内部标题带（card / modal），并给出所需顶部留白
  unknown_icon       props.icon 不在内置的 28 个图标名里（画布会降级显示前几个字符）
  stale_state_ref    动态状态的 visible / hidden 引用了已不存在的直接子节点
  broken_link        props.link_page 指向的页面不存在（点击不会跳转）

  --page p    只查这一页（结果里只有一页）
  --pages a,b 查列举的页面
  --all       查全部页面
  省略 --page 时等价于 --all
  --strict    有任何诊断时以退出码 1 结束（报告照常打印，供 CI / 自检脚本）

返回形态只有一种：按页分组的 {"revision","pages":[...],"errors","warnings"}；
--page 时 pages 里只有那一页（汇总计数同步）。脚本不必按参数猜形状。

推荐闭环（盲测智能体照此走即可自检）：
  wf new scratch/app.wfp --page p_main
  wf schema
  wf --file scratch/app.wfp --headless patch --dry-run --check --summary "…" --ops-file ops.json
  wf --file scratch/app.wfp --headless patch --check --summary "…" --ops-file ops.json
  wf --file scratch/app.wfp --headless snapshot --out template/preview.svg
`,
	"snapshot": `wf snapshot — 渲染线框快照（SVG 纯 Go 可用；PNG 需要运行中的 GUI）

用法: wf snapshot [--page <id|name>] [--state <name>] [--format svg|png] [--scale <n>] [--out <path>] [--annotations]

--format   svg（默认）或 png。SVG 是纯 Go 生成的矢量文本；PNG 走 GUI 进程的离屏
           栅格化（同一份 Scene IR），无头/离线模式下会明确报错并要求改用 svg。
--scale    PNG 的像素倍率，0.5–3，默认 1。页面 400×300、scale 2 得 800×600。
--state    按指定的页面状态出图（只读：不改磁盘上的文档）；状态不存在会报错并
           列出可用状态。仅支持 SVG（PNG 不支持 --state）。
--out      输出路径。SVG 省略时把文本打到 stdout（方便管道）；PNG 省略时只回
           base64 与元数据——二进制倒进终端会毁掉终端，也让 JSON 契约失真。
--annotations 额外画未解决批注角标（仅 SVG）。

PNG 输出是纯页面内容：页面背景 + 控件 + 文字，不含选中框、悬停框、标尺与网格。

推荐闭环（智能体照此走）：
  wf --file app.wfp --headless snapshot --out preview.svg   # 矢量核对
  wf snapshot --format png --scale 2 --out preview.png      # 需要 GUI 在线
`,
	"mcp": `wf mcp — 以 stdio MCP 服务器运行

用法: wf mcp

把同一批原语包装成 18 个 MCP 工具，供 Claude Desktop 等客户端接入；
stdout 只写协议帧，日志一律走 stderr。

  wishframe_ping         进程、修订号与当前文件
  wishframe_summary      文档概览（页面、计数、未解决批注）
  wishframe_tree         页面的语义树（可选 depth / kind 过滤）
  wishframe_search       跨节点文本搜索（name/label/text/items 子串）
  wishframe_inspect      单个部件详情（id 或 name）
  wishframe_diff         自某个修订号以来的变更
  wishframe_patch        原子事务（可选 dry_run / check / 顶层 page_id）
  wishframe_save         写盘（省略 path 则写回当前文件）
  wishframe_undo         在共享撤销栈上回退一步（Live GUI 会话内有效）
  wishframe_redo         重做一步
  wishframe_annotations  批注列表（可按页/分类/状态过滤）
  wishframe_check        几何与文本体检（恒返回按页分组的报告，单页时只有一页）
  wishframe_snapshot     页面 SVG 线框快照
  wishframe_schema       完整的写入自描述（与 wf schema 同源）
  wishframe_kit_list     自定义控件集与其中的控件
  wishframe_kit_stamp    把一个自定义控件放到画布上（整组一笔事务）
  wishframe_kit_save     把一组节点存成自定义控件
  wishframe_flow         页面流转图（json 或 mermaid）

wishframe_patch 的 dry_run 只在文档副本上试跑（不落盘、不自动保存），
check 会把受影响页面的体检结果一并返回，page_id 作为未写 page_id 的 op 的默认值。
`,
}

// usageFor 返回子命令的用法；未收录时退回全局用法。
func usageFor(cmd string) string {
	if text, ok := commandUsage[cmd]; ok {
		return text
	}
	return usage
}

// printCommandHelp 打印子命令用法（退出码 0）。
func (a *app) printCommandHelp(cmd string) error {
	_, err := fmt.Fprint(a.stdout, usageFor(cmd))
	return err
}
