# 愿型 Wishframe

> 人类用 GUI，智能体用上下文，双方共享同一个实时可编辑的空间平面。

Wishframe 是一款面向人类与 AI 智能体共同使用的低/中保真界面原型工具：Axure / Balsamiq 式的线框美学，
纯 Go（生产构建零 cgo）+ [mygo](https://github.com/egoist/mygo) 跨平台 GUI，
内置面向智能体的本地 DevTools 协议与 [MCP](https://modelcontextprotocol.io) Server。

![Wishframe：左侧原生 GUI（页面树、画布、检查器），右侧同一条命令总线上的 wf 终端](docs/screenshot.png)

*左：选中的「回滚」按钮带 `link_page` 跳转（检查器里可直接跳页，画布上 `Ctrl+点击` 也能跳）；
右：`wf version` / `wf check` / `wf snapshot` 的真实回执。样例原型是
[`testdata/release-console.wfp`](testdata/release-console.wfp)。*

## 核心特点

- **人机共用一条命令总线**：智能体的每次批量修改都是一个事务，人类按一次 `Ctrl+Z` 就能整条撤回；
  读语义树、读 diff、下发事务化修改都走结构化协议，不需要"看懂界面"或模拟点击。
- **21 种线框控件、28 枚矢量图标**：自动布局（`row` / `column` / `grid`）、动态状态、
  轻量页面跳转（`link_page`）、批注与几何体检。
- **两种存储无损互转**：`.wfp`（ZIP 多页归档，默认）与 `.wishframe.json`（Git 友好的纯文本），
  `wf pack` / `wf unpack` 随时互转。
- **自定义控件（控件集）**：把画布上的一组部件存成模板，跨文档一键放回；`.wfkit.json`
  纯文本可分享、可进 Git，`wf kit` 与 GUI 面板都能管。
- **页面流视图**：从 `link_page` 推导跳转关系（入口、孤儿页、失效跳转），
  `wf flow --mermaid` 直接出图，GUI 里点「流程」看图、`Alt+←` 回到上一页。
- **18 个 MCP 工具 + 8 类结构化体检**：点名重叠、越界、文字裁剪、标题带碰撞、未知图标、
  悬空状态引用与坏跳转；快照支持纯 Go 生成的 SVG，在线 GUI 下另可出位图 PNG。
- **纯 Go、零 cgo**：Windows / macOS / Linux 一份代码，仓库自带零 cgo 的三平台发布流水线。

## 快速开始

### 启动 GUI

```bash
go run ./cmd/wishframe                                 # 空白文档
go run ./cmd/wishframe testdata/sample.wishframe.json  # 打开完整样例
```

启动时会在原型文件旁边写下 `.wf-bridge.json`（随机 token，只监听 `127.0.0.1`），
终端里的 `wf` 据此连上来读写同一份文档。

### 让智能体接管（`wf`）

```bash
wf summary                                # 文档概览：页面、视口、未解决批注
wf tree --page main_window                # 语义树（带派生方位标签）
echo '[{"type":"rename","node_id":"n_tree","name":"outline_tree"}]' \
  | wf patch --summary "rename the outline"   # 事务化改画布，人类立刻看到
wf check --strict                         # 8 类体检，有任何诊断即退出码 1
wf --file app.wfp --headless tree         # 没有 GUI 时直接读磁盘，同一套校验与回滚
```

stdout 只有一行紧凑 JSON，诊断走 stderr，退出码 `0`（成功）/ `1`（运行失败）/ `2`（用法错误）。
写之前先读 `wf schema`——控件、图标与操作字段都能在那里查到。

### 接到 MCP 客户端

```jsonc
// Claude Desktop 的 claude_desktop_config.json
{
  "mcpServers": {
    "wishframe": {
      "command": "wf",
      "args": ["mcp"]   // 连正在运行的 GUI；完全离线用 ["--file", "app.wfp", "--headless", "mcp"]
    }
  }
}
```

18 个工具覆盖读（`summary` / `tree` / `search` / `inspect` / `diff`）、写（`patch` / `save` /
`undo` / `redo`）、批注、体检、快照与自描述。事务被回滚时返回 `isError: true` 与原因，会话不中断。

### 存储互转

```bash
wf pack   testdata/sample.wishframe.json proto.wfp
wf unpack proto.wfp back.wishframe.json
```

## 下载与安装

发版产物来自 `.github/workflows/release.yml`（三平台零 cgo 构建）：

| 平台 | 原生安装包（推荐给使用者） | 便携包（开发者 / CI） |
| :--- | :--- | :--- |
| Windows | `wishframe-setup-<ver>-amd64.exe`（NSIS 安装程序，注册文件关联） | `wishframe-<ver>-windows-amd64.zip` |
| macOS | `wishframe-<ver>-darwin-arm64.dmg`（拖进 Applications） | `wishframe-<ver>-darwin-arm64.tar.gz` |
| Linux | `wishframe_<ver>_amd64.deb` / `wishframe-<ver>-1.x86_64.rpm` | `wishframe-<ver>-linux-amd64.tar.gz` |

- 原生安装包会注册 `.wfp` / `.wishframe` 的文件关联：**双击原型文件即用 Wishframe 打开**
  （Windows 与 Linux 安装时注册，macOS 随 `.app` 的 Info.plist 生效）。
- 便携包解压后同时拿到 GUI（`wishframe`）与 `wf` CLI，适合放进 `PATH` 做脚本与智能体接入。
- Linux 包只依赖 GTK（`linux.webview: false`）：愿型是纯原生 GPU UI，不拉 WebKitGTK。
- 所有产物都在 `SHA256SUMS.txt` 里，发布页可校验。

## 离线演示导出

把整份原型导出成**一个** `.html` 文件，双击即可在浏览器里点着走（不依赖网络，也不装任何东西）：

```bash
wf export html --out demo.html                 # 连在线 GUI，导出当前文档
wf --file app.wfp --headless export html --out demo.html   # 离线导出
```

- 每页画面与画布 / SVG 快照同源；`link_page` 的节点变成可点击热区（键盘 `Enter` 也能点）；
- 顶部有页面切换、`← 返回`（`Alt+←`）、`高亮热区 (H)`、`适应窗口 / 100%`、`批注` 抽屉；
- 断链热区点击只在顶部提示「目标页不存在」，不会跳转；
- 导出文件不引用任何 CDN / 字体 / 脚本，可以邮件、U 盘、内网随便传；
- GUI 里点工具栏「导出 HTML」走同一个导出器。

## 数据安全

- **3 代滚动备份**：每次保存前把上一版存成 `app.wfp.bak1`（再往前是 `.bak2`、`.bak3`）。
  网络盘 / 移动盘写不进去时自动改存到用户配置目录的 `wishframe/backups`，并在状态栏说一句。
- **防崩溃自动草稿**：文档改动后每 30 秒落一份草稿（未保存文档放用户配置目录，
  已保存文档放原目录的 `.<name>.wf-autosave`）。下次启动会提示有可恢复内容，
  点工具栏「恢复」查看历史备份与草稿。恢复出来的内容**不会自动覆盖**原文件，确认后按 `Ctrl+S`。
- 在 Git 项目里建议忽略这些本地恢复文件：

```gitignore
*.bak1
*.bak2
*.bak3
*.wf-autosave
```

## 从源码构建

Go 1.27+；生产构建零 cgo（`-race` 测试本身需要 C 工具链）。

```bash
CGO_ENABLED=0 go build ./cmd/wf      # CLI（零 GUI 依赖）
go tool mygo build -skip-installer   # GUI
go test ./...
```

三平台产物（windows/amd64、darwin/arm64、linux/amd64）由 `.github/workflows/release.yml`
在打 `v*` tag 时构建，随附 `SHA256SUMS.txt`。

## 文档导航

- [`doc/spec.md`](doc/spec.md) — 产品规格：数据模型、GUI、DevTools 协议与路线图
- [`AGENTS.md`](AGENTS.md) — 仓库约定与工程边界（面向编码代理）
- `wf schema` / `wishframe_schema` — 查看全部控件、图标与操作字段
- [`doc/releases/`](doc/releases) — 各版本发行说明
- `wf kit` — 自定义控件集（`wf kit list` 看一眼，`wf kit export` 分享）
- `wf flow` — 页面流转图（`wf flow --mermaid` 直接得到可粘贴的 Mermaid）
- `wf export html` — 导出单文件离线 HTML 演示（`wf export html --out demo.html`）

## 许可证

本项目以 [MIT 协议](LICENSE) 发布，Copyright (c) 2026 Wishframe contributors。

工具栏与控件图标来自 [IconMCP](https://iconmcp.com/)（MIT），已内联打包。
