# 愿型 Wishframe

> 人类用 GUI，智能体用上下文，双方共享同一个实时可编辑的空间平面。

Wishframe 是一款面向人类与 AI 智能体共同使用的低/中保真界面原型工具：Axure / Balsamiq 式的线框美学，
纯 Go（生产构建零 cgo）+ [mygo](https://github.com/egoist/mygo) 跨平台 GUI，内置面向智能体的本地 DevTools 协议。

- 人类拖拽搭骨架、命名部件、钉批注；
- 智能体通过结构化协议读语义树、读 diff、下发事务化修改；
- 两条路径共用一条命令总线（人类 `Ctrl+Z` 可以撤回智能体的修改）。

![Wishframe：左侧是原生 GUI（页面树、画布、检查器），右侧是同一条命令总线上的 wf 终端](docs/screenshot.png)

*左边选中的「回滚」按钮带 `link_page` 跳转（检查器里可直接跳页，`Ctrl+点击` 在画布上跳）；
右边是 `wf version` / `wf check` / `wf snapshot` 的真实回执。样例原型是
[`testdata/release-console.wfp`](testdata/release-console.wfp)。*

## 快速开始

```bash
go run ./cmd/wishframe                                  # 打开空白 main_window 文档
go run ./cmd/wishframe testdata/sample.wishframe.json   # 直接打开一份完整样例
```

首个窗口会自动把整页缩放到窗口内（"适应窗口"随时可用）。桌面 GUI 的入口是 `cmd/wishframe`；
命令行走 `cmd/wf`（下文的 `wf`），两者可以同时用。

原型文件有三种写法，GUI 与 `wf` 都能直接读写：

| 后缀 | 形态 | 何时用 |
| :--- | :--- | :--- |
| `*.wfp` | ZIP 归档（**默认**） | 日常保存；按页拆分、可放参考位图 |
| `*.wishframe` | 同一个 ZIP 归档的历史后缀 | 既有文件，继续能开 |
| `*.wishframe.json` | 单文件 JSON，可直接 `git diff` | 需要 review 每次改动的原型 |

「打开/另存为」默认弹系统原生文件对话框（`Ctrl+O` / `Ctrl+Shift+S`），里面同时列出
`.wfp` / `.wishframe` / `.wishframe.json` 三种后缀；另存为在没写后缀时补 `.wfp`，
最近打开的文件记在用户配置目录的 `wishframe/recent.json` 里（最多 8 条，空白首屏与工具栏「最近打开」都能点到）。
没有图形环境时自动退回手动输入路径的弹窗。

GUI 启动时会在原型文件所在目录（未打开文件时是当前工作目录）写出 `.wf-bridge.json`
（权限 `0600`，含随机 token），终端里的智能体用 `wf` 连上来就能实时读写同一份文档：

```bash
go run ./cmd/wf summary                       # 自动发现在线 GUI，读文档概览
go run ./cmd/wf tree --page main_window       # 精简语义树（带派生方位标签）
go run ./cmd/wf inspect sidebar_tree          # 单个部件的 rect / props / 批注
echo '[{"type":"rename","node_id":"n_tree","name":"outline_tree"}]' \
  | go run ./cmd/wf patch --summary "rename the outline"   # 实时写回画布
go run ./cmd/wf diff --since 14               # 读取人类自上次以来的改动
```

没有在线 GUI 时用 `--file` 直接操作磁盘（同一套校验与回滚语义）：

```bash
go run ./cmd/wf --file testdata/sample.wishframe.json --headless summary
```

原型可以存成单文件 JSON，也可以存成标准 ZIP 归档（`*.wishframe`，按页拆分的多层级包），两者无损互转：

```bash
go run ./cmd/wf pack   testdata/sample.wishframe.json proto.wfp
go run ./cmd/wf unpack proto.wfp back.wishframe.json
go run ./cmd/wf --file proto.wfp --headless tree         # 归档同样能读、能改、能写回
```

`wf` 只输出一行紧凑 JSON 到 stdout，诊断信息走 stderr，退出码 `0` / `1`（运行失败）/ `2`（用法错误）。

### 交互速查

| 操作 | 手势 / 快捷键 |
| :--- | :--- |
| 选中 | 左键点击画布部件，或点左栏大纲里的行 |
| 移动 | 按住部件拖动（过程中显示吸附参考线，松手才提交 1 条事务） |
| 缩放部件 | 拖 8 向手柄中的任意一个，尺寸不小于 24×20 |
| 平移画布 | 空格 + 左键拖动，或中键拖动 |
| 缩放画布 | 滚轮 / 触控板捏合（以指针为锚点）；键盘 `Ctrl+=` 放大、`Ctrl+-` 缩小、`Ctrl+0` 适应窗口 |
| 改名 | 大纲里双击或 `F2`；也可在检查器的"图层名"里回车提交（画布上那行字是「显示文本」，不是图层名） |
| 删除 | `Delete` |
| 插入部件 | 点左栏"控件"托盘（插入到选中容器或页面根） |
| 页面管理 | 左栏顶部页面区：点一行切页，双击或 `F2` 改名，`Delete` 删除；下方「新建页面 / 重命名页面 / 删除页面」全部可 `Ctrl+Z` 撤销 |
| 体检 | 工具栏「体检」（与 `wf check` 同一套规则）；面板里每条问题点一下即切到对应页面与部件 |
| 智能体改动 | 有改动时工具栏出现「定位变更」；连接面板里列出最近 8 次变更，可逐条定位 |
| 暂停智能体 | 连接面板「暂停接收改动」：暂停后 `tx.apply` 被拒，读取与保存照常；状态栏常驻提示 |
| 钉批注 | 画布上右键部件，或在检查器底部填 kind + body |
| 页面跳转 | 检查器「跳转页面 link_page」下拉选目标页（取值是页面 ID，标签是「标题 (ID)」），旁边的「跳转」按钮直接预览；画布上 `Ctrl+Click`（macOS `⌘+Click`）带链接的部件即切页并清空选区，目标页不存在时只在状态栏提示 |
| 撤销 / 重做 | `Ctrl+Z` / `Ctrl+Y`、`Ctrl+Shift+Z` |
| 保存 / 另存为 | `Ctrl+S` / `Ctrl+Shift+S`（首次保存走原生对话框，默认补 `.wfp`） |
| 打开 | `Ctrl+O`，或首屏「打开文件…」；「最近打开」可回到上次的文件 |
| 网格吸附 | 顶部"网格"切换按钮（`Ctrl+G`，切换后在状态栏播报）；网格默认铺满整个画布（页面内深、页面外淡），「网格延伸」按钮可关掉 |
| 标尺 | `Ctrl+R` 或「标尺」按钮：以页面原点为 0，向左/向上是负刻度，指针位置在两条标尺上有指示线 |
| 平移光标 | 按住空格变手掌、拖动时变抓握；指针停在选中框的手柄上显示对应方向的缩放光标 |
| 清除智能体高亮 | 工具栏"清除高亮"（仅在有智能体改动时出现） |
| 自动布局 | 检查器 "布局 layout"：`free` / `row` / `column` / `grid` + `gap` / `padding` / `align` |
| 文字层级 | 检查器 "字号 / 字重"：`font_size`（xs / sm / md / lg / xl = 10/11/13/18/24px）、`font_weight`（normal / medium / bold）；省略即 13px 常规 |
| 表格样式 | 检查器 "列宽权重 / 列对齐 / 选中行"：`column_widths` 按权重分列（省略则等宽）、`column_align` 每列 left/center/right、`selected_row` 高亮一行（-1 = 无）；奇数行自动斑马纹 |
| 动态状态 | 检查器 "动态状态 states"：新建（名称 + 覆盖文案 + 可见/隐藏子节点）、预览、删除；页面级状态在工具栏"状态"下拉里切换，页面还没有状态时该位置是「＋ 页面状态」按钮。切换是**视图预览**：不写文档、不进撤销栈、不标脏 |
| 键盘漫游 | 工具栏两组按钮、大纲、控件托盘各是一个 Tab 站点：`Tab` 进组，方向键在组内移动，`Tab` 再离开整组 |

## 智能体协作（DevTools 协议）

GUI 与 CLI 共用一套 JSON-RPC 2.0 方法与同一份命令总线：智能体的每一次批量修改都是一个
`Transaction{Author: agent}`，人类在 GUI 里按一次 `Ctrl+Z` 就能整条撤回。

### `wf` 子命令

| 命令 | 作用 | 输出要点 |
| :--- | :--- | :--- |
| `wf ping` | 探活在线 GUI | `pid`、`revision`、`file_path` |
| `wf summary` | 文档概览 | 页面清单、视口、`design_refs`、未解决批注数 |
| `wf tree [--page <p>] [--depth N] [--kind k] [--query Q]` | 页面语义树 / 文本搜索 | 节点层级 + `rect`（页面绝对坐标）+ `abs_rect` + 派生方位标签（`top-bar`、`left-sidebar`…）；`--depth` 限制层数，`--kind` 只留该控件；`--query` 改走搜索模式，返回命中列表（页 / 节点 / 路径 / 命中字段） |
| `wf inspect <name-or-id>` | 单个部件详情 | 完整 `rect`、父子关系、`props`、`states`、关联批注 |
| `wf diff --since <rev>` | 增量变更 | 人类自 `rev` 以来的移动/缩放/改名/增删/批注变化 |
| `wf patch --summary "<msg>"` | 提交事务 | `--ops '<json>'`、`--ops-file <path>` 或 stdin；`--ops-file -` 读 stdin；可加 `--check` 顺带体检 |
| `wf save [--path <p>]` | 落盘 | 写回当前文件或指定路径 |
| `wf schema [--section s]` | **离线自描述** | 全部 kind 与 props（键/类型/枚举）、坐标空间约定、批注分类、placement 字段、全部原语与字段形状；`--section` 按节拉取（`overview` / `kinds` / `ops` / `rules` / `examples`，省略为全量） |
| `wf new <path>` | **离线新建** | `--title`、`--page`、`--viewport WxH`、`--layout free\|column\|row\|grid`；按后缀写 JSON 或 `.wfp` 归档；返回带 `page_id` / `root_node_id` |
| `wf annotations [--page] [--kind] [--status]` | 批注列表 | 完整批注（id/target/author/kind/body/status）与总数，可按页/分类/状态过滤 |
| `wf search <文字> [--page <p>]` | **跨节点文本搜索** | `{query,count,hits[]}`：命中带页、节点、路径、命中字段与方位；不传 `--page` 搜全文档 |
| `wf undo` / `wf redo` | **共享撤销栈** | 与人类 `Ctrl+Z` / `Ctrl+Y` 同一条栈，作者记为 `agent`；无头模式没有历史，会明确报错 |
| `wf check [--page <p>] [--all] [--strict]` | **几何与文本体检** | 恒返回按页分组的报告（`--page` 时只有一页）；8 类诊断（`overlaps` / `out_of_parent` / `out_of_viewport` / `text_overflow` / `caption_collision` / `unknown_icon` / `stale_state_ref` / `broken_link`），每条带 `node_id`、`severity` 与中文说明 |
| `wf snapshot [--page] [--format svg\|png] [--scale n] [--out f] [--annotations]` | **视觉快照** | `svg`（默认）纯 Go 渲染整页线框，省略 `--out` 直接把 SVG 打到 stdout；`png` 由在线 GUI 离屏栅格化，`--scale` 0.5–3，省略 `--out` 只回元数据与 base64（二进制不进终端） |

全局选项：`--file <path>`（无头模式必需）、`--bridge <discovery.json>`、`--headless`。
每个子命令都支持 `wf <cmd> --help`：**在连接 Bridge、检查 `--file` 之前**就打印用法并退出 0，
所以离线也能查。子命令的 flag 可以写在位置参数之后（`wf inspect settings_title --page p_settings`），
`--ops-file -` 从 stdin 读，`--ops-file` 同时接受顶层数组与 `{"ops":[…]}`
（对象里可带顶层 `page_id`，未写 `page_id` 的 op 自动继承）。
`wf tree` 支持 `--depth N` 与 `--kind k` 过滤，`--query Q` 按文字跨节点搜索；
每个节点带 `abs_rect`（页面绝对坐标）
与 `layout_mode`。

### 写入原语（`tx.apply`）

节点：`add_node`、`move_resize`、`rename`、`update_props`、`reparent`、`delete_node`。
状态与批注：`set_state`（`visible` 白名单 / `hidden` 排除名单，互斥，写直接子节点 ID）、
`add_annotation`（省略 `author` 默认记为 `agent`）、
`update_annotation`（改正文/分类，只改给出的字段）、`delete_annotation`、`resolve_annotation`。

属性修改默认**整份替换** props；加 `"merge": true` 时只覆盖给出的非零字段，
改一个 `font_size` 不会把 `items` / `columns` 清空。
文档与页面生命周期：`update_document`（meta）、`add_page`、`rename_page`、`delete_page`
（至少保留 1 页）、`set_viewport`、`update_layout`（页面根或任意容器）。

整批要么全部生效，要么完全回滚——被拒绝的事务连一个字节都不会写进磁盘。
`props` 里的**未知字段会被拒绝**（不再静默丢弃），错误信息会列出该 kind 的合法字段；
权威清单永远以 `wf schema` 为准。

### 快照与体检

```bash
wf --file proto.wfp --headless snapshot --out scratch/proto.svg   # 写 SVG + 元信息
wf --file proto.wfp --headless snapshot | head -c 200             # 直接看 SVG 文本
wf --file proto.wfp --headless check                              # 8 类几何/文本体检
wf --file proto.wfp --headless annotations --status open          # 未解决批注
```

`wf check` 默认以退出码 `0` 结束（体检跑完就算成功，问题写在报告里）；
加 `--strict` 则在有任何诊断时以 `1` 退出，方便 CI 与自检脚本直接判断。

`page.snapshot` / `doc.check` / `doc.annotations` 在 Bridge 与 MCP（`wishframe_snapshot`、
`wishframe_check`、`wishframe_annotations`）上都有对应原语，Live 与 Headless 共用同一套实现。

快照里的可取巧之处（都在 `wf schema` 里有说明）：

- `table` 的 `props.items` 用 `|` 分列：`"v2.4.1|已发布|张三"`；没有 `|` 时整行只占第一列。
- `button` 的 `props.icon` 取内置图标名（`plus` / `search` / `check` / `trash` / `settings` … 共 28 枚，
  清单见 `wf schema` 的 `icons`）；未知名字会在图标框里画前几个字符，而不是留空框。
- `text` / `textarea` 的长文案按可用宽度自动折行，不会横向溢出。

```bash
# 智能体在画布上搭一行操作按钮，人类随即在 GUI 里看到并可以直接拖拽微调
echo '[
  {"type":"add_node","page_id":"p_main","parent_id":"n_body","node":{
    "name":"action_row","kind":"toolbar","rect":{"x":0,"y":756,"w":1280,"h":44},
    "props":{"items":["Save","Cancel"]}}},
  {"type":"add_annotation","annotation":{
    "target":{"node_id":"n_root"},"author":"agent","kind":"intent",
    "body":"底部操作栏先固定居右，等视觉稿确定后再调"}}
]' | go run ./cmd/wf patch --summary "agent drafts the action row"
```

### MCP 客户端接入（`wf mcp`）

`wf mcp` 把同一批原语以 [MCP](https://modelcontextprotocol.io) 工具的形式暴露给
Claude Desktop、Cursor 等客户端（stdio 传输，stdout 只有协议帧，日志走 stderr）：

```jsonc
// Claude Desktop 的 claude_desktop_config.json
{
  "mcpServers": {
    "wishframe": {
      "command": "wf",
      "args": ["mcp"],                       // 连正在运行的 GUI
      // 或者完全离线：["--file", "testdata/sample.wishframe.json", "--headless", "mcp"]
    }
  }
}
```

14 个工具：`wishframe_ping`、`wishframe_summary`、`wishframe_tree`、`wishframe_search`、
`wishframe_inspect`、`wishframe_diff`、`wishframe_patch`、`wishframe_save`、
`wishframe_undo`、`wishframe_redo`、`wishframe_annotations`、`wishframe_check`、
`wishframe_snapshot`、`wishframe_schema`。字段与参数以 `wishframe_schema` 的输出为准。事务被回滚时工具返回 `isError: true` 与原因，会话不会中断。

几处需要留意的参数：

- `wishframe_schema`：与 `wf schema` **逐字节同源**（共建 `bridge.BuildSchema()`），
  一次调用拿全 21 种 kind 与 props、28 个内置图标名、layout 字段与示例、批注 target 规则、
  `table` 的 `|` 分列说明、全部 ops 形状，以及 `render_rules` / `check_rules` 两组隐性规则
  （标题带高度、文字度量、`overlay` 豁免 `overlaps` 等）。不要在 MCP 里猜字段。
  完整输出约 27 KB，**上下文有限的客户端会截断**，所以支持 `section`：
  `overview`（5.5 KB）/ `kinds`（10 KB）/ `ops`（5 KB）/ `rules`（5 KB）/ `examples`（1.7 KB），
  省略或 `all` 为全量；`wf schema --section <name>` 是同一份实现。
- `wishframe_patch` 的 `dry_run`（只在文档副本上试跑，不落盘、不自动保存）、
  `check`（把受影响页面的体检一并返回）、`page_id`（op 省略 page_id 时的默认值）。
- `wishframe_tree` 的 `depth`（`0` 只给根，`1` 根加直接子节点）与 `kind`（按类型过滤，
  通往命中后代的路径保留），语义与 `wf tree --depth/--kind` 完全一致（共用 `bridge` 的实现）。
- `wishframe_tree` 的 `query` 是**搜索模式**：在 name / label / text / placeholder / items 里
  做子串匹配，返回命中列表（页、节点、从根到该节点的路径、命中字段、空间方位）；
  不传 `page` 搜全文档。`wf tree --query` 是同一件事。
- `wishframe_inspect` 省略 `page` 时遍历所有页面：唯一命中直接返回，多页同名返回列出候选
  页面 ID/名称的错误。它和 `wishframe_summary` / `wishframe_tree` 都会回读动态 `states`
  明细（名称、覆盖文案、`visible` 白名单、是否激活），写完 `set_state` 可以立刻核对。

### 推荐闭环（盲测智能体照此走即可自检）

```bash
wf new scratch/app.wfp --page p_main                                    # 1 创建干净原型
wf schema                                                               # 2 读协议与坐标约定
wf --file scratch/app.wfp --headless patch --dry-run --check \
   --summary "…" --ops-file ops.json                                    # 3 预检：不落盘
wf --file scratch/app.wfp --headless patch --check \
   --summary "…" --ops-file ops.json                                    # 4 提交 + 按页体检
wf --file scratch/app.wfp --headless snapshot --out preview.svg         # 5 出图肉眼验收
```

`--dry-run` 在文档副本上跑完整校验与体检，`valid:false` 就是"这批会被整批回滚"；
`--check` 会覆盖本次 ops 涉及的所有页面（含 `add_page` 新建的页）。

单页文档里 op 的 `page_id` 可以省略（服务端补唯一那一页）；多页文档必须显式写。
`wf` 的全局选项（`--file` / `--headless` / `--bridge`）写在子命令前后都认——
`wf mcp --file x.wfp` 与 `wf --file x.wfp mcp` 等价。

### 连接与安全

- Bridge 只监听 `127.0.0.1` 的**随机空闲端口**，每次启动生成新的 32 字节随机 token；
  `/rpc` 还校验 `Host` 必须是该回环地址、并拒绝带 `Origin` 的请求（防 DNS 重绑定）；
- 发现文件 `.wf-bridge.json`（`0600`，已在 `.gitignore` 中排除）记录 `{pid, addr, token, file_path, started_at}`；
- 每个请求必须带 `X-Wishframe-Token`，不匹配直接 `401`；
- GUI 正常退出会删掉发现文件（只删 token 属于本实例的那份，多窗口不会互删）；
  被强杀留下的残骸由 `wf` 探活失败时自动清理；
- Live 模式下 `doc.save` 只能写回 GUI 当前打开的文件；换路径请用桌面端的"另存为"；
- `--no-bridge` 可以完全关掉上述能力（纯离线画图）。

### 一次完整的人机来回

1. 人类在 GUI 里拖出骨架、给区域命名（`filter_bar`、`result_table`），并给关键部件钉批注；
2. 智能体 `wf summary` + `wf tree` 摸清结构，`wf inspect result_table` 看细节，据此写代码；
3. 智能体 `wf patch` 补上新部件，人类屏幕立刻出现变更高亮，可以直接拖拽微调或一键撤回；
4. 智能体 `wf diff --since <rev>` 精确拿到人类的微调，不必重读整张图。

## 当前状态

**M0–M5.4 已完成**：文档内核与命令总线、`mygo` 线框画布、DevTools Bridge 与 `wf`、
动态状态与自动布局、布局引擎 v2（`PlacementSpec`）、21 种控件与 28 枚内置图标、MCP Server
（14 个工具）、ZIP/JSON 双存储、单一 Scene 渲染源（M5.1）、协议与查询面收口（M5.2）、轻量页面跳转与 PNG 位图快照（M5.3），以及版本收口与跨平台发布流（M5.4）。
路线图与验收标准见 [`doc/spec.md` §8](doc/spec.md)。

门禁：`gofmt` / `go build` / `go vet` / `go tool mygo vet` / `go test -race ./...` 全绿。
**生产构建零 cgo**（只依赖标准库与 `mygo`）；`-race` 测试本身需要 cgo 与 C 工具链，
没有 GCC 的机器用 `go test -count=1 ./...` 代替。

| 文档 / 包 | 内容 |
| :--- | :--- |
| [`doc/spec.md`](doc/spec.md) | 产品定位、数据模型、GUI 规格、DevTools 协议、里程碑与待决事项（唯一事实来源） |
| [`internal/document`](internal/document) | 语义文档模型、派生方位标签、diff 引擎、自动布局求解器、动态状态解析 |
| [`internal/command`](internal/command) | 统一命令总线、原子事务、共享撤销栈 |
| [`internal/storage`](internal/storage) | `Store` 抽象、原子 JSON 单文件存储与 ZIP 多层级归档（`OpenStore` 按扩展名选择） |
| [`internal/gui`](internal/gui) | 画布几何与吸附、视图状态机、线框渲染、三栏工作区 |
| [`internal/bridge`](internal/bridge) | JSON-RPC 2.0 协议、方法分发、本地服务、发现文件、客户端、自描述 schema |
| [`internal/cli`](internal/cli) | `wf` 命令实现：模式路由、Live / Headless 传输、pack/unpack、紧凑 JSON 输出 |
| [`internal/mcp`](internal/mcp) | stdio MCP Server：14 个强类型工具、isError 语义、零 mygo 依赖 |
| [`internal/render`](internal/render) | 与后端无关的 Scene IR（`scene.go`：21 种控件的唯一排版）+ SVG 序列化（`wf snapshot` / MCP `wishframe_snapshot`），零 GUI 依赖 |
| [`cmd/wishframe`](cmd/wishframe) | GUI 入口（同时开启 Bridge） |
| [`cmd/wf`](cmd/wf) | CLI 入口（不依赖 mygo，体积与启动开销都远小于 GUI 二进制） |

`internal/gui` 内部分四层，越靠前越可无头测试：

1. `canvas_math.go` / `snap.go` —— 纯几何：坐标变换、命中检测、8 向手柄、吸附引擎；
2. `state.go` / `props.go` / `kinds.go` —— `Controller`：选择、拖拽草稿、以及经命令总线提交的编辑操作；
3. `wireframe.go` —— 消费 `render.Scene` 画到 mygo Painter（含选中框、手柄、参考线、标尺、批注角标、变更高亮）；
4. `app.go` / `outline.go` / `inspector.go` / `canvas_view.go` —— mygo 三栏工作区。

完整需求以 `doc/spec.md` 为唯一事实来源（single source of truth），本 README 只做导航；
字段级权威（`props` / 图标 / 原语形状）是 `wf schema` 的输出。

## 目录结构

```
Wishframe/
├── .github/workflows/ci.yml  gofmt / build / vet / test -race
├── cmd/
│   ├── wishframe/            GUI 入口：wishframe [--no-bridge] [file.wishframe.json]
│   └── wf/                   CLI 入口：wf <ping|summary|tree|inspect|diff|patch|save|annotations|check|snapshot|schema|new|mcp|pack|unpack>
├── doc/
│   └── spec.md               规格与设计文档
├── internal/
│   ├── document/             语义树 AST、派生方位标签、diff 引擎
│   ├── command/              统一命令总线、原子事务、共享撤销栈
│   ├── storage/              Store 抽象、原子 JSON 单文件与 ZIP 多层级归档
│   ├── bridge/               JSON-RPC 2.0 协议、分发、本地服务、发现文件、客户端
│   ├── mcp/                  stdio MCP Server（14 个工具）
│   ├── cli/                  wf 命令：模式路由、Live / Headless 传输、JSON 输出
│   ├── render/               纯 Go SVG 线框渲染（快照 / MCP）
│   └── gui/                  画布几何与吸附、视图状态机、线框渲染、三栏工作区
├── scratch/                  本地试验产物（只有 README 进版本库，其余忽略）
├── testdata/
│   └── sample.wishframe.json 完整合法的桌面端原型样例
├── go.mod
├── README.md
├── AGENTS.md                 面向 AI 编码代理的仓库约定
├── .gitignore
├── .gitattributes
└── .editorconfig
```

## 路线图

| 阶段 | 目标 | 状态 |
| :--- | :--- | :--- |
| M0 | 文档内核与命令总线：数据结构、撤销栈、Diff 引擎、Storage 抽象 | ✅ |
| M1 | `mygo` 线框画布 MVP：三栏工作区、控件渲染、拖拽/吸附、命名、批注、本地读写 | ✅ |
| M2 | DevTools 协议与 CLI：本地 Bridge、`wf` 命令行、实时刷新与变更高亮 | ✅ |
| M3 | 动态 States、Row/Column/Grid 自动布局、MCP Server、ZIP/JSON 双存储 | ✅ |
| M4 | 布局引擎 v2（`PlacementSpec`）、21 种控件、图标工具栏、官方 mygo 打包链路 | ✅ |
| M4.1 | 数据安全：未保存确认、NaN/Inf、保存竞态、坏文件启动 | ✅ |
| M4.2 | 交互与无障碍：失焦提交、中文内联报错、键盘导航、对比度与角色语义 | ✅ |
| M4.3 | 安全与资源边界：Live 保存路径、DNS 重绑定、历史/归档/文档上限 | ✅ |
| M5.1 | 单一渲染源：`internal/render/scene.go` 的 Scene IR，SVG 与画布共享排版 | ✅ |
| M5.2 | 协议收口：`doc.check` 单一封包、`doc.search`、`doc.undo/redo`、28 图标、`column_align`、`layout_notes` | ✅ |
| M5.3 | 轻量页面跳转（`link_page` + `Ctrl+Click`）、`broken_link` 体检、PNG 位图快照 | ✅ |
| M5.4 | 版本收口（单一真源 + `-ldflags` 注入）、三平台零 cgo 发布流（`release.yml`） | ✅ |
| M5.5 | 更强的跳转连线（Flow）、安装器与自动更新 | — |

完整的目标范围与验收标准见 [`doc/spec.md` §8](doc/spec.md)（那才是权威版本，本表只做导航）。

## 开发前提

- Go 1.27+（生产构建零 cgo；`go test -race` 需要 C 工具链）
- [mygo](https://github.com/egoist/mygo) `v1.0.0-beta.13`（纯 Go 原生 GUI，Windows / macOS / Linux）
- Windows 与 macOS 为一线目标平台

### 依赖边界

**应用运行时除 `mygo` 外没有第三方依赖。** `go.mod` 里另外几条 `// indirect` 来自
`tool github.com/egoist/mygo/cmd/mygo`（打包 CLI）自己的依赖链，例如
`go.digitalxero.dev/rpm`、`github.com/klauspost/compress`、`github.com/ulikunitz/xz`：

```bash
# 它们不会进入任何一个应用的二进制依赖树
go list -deps ./cmd/wishframe | grep -cE 'digitalxero|klauspost|ulikunitz|ProtonMail'   # → 0
go list -deps ./cmd/wf | grep -c mygo                                                  # → 0
```

### 测试与工具链

- `go test -race ./...` 依赖 cgo：**CI 在 ubuntu-latest 上强制执行**（GCC 现成）。
- Windows 上没有 GCC 时改用 `go test -count=1 ./...`（C-303）：生产构建零 cgo，
  只有竞态检测需要 C 工具链。
- CI 还会跑 `go tool mygo vet .`（框架自带的原生 UI 检查），本地同样建议跑一遍。
  注意它收的是**一个应用目录**、不是包模式：写成 `./...` 会被当成目录名，报 `chdir ./...`。

### 打包

仓库根部的 `mygo.json` + `resources/icon.png` 是官方构建工具链的入口：

```bash
go tool mygo vet .                  # Go vet + 原生 UI 规则（收一个目录，不是 ./...）
go tool mygo build -skip-installer  # 产物在 build/（已 gitignore），不打安装器
```

`docs/screenshot.png` 是 README 主图，可用
`WISHFRAME_DOCS_SHOT=1 go test ./internal/gui -run TestDocsScreenshot` 重新生成
（走真实渲染路径，样例取 `testdata/release-console.wfp`）。

`build/` 与 `/.mygo/` 都是构建缓存，不提交。`mygo build` 打包出来的
`build/windows-amd64/Wishframe.exe` 与 `go build ./cmd/wishframe` 的产物行为一致。

### 版本号与发版

版本号只有一个真源：`internal/bridge` 的 `defaultVersion`（出厂值，也是
`mygo.json` 的 `version` 的副本，有测试比对两者）。`bridge.ping`、`wf version`、
`wishframe --version` 与 MCP `serverInfo.version` 都读它。

发版构建用 `-ldflags` 覆盖它（tag 去掉 `v` 前缀）：

```bash
# CLI：直接注入 main.buildVersion
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.buildVersion=0.5.0" -o wf ./cmd/wf
./wf version        # 0.5.0

# GUI：mygo build 不支持 -ldflags，用 MYGO_LDFLAGS（排在它自己的 -ldflags 之后，-X 生效）
MYGO_LDFLAGS="-X main.buildVersion=0.5.0" go tool mygo build -skip-installer
./build/windows-amd64/Wishframe.exe --version   # 0.5.0
```

`.github/workflows/release.yml` 就是这个流程的自动化版本：`v*` tag 推上去会跑门禁、
三平台（windows/amd64、darwin/arm64、linux/amd64）零 cgo 构建、打包归档并附
`SHA256SUMS.txt`，最后用 `gh release create` 发版；`workflow_dispatch` 干跑一次只产
workflow artifacts，不建 Release。正式发行说明放 `doc/releases/<version>.md`
（缺省时退回 GitHub 自动生成）。

## 版本控制约定

- 分支 `main`；提交信息使用 Conventional Commits（`feat:` / `fix:` / `docs:` / `refactor:` / `test:` / `chore:`）。
- 仓库内换行一律 LF（`core.autocrlf=false` + `.gitattributes` 强制），请勿提交 CRLF。
- `CHANGELOG.md` / `TODO.md` / `NOTES.md` 属本地笔记，已在 `.gitignore` 中排除，不进仓库。
  需要长期保存的结论请写进 `doc/` 下的正式文档。

## 许可证

本项目以 [MIT 协议](LICENSE) 发布，Copyright (c) 2026 Wishframe contributors。
`mygo.json` 里的 `copyright` 与 `LICENSE` 保持一致；发版归档会自动带上 `LICENSE`。

第三方素材：

- 工具栏与 21 种控件的矢量图标来自 [IconMCP](https://iconmcp.com/)（MIT 协议），
  统一 16×16 outline 风格，内联在 [`internal/gui/icons.go`](internal/gui/icons.go)，
  运行期不联网、不引入额外依赖。
