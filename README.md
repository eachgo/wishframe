# 愿型 Wishframe

> 人类用 GUI，智能体用上下文，双方共享同一个实时可编辑的空间平面。

Wishframe 是一款面向人类与 AI 智能体共同使用的低/中保真界面原型工具：Axure / Balsamiq 式的线框美学，
纯 Go（零 cgo）+ [mygo](https://github.com/egoist/mygo) 原生跨平台 GUI，内置面向智能体的本地 DevTools 协议。

- 人类拖拽搭骨架、命名部件、钉批注；
- 智能体通过结构化协议读语义树、读 diff、下发事务化修改；
- 两条路径共用一条命令总线（人类 `Ctrl+Z` 可以撤回智能体的修改）。

## 快速开始

```bash
go run ./cmd/wishframe                                  # 打开空白 main_window 文档
go run ./cmd/wishframe testdata/sample.wishframe.json   # 直接打开一份完整样例
```

首个窗口会自动把整页缩放到窗口内（"适应窗口"随时可用）。`go run ./cmd/wishframe` 是唯一的入口，
原型文件是可直接 `git diff` 的单文件 JSON（`*.wishframe.json`）。

### 交互速查

| 操作 | 手势 / 快捷键 |
| :--- | :--- |
| 选中 | 左键点击画布部件，或点左栏大纲里的行 |
| 移动 | 按住部件拖动（过程中显示吸附参考线，松手才提交 1 条事务） |
| 缩放部件 | 拖 8 向手柄中的任意一个，尺寸不小于 24×20 |
| 平移画布 | 空格 + 左键拖动，或中键拖动 |
| 缩放画布 | 滚轮 / 触控板捏合（以指针为锚点），`适应窗口`、`100%` 可复位 |
| 改名 | 大纲里双击或 `F2`；也可在右侧检查器的"名称"里回车提交 |
| 删除 | `Delete` |
| 插入部件 | 点左栏"控件"托盘（插入到选中容器或页面根） |
| 钉批注 | 画布上右键部件，或在检查器底部填 kind + body |
| 撤销 / 重做 | `Ctrl+Z` / `Ctrl+Y`、`Ctrl+Shift+Z` |
| 保存 / 另存为 | `Ctrl+S` / 顶部按钮（首次保存会弹出路径输入） |
| 网格吸附 | 顶部"网格"复选框（`Ctrl+G`） |

## 当前状态

**M1 已完成 · 线框画布 MVP 可用**：三栏工作区、18 种控件线框渲染、拖拽/缩放/吸附、大纲与检查器、
批注、本地 JSON 读写全部打通；人类的所有修改都经统一命令总线提交，与 M0 的撤销栈、diff 引擎共用一套。
`gofmt` / `go build` / `go vet` / `go test -race ./...` 全绿，零 cgo。

| 文档 / 包 | 内容 |
| :--- | :--- |
| [`doc/spec.md`](doc/spec.md) | 产品定位、数据模型、GUI 规格、DevTools 协议、里程碑与待决事项（唯一事实来源） |
| [`internal/document`](internal/document) | 语义文档模型、派生方位标签、diff 引擎 |
| [`internal/command`](internal/command) | 统一命令总线、原子事务、共享撤销栈 |
| [`internal/storage`](internal/storage) | `Store` 抽象与原子 JSON 单文件存储 |
| [`internal/gui`](internal/gui) | 画布几何与吸附、视图状态机、线框渲染、三栏工作区 |
| [`cmd/wishframe`](cmd/wishframe) | GUI 入口 |

`internal/gui` 内部分四层，越靠前越可无头测试：

1. `canvas_math.go` / `snap.go` —— 纯几何：坐标变换、命中检测、8 向手柄、吸附引擎；
2. `state.go` / `props.go` / `kinds.go` —— `Controller`：选择、拖拽草稿、以及经命令总线提交的编辑操作；
3. `wireframe.go` —— 18 种控件的线框绘制（含选中框、手柄、参考线、批注角标、变更高亮）；
4. `app.go` / `outline.go` / `inspector.go` / `canvas_view.go` —— mygo 三栏工作区。

完整需求以 `doc/spec.md` 为唯一事实来源（single source of truth），本 README 只做导航。

## 目录结构

```
Wishframe/
├── .github/workflows/ci.yml  gofmt / build / vet / test -race
├── cmd/
│   └── wishframe/            GUI 入口：wishframe [file.wishframe.json]
├── doc/
│   └── spec.md               规格与设计文档
├── internal/
│   ├── document/             语义树 AST、派生方位标签、diff 引擎
│   ├── command/              统一命令总线、原子事务、共享撤销栈
│   ├── storage/              Store 抽象与原子 JSON 单文件存储
│   └── gui/                  画布几何与吸附、视图状态机、线框渲染、三栏工作区
├── testdata/
│   └── sample.wishframe.json 完整合法的桌面端原型样例
├── go.mod
├── README.md
├── AGENTS.md                 面向 AI 编码代理的仓库约定
├── .gitignore
├── .gitattributes
└── .editorconfig
```

M2 起将新增 `internal/bridge/`（DevTools Bridge，JSON-RPC 2.0）。

## 路线图

| 阶段 | 目标 |
| :--- | :--- |
| M0 | ✅ 已完成 · 文档内核与命令总线：数据结构、Undo 栈、Diff 引擎、Storage 抽象 |
| M1 | ✅ 已完成 · mygo 线框画布 MVP：三栏工作区、18 种控件渲染、拖拽/吸附、命名、批注、本地读写 |
| M2 | DevTools 协议与 CLI：本地 Bridge、`wf` 命令行、实时热更新与变更高亮 |
| M3 | 动态 States、Row/Column 自动布局、MCP Server、定稿打包格式 |

## 开发前提

- Go 1.27+
- [mygo](https://github.com/egoist/mygo) `v1.0.0-beta.13`（纯 Go 原生 GUI，Windows / macOS / Linux）
- Windows 与 macOS 为一线目标平台

新增依赖只允许 `mygo`；CI 的 `go test -race ./...` 会真跑 `ui.Tester` 的无头渲染测试，
因此画布与工作区的行为改动必须同时更新像素级或交互级断言。

## 版本控制约定

- 分支 `main`；提交信息使用 Conventional Commits（`feat:` / `fix:` / `docs:` / `refactor:` / `test:` / `chore:`）。
- 仓库内换行一律 LF（`core.autocrlf=false` + `.gitattributes` 强制），请勿提交 CRLF。
- **`CHANGELOG.md` 与 `TODO.md` 属本地笔记，已在 `.gitignore` 中排除，不进仓库。**
  需要长期保存的结论请写进 `doc/` 下的正式文档。

## 许可证

尚未选定（见本地 `TODO.md` 待决项）。
