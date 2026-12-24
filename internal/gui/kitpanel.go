package gui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/kit"
)

// 自定义控件的两侧界面：左侧"控件集"面板（放/管）与检查器里的
// 「存为控件」弹窗（存）。

const (
	// kitTabBasic / kitTabKits 是左侧托盘的两种形态。
	kitTabBasic = "basic"
	kitTabKits  = "kits"
	// kitAllValue 是"控件集筛选"下拉里"全部"的取值（空串没法当选项显示）。
	kitAllValue = "__all__"
	// kitNewValue 是"存为控件"弹窗里"新建控件集"的取值。
	kitNewValue = "__new__"
)

// widgetPicker 是左侧托盘：基础 21 种控件 / 自定义控件集 的双段切换。
//
// 整块（切换器 + 内容）是**一个** Tab 站点：Tab 进入后用方向键漫游，
// 否则两种形态的切换器会各占一站，一圈 Tab 就多出两站。
func (a *App) widgetPicker() {
	ui.Column().
		Style(s.Of(s.Direction(s.Vertical), s.Gap(sectionGap()), s.Width(s.Fill), s.Grow(2), s.MinHeight(120))).
		Role(ui.RoleToolbar).
		Label("控件托盘").
		FocusGroup(ui.Horizontal | ui.Vertical).
		Children(func() {
			ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
				ui.Text("控件").Style(paneHeadSty)
				ui.Spacer()
				for _, opt := range []struct {
					value, label, hint string
				}{
					{kitTabBasic, "基础", "21 种内置线框控件"},
					{kitTabKits, "控件集", "我保存/导入的自定义控件"},
				} {
					value := opt.value
					ui.Button(opt.label).
						Role(ui.RoleToggleButton).
						Label(opt.label).
						Checked(func() bool { return a.kitTab.Get() == value }).
						Tooltip(opt.hint).
						Style(s.Of(a.kitTabStyle(value))).
						OnClick(func() { a.switchKitTab(value) })
				}
			})
			// 两种形态的内容必须放在 Dynamic 里重建：托盘只在视图构建时创建，
			// 直接读信号不会重新排版（切换按钮点了却"没反应"）。
			ui.Dynamic(func() {
				if a.kitTab.Get() == kitTabKits {
					a.kitPanel()
					return
				}
				// V-208：计数提示放在滚动容器**上面**——放在下面时，窗口一矮
				// 它自己就被裁掉了。托盘用有名字的滚动容器，滚轮与方向键都能滚。
				ui.Row().
					Style(s.Of(s.Direction(s.Horizontal), s.Width(s.Fill))).Children(func() {
					ui.Text(fmt.Sprintf("共 %d 种控件", len(document.AllNodeKinds))).
						Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted)))
					ui.Spacer()
					ui.Text("⇅ 滚动查看全部").
						Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
				})
				ui.ScrollView().
					Style(s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(96))).
					Label("控件托盘滚动区").
					Children(func() {
						a.widgetTray()
					})
			})
		})
}

// sectionGap 是段落之间的小间距（沿用 4px 网格）。
func sectionGap() float32 { return gapField }

// kitTabStyle 让选中的那个切换按钮点亮。
func (a *App) kitTabStyle(value string) s.Attr {
	base := s.Of(compactButtonSty)
	return s.Of(base, s.Dynamic(func() s.Attr {
		if a.kitTab.Get() == value {
			return s.Background(s.Palette.Selection)
		}
		return s.Background(s.Palette.Surface)
	}))
}

// switchKitTab 切换托盘形态；切到控件集时刷新列表。
func (a *App) switchKitTab(tab string) {
	if a.kitTab.Peek() == tab {
		return
	}
	a.kitTab.Set(tab)
	a.reloadKits()
}

// reloadKits 重新读一遍全局库（导入/保存/删除之后调用）。
func (a *App) reloadKits() {
	a.kitKitsCache = a.ctl.KitSummaries()
	a.refreshKitStencils()
}

// refreshKitStencils 按当前筛选与搜索刷新控件列表。
func (a *App) refreshKitStencils() {
	kitID := a.kitFilter.Peek()
	if kitID == kitAllValue {
		kitID = ""
	}
	a.kitItemsCache = a.ctl.KitStencils(kitID, a.kitQuery.Peek())
	a.bumpKits()
}

// kitPanel 是"控件集"形态：筛选 + 搜索 + 导入/导出 + 列表。
func (a *App) kitPanel() {
	ui.Text("点一行就把控件放到画布上（整组可一次 Ctrl+Z 撤回）").Style(paneMutedSty)
	ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapTight), s.Width(s.Fill))).Children(func() {
		ui.SelectNamed(a.kitFilter, a.kitFilterValues(), a.kitFilterLabel).
			Label("控件集筛选").
			Style(s.Of(s.Grow(1), s.MinWidth(0), s.Height(28))).
			OnChange(a.refreshKitStencils)
		ui.Button("导入").
			Style(compactButtonSty).
			Tooltip("导入一个 .wfkit.json 控件集").
			OnClick(a.importKit)
		ui.Button("导出").
			Style(compactButtonSty).
			Tooltip("把当前筛选的控件集导出成 .wfkit.json").
			OnClick(a.exportKit)
	})
	ui.TextInput(a.kitQuery).
		Placeholder("按名称、说明或标签搜索").
		Label("搜索自定义控件").
		OnChange(a.refreshKitStencils).
		Style(s.Of(s.Width(s.Fill)))
	ui.Show(func() bool { return a.kitErr.Get() != "" }, func() {
		ui.Text(func() string { return a.kitErr.Get() }).
			Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
	})
	ui.ScrollView().Style(s.Of(s.Width(s.Fill), s.Grow(2), s.MinHeight(120))).Children(func() {
		ui.Dynamic(func() {
			a.kitVersion.Get()
			items := a.kitItemsCache
			if len(items) == 0 {
				ui.Text("在画布选中一个部件或容器，点击右侧「存为控件」即可沉淀常用组合，" +
					"或点击「导入」加载 .wfkit.json 控件集。").
					Style(descHintProse)
				return
			}
			ui.Column().
				Style(s.Of(s.Direction(s.Vertical), s.Gap(gapTight), s.Width(s.Fill), s.Padding(gapTight))).
				Role(ui.RoleListBox).
				Label("自定义控件列表").
				Children(func() {
					for _, it := range items {
						a.kitRow(it)
					}
				})
		})
	})
}

// kitFilterValues 是"控件集筛选"下拉的取值：全部 + 每个控件集。
func (a *App) kitFilterValues() []string {
	vals := []string{kitAllValue}
	for _, k := range a.kitKitsCache {
		vals = append(vals, k.ID)
	}
	return vals
}

// kitFilterLabel 把筛选取值渲染成人话。
func (a *App) kitFilterLabel(v string) string {
	if v == "" || v == kitAllValue {
		return "全部控件集"
	}
	for _, k := range a.kitKitsCache {
		if k.ID == v {
			return k.Name
		}
	}
	return v
}

// kitRow 是列表里的一行：名称 + 尺寸 + 节点数，点击放置，右侧删除。
func (a *App) kitRow(it kit.StencilSummary) {
	item := it
	ui.Row().
		Style(s.Of(outlineRowOK, s.Width(s.Fill), s.MinHeight(24))).
		Role(ui.RoleOption).
		Label(item.Name).
		Tooltip(fmt.Sprintf("%s · %g×%g · %d 个节点（点击放到画布）",
			item.Name, item.Width, item.Height, item.NodeCount)).
		Focusable().
		OnClick(func() { a.stampStencil(item) }).
		Children(func() {
			ui.Column().
				Style(s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0))).Children(func() {
				ui.Text(item.Name).Style(s.Of(descBody, s.SingleLine(true)))
				ui.Text(fmt.Sprintf("%g×%g · %d 个节点", item.Width, item.Height, item.NodeCount)).
					Style(s.Of(s.FontSize(fontCaption), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)))
			})
			ui.Button("删除").
				Style(compactButtonSty).
				Tooltip("从控件集里删除这个控件").
				OnClick(func() { a.deleteStencil(item) })
		})
}

// stampStencil 把控件放到画布上。
func (a *App) stampStencil(it kit.StencilSummary) {
	if _, err := a.ctl.StampStencil(it.KitID, it.ID); err != nil {
		a.setKitErr("放置控件失败：%s", humanError(err))
		return
	}
	a.clearKitErr()
	a.notifyOK("已放置控件 %s（Ctrl+Z 可整组撤回）", it.Name)
}

// deleteStencil 删控件：先问一句，再删（列表行里的破坏性动作不该一击生效）。
func (a *App) deleteStencil(it kit.StencilSummary) {
	if a.kitConfirm.Peek() != it.ID {
		a.kitConfirm.Set(it.ID)
		a.notify("再点一次「删除」确认移除控件 %s", it.Name)
		return
	}
	a.kitConfirm.Set("")
	if err := a.ctl.DeleteStencil(it.KitID, it.ID); err != nil {
		a.setKitErr("删除失败：%s", humanError(err))
		return
	}
	a.reloadKits()
	a.notifyOK("已删除控件 %s", it.Name)
}

// setKitErr / clearKitErr 管面板内的就地错误（不把失败甩给状态栏）。
func (a *App) setKitErr(format string, args ...any) {
	a.kitErr.Set(fmt.Sprintf(format, args...))
}

func (a *App) clearKitErr() { a.kitErr.Set("") }

// bumpKits 让控件集面板重建一次（列表是普通字段，靠计数器触发）。
func (a *App) bumpKits() {
	if a.kitVersion != nil {
		a.kitVersion.Set(a.kitVersion.Peek() + 1)
	}
}

// ── 存为控件 ────────────────────────────────────────────────────────────────

// openKitSave 打开「存为控件」弹窗，并把默认值填好。
func (a *App) openKitSave() {
	snap := a.snap.Peek()
	if snap == nil || snap.SelectedNode == nil {
		a.notify("先选中一个部件或容器")
		return
	}
	if snap.Page != nil && snap.Page.Root != nil && snap.Selected == snap.Page.Root.ID {
		a.notify("页面根代表整页，不能存成控件；请选中具体的部件或容器")
		return
	}
	a.reloadKits()
	a.kitSaveName.Set(snap.SelectedNode.Name)
	a.kitSaveDesc.Set("")
	a.kitSaveTags.Set("")
	a.kitSaveKitName.Set("")
	a.kitSaveErr.Set("")
	// 默认写进「我的控件」；没有控件集时同样落到它（保存时按需创建）。
	a.kitSaveKit.Set(kit.DefaultKitID)
	a.kitSaveOpen.Set(true)
}

// kitSaveKitValues 是"所属控件集"下拉的取值：已有控件集 + 新建。
func (a *App) kitSaveKitValues() []string {
	vals := []string{}
	hasDefault := false
	for _, k := range a.kitKitsCache {
		vals = append(vals, k.ID)
		if k.ID == kit.DefaultKitID {
			hasDefault = true
		}
	}
	if !hasDefault {
		// 「我的控件」按需创建，因此即使目录里还没有它也要能选到。
		vals = append([]string{kit.DefaultKitID}, vals...)
	}
	return append(vals, kitNewValue)
}

// kitSaveKitLabel 把下拉取值渲染成人话。
func (a *App) kitSaveKitLabel(v string) string {
	if v == kitNewValue {
		return "＋ 新建控件集"
	}
	if v == kit.DefaultKitID {
		return kit.DefaultKitName
	}
	for _, k := range a.kitKitsCache {
		if k.ID == v {
			return k.Name
		}
	}
	return v
}

// kitSaveDialog 是「存为控件」弹窗。
func (a *App) kitSaveDialog() {
	ui.Dialog(a.kitSaveOpen, func(panel ui.Element) {
		panel.Label("存为自定义控件").
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(520)))
		ui.Text("存为自定义控件").Style(dialogTitleSty)
		ui.Text("把选中的部件连同子节点存进全局控件集：之后在任何文档里都能一键放回，" +
			"跳转与动态状态会被清掉（它们只在原文档里有效）。").Style(descHintProse)

		a.fieldKeyHint("控件名称", kitErrName, "", func() ui.Element {
			input := ui.TextInput(a.kitSaveName)
			// OnSubmit 挂在输入框本身（Element 没有这个方法），Label/Style 随后。
			input.OnSubmit(a.commitKitSave)
			input.OnChange(func() {
				if strings.TrimSpace(a.kitSaveName.Peek()) != "" {
					a.clearFieldError(kitErrName)
				}
			})
			return input.Label("控件名称").Style(s.Of(s.Width(s.Fill)))
		})
		ui.Column().Style(fieldSty).Children(func() {
			ui.Text("所属控件集").Style(descHint)
			ui.SelectNamed(a.kitSaveKit, a.kitSaveKitValues(), a.kitSaveKitLabel).
				Label("所属控件集").
				OnChange(a.onKitSelectChanged).
				Style(s.Of(s.Width(s.Fill)))
		})
		// Get() 而不是 Peek()：Peek 不订阅信号，选到「新建控件集」时这一块
		// 不会重建（输入框看着"点了没反应"）。
		ui.Show(func() bool { return a.kitSaveKit.Get() == kitNewValue }, func() {
			a.fieldKeyHint("新控件集名称", kitErrKit, "", func() ui.Element {
				in := ui.TextInput(a.kitSaveKitName).
					Placeholder("团队组件库").
					Label("新控件集名称 输入").
					Style(s.Of(s.Width(s.Fill)))
				in.OnChange(func() {
					if strings.TrimSpace(a.kitSaveKitName.Peek()) != "" {
						a.clearFieldError(kitErrKit)
					}
				})
				return in
			})
		})
		ui.Column().Style(fieldSty).Children(func() {
			ui.Text("说明（可选）").Style(descHint)
			ui.TextInput(a.kitSaveDesc).
				Placeholder("用途说明，方便自己和智能体识别").
				Label("控件说明").
				Style(s.Of(s.Width(s.Fill)))
		})
		ui.Column().Style(fieldSty).Children(func() {
			ui.Text("标签（可选，逗号分隔）").Style(descHint)
			ui.TextInput(a.kitSaveTags).
				Placeholder("按钮, 主行动").
				Label("控件标签").
				Style(s.Of(s.Width(s.Fill)))
		})
		ui.Show(func() bool { return a.kitSaveErr.Get() != "" }, func() {
			ui.Text(func() string { return a.kitSaveErr.Get() }).
				Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
		})
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton("保存为控件").OnClick(a.commitKitSave)
			ui.Button("取消").OnClick(func() { a.kitSaveOpen.Set(false) })
		})
	})
}

// onKitSelectChanged 选择"新建控件集"时把光标放进名称框。
func (a *App) onKitSelectChanged() {
	if a.kitSaveKit.Peek() == kitNewValue {
		a.kitSaveKitName.Set("")
	}
}

// commitKitSave 校验并写入全局控件集。
func (a *App) commitKitSave() {
	name := strings.TrimSpace(a.kitSaveName.Peek())
	if name == "" {
		a.setFieldError(kitErrName, "请填写控件名称")
		return
	}
	a.clearFieldError(kitErrName)

	kitID := a.kitSaveKit.Peek()
	kitName := ""
	if kitID == kitNewValue {
		kitName = strings.TrimSpace(a.kitSaveKitName.Peek())
		if kitName == "" {
			a.setFieldError(kitErrKit, "请填写新控件集的名称")
			return
		}
		a.clearFieldError(kitErrKit)
		kitID = kit.Slugify(kitName)
	}
	if kitID == "" || kitID == kitAllValue {
		kitID = kit.DefaultKitID
	}

	snap := a.snap.Peek()
	if snap == nil || snap.Selected == "" {
		a.kitSaveErr.Set("先选中一个部件或容器")
		return
	}
	st, err := a.ctl.SaveNodeAsStencil(snap.Selected, kitID, kitName, kit.StencilMeta{
		Name:        name,
		Description: strings.TrimSpace(a.kitSaveDesc.Peek()),
		Tags:        splitTags(a.kitSaveTags.Peek()),
	})
	if err != nil {
		a.kitSaveErr.Set(humanError(err))
		return
	}
	a.kitSaveErr.Set("")
	a.kitSaveOpen.Set(false)
	a.reloadKits()
	// 存完就切到控件集面板：让"存进去的东西在哪儿"当场可见。
	a.kitTab.Set(kitTabKits)
	a.notifyOK("已存为控件「%s」（控件集 %s）", st.Name, kitNameOrID(kitID, kitName))
}

// kitNameOrID 给状态栏用：有显示名就用显示名，否则用 ID。
func kitNameOrID(kitID, kitName string) string {
	if kitName != "" {
		return kitName
	}
	if kitID == kit.DefaultKitID {
		return kit.DefaultKitName
	}
	return kitID
}

// splitTags 把逗号分隔的标签拆开。
func splitTags(raw string) []string {
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ── 导入 / 导出 ─────────────────────────────────────────────────────────────

// importKit 导入 `.wfkit.json`：有系统对话框就用它，否则走路径对话框。
func (a *App) importKit() {
	path, err := a.pickKitFile()
	if err != nil || path == "" {
		return
	}
	// 二次确认：同一个目标再点一次才覆盖（marker 见 kitConfirm）。
	marker := "import:" + path
	force := a.kitConfirm.Peek() == marker
	if _, err := a.ctl.ImportKit(path, force); err != nil {
		if isKitExists(err) {
			a.kitConfirm.Set(marker)
			a.setKitErr("控件集 %s 已存在：再点一次「导入」确认覆盖", filepath.Base(path))
			return
		}
		a.setKitErr("导入失败：%s", humanError(err))
		return
	}
	a.kitConfirm.Set("")
	a.clearKitErr()
	a.reloadKits()
	a.notifyOK("已导入控件集 %s", filepath.Base(path))
}

// exportKit 导出当前筛选的控件集；"全部"时导出第一个（按钮会说明）。
func (a *App) exportKit() {
	kitID := a.kitFilter.Peek()
	if kitID == kitAllValue || kitID == "" {
		kits := a.kitKitsCache
		if len(kits) == 0 {
			a.setKitErr("还没有可导出的控件集")
			return
		}
		kitID = kits[0].ID
	}
	dest, err := a.pickKitDest(kitID)
	if err != nil || dest == "" {
		return
	}
	marker := "export:" + dest
	force := a.kitConfirm.Peek() == marker
	if err := a.ctl.ExportKit(kitID, dest, force); err != nil {
		if isTargetExists(err) {
			a.kitConfirm.Set(marker)
			a.setKitErr("目标已存在：再点一次「导出」确认覆盖 %s", filepath.Base(dest))
			return
		}
		a.setKitErr("导出失败：%s", humanError(err))
		return
	}
	a.kitConfirm.Set("")
	a.clearKitErr()
	a.notifyOK("已导出到 %s", dest)
}

// pickKitFile / pickKitDest 复用原生对话框；没注入时给出可编辑的默认路径。
func (a *App) pickKitFile() (string, error) {
	if a.pickOpen != nil && !a.picking {
		a.picking = true
		defer func() { a.picking = false }()
		return a.pickOpen()
	}
	// 没有原生对话框：让用户手写路径（与打开文件的回退路径一致）。
	a.openKitPathDialog(kitPathModeImport)
	return "", nil
}

func (a *App) pickKitDest(kitID string) (string, error) {
	if a.pickSave != nil && !a.picking {
		a.picking = true
		defer func() { a.picking = false }()
		return a.pickSave(kitID + kit.Ext)
	}
	a.openKitPathDialog(kitPathModeExport)
	return "", nil
}

// ── 没有原生对话框时的路径输入 ─────────────────────────────────────────────

const (
	kitPathModeImport = "import"
	kitPathModeExport = "export"
)

// isKitExists / isTargetExists 把哨兵错误翻成"要覆盖吗"。
func isKitExists(err error) bool    { return errors.Is(err, kit.ErrKitExists) }
func isTargetExists(err error) bool { return errors.Is(err, kit.ErrTargetExists) }

// openKitPathDialog 打开控件集的路径输入弹窗（导入/导出共用）。
func (a *App) openKitPathDialog(mode string) {
	a.kitPathMode.Set(mode)
	if mode == kitPathModeExport {
		id := a.kitFilter.Peek()
		if id == kitAllValue || id == "" {
			if kits := a.kitKitsCache; len(kits) > 0 {
				id = kits[0].ID
			} else {
				id = kit.DefaultKitID
			}
		}
		a.kitPathDraft.Set(id + kit.Ext)
	} else {
		a.kitPathDraft.Set("")
	}
	a.kitPathErr.Set("")
	a.kitPathOpen.Set(true)
}

// kitPathDialog 渲染路径输入弹窗。
func (a *App) kitPathDialog() {
	ui.Dialog(a.kitPathOpen, func(panel ui.Element) {
		title := "导入控件集"
		if a.kitPathMode.Peek() == kitPathModeExport {
			title = "导出控件集"
		}
		panel.Label(title).
			Style(s.Of(s.Padding(gapSection), s.Gap(gapField), s.Direction(s.Vertical), s.Width(520)))
		ui.Text(title).Style(dialogTitleSty)
		ui.Text("控件集是纯文本的 .wfkit.json，可以直接进 Git、发给别人。").
			Style(descHintProse)
		input := ui.TextInput(a.kitPathDraft)
		input.OnSubmit(a.commitKitPath)
		input.OnChange(func() { a.kitPathErr.Set("") })
		input.Placeholder("team" + kit.Ext).Label("控件集路径").Style(s.Of(s.Width(s.Fill)))
		var pathErrText ui.Element
		ui.Row().
			Style(s.Of(rowSty, s.Align(s.Start), s.Width(s.Fill))).
			Hidden(func() bool { return a.kitPathErr.Get() == "" }).
			Children(func() {
				ui.Icon(iconError).Style(inlineIconStyle)
				pathErrText = ui.Text(func() string { return a.kitPathErr.Get() }).
					Style(s.Of(inlineErrorStyle, s.MaxLines(3)))
			})
		input.Invalid(func() bool { return a.kitPathErr.Get() != "" }).ErrorMessage(pathErrText)
		ui.Row().Style(rowSty).Children(func() {
			ui.PrimaryButton("确定").OnClick(a.commitKitPath)
			ui.Button("取消").OnClick(func() { a.kitPathOpen.Set(false) })
		})
	})
}

// commitKitPath 执行导入或导出。
func (a *App) commitKitPath() {
	path := strings.TrimSpace(a.kitPathDraft.Peek())
	if path == "" {
		a.kitPathErr.Set("请填写路径")
		return
	}
	if a.kitPathMode.Peek() == kitPathModeImport {
		// 与原生弹窗那条路一致：第一次只报冲突，用户再点一次「确定」才覆盖。
		marker := "import:" + path
		force := a.kitConfirm.Peek() == marker
		if _, err := a.ctl.ImportKit(path, force); err != nil {
			if isKitExists(err) {
				a.kitConfirm.Set(marker)
				a.kitPathErr.Set("控件集已存在：再点一次「确定」确认覆盖")
				return
			}
			a.kitPathErr.Set(humanError(err))
			return
		}
		a.kitConfirm.Set("")
		a.kitPathErr.Set("")
		a.kitPathOpen.Set(false)
		a.reloadKits()
		a.notifyOK("已导入控件集 %s", filepath.Base(path))
		return
	}
	kitID := a.kitFilter.Peek()
	if kitID == kitAllValue || kitID == "" {
		if kits := a.kitKitsCache; len(kits) > 0 {
			kitID = kits[0].ID
		} else {
			kitID = kit.DefaultKitID
		}
	}
	marker := "export:" + path
	force := a.kitConfirm.Peek() == marker
	if err := a.ctl.ExportKit(kitID, path, force); err != nil {
		if isTargetExists(err) {
			a.kitConfirm.Set(marker)
			a.kitPathErr.Set("目标已存在：再点一次「确定」确认覆盖")
			return
		}
		a.kitPathErr.Set(humanError(err))
		return
	}
	a.kitConfirm.Set("")
	a.kitPathOpen.Set(false)
	a.notifyOK("已导出到 %s", path)
}
