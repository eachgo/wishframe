package gui

import (
	"fmt"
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
		// 语义名（图层名）：回车提交，重名会原地报错且文档不变。
		// 它不是画布上的文字——nameHint() 会说明画布显示的是哪个字段（C-111）。
		a.fieldKeyHint("图层名（大纲与智能体引用）", errName, a.nameHint(n), func() ui.Element {
			input := ui.TextInput(a.nameDraft)
			// 聚焦即全选 + 失焦提交（C-102 / C-104）。
			focusThen(input, a.nameDraft.Peek, a.commitName)
			input.OnChange(func() {
				if a.errorLooksFixed(errName, a.nameDraft.Peek()) {
					a.clearFieldError(errName)
				}
			})
			return input.
				OnSubmit(a.commitName).
				Label("部件名称").
				Style(s.Of(s.Width(s.Fill)))
		})
		// 类型行右侧是「存为控件」：选中一个具体部件（或容器）时才有意义，
		// 选中页面根时禁用——整页不是一个可复用的控件。
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			ui.Text("类型 " + KindLabel(n.Kind) + "（" + n.Kind.String() + "）").
				Style(s.Of(descHint, s.Grow(1), s.MinWidth(0), s.SingleLine(true)))
			ui.Button("存为控件").
				Style(compactButtonSty).
				Tooltip("把选中的部件（含子节点）存成可复用的自定义控件").
				Disabled(func() bool {
					snap := a.snap.Get()
					return snap == nil || snap.Page == nil || snap.Page.Root == nil ||
						snap.Selected == snap.Page.Root.ID
				}).
				OnClick(a.openKitSave)
		})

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

// fieldSpec 描述一个检查器字段：标签、内联错误键、常驻说明与控件。
//
// 会报错的字段高度恒定：标签 + 控件 + **错误槽**。错误槽无论有没有错误都占
// 同样高度（没有错误时显示 Hint），因此校验失败不会把相邻字段与整列往下挤
// （V-307 / U-306 / C-117 / P-202）。
type fieldSpec struct {
	Label string
	// ErrKey 是这个字段的内联错误键；空串表示它不会报错。
	ErrKey string
	// Hint 是常驻说明：没有错误时显示在错误槽里，并参与 DescribedBy。
	Hint string
	// Narrow 为真时与同行字段等分宽度（几何、gap/padding、定位）。
	Narrow  bool
	Control func() ui.Element
}

// field 渲染"标签在上、控件在下"的表单项。
//
// 控件用闭包返回 Element：包装层要把 Invalid / ErrorMessage / DescribedBy
// 挂到**控件本身**上，因此需要拿到它（V-306）。
func (a *App) field(label string, control func() ui.Element) {
	a.fieldWith(fieldSpec{Label: label, Control: control})
}

// fieldKey 是带内联校验的版本。
func (a *App) fieldKey(label, errKey string, control func() ui.Element) {
	a.fieldWith(fieldSpec{Label: label, ErrKey: errKey, Control: control})
}

// fieldKeyHint 除了校验，还带一句常驻说明（例如"画布上显示的是显示文本"）。
func (a *App) fieldKeyHint(label, errKey, hint string, control func() ui.Element) {
	a.fieldWith(fieldSpec{Label: label, ErrKey: errKey, Hint: hint, Control: control})
}

// fieldWith 是三个 field 助手的共同实现。
func (a *App) fieldWith(spec fieldSpec) {
	style := s.Of(fieldSty, s.Width(s.Fill))
	if spec.Narrow {
		style = s.Of(fieldSty, s.Grow(1), s.MinWidth(0))
	}
	ui.Column().Style(style).Children(func() {
		ui.Text(spec.Label).Style(descHint)
		control := spec.Control()
		if !control.Valid() {
			return
		}
		msg, hint := a.fieldSlot(spec.ErrKey, spec.Hint)
		if hint.Valid() {
			control.DescribedBy(hint)
		}
		if spec.ErrKey == "" {
			return
		}
		errSig := a.errSignal(spec.ErrKey)
		// 红框 + 错误消息 + 说明都挂在控件本身：辅助技术也能知道"哪个字段错了、
		// 为什么错"，不只是肉眼看到一行 11px 红字（V-306）。
		control.Invalid(func() bool { return errSig.Get() != "" })
		if msg.Valid() {
			control.ErrorMessage(msg)
		}
	})
}

// fieldSlot 渲染字段下方的固定高度区域，返回其中的错误文本与说明文本。
//
// 两个文本元素一直在（只切换可见性），所以槽的高度不随错误出现而变，
// 触发校验时相邻字段不会跳动（P-202）。
func (a *App) fieldSlot(errKey, hintText string) (msg, hint ui.Element) {
	if errKey == "" && hintText == "" {
		return msg, hint
	}
	var errSig *ui.Signal[string]
	if errKey != "" {
		errSig = a.errSignal(errKey)
	}
	hasErr := func() bool { return errSig != nil && errSig.Get() != "" }
	ui.Row().Style(inlineSlotStyle).Children(func() {
		// 错误图标：颜色之外再给一个形状线索（V-306）。
		icon := ui.Icon(iconError).Style(inlineIconStyle)
		icon.Hidden(func() bool { return !hasErr() })
		msg = ui.Text(func() string {
			if errSig == nil {
				return ""
			}
			return errSig.Get()
		}).Style(inlineErrorStyle)
		msg.Hidden(func() bool { return !hasErr() })
		if hintText != "" {
			hint = ui.Text(hintText).Style(inlineHintStyle)
			hint.Hidden(hasErr)
		}
	})
	return msg, hint
}

// numField 渲染一个 x/y/w/h 数值输入，回车或失焦时一次性提交整个几何。
func (a *App) numField(label string, idx int) {
	keys := [4]string{errX, errY, errW, errH}
	a.smallFieldKey(label, keys[idx], a.geoDrafts[idx], a.commitGeometry)
}

// smallFieldKey 带内联错误与失焦提交的窄输入框（C-104）。
func (a *App) smallFieldKey(label, errKey string, sig *ui.Signal[string], onSubmit func()) {
	a.fieldWith(fieldSpec{Label: label, ErrKey: errKey, Narrow: true, Control: func() ui.Element {
		input := ui.TextInput(sig).
			OnSubmit(onSubmit).
			OnFocus(func(focused bool) {
				if !focused {
					onSubmit()
				}
			}).
			Label(label + " 输入").
			Style(s.Of(s.Width(s.Fill)))
		// P-103：用户把值改回合法后，陈旧的红字立刻消失，不用等下一次失焦提交。
		input.OnChange(func() {
			if a.errorLooksFixed(errKey, sig.Peek()) {
				a.clearFieldError(errKey)
			}
		})
		return input
	}})
}

// propFields 渲染整个属性区：短字段两两并排，避免检查器被单行字段撑太长。
func (a *App) propFields(n *document.Node, fields []string) {
	// icon 与 arrange 成对（一个控件的手感都在这两行里）；checked/disabled 也是。
	pairs := [][2]string{
		{propIcon, propArrange}, {propChecked, propDisabled}, {propFontSize, propFontWeight},
	}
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
		// 勾选框的可见文字就是它的名字：只写英文 "disabled" 的话，中文界面里
		// 像一句没翻译的开发注释（U-304）。
		ui.Checkbox(a.propDisabled, "禁用 disabled").
			OnChange(func() { a.commitPropBool(propDisabled, a.propDisabled.Peek()) })
		return
	case propChecked:
		ui.Checkbox(a.propChecked, "默认勾选 checked").
			OnChange(func() { a.commitPropBool(propChecked, a.propChecked.Peek()) })
		return
	case propRatio, propMin, propMax, propValue, propActiveIndex, propSelectedRow:
		a.numericPropField(field)
		return
	case propLinkPage:
		a.linkPageField(n)
		return
	case propFontSize:
		// 「（默认）」由 selectPropField 统一加一次，这里只给档位与像素值，
		// 否则会出现 "md（默认 13px）（默认）（默认）"（P-208）。
		a.selectPropField(field, document.AllFontSizes, func(v string) string {
			if v == "" {
				v = document.FontSizeMD
			}
			return fmt.Sprintf("%s · %gpx", v, document.FontSizePx(v))
		})
		return
	case propFontWeight:
		a.selectPropField(field, document.AllFontWeights, func(v string) string {
			if v == "" {
				return document.FontWeightNormal
			}
			return v
		})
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
	case propColumnWidths:
		label = "列宽权重 column_widths（逗号分隔）"
	case propColumnAlign:
		label = "列对齐 column_align（left/center/right，逗号分隔）"
	case propDirection:
		label = "direction (horizontal / vertical)"
	}
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	a.fieldKeyHint(label, propErrorKey(field), a.propHint(n, field), func() ui.Element {
		input := ui.TextInput(sig).
			OnSubmit(func() { a.commitProp(field) }).
			OnFocus(func(focused bool) {
				if !focused {
					a.commitProp(field)
				}
			}).
			Label(label + " 输入").
			Style(s.Of(s.Width(s.Fill)))
		input.OnChange(func() {
			if key := propErrorKey(field); a.errorLooksFixed(key, sig.Peek()) {
				a.clearFieldError(key)
			}
		})
		return input
	})
}

// linkPageField 渲染"跳转页面"下拉：第一项是（无），其余是文档里的每一页。
//
// 下拉的取值是页面 ID，标签写成「Title (ID)」——ID 是写进文档的东西，标题
// 是人认得出的东西，两个都要露出来。旁边的跳转按钮只在目标确实存在时可点，
// 编辑原型时能立刻预览"点下去会去哪一页"。
func (a *App) linkPageField(n *document.Node) {
	sig := a.propDrafts[propLinkPage]
	if sig == nil || n == nil {
		return
	}
	doc := a.ctl.Document()
	ids := make([]string, 0, len(doc.Pages)+1)
	ids = append(ids, "")
	labels := make(map[string]string, len(doc.Pages)+1)
	labels[""] = "（无跳转）"
	for i := range doc.Pages {
		pg := &doc.Pages[i]
		ids = append(ids, pg.ID)
		labels[pg.ID] = pg.Name + " (" + pg.ID + ")"
	}
	target := strings.TrimSpace(sig.Peek())
	_, valid := doc.FindPage(target)

	a.fieldKeyHint("跳转页面 link_page", propErrorKey(propLinkPage), a.propHint(n, propLinkPage), func() ui.Element {
		return ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight),
			s.Align(s.Center), s.Width(s.Fill))).Children(func() {
			// 下拉必须在这个 Children 回调里创建：元素在创建时就挂到当时的
			// 父节点上，在回调外建好再塞进来，它会留在外层列里独占一行，
			// 按钮就被挤到下面去了。
			ui.Column().Style(s.Of(s.Grow(1), s.Shrink(1), s.MinWidth(0))).Children(func() {
				ui.SelectNamed(sig, ids, func(v string) string {
					if label, ok := labels[v]; ok {
						return label
					}
					// 目标页被删掉了：仍然显示它，让人看见"这里指向了一个不存在的页面"。
					return v + "（已不存在）"
				}).
					Label("跳转页面 link_page").
					OnChange(func() {
						if _, err := a.ctl.SetSelectedPropText(propLinkPage, sig.Peek()); err != nil {
							if err == ErrNoChange {
								a.clearFieldError(propErrorKey(propLinkPage))
								return
							}
							a.setFieldError(propErrorKey(propLinkPage), humanError(err))
							return
						}
						a.clearFieldError(propErrorKey(propLinkPage))
					}).
					Style(s.Of(s.Width(s.Fill)))
			})
			// 目标不存在时按钮直接禁用：可点却什么都不发生比点不动更让人困惑。
			ui.Button("跳转").Style(s.Of(s.Shrink(0))).OnClick(func() {
				// 与画布 Ctrl+点击、流程卡片一致：先压返回栈，Alt+← 才回得来（P-105）。
				a.pushNavBack(a.ctl.PageID())
				if err := a.ctl.SetPage(target); err != nil {
					a.notifyErr("跳转失败：%s", humanError(err))
					return
				}
				if pg, ok := a.ctl.Document().FindPage(target); ok {
					a.afterPageChanged(pg.Name)
				}
			}).Disabled(!valid || target == "")
		})
	})
}

// selectPropField 渲染一个枚举 prop（shape / arrange），选中即提交。
func (a *App) selectPropField(field string, values []string, def func(string) string) {
	sig := a.propDrafts[field]
	if sig == nil {
		return
	}
	key := propErrorKey(field)
	a.fieldKey(fieldLabel(field), key, func() ui.Element {
		return ui.SelectNamed(sig, values, func(v string) string {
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
		return "显示文本 label"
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
	case propFontSize:
		return "字号 font_size"
	case propFontWeight:
		return "字重 font_weight"
	case propColumnWidths:
		return "列宽权重 column_widths（逗号分隔）"
	case propColumnAlign:
		return "列对齐 column_align"
	case propSelectedRow:
		return "选中行 selected_row（-1 = 无）"
	case propChecked:
		return "默认勾选 checked"
	case propDisabled:
		return "禁用 disabled"
	case propActiveTab:
		return "当前标签 active_tab"
	case propRatio:
		return "分栏比例 ratio（0–1）"
	case propLinkPage:
		return "跳转页面 link_page"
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
	a.fieldKey(label, key, func() ui.Element {
		input := ui.TextInput(sig).
			OnSubmit(commit).
			OnFocus(func(focused bool) {
				if !focused {
					commit()
				}
			}).
			Label(field + " 数值").
			Style(s.Of(s.Width(s.Fill)))
		input.OnChange(func() {
			if a.errorLooksFixed(key, sig.Peek()) {
				a.clearFieldError(key)
			}
		})
		return input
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
		s.Padding(gapField), s.Radius(4), s.Gap(gapTight),
		s.Background(s.Palette.Surface),
	))
	row.Children(func() {
		ui.Row().Style(rowSty).Children(func() {
			ui.Text(AnnotationKindLabel(ann.Kind)).Style(s.Of(s.FontSize(fontCaption), s.FontWeight(s.Semibold)))
			ui.Text(AnnotationStatusLabel(ann.Status)).Style(paneMutedSty)
			ui.Spacer()
			label := "标记已解决"
			if resolved {
				label = "重新打开"
			}
			ui.Button(label).
				Style(compactButtonSty).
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
	a.field("mode", func() ui.Element {
		return ui.Select(a.layoutMode, layoutModeValues).Label("布局模式").OnChange(a.commitLayout)
	})
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		a.smallFieldKey("gap", errGap, a.layoutGap, a.commitLayout)
		a.smallFieldKey("padding", errPadding, a.layoutPadding, a.commitLayout)
	})
	// columns 只对 grid 有意义：其它模式下显示但置灰，避免"填了没反应"。
	// 说明文字与禁用态都跟着模式走，所以整块放在 Dynamic 里重建。
	ui.Dynamic(func() {
		grid := a.layoutMode.Get() == string(document.LayoutGrid)
		a.fieldKeyHint("columns（仅 grid：固定列数，0 = 自动）", errLayout,
			a.columnsHint(), func() ui.Element {
				input := ui.TextInput(a.layoutColumns).
					OnSubmit(a.commitLayout).
					OnFocus(func(focused bool) {
						if !focused {
							a.commitLayout()
						}
					}).
					Label("布局列数").
					Style(s.Of(s.Width(s.Fill))).
					Disabled(!grid)
				input.OnChange(func() {
					if a.errorLooksFixed(errLayout, a.layoutColumns.Peek()) {
						a.clearFieldError(errLayout)
					}
				})
				return input
			})
	})
	a.field("align（跨轴对齐）", func() ui.Element {
		return ui.Select(a.layoutAlign, layoutAlignValues).Label("跨轴对齐").OnChange(a.commitLayout)
	})
	a.field("justify（主轴分布）", func() ui.Element {
		return ui.Select(a.layoutJustify, layoutJustifyValues).Label("主轴分布").OnChange(a.commitLayout)
	})
	ui.Checkbox(a.layoutClip, "clip（按容器边界裁剪子节点）").OnChange(a.commitLayout)
}

// columnsHint 是 columns 字段下面的常驻说明：当前模式用不上时直接讲清楚。
//
// 调用方一定在 Dynamic / 视图体内（那里 Get 是被跟踪的），所以这里读信号是安全的。
func (a *App) columnsHint() string {
	if a.layoutMode.Get() == string(document.LayoutGrid) {
		return "按固定列数均分；0 表示按容器宽度自动推算"
	}
	return "只有 grid 模式使用这一项"
}

// commitLayout 把检查器里的字段合成一套排布参数提交给命令总线。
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
	cols, err := ParseNumber(a.layoutColumns.Peek())
	if err != nil {
		a.setFieldError(errLayout, humanError(err))
		return
	}
	if cols < 0 {
		a.setFieldError(errLayout, "列数不能为负（0 表示自动）")
		return
	}
	a.clearFieldError(errLayout)
	layout.Columns = int(cols)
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
	// 预览优先：正在看的分支就是"激活"的那一行（U-201）。
	if preview := a.ctl.PreviewNodeState(n.ID); preview != "" {
		active = preview
	} else if preview := a.ctl.PreviewNodeState(n.ID); preview == "" {
		// 显式预览"默认"时也要能回到无状态：预览记录里存的是空串，
		// 这里用文档值兜底即可（切回默认时 delete 掉记录，行为相同）。
		_ = preview
	}
	if len(states) == 0 {
		ui.Text("暂无状态（下方可新建）").Style(paneMutedSty)
	}
	for _, st := range states {
		a.stateRow(snap, n, st, st.Name == active)
	}

	// 状态名走 fieldKeyHint：错误贴在字段下面（P-202），而不是甩到窗口底部
	// 的状态栏——那里离用户正在输入的框有半屏远。
	a.fieldKeyHint("状态名 name", errState, "", func() ui.Element {
		return ui.TextInput(a.stateName).OnSubmit(a.commitState).Label("状态名称").
			Style(s.Of(s.Width(s.Fill)))
	})
	a.field("覆盖文案 text（留空则沿用默认）", func() ui.Element {
		return ui.TextInput(a.stateText).Label("状态文案").Style(s.Of(s.Width(s.Fill)))
	})
	a.field("可见子节点 visible（名称或 ID，逗号分隔；留空=全部）", func() ui.Element {
		return ui.TextInput(a.stateVisible).Label("状态可见子节点").Style(s.Of(s.Width(s.Fill)))
	})
	ui.Button("保存并激活状态").OnClick(a.commitState)
}

func (a *App) stateRow(snap *WorkspaceSnapshot, n *document.Node, st document.NodeState, active bool) {
	ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
		name := st.Name
		if active {
			name += " ●"
		}
		ui.Text(name).Style(s.Of(descBody, s.FontWeight(weightOf(active))))
		if len(st.Visible) > 0 {
			ui.Text(strconv.Itoa(len(st.Visible)) + " 个子节点可见").Style(paneMutedSty)
		}
		ui.Spacer()
		ui.Button("预览").
			Disabled(func() bool { return active }).
			Style(compactButtonSty).
			OnClick(func() {
				// 同 U-201：看一个分支是视图操作，不进撤销栈、不标脏。
				if err := a.ctl.SetPreviewNodeState(snap.PageID, n.ID, st.Name); err != nil && err != ErrNoChange {
					a.notifyErr("切换状态失败：%s", humanError(err))
				}
			})
		ui.Button("删除").
			Style(compactButtonSty).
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
		a.setFieldError(errState, "请填写状态名")
		return
	}
	a.clearFieldError(errState)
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
	a.field("position（flow 参与排布 / overlay 叠层）", func() ui.Element {
		return ui.Select(a.placementPosition, placementPositionValues).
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
	a.field("anchor（相对父容器的 9 点锚点）", func() ui.Element {
		return ui.SelectNamed(a.placementAnchor, placementAnchorValues, func(v string) string {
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

// ── 名称与文案提示（C-111 / U-203） ─────────────────────────────────────────

// displayTextField 返回这个 kind 在画布上真正显示文字的 prop 字段。
//
// 检查器里有两个"名字"：图层名（大纲 / 智能体引用，画布不显示）与显示文本
// （画布上看到的那行字）。把它们分清，用户改上方名字却发现画布没变化时才不会
// 困惑（C-111）。
func displayTextField(kind document.NodeKind) string {
	switch kind {
	case document.KindButton, document.KindCard, document.KindModal,
		document.KindPlaceholder, document.KindBreadcrumb,
		// 勾选框与开关把文案画在控件右侧，取的是 label；
		// select 优先显示 label（没有才退回 placeholder）；
		// slider 的标题同样来自 label。
		document.KindCheckbox, document.KindToggle, document.KindSelect,
		document.KindSlider:
		return propLabel
	case document.KindText, document.KindInput, document.KindTextarea:
		return propText
	case document.KindSegmented:
		// 分段控件画的是 items 里的文案（激活项会被状态覆盖替换）。
		return propItems
	}
	return ""
}

// nameHint 是图层名下面的常驻说明：它告诉用户画布上显示的是哪一个字段。
func (a *App) nameHint(n *document.Node) string {
	if n == nil {
		return ""
	}
	// 说明保持一行能放下（错误槽是单行、固定高度），因此只讲最关键的一句：
	// 画布上显示的不是这个名字。
	switch displayTextField(n.Kind) {
	case propLabel:
		return "画布显示「显示文本 label」，不是这个图层名"
	case propText:
		return "画布显示「正文 text」，不是这个图层名"
	case propItems:
		return "画布显示「列表项 items」，不是这个图层名"
	}
	return "图层名只给大纲与智能体用，画布上不显示"
}

// propHint 是属性字段下面的常驻说明。文案字段要说明"改了会落到哪里"（U-203）。
func (a *App) propHint(n *document.Node, field string) string {
	if n == nil {
		return ""
	}
	if field == propIcon {
		// 图标字段是半宽窄栏，说明必须短到一行放得下。
		return "名字见 wf schema icons"
	}
	if field != displayTextField(n.Kind) {
		return ""
	}
	state, name, ok := a.activeStateOf(n)
	if !ok || state.Text == "" {
		return ""
	}
	// 状态覆盖了基础文案：画布上看不到对基础字段的修改，必须说清楚（U-203）。
	return "状态「" + name + "」覆盖了文案，这里的修改会写进该状态"
}

// activeStateOf 返回选中部件当前生效的状态（预览优先，其次文档）。
func (a *App) activeStateOf(n *document.Node) (document.NodeState, string, bool) {
	snap := a.snap.Peek()
	if snap == nil || n == nil {
		return document.NodeState{}, "", false
	}
	return a.ctl.activeStateOf(snap.PageID, n.ID)
}

// commitTextToActiveState 把文案写进当前生效的状态覆盖。
//
// 状态用 Text 覆盖了基础文案时，改基础字段画布上不会变（U-203）。与其让用户
// 对着"没反应"的输入框发呆，不如直接落到他正在看的那条分支上，并在字段旁
// 说明"这次改动写进了状态"。返回 true 表示已经处理。
func (a *App) commitTextToActiveState(n *document.Node, field, value string) bool {
	// 只有"单个文案字段"能被一条 state.text 覆盖：label 与 text。
	// items / columns 是列表，把它们塞进覆盖文案会变成一整个字符串。
	if n == nil || (field != propLabel && field != propText) {
		return false
	}
	if field != displayTextField(n.Kind) {
		return false
	}
	state, _, ok := a.activeStateOf(n)
	if !ok || state.Text == "" {
		return false
	}
	if state.Text == value {
		return true
	}
	snap := a.snap.Peek()
	if snap == nil {
		return false
	}
	state.Text = value
	if _, err := a.ctl.UpsertState(snap.PageID, n.ID, state, true); err != nil && err != ErrNoChange {
		a.notifyErr("状态未更新：%s", humanError(err))
		return true
	}
	a.notifyOK("已写入状态「%s」的覆盖文案", state.Name)
	return true
}
