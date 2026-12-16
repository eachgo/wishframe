# AGENTS.md — 仓库约定（面向人类与 AI 编码代理）

本文件只写"怎么在这个仓库里干活"，产品需求看 [`doc/spec.md`](doc/spec.md)。

## 硬性约定

1. **`CHANGELOG.md` / `TODO.md` / `NOTES.md` 是本地笔记，永不提交。**
   它们已在 `.gitignore` 中排除。`git add -A` 时忽略它们的出现；
   不要用 `git add -f` 强行加进来，也不要把它们的内容搬进提交信息凑数。
   需要留档的决策写进 `doc/` 下的正式文档，并随代码一起提交。
2. **换行符一律 LF。** 仓库配置为 `core.autocrlf=false`，由 `.gitattributes` 强制。
   提交前若 `git diff` 出现整文件改写，先检查换行符而不是重写文件。
3. **不要提交构建产物与运行时状态**：`dist/`、`bin/`、`*.exe`、`.wishframe/`、桥接 socket / 发现文件。
4. **单一事实来源**：`doc/spec.md`。实现与其冲突时，先改文档再改代码，或明确在提交说明中标注偏离原因。

## 提交规范

- Conventional Commits：`<type>(<scope>): <subject>`
  - type：`feat` `fix` `docs` `refactor` `perf` `test` `build` `chore` `ci`
  - scope 建议：`doc`、`engine`、`command`、`storage`、`bridge`、`gui`、`cli`
- 主题行 ≤ 72 字符，祈使句，不带句号；细节写正文。
- 一个提交只做一件事。跨层的原子性改动（如"新增 `move_resize` 命令 + 撤销 + 测试"）允许合并为一个提交。

## 代码约定

- 纯 Go，**零 cgo**，只依赖标准库与 `mygo`；新增第三方依赖需在提交说明中说明理由。
- `go build ./...`、`go vet ./...`、`go test -race ./...` 必须干净通过（M0 起生效）。
- 数据模型用显式结构体 + JSON tag，不使用 `map[string]any` 作为文档模型。
- 所有文档修改必须经命令总线，GUI 与 Agent 共用同一入口；不要在 GUI 里直接改 AST。
- 事务要么全部生效要么全部回滚；新增命令必须附带回滚测试。

### GUI（`internal/gui`）额外约定

- **mygo 只出现在 `internal/gui` 与 `cmd/`**：`internal/document`、`internal/command`、
  `internal/storage` 保持零 GUI 依赖，M2 的 CLI 与 Bridge 才能复用同一内核。
- **几何与吸附保持纯 Go**：`canvas_math.go` / `snap.go` 不 import mygo，
  这样 `go test -race ./...` 在无显示器环境也能全量验证。
- **拖拽/缩放只改本地预览**：过程中只更新 `DragDraft` 与 `SnapGuides`，
  松手时提交**唯一一条** `OpMoveResize` 事务；不要为每个 pointer move 提交事务。
- **UI 断言要有证据**：画布与工作区的改动用 `ui.NewTester`（无头）做像素或交互断言，
  不要只靠“看起来对”。改了 `wireframe.go` 的绘制就要过 `wireframe_test.go`。
- `p.Line` 只画轴对齐线段，斜线必须用 `strokeSeg`（内部走 `Path`），否则会退化成 1px 边线。
- 提交 GUI 相关改动前建议多跑一条：`go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13 vet ./...`。

## 里程碑纪律

**M0（文档内核、统一命令总线与存储层）、M1（`mygo` 线框画布 MVP）已完成，当前进入 M2
（DevTools 协议与 CLI）。**
`internal/document` / `internal/command` / `internal/storage` 已定型：画布与检查器
只能经命令总线提交修改，不得绕过总线直接改 AST；GUI 代码放 `internal/gui/`，
入口放 `cmd/wishframe/`，继续保持纯 Go 零 cgo。M2 的 Bridge 应订阅
`command.Bus` 并用 `Controller.SetHighlighted` 驱动画布上的变更高亮。
