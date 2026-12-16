package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// inspectorPane 是右侧检查器：核心字段（name / kind / rect）置顶，
// 中段是按 kind 显示的 props，底部是批注列表与新增入口。
func (a *App) inspectorPane() {
	ui.Column().Style(s.Of(paneSty, s.Width(paneRightWidth), s.MinWidth(paneRightWidth))).Children(func() {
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
		a.field("名称 name", func() {
			ui.TextInput(a.nameDraft).OnSubmit(a.commitName).Label("部件名称").Style(s.Of(s.Width(s.Fill)))
		})
		ui.Text("类型 kind：" + KindLabel(n.Kind) + " (" + n.Kind.String() + ")").Style(paneMutedSty)

		ui.Text("几何 rect").Style(paneMutedSty)
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			a.numField("x", 0)
			a.numField("y", 1)
		})
		ui.Row().Style(s.Of(rowSty, s.Width(s.Fill))).Children(func() {
			a.numField("w", 2)
			a.numField("h", 3)
		})

		fields := PropsFields(n.Kind)
		if len(fields) > 0 {
			ui.Text("属性 props").Style(paneMutedSty)
		}
		for _, f := range fields {
			a.propField(n, f)
		}

		a.annotationSection(snap, n.ID)
	})
}

// field 渲染"标签在上、控件在下"的表单项。控件用闭包构造，
// 这样输入框的 OnSubmit 之类的链式调用不会被 Element 的类型挡住。
func (a *App) field(label string, control func()) {
	ui.Column().Style(s.Of(fieldSty, s.Width(s.Fill))).Children(func() {
		ui.Text(label).Style(paneMutedSty)
		control()
	})
}

// numField 渲染一个 x/y/w/h 数值输入，回车时一次性提交整个几何。
func (a *App) numField(label string, idx int) {
	ui.Column().Style(s.Of(fieldSty, s.Grow(1), s.MinWidth(0))).Children(func() {
		ui.Text(label).Style(paneMutedSty)
		ui.TextInput(a.geoDrafts[idx]).
			OnSubmit(a.commitGeometry).
			Style(s.Of(s.Width(s.Fill)))
	})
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
	case propRatio:
		a.field("ratio (0–1)", func() {
			ui.TextInput(a.propDrafts[propRatio]).OnSubmit(func() {
				v, err := ParseNumber(a.propDrafts[propRatio].Peek())
				if err != nil {
					a.notify("%v", err)
					return
				}
				if _, err := a.ctl.SetSelectedPropNumber(propRatio, v); err != nil {
					a.notify("属性未更新：%v", err)
				}
			}).Style(s.Of(s.Width(s.Fill)))
		})
		return
	}

	label := field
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
	a.field(label, func() {
		ui.TextInput(sig).OnSubmit(func() { a.commitProp(field) }).Style(s.Of(s.Width(s.Fill)))
	})
}

// annotationSection 列出部件（或页面）上的批注，并提供新增入口。
func (a *App) annotationSection(snap *WorkspaceSnapshot, nodeID string) {
	pageID := ""
	if snap.Page != nil {
		pageID = snap.Page.ID
	}
	anns := a.ctl.AnnotationsFor(nodeID, pageID)

	ui.Divider().Style(s.Of(s.Width(s.Fill)))
	ui.Text("批注 annotations").Style(paneMutedSty)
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
		ui.Text("类型").Style(paneMutedSty)
		ui.Select(a.annotKind, annotationKindValues()).Style(s.Of(s.Grow(1)))
	})
	ui.TextArea(a.annotBody).
		Placeholder("说明这条部件要表达什么").
		Style(s.Of(s.Height(72), s.Width(s.Fill)))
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
		ui.Text(ann.Body).Style(s.Of(s.FontSize(12)))
	})
}
