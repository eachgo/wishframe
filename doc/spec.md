# 愿型 (Wishframe) 产品与技术规格说明书 (`spec.md`)

> 版本：0.6.0（M6.2 已完成）  
> 状态：已定案并实现；后续变更走"先改本文档、再改代码"

## 0. 文档职责（三份文件的分工）

| 文件 | 只写这些 | 不写这些 |
| :--- | :--- | :--- |
| `doc/spec.md`（本文） | 系统架构、AST 与协议不变量、安全与资源边界、GUI 规格（含键盘与手势速查）、协议与 `wf` / MCP 速查、存储策略、路线图 | 安装步骤、提交规范、包职责表 |
| [`README.md`](../README.md) | 定位与核心特点、快速开始（GUI / `wf` / MCP / 存储互转）、最小构建命令、文档导航、许可 | 里程碑流水账、门禁宣告、内部编号、协议细则与字段表 |
| [`AGENTS.md`](../AGENTS.md) | 仓库工作流、目录与包职责、构建/打包/发布命令、包隔离边界、代码与提交规范 | 里程碑进度、扩展名规则、产品需求 |

**字段级权威字典只有一处**：`bridge.BuildSchema()`（`wf schema` / MCP `wishframe_schema`）。
21 种控件的 `props` 键与取值、28 个内置图标名、17 个事务原语的字段形状都由它输出；
本文只解释**为什么**这样设计，不复制那 21 张表。两者冲突时以 `BuildSchema()` 为准，并回来修本文。

## 1. 产品定位与核心理念

**愿型（Wishframe）** 是一款面向人类与 AI 智能体共同使用的低/中保真界面原型工具，采用 Axure / Balsamiq 式的线框美学，基于纯 Go 与 [mygo](https://github.com/egoist/mygo) 原生跨平台 GUI 框架构建。

### 1.0 关键架构取舍

| 取舍 | 选择 | 理由 |
| :--- | :--- | :--- |
| 进程模型 | 单进程双平面（GUI + Bridge 共享一条命令总线） | 人与智能体的改动必须落在同一份内存文档、同一个撤销栈里 |
| 存储默认格式 | `.wfp`（ZIP 多页包）；`.wishframe.json` 作为 Git 纯文本选项 | 日常保存要快且能按页拆分；需要行级 diff 时改用单文件 JSON |
| 智能体接入 | `127.0.0.1` 随机端口 + token 的 HTTP JSON-RPC | 任何语言都能接，无需 cgo / 私有 socket 协议 |
| 线框出图 | `internal/render` 的纯 Go SVG 渲染 | 无头 CLI 与 MCP 也能出图，不必启动窗口 |

### 1.1 要解决的核心问题

在人机协作设计软件界面的过程中，现有沟通媒介存在明显的模态错配：

- **自然语言不擅长 2D 空间表达**：用文字反复描述“左上角、中间偏左、再往右移一点、和下面列表左对齐”既耗时又极易产生歧义。
- **一次性 HTML / 位图无法作为共同工作面**：让 LLM 每次生成 HTML 或位图示意图不仅反馈慢，而且属于有损或不可直接操纵的结果——人类无法随手拖拽微调，修改意图也无法结构化回传给智能体。
- **传统设计软件面向像素而非语义**：专业 UI 工具偏重视觉精修与专有格式，既增加了原型阶段的心智负担，也不利于 LLM 通过上下文低成本读写。

### 1.2 核心原则

**人类用 GUI，智能体用上下文，双方共享同一个实时可编辑的空间平面。**

- **人机各用所长**：人类通过原生 GUI 直接拖拽、缩放、对齐、为部件命名和钉批注；智能体无需“看懂界面”或模拟点击，直接通过类似 DevTools 的结构化协议读取语义树、坐标、批注与变更 diff，并下发事务化修改。
- **命名即锚点**：为部件赋予稳定的语义名称（如 `top_toolbar`、`sidebar_tree`、`filter_bar`），后续对话与代码生成按名指代，不必再描述"左上角那个按钮"的位置。
- **结构与视觉解耦**：Wishframe 只管空间结构、组件语义、交互状态与意图批注，不越界干涉最终视觉风格。

### 1.3 明确的非目标（Non-Goals）

为保持工具轻快、聚焦，以下能力明确排除在 Wishframe 职责之外：

- **不做高保真视觉精修**：不纠结圆角半径、阴影参数、渐变、微动效或精细皮肤；具体视觉规范由外部文档（如 `design.md`）另行约定。
- **不做像素级效果图渲染**：需要高保真视觉示意的局部或整页，通过外部位图渲染流程协作，在 Wishframe 中仅以语义占位符或引用标注衔接。
- **不做矢量插画编辑器**：不提供钢笔贝塞尔路径编辑器、复杂布尔运算或位图修图功能。
- **不做云端多人实时协同**：定位为本地优先（Local-First）工具，原型文件随项目仓库存放并通过 Git 管理版本。

## 2. 总体架构

基于纯 Go（零 cgo）与 `mygo` 框架，采用**单进程双平面架构**：同一个进程既承接面向人类的原生 GUI，又提供面向智能体的本地 DevTools 协议端点，两者共享同一份内存文档引擎与命令总线。

| 架构层次 | 核心职责 | 关键设计要点 |
| :--- | :--- | :--- |
| Human Plane (`mygo` GUI) | 人类空间画布、大纲树、检查器、批注交互 | 依托 `mygo` 提供 Windows/macOS/Linux 的跨平台窗口与原生控件 |
| Agent Plane (DevTools Bridge) | 回环 HTTP JSON-RPC 服务，向上封装 CLI 与 MCP 入口 | 上下文友好、低 token 输出、支持无头 CLI 与联机实时驱动 |
| Unified Command Bus | 统一事务执行、历史窗口、Undo/Redo 栈与变更事件 | GUI 操作与 Agent 操作走同一套命令，支持人类 `Ctrl+Z` 撤回 Agent 修改 |
| Document Engine | 维护内存中的语义 AST、布局计算、派生方位标签与版本游标 | 提供 `diff` 能力，精确追踪人类自上次读取后的改动 |
| Render Layer (`internal/render`) | 把页面排布成与后端无关的 Scene IR，并序列化成 SVG | 纯 Go、零 GUI 依赖：无头 CLI 与 MCP 也能出图；GUI 画布消费同一份 Scene，两端不会各画一套 |
| Storage Adapter | 文档的持久化加载与保存 | 抽象物理格式，解耦逻辑模型与 JSON / ZIP 打包实现 |

## 3. 文档与数据模型

### 3.1 逻辑层级

一个 Wishframe 文档由以下五类一等公民构成：

1. **Document**：顶层容器，记录文档元信息、schema 版本、全局外部引用（如关联的 `design.md` 路径）与递增修订号 `revision`。
2. **Page**：独立画布页面或弹窗视口（如 `main_window`、`settings_dialog`），带目标视口尺寸、可选的页面级 `states` 与 `active_state`（见 §3.2 的 Page 字段）。
3. **Node（语义部件树）**：画布中的基本元素，支持父子嵌套。
4. **State（动态面板状态）**：任意容器或页面可定义多个命名状态（如 `default`、`empty`、`loading`、`error`、`editing`），避免为表达不同界面分支而复制多份画布。
5. **Annotation（意图批注）**：可钉在具体部件或画布坐标上的结构化说明，承载交互逻辑、数据约束或外部设计文档引用。

### 3.2 页面（Page）与部件（Node）核心属性

**Page**（`pages[]` 的一项）：

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | string | 页面唯一标识（`p_0001` 递增）；同一文档内唯一，也是归档里的文件名片段 |
| `name` | string | 页面语义名（`main_window`），文档内唯一，可用作寻址 |
| `viewport` | object | `{w, h}`，页面视口尺寸，必须为正的有限值 |
| `root` | Node | 根容器，铺满视口；页面级 `states` 的 `visible` 白名单作用于它的直接子节点 |
| `states` | array | 页面级动态状态 `{name, text, visible[], hidden[]}`，语义与节点级一致 |
| `active_state` | string | 页面当前激活的状态名；空串表示"默认（无状态）" |

**Node**（页面内的语义部件）：

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | string | 不可变机器唯一标识（`n_0001` 递增），用于内部引用与稳定 diff |
| `name` | string | 人类与智能体共用的可读语义名（如 `sidebar_tree`），**同页内强制唯一**，支持直接寻址 |
| `kind` | enum | 语义控件类型（见 3.3 节） |
| `rect` | object | 声明的几何 `{x, y, w, h}`（页面绝对坐标）。自由布局下它就是最终位置；自动布局/百分比定位下它是**计算的输入**（尺寸基数与兜底坐标） |
| `layout` | object | 容器排布：`mode`（`free` / `row` / `column` / `grid`）+ `gap`（`float64` 像素）、`padding`（`float64` 像素，标量而非四边对象）、`columns`（`int`，仅 grid，0 = 自动）、`clip`（`bool`）、`align`（`start` / `center` / `end` / `stretch`）、`justify`（`start` / `center` / `end` / `space-between` / `space-evenly`） |
| `placement` | object | 可选定位与尺寸策略，见 3.2.1；决定部件参与流式排布还是按父容器做百分比/锚点定位 |
| `props` | object | 控件语义属性（全部键与取值见 `wf schema` 的 `kinds[].props`）：文案在 `props.text` / `props.label`，输入提示在 `props.placeholder`，列表在 `props.items`，列头在 `props.columns`，另有 `shape` / `arrange` / 字号字重 / 表格列宽与选中行（见 3.2.2） |
| `states` | array | 可选动态状态定义 `{name, text, visible[], hidden[]}`。`visible` 是**白名单**（只显示列出的直接子节点），`hidden` 是**排除名单**（隐藏列出的，其余照常显示）；两者互斥，同时非空整批拒绝；都空表示全部显示。名单里必须写直接子节点的 `id`（写名字会报错并提示正确 id）。`text` 覆盖该节点文案，空串表示沿用 `props`。状态可读回：`doc.summary` 的页面、`page.tree` / `node.inspect` 的节点都会带 `states` 明细与 `active_state` |
| `active_state` | string | 节点当前激活的状态名；渲染与体检都经它求值 |
| `children` | array | 子节点列表（最多嵌套 64 层） |

#### 3.2.1 `PlacementSpec`（定位与尺寸）

`placement` 只在有父容器时有意义（页面根节点忽略它）。它把"部件放在哪、多大"
从容器布局里解耦出来，解决仪表盘/移动端两种完全不同的排版诉求：

| 字段 | 取值 | 语义 |
| :--- | :--- | :--- |
| `position` | `flow`（默认）/ `overlay` | `flow` 参与父容器 row/column/grid 的流式排布；`overlay` 脱离流式、按父矩形定位（悬浮 Dock、角标、出血图形） |
| `w_mode` / `h_mode` | `fixed`（默认）/ `fill` / `percent` | `fixed` 用 `rect` 尺寸；`fill` 按 `weight` 瓜分剩余主轴空间（交叉轴/叠层时等于撑满）；`percent` 用父容器比例 |
| `w_pct` / `h_pct` | 数字 | 相对父容器宽/高的百分比。**允许 > 100**，用于贴边出血（如右侧 140% 的异形图） |
| `weight` | 数字 | `fill` 的权重，`<= 0` 按 1 处理；校验拒绝负数 |
| `min_w` / `min_h` / `max_w` / `max_h` | 数字 | 计算结果的夹紧范围，0 表示不限 |
| `anchor` | 9 点锚点 | `top-left` / `top-center` / `top-right` / `center-left` / `center` / `center-right` / `bottom-left` / `bottom-center` / `bottom-right`，把部件按边缘或中心对齐父矩形 |
| `x_pct` / `y_pct` | 数字 | 相对父容器宽/高的坐标百分比（优先级高于 `anchor`） |
| `offset_x` / `offset_y` | 数字 | 在上述定位之上叠加的像素偏移，允许负数（负值常用于"悬浮在容器下沿之外"） |

单轴优先级：`x_pct`/`y_pct` > `anchor` > 保留声明坐标，三者都叠加 `offset`。
参照系约定：**流式排布**以容器内容区（去掉 `padding`）为基准；
**百分比/锚点定位**以父节点矩形为基准，因此 `w_pct: 140` 会真的画出父容器之外。

求解器只产出 `节点 ID → Rect` 的计算结果，绝不回写 AST 的 `rect`；
画布、命中检测、协议里的方位标签都读同一份结果，人机两侧因此看到的坐标一致。

#### 3.2.2 文本视觉层级（`font_size` / `font_weight`）

线框默认"13px 常规"能表达结构，但表达不了**层级**：KPI 数字、区块标题、说明文字
在原型里长得一样，评审就看不出主次。v0.5 给 `text` / `card` / `modal` / `button` /
`placeholder` 增加两个受控档位字段（都是可选，省略即保持 v0.4 的样子）：

| 字段 | 取值 | 说明 |
| :--- | :--- | :--- |
| `font_size` | `xs` / `sm` / `md` / `lg` / `xl` | 字号档位：10 / 11 / **13（默认）** / 18 / 24 px |
| `font_weight` | `normal` / `medium` / `bold` | 字重档位：400（默认）/ 500 / 700 |

- 档位而非任意数值：原型阶段只需要"比别人大/一样大/更粗"，开放 px 会让
  同一份文档里堆出十个字号，反而更难读。
- 各处共用 `document.ResolvedFontSize` / `ResolvedFontWeight`：SVG 快照、GUI 画布与
  体检的**行高/字宽估算**取同一个值，因此"画出来装不下"与 `wf check` 的判断不会互相矛盾。
- `card` / `modal` 的标题默认半粗（600），写了 `font_weight` 才会改。

**标题带与文字度量的两条口径**（渲染与体检共用，改一处必须同步另一处）：

- `card` 的标题带取 `min(26, 0.3*h)`；这个值**小于一行标题的高度（18px）时干脆不画带**，
  改由渲染层在卡片顶部内嵌标题（无分隔线）。画一条 6–15px 的带只会把 13px 的字拦腰切断。
  `modal` 一定有标题栏（`min(28, h)`）。
- 字宽估算 `document.RuneEmWidth` 分三档：常规拉丁约 `0.55em`，宽字符（`W` `M` `@` `%`
  与 `w` `m`）约 `0.90em`，窄字符（`i` `l` `I` `1` `t` `f` `.` `,` 等）约 `0.32em`；
  大写字母 `0.68em`、数字 `0.56em`、CJK 与全角 `1.0em`。一刀切 `0.55em` 会漏报
  `WWWWWWWWWW` 在窄框里的裁剪、误报 `iiiiii` 的溢出。

#### 3.2.3 表格的列宽与行视觉（仅 `table`）

| 字段 | 取值 | 说明 |
| :--- | :--- | :--- |
| `column_widths` | `number[]` | 列宽**权重**：按比例分配表宽；省略、长度与 `columns` 不符、含非正数时退回等宽 |
| `link_page` | `string` | 点击这个部件后跳转到的**页面 ID**（所有 kind 通用）。只记录目标页，不表达动画、条件分支或参数（那些写在 `behavior` 批注里）；空串表示没有跳转，显式写 `""` 在 `merge` 里等于清除。指向不存在的页面由体检的 `broken_link` 报出，GUI 与协议都不会自动改写它 |
| `column_align` | `string[]` | 每列对齐：`left` / `center` / `right`（空串等于 left）；比 `columns` 短或缺项时，缺的列按 left 画 |
| `selected_row` | `int`（0 起） | 高亮的行下标；**省略或 `-1` 表示没有选中行**（不会回落到第 0 行）。`0` 是有效值，指第一行 |

渲染：奇数行画淡斑马纹，选中行画强调色淡底并加粗文字；体检的逐格溢出检查
按**实际列宽**计算（不是平均分）。行高固定 24px、表头 26px（表头 + N 行 = 26 + 24N），
放不下的行被截掉并由 `wf check` 报出。

与 `segmented.active_index` 的区别：`active_index` 省略时**渲染回落到第 0 项**
（分段控件总要有一项选中），而 `selected_row` 省略就是"没有选中行"。

### 3.3 内置语义控件集（21 种）

线框绘制重在“一眼认出是什么部件”，不追求复杂样式配置。内置以下高频桌面、通用软件与车机/仪表盘控件：

| 类别 | 控件 `kind` | 典型用途与关键语义属性 |
| :--- | :--- | :--- |
| 容器与结构 | `container`、`split_pane`、`tabs`、`modal`、`card` | 区域划分、可拖拽分栏、选项卡切换、弹窗、卡片（带明确边界与可选 `label` 的容器，仪表盘常用） |
| 基础交互 | `button`、`input`、`textarea`、`checkbox`、`toggle`、`select`、`segmented`、`slider` | 表单与操作触发；`segmented` 用 `items` + `active_index` + `direction` 表达档位条；`slider` 用 `value` / `min` / `max` / `direction` / `label` 表达连续量 |
| 信息与导航 | `text`、`toolbar`、`statusbar`、`breadcrumb` | 标题/正文文本、顶部工具栏、底部状态栏、路径导航；`text` 长文案按可用宽度折行 |
| 数据展示 | `list`、`table`、`tree` | 列表、多列表格（`columns` 列头 + `items` 用 `\|` 分隔单元格）、树形大纲 |
| 外部衔接 | `placeholder` | 图表、自定义画布或外部高保真位图占位；`shape` 取 `rect` / `circle` / `capsule` / `irregular`，`ref` 指向外部设计稿或 `design.md` 条目 |

控件级附加属性：

- `button`：`icon`（图标名，线框阶段画成占位图形）与 `arrange`
  （`text_only` / `icon_only` / `icon_left` / `icon_top`），用于"图标为主"的工具栏与操作条。
- `placeholder`：`shape` 决定轮廓——`rect`（虚线框 + 对角叉）、`circle`（圆形 + 十字）、
  `capsule`（胶囊）、`irregular`（波浪异形，表达自绘图形/趋势图）。

### 3.4 批注（Annotation）结构

每条批注包含：

| 字段 | 取值 | 说明 |
| :--- | :--- | :--- |
| `id` | string | 唯一标识（`a_0001` 递增） |
| `target` | object | 绑定对象：`{node_id}`，或页面坐标 `{page_id, x, y}` |
| `author` | `human` / `agent` | 批注是谁写的；`tx.apply` 的作者由服务端强制写成 `agent` |
| `kind` | `intent` / `behavior` / `constraint` / `design_ref` / `question` | 意图 / 交互行为 / 布局或业务约束 / 外部视觉规范引用 / 待确认问题 |
| `body` | string | 批注正文 |
| `status` | `open` / `resolved` | 是否已落实 |

### 3.5 逻辑 Schema 示例（精简片段）

```json
{
  "schema_version": "0.1",
  "revision": 14,
  "meta": {
    "title": "Workspace Main Prototype",
    "design_refs": ["docs/design.md"]
  },
  "pages": [
    {
      "id": "p_main",
      "name": "main_window",
      "viewport": { "w": 1280, "h": 800 },
      "root": {
        "id": "n_root",
        "name": "window_root",
        "kind": "container",
        "layout": { "mode": "column", "gap": 0 },
        "children": [
          {
            "id": "n_tb",
            "name": "top_toolbar",
            "kind": "toolbar",
            "rect": { "x": 0, "y": 0, "w": 1280, "h": 44 },
            "props": { "items": ["Open", "Save", "Export"] }
          },
          {
            "id": "n_body",
            "name": "workspace_split",
            "kind": "split_pane",
            "props": { "direction": "horizontal", "ratio": 0.22 },
            "children": [
              { "id": "n_tree", "name": "sidebar_tree", "kind": "tree" },
              { "id": "n_canvas", "name": "editor_canvas", "kind": "placeholder", "props": { "label": "Main Viewport" } }
            ]
          }
        ]
      }
    }
  ],
  "annotations": [
    {
      "id": "a_01",
      "target": { "node_id": "n_tree" },
      "author": "human",
      "kind": "behavior",
      "body": "支持双击直接重命名，右键弹出新建与删除菜单",
      "status": "open"
    }
  ]
}
```

## 4. 存储格式策略（已定案）

底层数据全面采用 **JSON**（复用 Go 标准库，零外部依赖）。物理封装通过 `storage.Store` 接口隔离，
**两种形态同时支持**，由扩展名选择实现（`storage.OpenStore`）：

| 形态 | 路径 | 何时用 | 结构 |
| :--- | :--- | :--- | :--- |
| 标准 ZIP 多层级包（**默认**） | `*.wfp` / `*.wishframe`（后者是历史后缀） | 日常保存：按页拆分、可放参考位图/快照 | 见下 |
| 单文件 JSON（Git 纯文本选项） | `*.wishframe.json` | 需要 `git diff` / 行级合并，或想用任意编辑器打开 | 整份 `Document` 的 2 空格缩进 JSON |

`.wfp` 与 `.wishframe` 是同一种 ZIP 归档的两个后缀（`storage.OpenStore` 按后缀选实现，
`storage.IsArchivePath` 是唯一判断点）；另存为在用户没写后缀时补 `.wfp`。
原生文件对话框把**三种**后缀都列出来（`.wfp` / `.wishframe` / `.wishframe.json`），
用户可以当场决定要"日常包"还是"可 review 的纯文本"。

ZIP 归档的固定布局：

```
manifest.json         {schema_version, revision, meta, format: "wishframe-zip", page_order[]}
pages/<page_id>.json   每页一份独立 JSON（2 空格缩进）
annotations.json      {annotations[]}
```

约定与取舍：

- **两种形态无损互转**：`wf pack <src.json> <dst.wishframe>` 与
  `wf unpack <src.wishframe> <dst.json>`，往返后文档逐字段相同。
  目标文件已存在时默认拒绝（退出码 1，提示加 `--force`）；`--force` / `-f` 才覆盖。
- **归档条目时间戳固定**：未修改的文档重新保存会得到完全相同的字节，
  因此在 Git 里不会产生"只是重存了一下"的噪音。但 ZIP 是压缩二进制，
  拿不到行级 diff 与三方合并——**需要这些时请存成 `.wishframe.json`**。
- **写盘一律原子**：同目录临时文件 → `Sync` → `Chmod` → `os.Rename`，失败不留半截文件、
  也不留临时文件；读盘必须先过 `document.Validate()`。
- **拒绝 zip slip**：条目名出现绝对路径、反斜杠或任何 `..` 段直接报错，归档不能决定文件写到哪。
- **页面 ID 也是文件名片段**：`document.ValidatePageID` 是唯一规则——非空、不含 `/ \ : * ? " < > |`、不以 `.` 开头、不含 NUL 与其它 ASCII 控制字符（`< 0x20` 与 `0x7f`）。文档校验（`Document.Validate`）、新建页面（`add_page`）与 ZIP 归档读写（条目名就是 `pages/<id>.json`）共用它。
- **归档读回时三项对称校验**（写什么就只读回什么）：`manifest.format` 必须是 `wishframe-zip`；同名条目直接拒绝（否则"读到哪一份"取决于解压器）；每个页面条目里的 `page.ID` 必须与 `page_order` 及条目路径一致。
- 核心引擎仅依赖逻辑 `Document`，不感知物理存储形态；GUI、`wf`、MCP 全部经同一个 `storage.OpenStore`。

### 4.1 自定义控件与控件集（`.wfkit.json`）

自定义控件（stencil）是"把画布上的一组部件沉淀成可复用模板"。借鉴 Photoshop 的画笔面板：
**全局库**放在用户配置目录，**单文件**用于分享，与任何具体原型无关。

```
<dir>/<kit_id>.wfkit.json          # 每个控件集一个文件（纯文本、2 空格缩进）
```

- 目录规则：环境变量 `WISHFRAME_KIT_DIR` 非空时直接使用，否则
  `<os.UserConfigDir()>/wishframe/kits`。目录不存在时 `list` 返回空列表而不是报错；
  默认控件集 `personal`（「我的控件」）**首次保存时按需创建**，不在启动时静默写盘。
- 文件格式：`{"format":"wishframe.kit/v1","id","name","description?","author?","updated_at?","items":[…]}`，
  每个 `item` 是 `{id,name,description?,tags?,width,height,nodes[]}`。`id` 走
  `document.ValidatePageID`（它同时是文件名片段）；文件读取上限 4 MiB，`DisallowUnknownFields()` 严格解码。
- **坐标口径**：Wishframe 里子节点也是页面绝对坐标，所以模板的"归零"是对**整棵子树**
  的每个节点减去同一个 `(minX, minY)`；放置时再加回去。只平移顶层会让子节点留在原位置。
- **跨项目净化**：提取时清空每个节点的 `link_page`、`states`、`active_state`——
  页面 ID 与状态名都是文档内标识，带到另一个项目里只会变成 `broken_link` / `stale_state_ref`。
- **父子同选去重**：同时选中容器与其子节点时只保留最顶层，子节点随容器一起复制一次。
- **放置是一笔事务**：整组 `add_node` 一次 `tx.apply`，因此一次 `Ctrl+Z` 撤回整组；
  每个节点重新分配文档内唯一 ID 与页内唯一名字（`send_btn` → `send_btn_2`）。

Bridge 方法：`kit.list`、`kit.get`、`kit.save`（从 `page`+`node_ids` 提取，或直接给 `nodes`）、
`kit.stamp`（`page` / `kit_id` / `stencil_id` / `x` / `y` / `parent_id`，省略坐标自动找空位）、
`kit.delete`（给 `stencil_id` 删一个控件，不给就删整个控件集）。CLI 是 `wf kit …`（见 §6.4），
MCP 是 `wishframe_kit_list` / `wishframe_kit_stamp` / `wishframe_kit_save`（共 18 个工具，另一个是 `wishframe_flow`）。

### 4.2 桌面分发与文件关联

- **文件关联**（`mygo.json` 的 `fileAssociations`）：`.wfp` 与 `.wishframe` 两个原型后缀，
  MIME `application/x-wishframe-prototype`。**不注册** `.json` 或 `.wfkit.json`——抢通用
  JSON 关联会毁掉别人的工具链。
- **双击打开**：`cmd/wishframe` 注册 `mygo.App.OnOpenFile`。macOS 可能在 `WhenReady`
  **之前**就发事件（双击 .wfp 冷启动），因此入口先暂存路径、窗口就绪后再打开；
  运行中再收到事件时若同一文件只置顶窗口，否则走 `App.OpenExternalFile`。
- **不静默覆盖**：`OpenExternalFile` 在文档有未保存改动时复用「打开」的未保存确认，
  用户确认/保存后才加载；失败只写状态栏。
- **Linux 纯原生**：`linux.webview: false` → 包只依赖 GTK（实测 DEB 的 `Depends` 是
  `libgtk-4-1`，不含 WebKitGTK）；`linux.formats: ["deb", "rpm"]`。
- **发布产物**（`release.yml`，全部 `CGO_ENABLED=0`、`MYGO_LDFLAGS` 注入版本）：
  Windows `wishframe-setup-<ver>-amd64.exe`（NSIS）、macOS `<ver>-darwin-arm64.dmg`、
  Linux `wishframe_<ver>_amd64.deb` + `wishframe-<ver>-1.x86_64.rpm`；另有三平台便携
  `zip`/`tar.gz`（含 GUI + `wf` + README + LICENSE）。全部汇总到 `dist/` 并写
  `SHA256SUMS.txt`、`sha256sum -c` 自检。**不做自动更新**（推迟到后续里程碑）。

### 4.3 数据韧性与恢复（M6.1）

**3 代滚动备份**：每次保存前把当前文件轮转进 `<path>.bak1`（最新）…`.bak3`（最旧），
被挤掉的旧代删除。轮转用"复制 + 同目录临时文件 + 原子改名"——原文件在保存成功之前
始终在位，绝不会出现"原文件被改名成 .bak1、新文件没写成"的两头空。

- 同目录写不进去（只读挂载、权限、SMB 句柄占用、移动盘拔出）时，备份**降级**到
  `<UserConfigDir>/wishframe/backups/<短哈希>/bak1..bak3` + `meta.json`（记
  `original_path` / `updated_at`），`BackupResult.UsedFallback` 与中文 `Warning`
  让 GUl 状态栏提示一次。
- 重命名最多 2 次短退避重试（30ms / 80ms）；**备份失败绝不阻断主保存**。

**自动草稿**（防崩溃）：文档变脏后 30 秒防抖，主线程取一份深拷贝，**后台协程**异步写盘
（同一时刻只有一次写，慢速网络盘不卡 UI）。

- 未命名文档：`<recovery>/untitled-<时间>-<随机>.wfp` + `.meta.json`，一个会话一份，
  保存/放弃时删除；崩溃后自然留在盘上。
- 已保存文档：优先写原目录的 `.<base>.wf-autosave`（不覆盖原文件、不改脏标记）；
  原目录不可写时降级到 `<recovery>/fallback-<hash>.wfp`。
- 恢复：`FindRecoveryFor` 只返回"比原文件更新"的草稿（原文件离线时无条件返回降级草稿），
  `ListRecoveries` 列出所有残留草稿。GUI 的「恢复」弹窗分「历史备份」与「自动草稿」两组，
  恢复时走未保存保护，**保留原路径但把文档标为未保存**——要覆盖磁盘上的旧内容得由人按 `Ctrl+S`。
- 目录：`WISHFRAME_RECOVERY_DIR`（默认 `<UserConfigDir>/wishframe/recovery`）、
  `WISHFRAME_BACKUP_DIR`（兜底备份目录），测试靠它们隔离。

## 5. 人类交互平面（`mygo` GUI 规格）

### 5.1 视觉基调

采用 **Axure / Balsamiq 线框风格**：清晰的等宽或简洁边框、适度的灰阶层级区分容器深度、高对比度文字与选中态轮廓。不提供圆角、阴影、渐变等细粒度装饰调节面板，确保注意力始终聚焦在空间结构与信息架构上。

视觉底线由护栏测试锁住，不靠人工目测：

| 项 | 下限 | 当前值（浅色 / 深色） |
| :--- | :--- | :--- |
| 正文与次要文本 | 4.5:1 | 16.1 / 13.6（次要文本 6.1 / 7.3） |
| 主按钮文字（强调色上） | 4.5:1 | 5.17 / 5.17（悬停 6.70 / 4.64，按下 8.72 / 6.70） |
| 控件边框 | 3:1 | 3.11 / 3.31 |
| 焦点环（对面板与画布底） | 3:1 | 4.70 / 5.86 |

- 焦点环用**不透明**的强调色：默认主题里它是 55% 透明度的合成色，压在面板上只有 2.24:1。
- 强调色作**填充**（主按钮底色、选中态）时对窗口底色 ≥3:1；写在这些底色上的文字 ≥4.5:1。
- 字号只有四档，全部来自 `theme.go`：弹窗/主标题 16px 粗体（`fontHeading`）、面板与区段标题 14px 半粗（`fontSection`）、正文与控件 13px（`fontBody`）、辅助信息与内联报错 11px（`fontCaption`）；正文行高 1.5。GUI 里出现裸的 `FontSize(数字)` 或四档之外的标识符都会被护栏测试拦下。
- 间距全部落在 4px 网格：小节之间 12px、字段之间 8px、标签与控件 4px。

### 5.2 工作区布局

> **绘制只有一处**：21 种控件的几何与文字排版在 `internal/render/scene.go`
> （`BuildPageScene` → 与后端无关的 `Scene`）。SVG 快照与画布是两个后端：
> 前者序列化成 SVG，后者把 `DrawOp` 画到 mygo 的 Painter 上；颜色用语义令牌，
> 因此深浅主题由主题决定。交互覆盖层（选中框、手柄、参考线、标尺、网格、
> 变更高亮、画布角标）留在 GUI，不进 IR。

- **顶部栏**：当前文档名、页面切换、动态状态切换（`default / empty / loading...`）、撤销/重做、体检入口、Agent 连接状态指示（显示当前是否有智能体在线及最近一次同步时间）。
- **左侧栏（大纲与控件）**：
  - 最上面是**页面列表**：列出全部页面（名称、视口、是否有动态状态），点一行切页、双击或 `F2` 改名、`Delete` 删除；下面一排按钮是「新建页面 / 重命名页面 / 删除页面」。页面操作全部走命令总线的事务（可 `Ctrl+Z` 撤销、Bridge 可见），最后一页不允许删除。
  - 中半区：语义节点大纲树，支持点击选中、双击或 `F2` 就地改名、`Delete` 删除、方向键在行间移动。画布上选中一个部件时，大纲会把那一行滚进视野（联动只滚动，不抢键盘焦点）。
  - 下半区：语义控件托盘，点击即插入到当前选中容器（或页面根）。
- **体检（`wf check` 的界面入口）**：工具栏「体检」按钮跑一遍全文档检测（与 `wf check` / `wishframe_check` / `patch --check` **同一套规则**），有问题时按钮直接显示条数。
  面板按页面分组列出全部 **8 类**诊断（`overlaps` / `out_of_parent` / `out_of_viewport` / `text_overflow` / `caption_collision` / `unknown_icon` / `stale_state_ref` / `broken_link`），**每条都能点**：点击即切到那一页、选中那个部件、并把画布移到它身上（已在可视区时不动）。清爽的页面只显示一行「通过」。
- **中央画布**：
  - 支持缩放、空格拖拽平移、网格开关与智能对齐吸附线（边缘/中线对齐）。
  - **光标反馈**：平移中显示抓握光标，按住空格（未按下鼠标）显示手掌光标，指针停在选中框的 8 向手柄上显示对应方向的缩放光标。键盘"按住即变、松开即恢复"读的是 mygo 的 `KeyDown` 信号，不轮询。
  - **全视口网格**：网格以页面原点 `(0,0)` 为基准向正负方向铺满整个可见画布。页面内是常规密度，页面外的粘贴板区用更淡的线——既保留画板边界层次，又让负坐标区有明确的空间参照。缩放后屏幕间距低于 `wireGridMinPx` 时整体隐藏；「网格延伸」按钮可退回"只画页面内"。
  - **标尺**（`Ctrl+R`）：顶部与左侧各一条 20px 标尺带（左上角是 20×20 交汇角块），刻度以页面原点为基准，**向左/向上是负数**；原点 `0` 与页面右/下边界用强调色，主刻度带数字、次刻度画短线。步长按缩放从 `10 / 20 / 50 / 100 / 200 / 500` 里挑选，使主刻度的屏幕间距稳定在 50–120px。指针在画布内时，两条标尺上各画一条 1px 强调色位置指示线；竖排刻度旋转 -90° 显示（20px 宽带也放得下 `-200`）。`FitPadding`（36px）大于标尺厚度，因此"适应窗口"后页面顶/左边仍留在标尺之外，页眉也会让开标尺带。
  - 直接操纵：拖拽移动、八向手柄缩放；方向键微调选中部件（`Shift` 为十像素）。
  - 批注交互：右键部件（或画布坐标）钉入批注；检查器里列出该部件的全部批注，可一键标记 `resolved` / 重新打开。
- **右侧栏（检查器）**：
  - 核心字段置顶：`name`（**图层名**，供大纲与智能体引用）、`kind`（控件类型）、`rect`（位置与尺寸）、`layout`（自由/行/列排布）。
  - 下半区：当前部件的语义 `props`、动态 `states` 列表以及绑定的 `annotations`。
  - **两个"名称"必须分清**：`name` 是图层名，画布不显示；画布上的那行字是 `label`（按钮/卡片）或 `text`（文本类）。图层名字段下方常驻一句"画布显示「…」，不是这个图层名"的说明。

### 5.3 人机协同反馈

**协作反馈**（人与智能体之间）：

- **变更高亮**：智能体通过 Bridge 新增或修改部件后，画布在下一帧重绘，并在受影响的部件外缘显示变更高亮框；工具栏出现「清除高亮」与「定位变更」。
- **共享撤销栈**：智能体每一次 `tx.apply` 在撤销栈里是一个原子条目；人类按 `Ctrl+Z` 即可整条回退。
- **保存说"已保存"就真的落盘**：`Ctrl+S` 会先把检查器里挂着、还没失焦的草稿（图层名 /
  几何 / 属性）提交掉，再写盘；草稿没通过校验就**不保存**并说明原因。写盘失败时状态栏
  常驻显示「保存失败 · 未落盘」（不再显示绿色的"已保存"），关窗也会拦住，下一次成功写盘
  自动恢复。错误文案抹掉原子写盘的临时文件名，目标目录不存在时直接说"上级目录不存在"。
- **删页连带清理批注**：删除一页时，页级批注与钉在该页任何节点上的批注一并清除——只清
  页级会留下指向已不存在节点的批注，`Validate` 因此整批回滚，带批注的页面就永远删不掉。
- **最近变更**：连接面板列出最近 8 次智能体事务（摘要、时间、页面、部件数），每条可一键定位。
- **暂停接收**：工具栏智能体胶囊旁的一键开关（也在连接面板里）会让 `tx.apply` 被拒（读取与保存照常）；
  状态栏常驻提示暂停状态。Bridge 状态分三态：**待命**（已监听、`Requests == 0`，琥珀点 +
  `agent: standby`）、**活跃**（收到过请求，绿点 + `agent: live`）、**已暂停**（灰点 + `agent: paused`）。
- **草稿优先于刷新**：智能体事务触发重建时，检查器**不覆写人类正在输入、尚未提交的草稿**（名称、x/y/w/h、属性、定位、gap/padding/columns）；只有草稿仍等于上次写入的文档值时才同步，切换选中部件才整体重置。人类提交时以人类输入为准。
- **状态覆盖下的文案编辑**：状态用 `state.text` 覆盖文案时，画布看不到对基础 `text`/`label` 的修改；检查器在字段旁常驻提示，提交直接写进该状态。

**通用 UI 不变量**（与智能体无关，所有交互都要满足）：

- **内联校验可读、可感知、不跳动**：失败时控件本身标记 `Invalid`（红框 + `aria-invalid`），错误消息经 `ErrorMessage` 关联（读屏按 `aria-errormessage` 读），说明经 `DescribedBy` 关联，并配一个形状图标。每个会报错的字段预留**固定高度错误槽**（没有错误时显示常驻说明），因此错误出现或消失都不会让相邻字段或整列跳动。草稿改回合法即清错，切换部件清空全部内联错误。
- **不做静默改写**：宽高低于画布最小可点尺寸时明确报错并保留输入，由人决定填多少（拖拽手柄的交互最小尺寸是另一条路径）。
- **报错文案不泄露实现细节**：不出现原子写盘用的临时文件名，也不出现 `encoding/json` 的英文原文；JSON 语法错误会说明"哪里不对、大约第几行、下一步怎么办"。
- **键盘可达**：工具栏两组按钮、页面列表、页面按钮组、大纲树、控件托盘各自是一个 Tab 站点（组内方向键漫游、`Tab` 离开整组）；缩放有 `Ctrl+=` / `Ctrl+-` / `Ctrl+0`；每个可点目标不小于 24×24。
- **读屏语义**：七个弹窗各有名字——文件位置、智能体连接、最近打开、未保存确认、钉批注、体检报告、新建页面状态；状态栏只有反馈消息本身是实时区域（普通/成功 `RoleStatus`、失败 `RoleAlert`）；大纲行给出真实 `aria-level` 与"已展开"（这一栏没有折叠，因此不声称可展开）；画布地标始终有名字。
- **保存状态常驻可见**：状态栏一直显示 `未命名` / `已保存 HH:MM:SS` / `未保存改动`，不依赖会消失的提示消息。
- **未保存把关不留残影**：「保存并继续」在还没有落地路径时先弹路径对话框；挂起动作在对话框以任何方式关闭（保存成功 / 取消 / Esc / 点遮罩）以及另存为失败时都丢弃。
- **状态控件不给死控**：页面没有自定义状态时，工具栏给「＋ 页面状态」按钮而不是永久禁用的下拉框；两种形态占位同宽，切页不横向跳动。
- **示例随二进制发布**：「打开示例」读编译进程序的原型，与工作目录无关，以未命名文档落到画布上，第一次保存照常询问路径。

**视图与文档的分界**：工具栏的页面状态与检查器里的「预览」只切换**正在看的分支**——不提交事务、不进撤销栈、不标脏、不存盘；智能体经 `set_state` 写入的 `active_state` 才是文档状态。

两侧都要生效，缺一半就会"改了看不见"：

- 没有预览时，文档自己的 `Page.ActiveState`（智能体经 CLI / MCP 写入）**照常参与求值**：
  画布、大纲、命中检测与布局都按它算。
- 有预览时，画布顶部显示一条「预览中：<状态名>（不影响文档）」提示带，旁边是
  「退出预览」；下拉选「默认」同样会清掉预览。
- 预览分支下插入部件会**先自动退回默认视图**并说明一句：正在看的那个状态可能把新节点
  排除在外，否则会插出看不见的"幽灵节点"。

**工具栏分组（Wave 3）**：文件组（新建、打开、保存、导出、恢复、更多）、页面与状态选择器、
编辑与视图组（撤销、重做、流程、网格、标尺）、右侧 Bridge 状态胶囊与一键暂停/恢复。高频动作带
短中文标签，低频动作（另存为、最近打开、适应窗口、缩放 100%、体检、网格延伸、定位变更、
清除高亮）收进「更多」弹窗，整条栏在 1080px 宽度下零溢出。

**页面 → 当前页状态**：左栏页面列表下方是「当前页状态 · <页名>」分组，含「默认」基线 chip
与每页各自的状态 chip（激活项高亮）；点 chip 只切预览、不写文档，切页时整组随新页重建。

**切页只有一条路径**：页面列表点击、工具栏下拉与画布上的 `Ctrl+点击` 跳转都走同一个
"切页之后"——适应窗口、大纲滚回顶部、页面列表把当前行滚进视野、状态栏播报
「已切到页面「X」」。页面行的 `Enter` 也切到该页，`F2` 才改名；键盘漫游到某一行会把它
滚进视野（否则走出可见区就不知道自己在哪一页）。长页名与长节点名都单行截断 + 悬浮显示全名。

### 5.4 键盘与手势速查

| 操作 | 手势 / 快捷键 |
| :--- | :--- |
| 选中 | 左键点击画布部件，或点左栏大纲里的行 |
| 移动 | 按住部件拖动（过程中显示吸附参考线，松手才提交 1 条事务） |
| 缩放部件 | 拖 8 向手柄中的任意一个，尺寸不小于 24×20 |
| 平移画布 | 空格 + 左键拖动，或中键拖动 |
| 缩放画布 | 滚轮 / 触控板捏合（以指针为锚点）；`Ctrl+=` 放大、`Ctrl+-` 缩小、`Ctrl+0` 适应窗口 |
| 改名 | 大纲里双击或 `F2`；也可在检查器"图层名"回车提交（画布上那行字是「显示文本」，不是图层名） |
| 删除 | `Delete` |
| 插入部件 | 点左栏"控件"托盘（插入到选中容器或页面根） |
| 页面管理 | 左栏顶部页面区：点一行切页，双击或 `F2` 改名，`Delete` 删除；「新建 / 重命名 / 删除页面」都可 `Ctrl+Z` 撤销 |
| 体检 | 工具栏「体检」（与 `wf check` 同一套规则）；面板里每条问题点一下即切到对应页面与部件 |
| 智能体改动 | 有改动时工具栏出现「定位变更」；连接面板列出最近 8 次变更，可逐条定位 |
| 暂停智能体 | 连接面板「暂停接收改动」：暂停后 `tx.apply` 被拒，读取与保存照常；状态栏常驻提示 |
| 钉批注 | 画布上右键部件，或在检查器底部填 kind + body |
| 页面跳转 | 检查器「跳转页面 link_page」下拉选目标页（取值是页面 ID，标签是「标题 (ID)」），旁边「跳转」按钮直接预览；画布上 `Ctrl+Click`（macOS `⌘+Click`）带链接的部件即切页并清空选区，目标页不存在时只在状态栏提示 |
| 撤销 / 重做 | `Ctrl+Z` / `Ctrl+Y`、`Ctrl+Shift+Z` |
| 保存 / 另存为 | `Ctrl+S` / `Ctrl+Shift+S`（首次保存走原生对话框，默认补 `.wfp`） |
| 打开 | `Ctrl+O`，或首屏「打开文件…」；「最近打开」可回到上次的文件 |
| 网格吸附 | 顶部"网格"切换（`Ctrl+G`，切换后在状态栏播报）；网格默认铺满整个画布（页面内深、页面外淡），「网格延伸」可关掉 |
| 标尺 | `Ctrl+R` 或「标尺」按钮：以页面原点为 0，向左/向上是负刻度，指针位置在两条标尺上有指示线 |
| 平移光标 | 按住空格变手掌、拖动时变抓握；指针停在选中框的手柄上显示对应方向的缩放光标 |
| 清除智能体高亮 | 工具栏"清除高亮"（仅在有智能体改动时出现） |
| 自动布局 | 检查器 "布局 layout"：`free` / `row` / `column` / `grid` + `gap` / `padding` / `align` |
| 文字层级 | 检查器 "字号 / 字重"：`font_size`（xs / sm / md / lg / xl = 10/11/13/18/24px）、`font_weight`（normal / medium / bold）；省略即 13px 常规 |
| 表格样式 | 检查器 "列宽权重 / 列对齐 / 选中行"：`column_widths` 按权重分列、`column_align` 每列 left/center/right、`selected_row` 高亮一行（-1 = 无）；奇数行自动斑马纹 |
| 动态状态 | 检查器 "动态状态 states"：新建（名称 + 覆盖文案 + 可见/隐藏子节点）、预览、删除；页面级状态在工具栏"状态"下拉里切换，没有状态时该位置是「＋ 页面状态」按钮。切换是**视图预览**：不写文档、不进撤销栈、不标脏 |
| 键盘漫游 | 工具栏两组按钮、大纲、控件托盘各是一个 Tab 站点：`Tab` 进组，方向键在组内移动，`Tab` 再离开整组 |

## 6. 智能体交互平面（DevTools 协议规格）

### 6.1 连接与运行模式

- **联机模式（Live Bridge）**：`mygo` GUI 启动时在 `127.0.0.1` 上随机监听一个空闲端口（HTTP，路由 `POST /rpc`），并把 `{pid, addr, token, file_path, started_at}` 写进**原型文件所在目录**（未打开文件时是当前工作目录）的 `.wf-bridge.json`（`0600`）。智能体读它就接上了正在编辑的画布。
- **无头模式（Headless CLI）**：GUI 未启动时，`wf --file <path> --headless <cmd>` 直接对磁盘文件执行同一批方法（`tree` / `inspect` / `patch` / `check` / `snapshot` …），适合纯终端自动化。

两条模式共用同一份 `bridge.Handler`、同一套校验与回滚语义，区别只在于"那份内存文档在哪里"：

| | Live（GUI 进程内） | Headless（每个 `wf` 进程） |
| :--- | :--- | :--- |
| 文档与撤销栈 | 进程内**唯一一份**：人机共享同一内存文档、同一撤销栈 | 每次调用从磁盘读入、结束后写回；**进程之间没有共享历史**，`wf undo` 必然报"撤销栈为空" |
| `doc.diff` | 能拿到保留窗口内的增量 | 无历史可回溯，请用 `git diff` 或重读全量 |
| 写盘 | 只能写回 GUI 当前文件（见 §6.1.1） | 由调用方用 `--file` 指定，写回它 |
| 并发 | 多个请求到达同一进程 | 多个 `wf` 进程同时改同一文件是**最后写入者胜出**（Last-Write-Wins）：写盘是整份原子替换，没有跨进程锁。并发改同一文档时，提交后请用 `bridge.ping` 对一下 `revision`，再用 `doc.diff --since` 对账 |

#### 6.1.1 安全与资源边界

**安全**（Live 模式）：

| 边界 | 做法 |
| :--- | :--- |
| 监听范围 | 只绑 `127.0.0.1` 的随机空闲端口；每次启动生成新 token，`X-Wishframe-Token` 常量时间比较 |
| DNS 重绑定 | `/rpc` 要求 `Host` 等于监听地址，并**拒绝任何带 `Origin` 的请求**（403）：浏览器把域名解析到 127.0.0.1 也打不进来 |
| 写盘路径 | Live 模式下 `doc.save` 只能写回 GUI 当前打开的文件——**只要给了 `path` 且它不是当前文件就拒**，包括还没有打开任何文件的空白文档会话（否则一个 `path` 就能让 GUI 走"另存为"覆盖任意文件）。换路径或首次落盘必须走桌面端"另存为"。无头模式（`--file`）由调用方自己拥有文件，不受此限。`samePath` 只做绝对化 + `Clean` + （Windows / macOS）大小写归一化，**不解析符号链接** |
| 发现文件 | `.wf-bridge.json` 固定 `0600`、不进版本库；退出时只删**token 属于本实例**的那份，两个窗口不会互删 |
| 链接探测 | `wf` 对发现文件先做一次 TCP 探活，失败即清理残骸 |

**资源**：

| 对象 | 上限 |
| :--- | :--- |
| 单次请求体 | 8 MiB |
| 客户端响应体 | 32 MiB（要容纳 24 MP PNG 的 base64；超限报"response too large"而不是解码失败） |
| 快照倍率 | `scale` 0.5–3；位图边长 ≤ 8192 px、总像素 ≤ 24 MP |
| 归档单条目解压 | 64 MiB |
| 归档整包累计解压 | 128 MiB |
| 修订快照保留窗口 | 200 条（超出淘汰最旧，`doc.diff` 报"落后于保留窗口"） |
| 撤销 / 重做栈 | 各 200 层 |
| 文档嵌套深度 | 64 层 |
| 数值合法性 | `Viewport` / `Rect` / `Layout` / `Placement` 里的 NaN 与 Inf 一律拒绝 |
- **双入口适配**：底层是 JSON-RPC 2.0，向上薄封装出 **`wf` CLI 命令**（桌面 GUI 的入口是另一个二进制 `wishframe`）与 **MCP Server**（`wf mcp`，stdio 传输，**18** 个工具对应 §6.2/§6.3/§4.1/§6.6 的方法：ping / summary / tree / search / inspect / diff / patch / save / undo / redo / annotations / check / snapshot / **schema**）。
  CLI 与 MCP 共用同一份 `bridge.Handler`，语义只有一份。
- **协议错误码**：`-32700` 解析失败、`-32600` 请求非法、`-32601` 方法不存在、`-32602` 参数非法、`-32603` 内部错误，以及本工具特有的 `-32001` 未授权、`-32002` 找不到、`-32003` 事务已整批回滚、`-32004` 当前不可用（例如暂停接收、没有文档）。

### 6.2 核心读取原语（Context-Efficient Read）

读取接口的核心设计目标是**高信噪比、低 token 消耗**，避免把冗长坐标和默认属性倾倒进上下文：

| 方法 | 作用 | 返回要点 |
| :--- | :--- | :--- |
| `bridge.ping` | 探活 | `pid`、`revision`、`file_path`、`version`（产品版本号，与 `wf version` 同源） |
| `doc.summary` | 获取文档全局概览 | `revision`、页面清单（含视口、每页 `states` 明细与 `active_state`）、外部 `design_refs`、未解决批注数 |
| `page.tree` | 导出页面精简语义树 | 节点 `id`、`name`、`kind`、层级嵌套、`rect`（页面绝对坐标）与 `abs_rect`（求解后）、**自动派生的相对方位标签**（如 `top-left`、`center-left`、`bottom-bar`）、批注计数。`depth` / `kind` 过滤是**客户端本地裁剪**（`bridge.TrimTreeDepth` / `FilterTreeKind`，`wf tree` 与 MCP `wishframe_tree` 共用），服务端 `page.tree` 本身只收 `page` 与 `query` |
| `page.tree` + `query` | **跨节点文本搜索** | 在 `name` / `label` / `text` / `placeholder` / `items` 里做大小写不敏感的子串匹配，返回 `{query, count, hits[]}`；每条命中带 `page_id` / `node_id` / `path`（从根到该节点的名字链）/ `field`（命中字段）/ `match` / `spatial_hint`。不传 `page` 搜全文档，传了只搜那一页；`items` 的每一项单独算一条命中（`wf tree --query`、MCP `wishframe_tree` 的 `query`） |
| `node.inspect` | 检查单个部件详情 | 支持按 `name` 或 `id` 查询；返回完整 `rect`、计算后布局盒、父子关系、`props`、全部关联批注，以及节点 `states` 明细与 `active_state`。省略 `page` 时**遍历所有页面**：唯一命中直接返回，多页同名则返回列出候选页面的错误（不猜） |
| `doc.diff` | 读取增量变更（高频） | 传入 `since_revision`，返回自上次读取以来的移动、缩放、重命名、增删节点与批注更新。快照来自**内存里的保留窗口**（200 条）：`since_revision` 太旧时返回"落后于保留窗口"，调用方回退全量读取；无头模式没有历史可回溯，请用 `git diff` 或重新读取全量 |
| `page.snapshot` | 按需导出线框快照 | `format` 省略或 `svg`：纯 Go 渲染的自包含 SVG，返回 SVG 文本与宽高元数据；`format:png`：由 GUI 进程用**同一份 Scene IR** 离屏栅格化（`scale` 0.5–3，默认 1），返回 `width_px` / `height_px` / `png_base64`。无头/离线模式要 PNG 得到 `CodeUnavailable`（提示改用 svg）。位图是纯页面内容，不含选中框/悬停框/标尺/网格（M5.3） |
| `doc.annotations` | 列出批注 | 可按页面 / 分类 / 状态过滤（`wf annotations`） |
| `doc.check` | 几何与文本体检 | **恒返回按页分组的 `CheckSet`**（`page` 给定时 `pages` 里只有那一页）。8 类诊断：`overlaps` / `out_of_parent` / `out_of_viewport` / `text_overflow` / `caption_collision` / `unknown_icon` / `stale_state_ref` / `broken_link`（`wf check`、`wf patch --check`）；`button` 的 `arrange=icon_only` 不参与文字检查；`placement.position=overlay` 豁免 `overlaps`；单页体检同样带着整份文档的页面 ID 集合，`broken_link` 不会因为只查一页而漏报 |
| `doc.save` | 落盘 | 省略 `path` 写回当前文件（`SaveResult.revision` 是写盘前锁定的快照版本）；Live 模式下**任何**不是当前文件的 `path` 都被拒，包括"还没有打开文件"的空白文档会话——首次落盘与换路径只能由桌面端"另存为"发起 |
| `doc.search` | 跨节点文本搜索 | `{query, count, hits[]}`：在 name / label / text / placeholder / items 里做子串匹配。每条命中带 `page_id` / `node_id` / `path` / `field` / `match` / `spatial_hint`；`query` 为空是参数错误（`wf search`、`wishframe_search`） |
| `doc.undo` / `doc.redo` | 共享撤销栈 | 与人类 `Ctrl+Z` / `Ctrl+Y` 同一条栈，事件作者记为 `agent`（GUI 会照常高亮）；受暂停门控；栈空返回 `CodeUnavailable`（`wf undo` / `wf redo`、`wishframe_undo` / `wishframe_redo`） |
| `doc.export_html` | 导出离线 HTML 演示 | 把整份文档导出成**单文件自包含 HTML**（不写盘、只读）：每页内联同一份 Scene IR 的 SVG，`link_page` 节点叠成可点击热区（`<a class="wf-hotspot" role="button" tabindex="0" aria-label>`），带返回栈（`Alt+←`）、页面切换、高亮热区 `H`、适应窗口/100% 缩放与批注抽屉（`annotations=false` 可关）。不引用任何外部资源，同一文档两次导出字节级确定（`wf export html`） |
| `tx.preview` | 预检事务 | 在文档副本上跑完整校验：不写盘、不推送 GUI、不进历史栈。返回 `{dry_run, valid, error?, event?, revision, check?, layout_notes?}`；`dry_run:true` 就是它的标志。`layout_notes` 点名"placement 覆盖了声明坐标"的节点（anchor / x_pct / y_pct），提醒对齐子节点读 `abs_rect` |

`doc.check` 的**返回形态只有一个**：按页分组的 `CheckSet`
（`{"revision","pages":[…],"errors","warnings","infos"}`）。三个分级别计数（`errors` /
`warnings` / `infos`）之和**等于** `pages[].issues` 的行数，`infos` 也参与"有没有结果"的
判断（`IsClean()` 等价于总数为 0）：否则会出现"2 个问题却列 3 行"或"没有发现问题却列 1 行"。
GUI 面板里的 info 用提示色（不是警告橙），摘要按级别列出；体检之后文档又被改动时，
工具栏角标显示「体检 N（旧）」并在面板顶部说明结果来自哪个修订。指定 `page` 时 `pages` 里只有那一页，
汇总计数同步；`--all` / `--pages` / 省略 `page` 都回全部或列举的页面。

早先"指定单页回 `CheckReport`、其余回 `CheckSet`"逼得每个调用方按自己的参数猜形状，
猜错就解出一份空报告（还返回退出码 0）。现在 `document.CheckSet.UnmarshalJSON` 仍对
旧版单页报告宽容解码，因此 `wf check`、`wf patch --check`、`wishframe_check` 共用
`bridge.CheckResult`，与旧 Bridge 对接也不会出错。

#### 6.2.1 自描述（`wf schema` / `wishframe_schema`）

自描述文档由 `internal/bridge/schema.go` 的 `bridge.BuildSchema()` 唯一提供，CLI 与 MCP
都只是薄壳，两者输出逐字节同源（有测试直接比对两边 JSON）。它是**字段级权威字典**：
21 种 kind 的 props（键 / 类型 / 枚举）、28 个内置图标名、`layout` 的完整字段与示例、
`annotation.target` 的对象规则、`rect` / `abs_rect` / `computed_rect` 的输出时机、
`placement` 的锚点与偏移方向约定，以及 **17 个**事务原语各自的字段形状；
另有 `render_rules` / `check_rules` 两组"隐性规则"（标题带高度、文字度量、表格逐格比较、
`overlay` 豁免 `overlaps` 等）。

完整输出约 27 KB，上下文有限的 MCP 客户端会截断，因此支持**按节拉取**
（`wf schema --section <name>` / `wishframe_schema` 的 `section`）：

| 分片 | 内容 | 约 |
| :--- | :--- | :--- |
| `all`（默认） | 全量，与无参 `wf schema` 逐字节一致 | 27 KB |
| `overview` | 版本、坐标/ID/rect/search 规则、layout、placement、icons | 5.5 KB |
| `kinds` | 21 种控件与各自的 props | 10 KB |
| `ops` | 17 个事务原语与字段形状 | 5 KB |
| `rules` | `render_rules` + `check_rules` + 批注分类 | 5 KB |
| `examples` | `add_node` / `add_annotation` / overlay / layout 示例 | 1.7 KB |

分片由 `bridge.BuildSchemaSection` 实现，未知分片名返回列出合法值的错误。
它放在 `bridge` 而不是 `cli`，是为了让 `internal/mcp` 与 `internal/cli` 共用同一份元数据
而互不依赖（两者都依赖 `bridge`，不会成环），且这一层不碰 `mygo`。

#### 6.2.2 PNG 位图快照的依赖倒置

`page.snapshot` 的 `format=png` 需要**离屏栅格化**，而栅格化要 mygo 的绘制与文字后端
（字形、字重、CJK 折行），那是只有 GUI 进程里才有的东西。因此协议层只声明能力接口
`bridge.LiveRasterizer`，由 `gui.BridgeBackend` 实现；`internal/render`、`internal/cli`、
`internal/mcp` 一行 mygo 都不沾（`go list -deps ./cmd/wf` 仍是 0）。

栅格化本身复用**同一份 Scene IR**（`render.BuildPageScene`），所以位图、画布、SVG 三点一致。
实现细节与边界：

- `ui.NewTester(view, w, h)` 起一个离屏窗口，`Tester.Image()` 拿到 CPU 光栅结果，
  再用标准库 `image/png` 编码——纯 Go、零 cgo、无第三方依赖。
- **只画页面内容**：页面背景 + 控件 + 文字；选中框、悬停框、标尺、编辑器网格、批注角标
  属于编辑器辅助层，一律不进位图。
- **无副作用**：每次抓取都在离屏窗口里画一页的深拷贝（`Bus.Document()` 本身就是克隆），
  不切换当前页、不动选区、不动视口、不涨修订号；抓取全程串行化。
- **边界（需要知道的一条）**：mygo 的 `Tester` 在构造时安装进程级诊断钩子
  （`reactive.UntrackedRead` 等），公开 API 没有"卸载"。因此一次 PNG 抓取之后，
  该进程内每一次未归类的信号读取都会向一个内部切片追加一条栈信息。对本项目影响有限
  （抓图是按需动作，且 GUI 的读取几乎都在绑定里），但**不要**把它当成高频轮询的渲染器：
  要连续出图就一次会话拍一张，或改用 `format=svg`。
- 倍率 `scale` 限制在 0.5–3，并按边长 8192 px / 24 MP 设上限，避免荒谬参数变成 OOM。

### 6.3 核心写入原语（Transactional Write）

所有修改通过 `tx.apply` 提交一个带 `summary`（操作摘要，显示在 GUI 撤销历史中）的事务数组，
**17 个原语**整批原子生效或失败回滚（字段形状见 `wf schema` 的 `ops`）：

- `add_node`：在指定父容器下创建语义部件（指定 `name`、`kind`、`rect`、`props`）。
- `move_resize`：调整部件几何位置或尺寸。
- `rename`：修改部件语义名。
- `update_props`：更新控件属性、布局参数或定位（`placement` / `clear_placement`）。
  默认**整份替换** props（v0.4 行为，向下兼容）；`merge: true` 时只覆盖给出的非零字段，
  其余保留——改一个 `font_size` 不会把 `items` / `columns` 清空。
- `reparent`：调整部件在层级树中的归属与顺序。
- `delete_node`：删除部件及其子树。
- `set_state`：创建、切换或修改动态面板状态。
- `add_annotation` / `update_annotation` / `delete_annotation` / `resolve_annotation`：写入疑问/实现说明、
  改正文与分类、删除、或标记已落实。省略 `author` 时默认记为 `agent`（与 `wf schema` 一致）；
  `update_annotation` 只改给出的字段（`kind` / `body` / `status`），空正文会被拒绝。
- `update_document`：替换文档元信息（`meta.title` / `description` / `design_refs`）。
- `add_page`：新增页面（`id` / `name` / `viewport` / `root_kind` / `root_layout`），根容器铺满视口。
- `rename_page` / `delete_page`：页面改名与删除（文档至少保留 1 页，页面级批注一并清理）。
- `set_viewport`：修改页面视口（不改动根容器已声明的 `rect`）。
- `update_layout`：修改页面根（省略 `node_id`）或任意容器的 `layout`。

约定：

- **属性强类型且严格**：`props` 里出现 schema 之外的键时整批拒绝（不再静默丢弃），
  错误信息列出该 `kind` 的合法字段；权威清单由 `wf schema` 输出。
- **坐标空间**：`rect` 一律是**页面绝对坐标**（原点 = 页面左上角），即使节点嵌套在父容器内
  也是页面坐标，不是相对父容器的偏移。三个矩形字段的口径固定：
  - `rect`：节点**声明**的几何（排版输入），始终存在；
  - `abs_rect`：布局求解后的**最终**页面绝对矩形，`page.tree` / `node.inspect` 始终给出；
  - `computed_rect`：仅当它与 `rect` 不同时输出。

  父容器为 `free`（或未声明 layout）时三者一致；`row`/`column`/`grid` 或 `placement` 参与时，
  对齐子节点要读 `abs_rect`，不要拿 `rect` 相加。
- **事件顺序**：订阅者收到的 `Revision` 严格递增——事件在持总线锁时按 revision
  顺序入队，出锁后按队列顺序派发（GUI 因此先看到旧状态再看到新状态）。回调在锁外
  执行，里面可以安全地再读 `Document()` / `DiffSince()`。
- **属性强类型且严格**（续）：`link_page` 的 `""` 会被记成"显式给出"，所以 `merge` 能清除它。
- **单页文档的 `page_id` 可以省略**：`tx.apply` / `tx.preview` 在文档恰好一页时，
  给没写 `page_id` 的 op 补上那一页（此时"哪一页"没有歧义）。多页文档仍然必须显式指定，
  命令层的校验不放宽。

### 6.4 `wf` 子命令速查

`wf` 只输出一行紧凑 JSON 到 stdout，诊断走 stderr，退出码 `0`（成功）/ `1`（运行失败）/ `2`（用法错误）。

| 命令 | 作用 | 输出要点 |
| :--- | :--- | :--- |
| `wf ping` | 探活在线 GUI | `pid`、`revision`、`file_path`、`version` |
| `wf version` / `wf --version` | 打印版本号 | 一行版本号，离线可用 |
| `wf summary` | 文档概览 | 页面清单、视口、`design_refs`、未解决批注数 |
| `wf tree [--page] [--depth N] [--kind k] [--query Q]` | 页面语义树 / 文本搜索 | 层级 + `rect` + `abs_rect` + 派生方位标签；`--query` 改走搜索模式 |
| `wf search <文字> [--page]` | 跨节点文本搜索 | `{query,count,hits[]}`：页 / 节点 / 路径 / 命中字段 / 方位 |
| `wf inspect <name-or-id> [--page]` | 单个部件详情 | 完整 `rect`、父子、`props`、`states`、关联批注；省略 `page` 遍历全文档 |
| `wf diff --since <rev>` | 增量变更 | 人类自 `rev` 以来的移动/缩放/改名/增删/批注变化 |
| `wf patch --summary "<msg>"` | 提交事务 | `--ops` / `--ops-file` / stdin；`--dry-run`、`--check` |
| `wf save [--path]` | 落盘 | 写回当前文件或指定路径 |
| `wf undo` / `wf redo` | 共享撤销栈 | 作者记为 `agent`；无头模式没有历史，会明确报错 |
| `wf annotations [--page] [--kind] [--status]` | 批注列表 | 完整批注与总数，可按页/分类/状态过滤 |
| `wf check [--page] [--all] [--pages a,b] [--strict]` | 几何与文本体检 | 恒返回按页分组的 `CheckSet`（8 类诊断）；`--strict` 有任何诊断即退出码 1 |
| `wf snapshot [--page] [--state <name>] [--format svg\|png] [--scale n] [--out f] [--annotations]` | 视觉快照 | `svg` 默认、省略 `--out` 打 stdout；`png` 需在线 GUI，`--scale` 0.5–3；`--state <name>` 只读按指定页面状态出图（仅 svg，状态不存在会列出可用项） |
| `wf schema [--section s]` | 离线自描述 | `overview` / `kinds` / `ops` / `rules` / `examples`；省略为全量 |
| `wf new <path>` | 离线新建 | `--title`、`--page`、`--viewport WxH`、`--layout`；按后缀写 JSON 或 `.wfp` |
| `wf pack [--force] <src.json> <dst.wfp>` / `wf unpack [--force] <src.wfp> <dst.json>` | 存储互转 | 单文件 JSON ↔ ZIP 多页归档，无损；目标已存在默认拒绝，`--force` / `-f` 覆盖 |
| `wf kit list\|show\|export\|import\|delete` | 自定义控件集（**离线可用**） | `list` 列控件集与各自控件；`show <kit> [stencil]` 看完整子树；`export <kit> <out.wfkit.json> [--force]`；`import <in.wfkit.json> [--force]`；`delete <kit> [stencil]` |
| `wf flow [--page <p>] [--mermaid]` | **页面流转图** | 从 `link_page` 纯推导：`pages`（入/出度、是否首屏）、`edges`（带起点节点与触发文案）、`broken`（失效跳转）、`entries` / `orphans`；`--mermaid` 直接打印可粘贴的 `flowchart LR` |
| `wf kit save --nodes <id…> --name <名>` / `wf kit stamp --stencil <id>` | 存为控件 / 放置控件（需要文档） | `save` 从 `--page` + `--nodes` 提取（`--kit` / `--kit-name` / `--desc` / `--tags`）；`stamp` 放置，`--x/--y` 省略自动找空位，headless 成功后自动落盘 |
| `wf mcp` | stdio MCP Server | 与在线 GUI 共用同一份文档；配 `--file … --headless` 可完全离线 |

全局选项：`--file <path>`（无头模式必需）、`--bridge <discovery.json>`、`--headless`。
它们写在子命令前后都认（`wf mcp --file x.wfp` 与 `wf --file x.wfp mcp` 等价）。
`wf <cmd> --help` 在连接 Bridge、检查 `--file` **之前**就打印用法并退 0，离线也能查。

### 6.6 页面流（`doc.flow` / `wf flow` / GUI 流程视图）

页面流**完全由现有数据推导**，没有新的持久化字段：节点上的 `props.link_page` 是唯一事实
来源，页面顺序取 `Document.Pages` 的切片顺序（也是 `page_order` 与 `wf tree` 用的那份）。

| 字段 | 含义 |
| :--- | :--- |
| `pages[]` | 每页的 `id` / `name` / `widget_count` / `in_degree` / `out_degree` / `is_first` |
| `edges[]` | `from_page` → `to_page`，带 `from_node` / `from_node_name` / `trigger`（节点文案，没有就是 `click`） |
| `broken[]` | 指向不存在页面的跳转（与体检 `broken_link` 同一口径） |
| `entries[]` | 入度为 0 的页面（入口候选） |
| `orphans[]` | 没人指向、也不是首屏的页面（原型里最容易漏画入口的地方） |

- `format=mermaid` 返回可直接粘贴的 `flowchart LR`：标签里会破坏语法的字符被转义，
  断链用虚线箭头 + "（不存在）"标签，输出**逐字节确定**（同一文档两次调用相同）。
- `page` 过滤只保留与该页相关的边与断链，**节点集合不变**：砍掉节点会让"这页没人指向"
  看不出来。
- GUI 的「流程」按钮切换到只读视图：按 BFS 深度分列排卡片（入口与"走不到的环"从第 0 列
  开始，环路靠 visited 截断），断链卡片用危险色边框提示，点卡片切回编辑并选中该页，
  「复制 Mermaid」把全文放进剪贴板。
- **预览返回栈**：`Ctrl/⌘+点击` 跳转时把来源页压入 `navBack`（同一页不重复），`Alt+←`
  或状态栏「← 返回」回到上一页；换文档（新建/打开）时清空。

### 6.5 MCP 工具与参数要点

`wf mcp` 把同一批原语以 [MCP](https://modelcontextprotocol.io) 工具的形式暴露给 Claude Desktop、
Cursor 等客户端（stdio 传输，stdout 只有协议帧，日志走 stderr）。18 个工具与 §6.2/§6.3/§4.1/§6.6 的方法
一一对应，字段以 `wishframe_schema` 的输出为准：

`wishframe_ping`、`wishframe_summary`、`wishframe_tree`、`wishframe_search`、`wishframe_inspect`、
`wishframe_diff`、`wishframe_patch`、`wishframe_save`、`wishframe_undo`、`wishframe_redo`、
`wishframe_annotations`、`wishframe_check`、`wishframe_snapshot`、`wishframe_schema`、
`wishframe_kit_list`、`wishframe_kit_stamp`、`wishframe_kit_save`、`wishframe_flow`（共 18 个）。

几处需要留意的参数：

- `wishframe_patch`：`dry_run`（只在文档副本上试跑，不落盘、不自动保存）、`check`（把受影响页面的
  体检一并返回）、`page_id`（op 省略 `page_id` 时的默认值）。
- `wishframe_tree`：`depth`（`0` 只给根，`1` 根加直接子节点）与 `kind`（按类型过滤，通往命中后代的
  路径保留），与 `wf tree --depth/--kind` 共用 `bridge` 的实现；`query` 是搜索模式（已由
  `wishframe_search` 取代，保留兼容）。
- `wishframe_schema`：与 `wf schema` **逐字节同源**（共建 `bridge.BuildSchema()`）。全量约 27 KB，
  上下文有限的客户端会截断，所以支持 `section`（`overview` 5.5 KB / `kinds` 10 KB / `ops` 5 KB /
  `rules` 5 KB / `examples` 1.7 KB）。
- `wishframe_snapshot`：`format="png"` 返回原生 `type:"image"` 内容块（需在线 GUI），其余情况返回 SVG 文本。
- 事务被回滚时工具返回 `isError: true` 与原因，会话不中断；只有 JSON-RPC 层面的错误才用 error 帧。

### 6.7 单文件离线 HTML 演示（`doc.export_html` / `wf export html`）

`render.DocumentHTML` 把整份文档打成一个可以直接双击打开的 HTML 文件，用来把原型
发给不装 Wishframe 的人评审。

- **视觉一致**：每页画面直接内联 `PageSVG` 的输出（同一份 Scene IR），热区按
  `document.ComputePageLayout` 的最终坐标叠在 SVG 上面——画布、SVG 快照与 HTML 三处
  不会长出第二种排版。
- **热区**：每个 `props.link_page` 非空的节点是一个 `<a class="wf-hotspot" data-target
  data-broken role="button" tabindex="0" aria-label>`；点击切页并把当前页压入返回栈、
  同步 `location.hash = "#page=<id>"`（`#page=` 也可直达）。目标页不存在的热区标
  `data-broken="true"`，点击只在顶部提示「目标页不存在（id）」，不跳转。
- **外壳**（全内联 CSS + 原生 JS，零外部资源）：标题、页面下拉、`← 返回`（栈空禁用、
  `Alt+←`）、`高亮热区 (H)`、`适应窗口 / 100%`、`批注` 抽屉（按当前页过滤，
  `--no-annotations` 可整块关掉）。
- **安全与确定性**：所有文本与属性经 `html.EscapeString`；内嵌 JSON 放在
  `<script type="application/json">` 并把 `</` 转成 `<\/`（节点文本里的 `</script>`
  无法提前结束脚本块）；输出不掺时间戳或随机 ID，同一文档两次导出逐字节相同。
- Bridge 只读方法 `doc.export_html`（`annotations` 可选，缺省 true），**不写盘**——
  写盘归调用方；MCP 工具集保持 18 个不变（不向 MCP 暴露写盘或大段 HTML）。
- CLI：`wf export html --out <file.html> [--no-annotations] [--force|-f] [--json]`，
  Live 走 RPC、`--file --headless` 走同一 handler 的本地渲染；目标已存在默认拒绝。
- GUI：工具栏「导出 HTML」，优先系统保存对话框（建议文件名 `<当前文档名>.html`），
  回退路径弹窗在目标存在时二次确认。

## 7. 典型人机协作工作流

### 7.1 人类搭骨架 → 智能体落地实现

1. 人类在 Wishframe 中拖出页面布局，为关键区域命名（如 `filter_bar`、`result_table`），并在部件上钉入交互与约束批注。
2. 智能体调用 `page.tree` 与 `doc.summary` 获取整体结构，按需 `node.inspect` 细查关键部件，结合外部 `design.md` 直接生成或修改项目代码。

### 7.2 智能体起草初版 → 人类拖拽微调 → 智能体吸收 Diff

1. 人类口述功能需求，智能体通过 `tx.apply` 在画布上搭出多状态初版线框图。
2. 人类在 `mygo` GUI 中直接把不顺手的部件拖到理想位置、重命名局部区域、补充两条批注。
3. 智能体调用 `doc.diff(since_revision)` 精准获知人类改动，无需重新理解整张图，直接据此推进实现。

### 7.3 与外部视觉流程的协作边界

- 全局风格、字体、配色、圆角与间距体系由独立文档（如 `design.md`）维护，在 Wishframe 文档元信息中登记路径。
- 特定模块的精细视觉稿由外部位图渲染流程产出，在 Wishframe 中通过 `placeholder` 节点的 `ref` 或 `design_ref` 批注建立双向指向。

### 7.4 端到端闭环（智能体自检）

```bash
wf new app.wfp --page p_main                                  # 1 创建干净原型
wf schema                                                     # 2 读协议与坐标约定
wf --file app.wfp --headless patch --dry-run --check \
   --summary "…" --ops-file ops.json                          # 3 预检：不落盘
wf --file app.wfp --headless patch --check \
   --summary "…" --ops-file ops.json                          # 4 提交 + 按页体检
wf --file app.wfp --headless snapshot --out preview.svg       # 5 出图肉眼验收
```

`--dry-run` 在文档副本上跑完整校验与体检，`valid:false` 就是"这批会被整批回滚"；
`--check` 覆盖本次 ops 涉及的所有页面（含 `add_page` 新建的页）。
单页文档里 op 的 `page_id` 可以省略（服务端补唯一那一页），多页文档必须显式写。

## 8. 里程碑规划（Roadmap）

| 阶段 | 目标范围 | 验收标准 | 状态 |
| :--- | :--- | :--- | :--- |
| M0 文档内核与命令总线 | 数据结构、语义树操作、Command Bus、撤销栈、Diff 引擎、Storage 抽象 | 纯 Go 单测覆盖全部原子操作、回滚与 diff 准确性 | ✅ |
| M1 `mygo` 线框画布 MVP | 三栏工作区、控件渲染、拖拽/缩放/吸附、命名、批注、本地读写 | 能在一页上放好带命名与批注的部件、保存并重新打开后结构与坐标不变 | ✅ |
| M2 DevTools 协议与 CLI | 本地 Bridge、`wf`（summary/tree/inspect/diff/patch）、GUI 实时刷新与变更高亮 | 终端 Agent 能读取画布并回写节点；人类 `Ctrl+Z` 能整条撤回 | ✅ |
| M3 状态机、布局与生态 | 动态 States、Row/Column/Grid 自动布局、MCP Server、ZIP/JSON 双存储 | 状态与布局求解在 `internal/document`；`wf mcp` 工具落地；`wf pack/unpack` 往返无损 | ✅ |
| M4 表达力与协议增强 | 布局引擎 v2（`PlacementSpec`）、21 种控件、图标工具栏、字号层级、表格列宽/选中行、文本搜索、批注增删改 | 上述能力均有 `wf schema` 字段、SVG 与画布渲染、单测覆盖 | ✅ |
| M4.1 数据安全 | 未保存确认、NaN/Inf 拒绝、保存竞态、坏文件启动 | 对应护栏测试通过 | ✅ |
| M4.2 交互与无障碍 | 失焦提交、中文内联报错、工具栏防抖、键盘导航、对比度与角色语义 | `TestGuardThemeContrast` 等护栏全绿 | ✅ |
| M4.3 安全与资源边界 | Live 保存路径限制、DNS 重绑定防护、发现文件归属、历史/归档/文档上限 | 对应单测通过（含 `-race`） | ✅ |
| M5.1 单一渲染源 | `internal/render/scene.go` 的 Scene IR：21 种控件只排一次版，SVG 快照与画布共享 | 两个后端像素对照一致；`scene_test` 覆盖 21 种 kind 与坐标有限性 | ✅ |
| M5.2 协议与查询面收口 | `doc.check` 单一封包、`doc.search`、`doc.undo/redo`、图标 20→28、`table.column_align`、`tx.preview` 的 `layout_notes` | Bridge 方法 / MCP 工具、28 图标、17 原语均有单测 | ✅ |
| M5.3 轻量跳转与位图 | `props.link_page` + 检查器下拉 + `Ctrl+Click` 跳页；体检第 8 类 `broken_link`；`page.snapshot` 的 `format=png`（GUI 离屏栅格化，`scale` 0.5–3） | `link_test`（document / command / render / gui）全绿；位图有 PNG 头/尺寸/无副作用断言 | ✅ |
| M5.4 版本收口与发布流 | 版本单一真源（`internal/bridge.defaultVersion` = `mygo.json`（随版本升级，当前 0.6.0））、`-ldflags` 注入、`wf version`、`.github/workflows/release.yml`（三平台零 cgo + SHA256SUMS） | `TestVersion*` 全绿；本地实测 `-X main.buildVersion` 与 `MYGO_LDFLAGS` 注入均生效 | ✅ |
| M5.5 自定义控件与控件集 | `.wfkit.json` 全局库（`WISHFRAME_KIT_DIR`）、`kit.list/get/save/stamp/delete`、`wf kit` 子命令组、3 个 MCP 工具（17 个）、GUI 控件集面板与「存为控件」 | `internal/kit` 提取/放置/存储单测全绿；放置整组可一次撤销 | ✅ |
| M5.6 页面流与预览返回栈 | `doc.flow`（JSON / Mermaid）、`wf flow`、`wishframe_flow`、GUI 流程视图（分层卡片 + 断链告警）与 `Alt+←` 返回栈 | `internal/document/flow_test.go` 覆盖空文档/环路/断链/重复目标/Mermaid 稳定性 | ✅ |
| M5.7 原生桌面分发 | `.wfp` / `.wishframe` 文件关联（双击打开、冷启动竞态、脏文档先确认）、`App.OnOpenFile`、NSIS / DMG / DEB+RPM 原生安装包、`linux.webview: false` | `release.yml` 三平台产出安装包并 `sha256sum -c` 校验；`TestMygoManifestForDesktopDistribution` 盯住清单 | ✅ |
| M6.2 单文件离线 HTML 演示 | `render.DocumentHTML`（内联 SVG + 可点击热区 + 返回栈/高亮/缩放/批注抽屉）、`doc.export_html`（RPC 21 个）、`wf export html`、GUI「导出 HTML」 | `html_test` / `export_test` / GUI 导出测试全绿；输出无外部资源、字节级确定 | ✅ |
| M6.1 数据韧性与恢复 | 3 代 `.bak` 滚动备份（同目录优先 + 网络/移动盘本地兜底）、防崩溃自动草稿（30 秒防抖、后台异步写盘）、「恢复备份与草稿」弹窗 | `backup_test` / `recovery_test` / GUI 恢复测试全绿（含 `-race`） | ✅ |
| M5.8 后续扩展 | 应用内自动更新（明确推迟）、更强的跳转表达（Axure 式连线编辑器，当前以只读 Flow 视图与 `link_page` 为准） | 待定 | — |

### 8.1 验证矩阵

| 环境 | 命令 | 说明 |
| :--- | :--- | :--- |
| CI（ubuntu-latest） | `gofmt -l .`、`go build ./...`、`go vet ./...`、`go test -race ./...`、`go tool mygo vet .` | `-race` 依赖 cgo，Linux CI 自带 GCC；`mygo vet` 收一个应用目录（内部再跑 `go vet ./...`），传 `./...` 会 chdir 失败 |
| 无 GCC 的 Windows | `go test -count=1 ./...` 代替 `-race` | 生产构建本身零 cgo，只有竞态检测需要 |
| 任意环境（边界守卫） | `go list -deps ./cmd/wf \| grep -c mygo` = `0` | `wf` 必须始终是纯命令行二进制 |

### 8.2 版本号与发版流程

版本号只有一处真源：`internal/bridge` 的 `defaultVersion`。`mygo.json` 的 `version`
是它的副本（`TestVersionMatchesMygoJSON` 比对），`bridge.ping`、`wf version` /
`wf --version` / `wishframe --version`、MCP `serverInfo.version` 全部读同一个变量。

发版构建用 `-ldflags` 覆盖（tag 去掉 `v` 前缀），代码本身不改：

| 入口 | 注入方式 | 理由 |
| :--- | :--- | :--- |
| `wf` | `go build -ldflags "-X main.buildVersion=0.6.0" ./cmd/wf` | 纯 CLI，直接注入 |
| `wishframe` | `MYGO_LDFLAGS="-X main.buildVersion=0.6.0" go tool mygo build -skip-build-command -platform <os/arch>` | `mygo build` 不接受 `-ldflags`；`MYGO_LDFLAGS` 追加在它自己的 `-ldflags` 之后，因此 `-X` 生效 |

`.github/workflows/release.yml` 是这条流程的自动化版本：

- 触发：`push.tags: ["v*"]`（正式发版）与 `workflow_dispatch`（干跑，只产 artifacts）。
- 门禁（`verify` job，ubuntu）：`gofmt` 检查、`go vet`、`go tool mygo vet`、
  `go test -race -count=1 ./...`、依赖隔离（`cmd/wf` 不含 mygo 等，`cmd/wishframe`
  不含打包器的重依赖）、`TestVersion*`（确认 `mygo.json` 与代码一致）。
- 构建矩阵（全部 `CGO_ENABLED=0`）：`windows-latest` → `windows/amd64`、
  `macos-latest` → `darwin/arm64`、`ubuntu-latest` → `linux/amd64`。
- **每个平台双轨产物**：
  - 原生安装包（`go tool mygo build -skip-build-command -platform <os/arch>`）：
    Windows NSIS 安装程序 `wishframe-setup-<ver>-amd64.exe`、macOS
    `wishframe-<ver>-darwin-arm64.dmg`、Linux `wishframe_<ver>_amd64.deb` +
    `wishframe-<ver>-1.x86_64.rpm`。因 `linux.webview: false`，DEB 的 `Depends`
    只有 GTK（流程里有断言，出现 webkit 直接失败）。
  - 便携归档：`wishframe-<ver>-<os>-<arch>.zip|tar.gz`，内含 `wishframe` + `wf` +
    `README.md` + `LICENSE`（有 `doc/releases/<ver>.md` 时一并放入）。
- 产物统一落到 `out/` 再上传（`upload-artifact path: out/*`），避免依赖文件名拼接的
  glob 漏文件；校验和按平台写成 `checksums-<os>-<arch>.sha256`（带后缀，合并到
  `dist/` 时不会互相覆盖），由 `release` job 汇总成 `SHA256SUMS.txt` 并
  `sha256sum -c` 自检。
- tag 触发时用 `gh release create` 发版（发行说明取 `doc/releases/<version>.md`，
  缺省退回 `--generate-notes`）；`workflow_dispatch` 只上传 artifacts，不建 Release。
- **tag 与 push 由人决定**：编码代理只做本地提交，不推送、不打 tag。

## 9. 待决事项（Open Questions）

已定案：

| # | 事项 | 结论 |
| :--- | :--- | :--- |
| 1 | 存储打包形态 | **`.wfp`（默认 ZIP 多页包）+ `.wishframe.json`（Git 纯文本选项）**；`.wishframe` 为历史后缀。两者经 `wf pack` / `wf unpack` 无损互转，写盘都走原子替换（§4） |
| 2 | 语义名约束 | **同页内强制唯一**：新部件由 `NextUniqueName` 自动加后缀，重名视为非法文档，`rename` 撞名时整批回滚。这样"按名指代"始终成立 |
| 3 | 快照渲染方式 | **纯 Go 独立渲染**（`internal/render`，零 GUI 依赖），输出自包含 SVG，CLI / Bridge / MCP 共用；无头也能出图 |
| 5 | 许可证 | **MIT**：`LICENSE` 入库，`mygo.json` 的 `copyright`（`© 2026 Wishframe contributors`）与之对齐；发版归档自动带上它。第三方图标来自 IconMCP（MIT），见 README |

仍待讨论：

| # | 事项 | 现状与倾向 |
| :--- | :--- | :--- |
| 4 | 页面跳转连线（Flow） | **已落地（M5.6）**：只读的推导视图——`doc.flow` / `wf flow` / `wishframe_flow` 出图（JSON 或 Mermaid），GUI「流程」按钮看分层卡片与出边目标，`Alt+←` 走返回栈。**不引入** Axure 式的连线编辑器：跳转关系已经由 `props.link_page` 表达（`behavior` 批注补文字说明），再画一遍线只会多出一份要同步的状态 |

