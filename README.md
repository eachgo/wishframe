# 愿型 Wishframe

> 人类用 GUI，智能体用上下文，双方共享同一个实时可编辑的空间平面。

Wishframe 是一款面向人类与 AI 智能体共同使用的低/中保真界面原型工具：Axure / Balsamiq 式的线框美学，
纯 Go（零 cgo）+ [mygo](https://github.com/egoist/mygo) 原生跨平台 GUI，内置面向智能体的本地 DevTools 协议。

- 人类拖拽搭骨架、命名部件、钉批注；
- 智能体通过结构化协议读语义树、读 diff、下发事务化修改；
- 两条路径共用一条命令总线（人类 `Ctrl+Z` 可以撤回智能体的修改）。

## 当前状态

**Pre-M0 · 架构讨论稿。** 尚无代码，仅有一份产品与技术规格说明书：

| 文档 | 内容 |
| :--- | :--- |
| [`doc/spec.md`](doc/spec.md) | 产品定位、数据模型、GUI 规格、DevTools 协议、里程碑与待决事项 |

完整需求以 `doc/spec.md` 为唯一事实来源（single source of truth），本 README 只做导航。

## 目录结构

```
Wishframe/
├── doc/                规格与设计文档
│   └── spec.md
├── README.md
├── AGENTS.md           面向 AI 编码代理的仓库约定
├── .gitignore
├── .gitattributes
└── .editorconfig
```

代码目录将随 M0（文档内核与命令总线）落地而出现，规划如下：

```
cmd/wishframe/           GUI 与 CLI 入口
internal/document/       语义树 AST、布局计算、diff 引擎
internal/command/        统一命令总线、事务、撤销栈
internal/storage/        Storage 抽象（单文件 JSON / ZIP 归档）
internal/bridge/         DevTools Bridge（JSON-RPC 2.0）
internal/gui/            mygo 线框画布
```

## 路线图

| 阶段 | 目标 |
| :--- | :--- |
| M0 | 文档内核与命令总线：数据结构、Undo 栈、Diff 引擎、Storage 抽象，`go test -race ./...` 全绿 |
| M1 | mygo 线框画布 MVP：三栏工作区、控件渲染、拖拽/吸附、部件命名、批注钉、本地读写 |
| M2 | DevTools 协议与 CLI：本地 Bridge、`wf` 命令行、实时热更新与变更高亮 |
| M3 | 动态 States、Row/Column 自动布局、MCP Server、定稿打包格式 |

## 开发前提

- Go 1.27+
- [mygo](https://github.com/egoist/mygo)（纯 Go 原生 GUI，Windows / macOS）
- Windows 与 macOS 为一线目标平台

## 版本控制约定

- 分支 `main`；提交信息使用 Conventional Commits（`feat:` / `fix:` / `docs:` / `refactor:` / `test:` / `chore:`）。
- 仓库内换行一律 LF（`core.autocrlf=false` + `.gitattributes` 强制），请勿提交 CRLF。
- **`CHANGELOG.md` 与 `TODO.md` 属本地笔记，已在 `.gitignore` 中排除，不进仓库。**
  需要长期保存的结论请写进 `doc/` 下的正式文档。

## 许可证

尚未选定（见本地 `TODO.md` 待决项）。
