package gui

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// inspectorPane 是右侧检查器：核心字段（name / kind / rect）置顶，
// 中段是按 kind 显示的 props，底部是批注列表与新增入口。
func (a *App) inspectorPane() {
	ui.Column().
		Style(s.Of(paneSty, s.Width(paneRightWidth), s.MinWidth(paneRightWidth))).
		Role(ui.RoleRegion).
		Label(a11yInspector).
		Children(func() {
			ui.Text("检查器").Style(paneHeadSty)
			ui.ScrollView().Style(scrollSty).Children(func() {
				ui.Dynamic(func() { a.inspectorBody(a.snap.Get()) })
			})
		})
}

func (a *App) inspectorBody(snap *WorkspaceSnapshot) {
	n := snap.SelectedNode
	if n == nil {
		ui.Column().Style(sectionSty).Children(func() {
			ui.Text("未选中部件").Style(paneMutedSty)
			ui.Text("在画布或大纲里点选一个部件即可编辑。").Style(paneMutedSty)
			a.annotationSection(snap, "")
		})
		return
	}

	ui.Column().Style(sectionSty).Children(func() {
		// 语义名：回车提交，重名会原地报错且文档不变。
		a.fieldKey("名称", errName, func() {
			input := ui.TextInput(a.nameDraft)
			// 聚焦即全选 + 失焦提交（C-102 / C-104）。
			focusThen(input, a.nameDraft.Peek, a.commitName)
			input.
				OnSubmit(a.commitName).
				Label("部件名称").
				Style(s.Of(s.Width(s.Fill)))
		})
		ui.Text("类型 " + KindLabel(n.Kind) + "（" + n.Kind.String() + "）").Style(descHint)

		a.section("位置与尺寸")
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			a.numField("x", 0)
			a.numField("y", 1)
		})
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			a.numField("w", 2)
			a.numField("h", 3)
		})

		// 容器类控件可以设置自动布局；其它控件的排布由所在容器决定。
		if KindHostsChildren(n.Kind) {
			a.layoutSection(n)
		}

		fields := PropsFields(n.Kind)
		if len(fields) > 0 {
			a.section("属性")
		}
		a.propFields(n, fields)

		a.stateSection(snap, n)
		a.annotationSection(snap, n.ID)

		// 定位（PlacementSpec）是进阶功能：放在最后并默认收起，别挤压常用字段。
		a.placementSection(n)
	})
}

// section 是检查器里的小节头：上分隔线 + 13px 半粗标题，间距统一（V-202/P-204）。
func (a *App) section(title string) {
	ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Gap(gapField), s.Width(s.Fill))).Children(func() {
		ui.Divider().Style(s.Of(s.Width(s.Fill)))
		ui.Text(title).Style(descTitle)
	})
}

// field 渲染"标签在上、控件在下"的表单项。控件用闭包构造，
// 这样输入框的 OnSubmit 之类的链式调用不会被 Element 的类型挡住。
func (a *App) field(label string, control func()) {
	ui.Column().Style(s.Of(fieldSty, s.Width(s.Fill))).Children(func() {
		ui.Text(label).Style(descHint)
		control()
	})
}

// fieldKey 是同上的带内联错误版本：错误键为空时不显示任何提示。
func (a *App) fieldKey(label, errKey string, control func()) {
	ui.Column().Style(s.Of(fieldSty, s.Width(s.Fill))).Children(func() {
		ui.Text(label).Style(descHint)
		control()
		if errKey != "" {
			a.errorLine(errKey)
		}
	})
}

// numField 渲染一个 x/y/w/h 数值输入，回车或失焦时一次性提交整个几何。
func (a *App) numField(label string, idx int) {
	keys := [4]string{errX, errY, errW, errH}
	a.smallFieldKey(label, keys[idx], a.geoDrafts[idx], a.commitGeometry)
}

// smallField 渲染一个"标签在上、窄输入框在下"的等宽表单项（几何、gap、padding 共用）。
func (a *App) smallField(label string, sig *ui.Signal[string], onSubmit func()) {
	a.smallFieldKey(label, "", sig, onSubmit)
}

// smallFieldKey 带内联错误与失焦提交的窄输入框（C-104）。
func (a *App) smallFieldKey(label, errKey string, sig *ui.Signal[string], onSubmit func()) {
	ui.Column().Style(s.Of(fieldSty, s.Grow(1), s.MinWidth(0))).Children(func() {
		ui.Text(label).Style(descHint)
		ui.TextInput(sig).
			OnSubmit(onSubmit).
			OnFocus(func(focused bool) {
				if !focused {
					onSubmit()
				}
			}).
			Label(label + " 输入").
			Style(s.Of(s.Width(s.Fill)))
		if errKey != "" {
			a.errorLine(errKey)
		}
	})
}

// propFields 渲染整个属性区：短字段两两并排，避免检查器被单行字段撑太长。
func (a *App) propFields(n *document.Node, fields []string) {
	// icon 与 arrange 成对（一个控件的手感都在这两行里）；checked/disabled 也是。
	pairs := [][2]string{{propIcon, propArrange}, {propChecked, propDisabled}}
	paired := make(map[string]bool, len(pairs)*2)
	for _, pair := range pairs {
		if !containsField(fields, pair[0]) || !containsField(fields, pair[1]) {
			continue
		}
		paired[pair[0]], paired[pair[1]] = true, true
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			for _, f := range pair {
				ui.Column().Style(s.Of(fieldSty, s.Grow(1), s.MinWidth(0))).Children(func() {
					a.propField(n, f)
				})
			}
		})
	}
	for _, f := range fields {
		if paired[f] {
			continue
		}
		a.propField(n, f)
	}
}

func containsField(fields []string, want string) bool {
	for _, f := range fields {
		if f == want {
			return true
		}
	}
	return false
}

// propField 按字段类型渲染 props 编辑器。
func (a *App) propField(n *document.Node, field string) {
	switch field {
	case propDisabled:
		ui.Checkbox(a.propDisabled, "disabled").
			OnChange(func() { a.commitPropBool(propDisabled, a.propDisabled.Peek()) })
		return
	case propChecked:
		ui.Checkbox(a.propChecked, "checked").
			OnChange(func() { a.commitPropBool(propChecked, a.propChecked.Peek()) })
		return
	case propRatio, propMin, propMax, propValue, propActiveIndex:
		a.numericPropField(field)
		return
	case propShape:
		a.selectPropField(field, document.AllShapes, func(v string) string {
			if v == "" {
				return document.ShapeRect
			}
			return v
		})
		return
	case propArrange:
		a.selectPropField(field, document.AllArranges, func(v string) string {
			if v == "" {
				return document.ArrangeTextOnly
			}
			return v
		})
		return
	}

	label := fieldLabel(field)
	switch field {
	case propItems, propColumns:
		label = field + "（逗号分隔）"
	case propDirection:
		label = "direction (horizontal / vertical)"
	}
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	a.fieldKey(label, propErrorKey(field), func() {
		ui.TextInput(sig).
			OnSubmit(func() { a.commitProp(field) }).
			OnFocus(func(focused bool) {
				if !focused {
					a.commitProp(field)
				}
			}).
			Label(label + " 输入").
			Style(s.Of(s.Width(s.Fill)))
	})
}

// selectPropField 渲染一个枚举 prop（shape / arrange），选中即提交。
func (a *App) selectPropField(field string, values []string, def func(string) string) {
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	key := propErrorKey(field)
	a.fieldKey(fieldLabel(field), key, func() {
		ui.SelectNamed(sig, values, func(v string) string {
			if v == "" {
				return def("") + "（默认）"
			}
			return v
		}).
			Label(fieldLabel(field)).
			OnChange(func() {
				if _, err := a.ctl.SetSelectedPropText(field, sig.Peek()); err != nil {
					if err == ErrNoChange {
						a.clearFieldError(key)
						return
					}
					a.setFieldError(key, humanError(err))
					return
				}
				a.clearFieldError(key)
			})
	})
}

// fieldLabel 是属性键的中文名。
func fieldLabel(field string) string {
	switch field {
	case propShape:
		return "形状 shape"
	case propArrange:
		return "图文排布 arrange"
	case propIcon:
		return "图标 icon"
	case propActiveIndex:
		return "默认选中 active_index"
	case propLabel:
		return "名称 label"
	case propText:
		return "正文 text"
	case propPlaceholder:
		return "占位提示 placeholder"
	case propItems:
		return "列表项 items"
	case propColumns:
		return "列头 columns"
	case propDirection:
		return "方向 direction"
	case propRef:
		return "引用 ref"
	case propValue:
		return "当前值 value"
	case propMin:
		return "最小值 min"
	case propMax:
		return "最大值 max"
	}
	return field
}

// numericPropField 渲染一个数值 prop（ratio / min / max / value），回车提交。
func (a *App) numericPropField(field string) {
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	label := fieldLabel(field)
	if field == propRatio {
		label = "ratio (0–1)"
	}
	key := propErrorKey(field)
	commit := func() {
		v, err := ParseNumber(sig.Peek())
		if err != nil {
			a.setFieldError(key, humanError(err))
			return
		}
		if _, err := a.ctl.SetSelectedPropNumber(field, v); err != nil {
			if err == ErrNoChange {
				a.clearFieldError(key)
				return
			}
			a.setFieldError(key, humanError(err))
			return
		}
		a.clearFieldError(key)
	}
	a.fieldKey(label, key, func() {
		ui.TextInput(sig).
			OnSubmit(commit).
			OnFocus(func(focused bool) {
				if !focused {
					commit()
				}
			}).
			Label(field + " 数值").
			Style(s.Of(s.Width(s.Fill)))
	})
}

// annotationSection 列出部件（或页面）上的批注，并提供新增入口。
func (a *App) annotationSection(snap *WorkspaceSnapshot, nodeID string) {
	pageID := ""
	if snap.Page != nil {
		pageID = snap.Page.ID
	}
	anns := a.ctl.AnnotationsFor(nodeID, pageID)

	a.section("批注")
	if len(anns) == 0 {
		ui.Text("暂无批注").Style(paneMutedSty)
	}
	for _, ann := range anns {
		a.annotationRow(ann)
	}

	if nodeID == "" {
		return
	}
	ui.Row().Style(rowSty).Children(func() {
		ui.Text("类型").Style(descHint)
		ui.Select(a.annotKind, annotationKindValues()).
			Label("批注类型").
			Style(s.Of(s.Grow(1)))
	})
	ui.TextArea(a.annotBody).
		Placeholder("说明这条部件要表达什么").
		Label("批注正文").
		Style(s.Of(s.Height(72), s.Width(s.Fill), s.LineHeight(1.5)))
	ui.Button("添加批注").OnClick(func() {
		a.addAnnotationTo(nodeID, a.annotKind.Peek(), a.annotBody.Peek())
	})
}

func (a *App) annotationRow(ann document.Annotation) {
	resolved := ann.Status == document.StatusResolved
	row := ui.Column().Style(s.Of(
		s.Padding(6), s.Radius(4), s.Gap(2),
		s.Background(s.Palette.Surface),
	))
	row.Children(func() {
		ui.Row().Style(rowSty).Children(func() {
			ui.Text(AnnotationKindLabel(ann.Kind)).Style(s.Of(s.FontSize(11), s.FontWeight(s.Semibold)))
			ui.Text(AnnotationStatusLabel(ann.Status)).Style(paneMutedSty)
			ui.Spacer()
			label := "标记已解决"
			if resolved {
				label = "重新打开"
			}
			ui.Button(label).
				Style(s.Of(s.Padding(4, 2), s.FontSize(11))).
				OnClick(func() { a.toggleAnnotation(ann.ID) })
		})
		ui.Text(ann.Body).Style(s.Of(descBody, s.LineHeight(1.5)))
	})
}

// ── 自动布局 ────────────────────────────────────────────────────────────────

// layoutModeValues / aligmentValues 是检查器下拉框的取值，顺序即 UI 顺序。
var layoutModeValues = []string{
	string(document.LayoutFree),
	string(document.LayoutRow),
	string(document.LayoutColumn),
	string(document.LayoutGrid),
}

var layoutJustifyValues = []string{
	document.JustifyStart,
	document.JustifyCenter,
	document.JustifyEnd,
	document.JustifySpaceBetween,
	document.JustifySpaceEvenly,
}

var layoutAlignValues = []string{
	document.AlignStart,
	document.AlignCenter,
	document.AlignEnd,
	document.AlignStretch,
}

// layoutSection 渲染容器的排布参数编辑区。
func (a *App) layoutSection(n *document.Node) {
	a.section("布局")
	a.field("mode", func() {
		ui.Select(a.layoutMode, layoutModeValues).Label("布局模式").OnChange(a.commitLayout)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("gap", errGap, a.layoutGap, a.commitLayout)
		a.smallFieldKey("padding", errPadding, a.layoutPadding, a.commitLayout)
	})
	a.field("align（跨轴对齐）", func() {
		ui.Select(a.layoutAlign, layoutAlignValues).Label("跨轴对齐").OnChange(a.commitLayout)
	})
	a.field("justify（主轴分布）", func() {
		ui.Select(a.layoutJustify, layoutJustifyValues).Label("主轴分布").OnChange(a.commitLayout)
	})
	ui.Checkbox(a.layoutClip, "clip（按容器边界裁剪子节点）").OnChange(a.commitLayout)
}

// commitLayout 把检查器里的四个字段合成一套排布参数提交给命令总线。
func (a *App) commitLayout() {
	snap := a.snap.Peek()
	if snap == nil || snap.SelectedNode == nil {
		return
	}
	gap, err := ParseNumber(a.layoutGap.Peek())
	if err != nil {
		a.setFieldError(errGap, humanError(err))
		return
	}
	a.clearFieldError(errGap)
	pad, err := ParseNumber(a.layoutPadding.Peek())
	if err != nil {
		a.setFieldError(errPadding, humanError(err))
		return
	}
	a.clearFieldError(errPadding)
	// 从原布局克隆再覆盖界面上的六个字段：justify / clip 等没被改动的
	// 字段因此不会因为改 gap 被抹掉。
	layout := snap.SelectedNode.Layout.Clone()
	if layout == nil {
		layout = &document.Layout{Mode: document.LayoutFree}
	}
	layout.Mode = document.LayoutMode(a.layoutMode.Peek())
	layout.Gap = gap
	layout.Padding = pad
	layout.Align = a.layoutAlign.Peek()
	layout.Justify = a.layoutJustify.Peek()
	layout.Clip = a.layoutClip.Peek()
	// start 是默认值，写回空串，别让"打开布局面板"本身把 JSON 撑胖。
	if layout.Align == document.AlignStart {
		layout.Align = ""
	}
	if layout.Justify == document.JustifyStart {
		layout.Justify = ""
	}
	if _, err := a.ctl.SetNodeLayout(snap.Selected, layout); err != nil {
		if err == ErrNoChange {
			return
		}
		a.setFieldError(errLayout, humanError(err))
		return
	}
	a.clearFieldError(errLayout)
}

// ── 动态状态 ────────────────────────────────────────────────────────────────

// stateSection 渲染当前部件的动态状态列表与新建表单。
func (a *App) stateSection(snap *WorkspaceSnapshot, n *document.Node) {
	a.section("动态状态")

	states, active := a.ctl.NodeStates(snap.PageID, n.ID)
	if len(states) == 0 {
		ui.Text("暂无状态（下方可新建）").Style(paneMutedSty)
	}
	for _, st := range states {
		a.stateRow(snap, n, st, st.Name == active)
	}

	a.field("状态名 name", func() {
		ui.TextInput(a.stateName).OnSubmit(a.commitState).Label("状态名称").Style(s.Of(s.Width(s.Fill)))
	})
	a.field("覆盖文案 text（留空则沿用默认）", func() {
		ui.TextInput(a.stateText).Label("状态文案").Style(s.Of(s.Width(s.Fill)))
	})
	a.field("可见子节点 visible（名称或 ID，逗号分隔；留空=全部）", func() {
		ui.TextInput(a.stateVisible).Label("状态可见子节点").Style(s.Of(s.Width(s.Fill)))
	})
	ui.Button("保存并激活状态").OnClick(a.commitState)
}

func (a *App) stateRow(snap *WorkspaceSnapshot, n *document.Node, st document.NodeState, active bool) {
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		name := st.Name
		if active {
			name += " ●"
		}
		ui.Text(name).Style(s.Of(s.FontSize(12), s.FontWeight(weightOf(active))))
		if len(st.Visible) > 0 {
			ui.Text(strconv.Itoa(len(st.Visible)) + " 个子节点可见").Style(paneMutedSty)
		}
		ui.Spacer()
		ui.Button("激活").
			Disabled(func() bool { return active }).
			Style(s.Of(s.Padding(4, 2), s.FontSize(11))).
			OnClick(func() {
				if _, err := a.ctl.SetActiveState(snap.PageID, n.ID, st.Name); err != nil && err != ErrNoChange {
					a.notifyErr("切换状态失败：%s", humanError(err))
				}
			})
		ui.Button("删除").
			Style(s.Of(s.Padding(4, 2), s.FontSize(11))).
			OnClick(func() {
				if _, err := a.ctl.DeleteState(snap.PageID, n.ID, st.Name); err != nil {
					a.notifyErr("删除状态失败：%s", humanError(err))
					return
				}
				a.notifyOK("已删除状态 %s", st.Name)
			})
	})
}

// commitState 新建或更新当前部件的动态状态，并立即激活。
func (a *App) commitState() {
	snap := a.snap.Peek()
	if snap == nil || snap.SelectedNode == nil {
		a.notify("先选中一个容器再定义状态")
		return
	}
	name := strings.TrimSpace(a.stateName.Peek())
	if name == "" {
		a.notify("请填写状态名")
		return
	}
	state := document.NodeState{
		Name:    name,
		Text:    strings.TrimSpace(a.stateText.Peek()),
		Visible: a.resolveVisibleIDs(snap.SelectedNode, a.stateVisible.Peek()),
	}
	if _, err := a.ctl.UpsertState(snap.PageID, snap.SelectedNode.ID, state, true); err != nil {
		a.notifyErr("状态未保存：%s", humanError(err))
		return
	}
	a.stateName.Set("")
	a.stateText.Set("")
	a.stateVisible.Set("")
	a.notify("状态已保存并激活：%s", name)
}

// resolveVisibleIDs 把"名称或 ID 混写"的输入解析成子节点 ID 列表，
// 让人可以写 sidebar_tree 而不是 n_0007。
func (a *App) resolveVisibleIDs(n *document.Node, raw string) []string {
	if strings.TrimSpace(raw) == "" || n == nil {
		return nil
	}
	byName := make(map[string]string, len(n.Children))
	byID := make(map[string]struct{}, len(n.Children))
	for _, c := range n.Children {
		byName[c.Name] = c.ID
		byID[c.ID] = struct{}{}
	}
	var out []string
	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if id, ok := byName[tok]; ok {
			out = append(out, id)
			continue
		}
		if _, ok := byID[tok]; ok {
			out = append(out, tok)
			continue
		}
		out = append(out, tok) // 交给 UpsertState 报"未知子节点"
	}
	return out
}

// ── 定位（PlacementSpec）────────────────────────────────────────────────────

var (
	placementPositionValues = []string{document.PlacementFlow, document.PlacementOverlay}
	placementSizeModeValues = []string{document.SizeFixed, document.SizeFill, document.SizePercent}
	placementAnchorValues   = append([]string{""}, document.AllAnchors...)
)

// placementSection 渲染定位与尺寸策略（flow/overlay、fixed/fill/percent、锚点、百分比、偏移、夹紧）。
func (a *App) placementSection(n *document.Node) {
	a.section("定位")
	// 默认收起：多数部件没有定位，展开 15 个字段会把检查器撑得很长。
	ui.Show(a.placementOpen.Get, func() {
		a.placementForm(n)
	}, func() {
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			ui.Text("未设置定位").Style(descHint)
			ui.Button("设置定位…").OnClick(func() { a.placementOpen.Set(true) })
		})
	})
	if !a.placementOpen.Peek() {
		return
	}
}

// placementForm 是展开后的定位表单。
func (a *App) placementForm(n *document.Node) {
	a.field("position（flow 参与排布 / overlay 叠层）", func() {
		ui.Select(a.placementPosition, placementPositionValues).
			Label("定位方式").
			OnChange(a.commitPlacement)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		ui.Column().Style(s.Of(fieldSty, s.Grow(1), s.MinWidth(0))).Children(func() {
			ui.Text("w_mode").Style(descHint)
			ui.Select(a.placementWMode, placementSizeModeValues).
				Label("宽度策略").
				OnChange(a.commitPlacement)
		})
		ui.Column().Style(s.Of(fieldSty, s.Grow(1), s.MinWidth(0))).Children(func() {
			ui.Text("h_mode").Style(descHint)
			ui.Select(a.placementHMode, placementSizeModeValues).
				Label("高度策略").
				OnChange(a.commitPlacement)
		})
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("w_pct %", pfWPct, a.placementDrafts[pfWPct], a.commitPlacement)
		a.smallFieldKey("h_pct %", pfHPct, a.placementDrafts[pfHPct], a.commitPlacement)
	})
	a.field("anchor（相对父容器的 9 点锚点）", func() {
		ui.SelectNamed(a.placementAnchor, placementAnchorValues, func(v string) string {
			if v == "" {
				return "（不使用锚点）"
			}
			return v
		}).Label("锚点").OnChange(a.commitPlacement)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("x_pct %", pfXPct, a.placementDrafts[pfXPct], a.commitPlacement)
		a.smallFieldKey("y_pct %", pfYPct, a.placementDrafts[pfYPct], a.commitPlacement)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("offset_x", pfOffsetX, a.placementDrafts[pfOffsetX], a.commitPlacement)
		a.smallFieldKey("offset_y", pfOffsetY, a.placementDrafts[pfOffsetY], a.commitPlacement)
		a.smallFieldKey("weight", pfWeight, a.placementDrafts[pfWeight], a.commitPlacement)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("min_w", pfMinW, a.placementDrafts[pfMinW], a.commitPlacement)
		a.smallFieldKey("min_h", pfMinH, a.placementDrafts[pfMinH], a.commitPlacement)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("max_w", pfMaxW, a.placementDrafts[pfMaxW], a.commitPlacement)
		a.smallFieldKey("max_h", pfMaxH, a.placementDrafts[pfMaxH], a.commitPlacement)
	})
	ui.Row().Style(rowSty).Children(func() {
		ui.Button("清除定位").OnClick(a.clearPlacementFromInspector)
		ui.Button("收起").OnClick(func() { a.placementOpen.Set(false) })
	})
}
