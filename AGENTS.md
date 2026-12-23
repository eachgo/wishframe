# AGENTS.md — 仓库约定（面向人类与 AI 编码代理）

本文件只写"怎么在这个仓库里干活"，产品需求看 [`doc/spec.md`](doc/spec.md)。

## 硬性约定

1. **`CHANGELOG.md` / `TODO.md` / `NOTES.md` 是本地笔记，永不提交。**
   它们已在 `.gitignore` 中排除。`git add -A` 时忽略它们的出现；
   不要用 `git add -f` 强行加进来，也不要把它们的内容搬进提交信息凑数。
   需要留档的决策写进 `doc/` 下的正式文档，并随代码一起提交。
2. **换行符一律 LF。** 仓库配置为 `core.autocrlf=false`，由 `.gitattributes` 强制。
   提交前若 `git diff` 出现整文件改写，先检查换行符而不是重写文件。
3. **不要提交构建产物与运行时状态**：`dist/`、`build/`、`bin/`、`*.exe`、`.mygo/`、
   `mygo_windows_*.syso`、`.wf-bridge.json`（Bridge 发现文件），以及本地压缩包
   （`*.7z`/`*.zip`/`*.tar*`）。
4. **临时试验产物放 `scratch/`**：那里只有 `scratch/README.md` 进版本库，其余内容被 `.gitignore` 忽略，
   因此在仓库里随手 `wf new scratch/xxx.wfp`、导出 JSON、存截图都不会污染 `git status`。
   需要长期保存并参与测试的示例放 `testdata/`。
5. **单一事实来源**：`doc/spec.md`。它写架构、协议不变量、边界与速查表；`README.md` 只负责
   "对外第一眼"（定位、快速开始、最小构建）；本文件只写"怎么干活"。`props` / 图标 / 原语的**字段级**权威是 `bridge.BuildSchema()`
   （`wf schema`），不要在文档里复制字段表。三者冲突时：先改 `doc/spec.md`，再改代码，
   或在提交说明里写明偏离原因。

## 目录与包职责

```
cmd/wishframe/   GUI 入口（同时开启本地 Bridge）
cmd/wf/          CLI 入口（不依赖 mygo，体积与启动开销都远小于 GUI 二进制）
internal/
  document/      语义文档模型、派生方位标签、diff 引擎、自动布局求解器、动态状态解析
  command/       统一命令总线、原子事务、共享撤销栈
  storage/       Store 抽象、原子 JSON 单文件与 ZIP 多层级归档（OpenStore 按扩展名分派）
  render/        与后端无关的 Scene IR（21 种控件的唯一排版）+ SVG 序列化，零 mygo 依赖
  bridge/        JSON-RPC 2.0 协议、方法分发、本地服务、发现文件、客户端、自描述 schema
  cli/           wf 命令实现：模式路由、Live / Headless 传输、pack/unpack、紧凑 JSON 输出
  kit/           自定义控件与控件集：全局库（.wfkit.json）、提取归零、放置重映射，零 mygo 依赖
  mcp/           stdio MCP Server：18 个强类型工具、isError 语义
  gui/           画布几何与吸附、视图状态机、线框渲染、三栏工作区（唯一允许 import mygo 的库）
doc/             spec.md（唯一事实来源）与 releases/<version>.md（发行说明）
testdata/        长期保存、参与测试与截图的原型样例
```

`internal/gui` 内部按"越靠前越可无头测试"分四层：

1. `canvas_math.go` / `snap.go` —— 纯几何：坐标变换、命中检测、8 向手柄、吸附引擎；
2. `state.go` / `props.go` / `kinds.go` —— `Controller`：选择、拖拽草稿、经命令总线提交的编辑操作；
3. `wireframe.go` —— 消费 `render.Scene` 画到 mygo Painter（选中框、手柄、参考线、标尺、批注角标、变更高亮）；
4. `app.go` / `outline.go` / `inspector.go` / `canvas_view.go` —— mygo 三栏工作区。

`scratch/` 与 `dist/` 是本地目录（见"硬性约定"）：前者放随手试验，后者放本地构建的二进制。

## 构建、打包与发布

```bash
gofmt -l .                     # 必须为空
go build ./...
go vet ./...
go tool mygo vet .             # 原生 UI 规则（收一个目录，不是 ./...）
go test ./...                  # 有 C 工具链时用 go test -race -count=1 ./...
go tool mygo build -skip-installer   # GUI + 安装器入口；产物在 mygo.json 的 out（build/）
CGO_ENABLED=0 go build ./cmd/wf      # CLI，必须能独立编出来
```

README 主图 `docs/screenshot.png` 由
`WISHFRAME_DOCS_SHOT=1 go test ./internal/gui -run TestDocsScreenshot` 重生成
（走真实渲染路径，样例取 `testdata/release-console.wfp`）。

文件关联与原生安装包由 `mygo.json` 驱动（`fileAssociations`、`linux.webview/formats`），
`TestMygoManifestForDesktopDistribution` 盯着这几项，改清单要同步该测试。桌面入口
注册了 `mygo.App.OnOpenFile`：冷启动可能在 `WhenReady` 之前到达，先暂存再打开。

发版走 `.github/workflows/release.yml`：`v*` tag 触发三平台零 cgo 构建 + `SHA256SUMS.txt` +
GitHub Release；`workflow_dispatch` 只产 workflow artifacts（正式打 tag 前的干跑）。
版本号注入用 `-X main.buildVersion=…`（CLI）或 `MYGO_LDFLAGS`（GUI，`mygo build` 不接受
`-ldflags`，而 `MYGO_LDFLAGS` 追加在它自己的之后）。`doc/releases/<version>.md` 是发行说明。

## 提交规范

- 分支 `main`；提交信息使用 Conventional Commits：`<type>(<scope>): <subject>`
  - type：`feat` `fix` `docs` `refactor` `perf` `test` `build` `chore` `ci`
  - scope 建议：`doc`、`engine`、`command`、`storage`、`bridge`、`gui`、`cli`
- 主题行 ≤ 72 字符，祈使句，不带句号；细节写正文。
- 一个提交只做一件事。跨层的原子性改动（如"新增 `move_resize` 命令 + 撤销 + 测试"）允许合并为一个提交。

## 代码约定

- 纯 Go，**生产构建零 cgo**（`-race` 测试本身依赖 cgo），只依赖标准库与 `mygo`；
  新增第三方依赖需在提交说明中说明理由。
- `go build ./...`、`go vet ./...`、`go tool mygo vet .`、`go test ./...` 必须干净通过
  （`mygo vet` 只收一个应用目录，它内部自己跑 `go vet ./...`；写成 `./...` 会被当成目录名）。
  带 `-race` 的测试需要 cgo/GCC：CI（ubuntu）强制跑 `go test -race ./...`，
  Windows 上无 gcc 时退化为 `go test -count=1 ./...`（C-303）。
- `go.mod` 里的 `tool github.com/egoist/mygo/cmd/mygo` 只用于打包，它的 indirect 依赖
  **不得进入应用二进制**；改依赖后跑一次
  `go list -deps ./cmd/wishframe | grep -cE 'digitalxero|klauspost|ulikunitz|ProtonMail'` 确认是 0。
- 打包入口是仓库根部的 `mygo.json`（`out: build`、`main: ./cmd/wishframe`）与
  `resources/icon.png`；`build/`、`/.mygo/`、`mygo_windows_*.syso` 都是产物，不提交。
- **版本号只有一个真源**：`internal/bridge` 的 `defaultVersion`（`var version` 初值），
  `mygo.json` 的 `version` 必须与它相同（`TestVersionMatchesMygoJSON` 盯着）。
  发版用 `-X main.buildVersion=…`（CLI）或 `MYGO_LDFLAGS`（GUI）覆盖，不要手改代码里的版本。
  新增入口二进制时也要读 `bridge.Version()`，别再定义第二份版本常量。
- 发版只走 `.github/workflows/release.yml`；**tag 与 push 由人决定**，代理只做本地提交。
- 数据模型用显式结构体 + JSON tag，不使用 `map[string]any` 作为文档模型。
- 所有文档修改必须经命令总线，GUI 与 Agent 共用同一入口；不要在 GUI 里直接改 AST。
- 事务要么全部生效要么全部回滚；新增命令必须附带回滚测试。

### GUI（`internal/gui`）额外约定

- **mygo 只出现在 `internal/gui` 与 `cmd/wishframe`**：`internal/document`、`internal/command`、
  `internal/storage`、`internal/bridge`、`internal/cli`、`internal/mcp`、`internal/render`、`cmd/wf`
  都必须保持零 GUI 依赖（间接也不行）。新增包若想 import `internal/gui`，先问一句"CLI 需要它吗"。
- **几何与吸附保持纯 Go**：`canvas_math.go` / `snap.go` 不 import mygo，
  这样 `go test -race ./...` 在无显示器环境也能全量验证。
- **拖拽/缩放只改本地预览**：过程中只更新 `Controller` 的拖拽草稿（`DragDraft`）与吸附参考线
  （`Guide` / `Controller.guides`），松手时提交**唯一一条** `OpMoveResize` 事务；
  不要为每个 pointer move 提交事务。
- **UI 断言要有证据**：画布与工作区的改动用 `ui.NewTester`（无头）做像素或交互断言，
  不要只靠"看起来对"。改了绘制就要同时过 `wireframe_test.go` 与 `internal/render/svg_test.go`。
- **21 种控件的排版只有一处**：`internal/render/scene.go` 的 `BuildPageScene` 产出与后端
  无关的 Scene IR，SVG 快照与画布都消费它。加控件/改几何只改 scene.go，两个后端各只负责
  "把 DrawOp 画出来"（`svg.go` 序列化、`wireframe.go` 的 `paintScene`）。
  不要把绘制逻辑写回 `wireframe.go`：那会立刻重新长出两套画法。
- `p.Line` 只画轴对齐线段，斜线必须用 `strokeSeg`（内部走 `Path`），否则会退化成 1px 边线。
- `p.Line` 之外不要自造变换；需要旋转文字时用 `p.Transform(ui.Rotation(deg).Around(x, y), fn)`。
- **PNG 位图快照只在 `internal/gui`**：`page.snapshot` 的 `format=png` 靠
  `bridge.LiveRasterizer` 能力接口注入，实现在 `internal/gui/snapshot.go`
  （`ui.NewTester` 离屏窗口 + 同一份 Scene IR）。不要把这个能力挪进 `render`/`cli`/`mcp`，
  也不要高频调用（mygo 的 Tester 会装进程级诊断钩子，公开 API 无法卸载）。
- **保存前先提交草稿**：`App.save()` 先调 `flushInspectorDrafts()`，再写盘。新增检查器字段时
  要保证它的草稿能被这个函数提交（与文档一致时走 `ErrNoChange` 短路），否则会出现
  "已保存" 但盘上没有刚输入的内容。
- **切页只有一条路径**：新增任何"跳页"入口都要调 `afterPageChanged(name)`（适应窗口、
  大纲回顶、页面列表滚入视野、播报），不要在入口里各写一份。
- **体检计数与行数必须一致**：`CheckReport`/`CheckSet` 的 `Errors+Warnings+Infos == 行数`，
  新增严重级别要同时改 `Total()` 与 GUI 的 `checkSummary`/`checkCount`。
- **跨协程只能经 `ui.Context.Post` 更新 UI**：Bridge 的 HTTP 协程会触发重绘，
  `App.requestRefresh()` 已经把这件事收口；不要从任意协程直接写 mygo 信号。

### 智能体平面（`internal/bridge`、`internal/cli`、`internal/mcp`、`cmd/wf`）额外约定

- **上面列出的 `bridge` / `cli` / `mcp` 与 `cmd/wf` 严禁 import mygo**（间接也不行）：
  `go list -deps ./cmd/wf` 里出现 `github.com/egoist/mygo` 就是回归。`wf` 必须始终是
  体积与启动开销都远小于 GUI 二进制的纯命令行程序。
- **同一套分发**：Live（Bridge）与 Headless（磁盘）必须走同一个 `bridge.Handler`，
  新增方法只写一份；用 `bridge.Backend` 抽象两端差异，不要在 CLI 里另写一份语义。
- **协议强类型**：新增 RPC 方法必须同时给出 typed Params/Result、错误码映射与回滚测试；
  参数与结果不使用 `map[string]any`。
  两处"作者"语义不同，别混：`tx.apply` **整个事务的作者**由服务端强制写成 `agent`
  （请求里没有、也不该有 author 字段）；`add_annotation` 的**单条批注** `author` 可省略，
  省略时服务端默认记为 `agent`。
- **安全边界不许放宽**：只监听 `127.0.0.1` 的随机端口，每次启动新随机 token，
  `X-Wishframe-Token` 必须常量时间比较；`.wf-bridge.json` 固定 `0600` 且不进版本库；
  GUI 退出必须删除发现文件，并对残骸做探活清理。
- **HTML 导出只读**：`render.DocumentHTML` 是纯函数（零 GUI 依赖、无外部资源、字节级
  确定）；`doc.export_html` 只返回字符串、不写盘，写盘归 CLI/GUI；**不要**把它包成 MCP 工具
  （工具集固定 18 个，不向 MCP 暴露写盘或大段 HTML）。
- **CLI 输出契约**：stdout 只有一行紧凑 JSON，诊断走 stderr，退出码 `0/1/2`。
  改动输出结构等于改 API，必须同步 `doc/spec.md` §6.4 的 `wf` 子命令速查。

### MCP（`internal/mcp`）额外约定

- **stdout 只写协议帧**：一行一个 JSON 对象；任何日志、告警、调试输出一律走 stderr，
  写错一行就会让 MCP 客户端断开连接。
- **工具失败 != 协议失败**：事务回滚、找不到节点这类问题必须返回 `isError: true` 的**结果**
  （会话继续、模型可读），只有 JSON-RPC 层面的错误才用 error 帧。
- 新增工具要同时写 JSON Schema、`ToolNames`、以及 mcp_test 里的成功与失败用例；
  工具名统一 `wishframe_` 前缀，必须一一对应 `bridge` 的既有方法，不要在 MCP 里发明新语义。
- **唯一的例外是 `wishframe_schema`**：它是元数据不是状态，对应离线的 `wf schema`
  而不是某个 RPC 方法。自描述文档只有 `bridge.BuildSchema()` 一份实现，
  MCP 与 CLI 都是薄壳——新增 kind / prop / op 时只改 `document` / `command` 的元数据，
  两个入口会自动同步（有测试比对两边输出）。
- 与 CLI 一样**严禁 import mygo**。

## 里程碑纪律

**M0–M5.4 全部完成**（文档内核、`mygo` 线框画布、DevTools Bridge 与 `wf`、动态 States 与
自动布局、MCP Server、ZIP/JSON 双存储、布局引擎 v2、数据安全、交互无障碍、安全与资源边界、
单一 Scene 渲染源、协议/查询面收口、轻量页面跳转与 PNG 位图快照）。
进度与验收标准只看 [`doc/spec.md` §8](doc/spec.md)，本文件不再重复里程碑细节。

已定型、不要随手改动的边界：

- `internal/document` / `internal/command` / `internal/storage` 是内核：画布、检查器、Bridge、
  CLI、MCP 都只能经命令总线提交修改，不得绕过总线直接改 AST。
- **自动布局只产出结果、不改 AST**：`ComputePageLayout` 返回 `节点 ID → Rect`，
  画布与命中检测都经 `RenderState.RectOf` 取同一份坐标；不要在绘制里另算一遍。
- **动态状态只有一处求值**：可见子节点与覆盖文案统一走
  `document.VisibleChildren` / `EffectiveText` / `EffectiveNodeView`，不要在 GUI 或协议里重复判断。
- `internal/bridge` 是协议与分发的唯一实现；`internal/cli` 与 `internal/mcp` 只是它的外壳，
  新能力一律加在 bridge 方法上，再薄封装到 CLI / MCP。
- `internal/gui` 负责人类平面：`Controller` 已满足 `bridge.Backend`（经由 `BridgeBackend`），
  外部事务由 `onBusEvent` 自动归一化（脏标记、选区清理、智能体高亮）。
  订阅者按 revision 严格递增收到事件（`Bus` 在锁内入队、锁外派发），回调里再读
  总线不会自锁。
- **会话边界**：Live 模式下 GUI、Bridge、`wf` 说的是同一份内存文档与同一个撤销栈；
  Headless 每次调用各自读盘、没有跨进程历史（`wf undo` 必报空），并发写盘是
  Last-Write-Wins（整份原子替换，无跨进程锁）。
- **写盘归属**：Live 的 `doc.save` 只许写回 GUI 当前文件——空白会话给出 `path` 也拒
  （-32602）；`samePath` 只做绝对化 + Clean + 大小写归一化，不解析符号链接。
- **页面流是纯推导**：`document.BuildFlow` 只读 `props.link_page` 与页面顺序，不新增
  持久化字段。新增"页面之间的关系"时先问一句"能不能从现有字段算出来"——能就别加字段。
  `doc.flow` / `wf flow` / GUI 流程视图共用这一份推导，不要在别处再遍历一遍跳转。
- **控件集只经 `internal/kit`**：`.wfkit.json` 的解码/校验/原子写盘与坐标归零都收在
  `internal/kit`，Bridge / CLI / MCP / GUI 都调它，不要在别处再写一份读写逻辑。
  `document.ValidatePageID` 同时是 kit 与 stencil 的 ID 规则（ID 就是文件名片段）；
  提取时清空 `link_page` / `states` / `active_state`，放置时整组只提交**一笔**事务。
- **测试必须隔离控件集目录**：`internal/gui` 的 `TestMain` 已把 `WISHFRAME_KIT_DIR` 指到临时目录，
  新增涉及 kit 的测试也要 `t.Setenv("WISHFRAME_KIT_DIR", t.TempDir())`，绝不碰用户真实配置。
- **写盘必须带备份**：所有落盘入口（GUI `Ctrl+S` / 另存为、Live `doc.save`、Headless 写回）
  都经 `storage.SaveWithBackup`，不要在别处直接 `store.Save`——3 代 `.bak` 与降级提示靠它。
- **自动草稿在后台写**：`gui/recovery.go` 的调度器只用一个 `time.Timer`（脏了重置），
  写盘在 goroutine 里串行化；`RequestClose` 会 `stopDrafts()`，新增关闭路径要一并停。
  测试用 `InitRecovery(短间隔, t.TempDir())` 注入，别碰用户真实恢复目录。
- **响应体上限**：请求 8 MiB、响应 32 MiB（`maxRequestBytes` / `maxResponseBytes`），
  客户端超限报 `ErrResponseTooLarge`，不要用 `io.LimitReader` 静默截断。
- **页面 ID 校验只有一处**：`document.ValidatePageID`，文档校验、`add_page` 与 ZIP
  归档条目名共用；归档读回时还校验 `manifest.format`、重复条目与 `page.ID` 一致性。
- 存储按扩展名分派：`storage.OpenStore(path)` 是唯一入口，`.wfp` 与 `.wishframe` 走 ZIP
  （`storage.IsArchivePath` 是唯一判断点），其余走单文件 JSON（`.wishframe.json`）；
  新增格式要同时补 `OpenStore` 分支、往返测试与 `wf pack/unpack`。
- 继续保持纯 Go（生产构建零 cgo）；除 `mygo` 外不新增第三方依赖。
