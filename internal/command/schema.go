package command

// 事务原语的自描述元数据，`wf schema` 直接输出它。
//
// 字段类型用 JSON 术语（string/number/bool/object/array/string[]），
// 与 document.PropSpec 的口径一致，方便智能体一次读懂"能写什么、写成什么样"。

// FieldShape 描述一个原语字段。
type FieldShape struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Desc string `json:"desc,omitempty"`
}

// OpShape 描述一种原语：用途 + 字段。
type OpShape struct {
	Type   OpType       `json:"type"`
	Desc   string       `json:"desc"`
	Fields []FieldShape `json:"fields"`
}

// OpShapes 按 AllOpTypes 的顺序返回全部原语的形状。
func OpShapes() []OpShape {
	return []OpShape{
		{
			Type: OpAddNode,
			Desc: "在父容器（省略则为页面根）下新建语义部件",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string", Desc: "页面 ID 或名称"},
				{Name: "parent_id", Type: "string", Desc: "父容器节点 ID，省略为页面根"},
				{Name: "node", Type: "object", Desc: "节点：id/name/kind/rect/layout/placement/props/children"},
				{Name: "index", Type: "number", Desc: "插入位置，省略或 -1 为末尾"},
				{Name: "placement", Type: "object", Desc: "placement 也可单独给出，等价于写进 node"},
			},
		},
		{
			Type: OpMoveResize,
			Desc: "调整部件几何（rect 是页面绝对坐标；父容器为 row/column/grid 时只作为排版输入，最终位置见 abs_rect）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
				{Name: "rect", Type: "object", Desc: "{x,y,w,h}，宽高非负"},
			},
		},
		{
			Type: OpRename,
			Desc: "修改部件语义名（同页内唯一）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
				{Name: "name", Type: "string"},
			},
		},
		{
			Type: OpUpdateProps,
			Desc: "修改部件的属性 / 布局 / 定位。props 默认整份替换；merge:true 时只覆盖" +
				"写了值的字段（其余保留），适合改一个属性而不动 items/columns",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
				{Name: "props", Type: "object", Desc: "属性表，键与类型见 kinds[].props"},
				{Name: "merge", Type: "bool", Desc: "为真时只覆盖非零/显式字段，未提及的字段保留原值（默认 false = 整份替换）"},
				{Name: "layout", Type: "object", Desc: "mode/gap/padding/align/justify/clip"},
				{Name: "placement", Type: "object", Desc: "定位与尺寸策略"},
				{Name: "clear_placement", Type: "bool", Desc: "先清空现有 placement"},
			},
		},
		{
			Type: OpReparent,
			Desc: "把部件挂到另一个父容器下（可指定顺序）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
				{Name: "parent_id", Type: "string"},
				{Name: "index", Type: "number"},
			},
		},
		{
			Type: OpDeleteNode,
			Desc: "删除部件及其整棵子树，并清理指向它们的批注",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
			},
		},
		{
			Type: OpSetState,
			Desc: "创建 / 修改 / 删除 / 激活动态面板状态（空名 + activate 表示回到无状态）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string", Desc: "省略时作用于页面级状态"},
				{Name: "state", Type: "object", Desc: "{name, text, visible[], hidden[]}：" +
					"visible 是可见白名单、hidden 是隐藏黑名单（两者互斥），" +
					"都填直接子节点的 id；都留空表示全部按默认显示"},
				{Name: "activate", Type: "bool"},
				{Name: "remove", Type: "bool"},
			},
		},
		{
			Type: OpAddAnnotation,
			Desc: "新增一条批注。author 省略时由服务端记为 agent（写了 human 也会被改写成 agent）",
			Fields: []FieldShape{
				{Name: "annotation", Type: "object", Desc: "{target, kind, body, status}"},
			},
		},
		{
			Type: OpUpdateAnnotation,
			Desc: "修改一条批注的正文 / 分类 / 状态（只改给出的字段；正文不能改成空）",
			Fields: []FieldShape{
				{Name: "annotation_id", Type: "string"},
				{Name: "kind", Type: "string", Desc: "intent | behavior | constraint | design_ref | question"},
				{Name: "body", Type: "string", Desc: "新的正文（非空）"},
				{Name: "status", Type: "string", Desc: "open | resolved，省略则不改"},
			},
		},
		{
			Type: OpDeleteAnnotation,
			Desc: "删除一条批注（与 add_annotation 对称，进同一个撤销栈）",
			Fields: []FieldShape{
				{Name: "annotation_id", Type: "string"},
			},
		},
		{
			Type: OpResolveAnnotation,
			Desc: "切换批注状态（open / resolved）",
			Fields: []FieldShape{
				{Name: "annotation_id", Type: "string"},
				{Name: "status", Type: "string", Desc: "open | resolved，省略为 resolved"},
			},
		},
		{
			Type: OpUpdateDocument,
			Desc: "替换文档元信息（标题、描述、外部设计引用）",
			Fields: []FieldShape{
				{Name: "meta", Type: "object", Desc: "{title(必填), description, design_refs[]}"},
			},
		},
		{
			Type: OpAddPage,
			Desc: "新增一张空白页面，根容器铺满视口",
			Fields: []FieldShape{
				{Name: "page", Type: "object", Desc: "{id?, name(必填), viewport?:{w,h}, root_kind?, root_layout?}"},
			},
		},
		{
			Type: OpRenamePage,
			Desc: "页面改名（同文档内唯一）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string", Desc: "页面 ID 或现用名"},
				{Name: "name", Type: "string"},
			},
		},
		{
			Type: OpDeletePage,
			Desc: "删除页面（文档至少保留 1 页），并清理该页的页面级批注",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
			},
		},
		{
			Type: OpSetViewport,
			Desc: "修改页面视口尺寸（不改动根容器已声明的 rect）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "viewport", Type: "object", Desc: "{w,h}，均为正数"},
			},
		},
		{
			Type: OpUpdateLayout,
			Desc: "修改页面根或任意容器的 layout（node_id 省略即页面根）",
			Fields: []FieldShape{
				{Name: "page_id", Type: "string"},
				{Name: "node_id", Type: "string"},
				{Name: "layout", Type: "object", Desc: "mode/gap/padding/align/justify/clip"},
			},
		},
	}
}
