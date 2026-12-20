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
- **14 个 MCP 工具 + 8 类结构化体检**：点名重叠、越界、文字裁剪、标题带碰撞、未知图标、
  悬空状态引用与坏跳转；快照支持纯 Go 生成的 SVG，在线 GUI 下另可出位图 PNG。
- **纯 Go、零 cgo**：Windows / macOS / Linux 一份代码，仓库自带零 cgo 的三平台发布流水线。

## 快速开始

### 启动 GUI

```bash
go run ./cmd/wishframe                                 # 空白文档
go run ./cmd/wishframe testdata/sample.wishframe.json  # 打开完整样例
```

首个窗口自动把整页缩放到窗口内（"适应窗口"随时可用）。启动时在原型文件旁边写下
`.wf-bridge.json`（随机 token，只监听 `127.0.0.1`），终端里的 `wf` 据此连上来读写同一份文档。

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
写之前先读 `wf schema`——它是 `kind` / `props` / 图标名 / 原语字段的权威清单。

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

14 个工具覆盖读（`summary` / `tree` / `search` / `inspect` / `diff`）、写（`patch` / `save` /
`undo` / `redo`）、批注、体检、快照与自描述。事务被回滚时返回 `isError: true` 与原因，会话不中断。

### 存储互转

```bash
wf pack   testdata/sample.wishframe.json proto.wfp
wf unpack proto.wfp back.wishframe.json
```

## 从源码构建

Go 1.27+；生产构建零 cgo（`-race` 测试本身需要 C 工具链）。

```bash
CGO_ENABLED=0 go build ./cmd/wf      # CLI：体积与启动开销都远小于 GUI
go tool mygo build -skip-installer   # GUI（输出目录见 mygo.json 的 out）
go test ./...
```

三平台产物（windows/amd64、darwin/arm64、linux/amd64）由 `.github/workflows/release.yml`
在打 `v*` tag 时构建，随附 `SHA256SUMS.txt`。

## 文档导航

- [`doc/spec.md`](doc/spec.md) — 产品定位、数据模型、GUI 规格、DevTools 协议、路线图（唯一事实来源）
- [`AGENTS.md`](AGENTS.md) — 仓库约定、包职责与工程边界（面向编码代理）
- `wf schema` / `wishframe_schema` — 字段级权威：21 种 kind 的 props、图标清单、17 个原语形状
- [`doc/releases/`](doc/releases) — 各版本发行说明

## 许可证

本项目以 [MIT 协议](LICENSE) 发布，Copyright (c) 2026 Wishframe contributors。

工具栏与控件的矢量图标来自 [IconMCP](https://iconmcp.com/)（MIT 协议），统一 16×16 outline 风格，
内联在代码里，运行期不联网、不引入额外依赖。
