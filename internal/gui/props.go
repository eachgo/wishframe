package gui

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// 检查器可编辑的 props 字段名。字段是强类型的 NodeProps 成员，
// 这里只负责把界面上的字符串映射到正确的成员上。
const (
	propLabel        = "label"
	propText         = "text"
	propPlaceholder  = "placeholder"
	propItems        = "items"
	propColumns      = "columns"
	propRef          = "ref"
	propActiveTab    = "active_tab"
	propDirection    = "direction"
	propRatio        = "ratio"
	propMin          = "min"
	propMax          = "max"
	propValue        = "value"
	propShape        = "shape"
	propIcon         = "icon"
	propArrange      = "arrange"
	propFontSize     = "font_size"
	propFontWeight   = "font_weight"
	propColumnWidths = "column_widths"
	propColumnAlign  = "column_align"
	propLinkPage     = "link_page"
	propSelectedRow  = "selected_row"
	propActiveIndex  = "active_index"
	propDisabled     = "disabled"
	propChecked      = "checked"
)

// UpdateSelectedGeometry 直接设置选中部件的几何，用于检查器里的 x/y/w/h 数值输入。
func (c *Controller) UpdateSelectedGeometry(rect document.Rect) (command.Event, error) {
	node, _, err := c.lookupNode(c.SelectedNodeID())
	if err != nil {
		return command.Event{}, err
	}
	// 这里**不**再静默夹紧到 MinNodeWidth/MinNodeHeight。
	//
	// 拖拽手柄时的最小尺寸是"交互尺寸"，属于画布；检查器里的数值输入是
	// 显式赋值，小于画布下限时由 app.commitGeometry 给出内联报错，让人类自己
	// 决定填多少——静默改写会让人以为"输 10 就得到 10"。
	if rectEqual(node.Rect, rect) {
		return command.Event{}, ErrNoChange
	}
	name := node.Name
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: "set geometry of " + name,
		Ops: []command.Op{{
			Type:   command.OpMoveResize,
			PageID: c.PageID(),
			NodeID: node.ID,
			Rect:   &rect,
		}},
	})
}

// SetSelectedPropText 把选中部件的一个文本 prop 设为 value。
// items / columns 用逗号分隔，空项会被丢弃。
func (c *Controller) SetSelectedPropText(field, value string) (command.Event, error) {
	value = strings.TrimSpace(value)
	return c.mutateSelectedProps(func(p *document.NodeProps) error {
		switch field {
		case propLabel:
			p.Label = value
		case propText:
			p.Text = value
		case propPlaceholder:
			p.Placeholder = value
		case propRef:
			p.Ref = value
		case propActiveTab:
			p.ActiveTab = value
		case propDirection:
			if value != "horizontal" && value != "vertical" {
				return errors.New("gui: direction must be horizontal or vertical")
			}
			p.Direction = value
		case propShape:
			if !document.ValidShape(value) {
				return fmt.Errorf("gui: unknown placeholder shape %q", value)
			}
			p.Shape = value
		case propIcon:
			p.Icon = value
		case propArrange:
			if !document.ValidArrange(value) {
				return fmt.Errorf("gui: unknown button arrange %q", value)
			}
			p.Arrange = value
		case propFontSize:
			if !document.ValidFontSize(value) {
				return fmt.Errorf("gui: unknown font size %q", value)
			}
			p.FontSize = value
		case propFontWeight:
			if !document.ValidFontWeight(value) {
				return fmt.Errorf("gui: unknown font weight %q", value)
			}
			p.FontWeight = value
		case propItems:
			p.Items = splitList(value)
		case propColumns:
			p.Columns = splitList(value)
		case propColumnWidths:
			widths, err := parseNumberList(value)
			if err != nil {
				return err
			}
			p.ColumnWidths = widths
		case propLinkPage:
			// 空串是"清除跳转"；非空必须是文档里真实存在的页面 ID。
			link := strings.TrimSpace(value)
			if link != "" {
				if _, ok := c.Document().FindPage(link); !ok {
					return fmt.Errorf("gui: unknown page %q", link)
				}
			}
			p.LinkPage = link
		case propColumnAlign:
			aligns := splitList(value)
			for i, a := range aligns {
				if !document.ValidColumnAlign(a) {
					return fmt.Errorf("gui: column_align[%d] must be left, center or right", i)
				}
			}
			p.ColumnAlign = aligns
		default:
			return fmt.Errorf("gui: %q is not a text prop", field)
		}
		return nil
	}, "set "+field)
}

// SetSelectedPropBool 设置 disabled / checked 这类布尔 prop。
func (c *Controller) SetSelectedPropBool(field string, on bool) (command.Event, error) {
	return c.mutateSelectedProps(func(p *document.NodeProps) error {
		switch field {
		case propDisabled:
			p.Disabled = on
		case propChecked:
			p.Checked = on
		default:
			return fmt.Errorf("gui: %q is not a boolean prop", field)
		}
		return nil
	}, "set "+field)
}

// SetSelectedPropNumber 设置 ratio 这类数值 prop。
func (c *Controller) SetSelectedPropNumber(field string, v float64) (command.Event, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return command.Event{}, fmt.Errorf("gui: %q must be a finite number", field)
	}
	return c.mutateSelectedProps(func(p *document.NodeProps) error {
		switch field {
		case propRatio:
			if v < 0 || v > 1 {
				return errors.New("gui: ratio must be between 0 and 1")
			}
			p.Ratio = v
		case propValue:
			p.Value = v
		case propActiveIndex:
			// -1 表示"不指定"（清空），其余负数仍然拒绝——与 selected_row 同一套约定。
			if v < 0 {
				if v != -1 {
					return errors.New("gui: active_index must not be negative")
				}
				p.ActiveIndex = nil
				break
			}
			idx := int(v)
			p.ActiveIndex = &idx
		case propMin:
			p.Min = v
		case propMax:
			p.Max = v
		case propSelectedRow:
			// -1 表示"没有选中行"：指针为 nil，避免与"选中第 0 行"混淆。
			if v < 0 {
				p.SelectedRow = nil
			} else {
				row := int(v)
				p.SelectedRow = &row
			}
		default:
			return fmt.Errorf("gui: %q is not a numeric prop", field)
		}
		if p.Max != 0 && p.Min > p.Max {
			return fmt.Errorf("gui: min %g is above max %g", p.Min, p.Max)
		}
		return nil
	}, "set "+field)
}

func (c *Controller) mutateSelectedProps(mutate func(*document.NodeProps) error, what string) (command.Event, error) {
	node, _, err := c.lookupNode(c.SelectedNodeID())
	if err != nil {
		return command.Event{}, err
	}
	props := node.Props.Clone()
	if props == nil {
		props = &document.NodeProps{}
	}
	if err := mutate(props); err != nil {
		return command.Event{}, err
	}
	// 值没变就不产生事务：失焦自动提交（C-104）因此不会堆积空 Undo 记录。
	if propsEqual(node.Props, props) {
		return command.Event{}, ErrNoChange
	}
	name := node.Name
	return c.apply(command.Transaction{
		Author:  document.AuthorHuman,
		Summary: what + " of " + name,
		Ops: []command.Op{{
			Type:   command.OpUpdateProps,
			PageID: c.PageID(),
			NodeID: node.ID,
			Props:  props,
		}},
	})
}

// propsEqual 比较两份属性是否等价（nil 与空结构等价）。
func propsEqual(a, b *document.NodeProps) bool {
	na, nb := a, b
	if na == nil {
		na = &document.NodeProps{}
	}
	if nb == nil {
		nb = &document.NodeProps{}
	}
	return reflect.DeepEqual(*na, *nb)
}

// PropTextValue 返回部件某个文本 prop 的当前值，供检查器回填输入框。
// items / columns 以逗号连接。
func PropTextValue(n *document.Node, field string) string {
	if n == nil || n.Props == nil {
		return ""
	}
	p := n.Props
	switch field {
	case propLabel:
		return p.Label
	case propText:
		return p.Text
	case propPlaceholder:
		return p.Placeholder
	case propRef:
		return p.Ref
	case propActiveTab:
		return p.ActiveTab
	case propDirection:
		return p.Direction
	case propItems:
		return strings.Join(p.Items, ", ")
	case propColumns:
		return strings.Join(p.Columns, ", ")
	case propRatio:
		return strconv.FormatFloat(p.Ratio, 'f', 2, 64)
	case propMin:
		return strconv.FormatFloat(p.Min, 'f', -1, 64)
	case propMax:
		return strconv.FormatFloat(p.Max, 'f', -1, 64)
	case propValue:
		return strconv.FormatFloat(p.Value, 'f', -1, 64)
	case propShape:
		return p.Shape
	case propIcon:
		return p.Icon
	case propArrange:
		return p.Arrange
	case propActiveIndex:
		if p.ActiveIndex == nil {
			return ""
		}
		return strconv.Itoa(*p.ActiveIndex)
	case propDisabled:
		return strconv.FormatBool(p.Disabled)
	case propChecked:
		return strconv.FormatBool(p.Checked)
	case propFontSize:
		return p.FontSize
	case propFontWeight:
		return p.FontWeight
	case propColumnWidths:
		// 逗号分隔的数字列表：与 items/columns 的输入风格一致。
		parts := make([]string, 0, len(p.ColumnWidths))
		for _, w := range p.ColumnWidths {
			parts = append(parts, strconv.FormatFloat(w, 'f', -1, 64))
		}
		return strings.Join(parts, ", ")
	case propColumnAlign:
		return strings.Join(p.ColumnAlign, ", ")
	case propLinkPage:
		return p.LinkPage
	case propSelectedRow:
		if p.SelectedRow == nil {
			return ""
		}
		return strconv.Itoa(*p.SelectedRow)
	}
	return ""
}

// PropEditable 报告某个字段是否应该出现在检查器里。
func PropEditable(k document.NodeKind, field string) bool {
	for _, f := range PropsFields(k) {
		if f == field {
			return true
		}
	}
	return false
}

// FormatNumber 以紧凑形式格式化几何数值，检查器与状态栏共用。
func FormatNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ParseNumber 解析检查器里输入的数值。
//
// strconv 会接受 "NaN" / "Inf" / "Infinity"：它们既写不进 JSON（encoding/json
// 直接报错），也会让几何与布局求解出 NaN 并把整页画没。因此在入口就拒掉。
func ParseNumber(s string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, fmt.Errorf("gui: %q is not a number", s)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("gui: %q is not a finite number", s)
	}
	return v, nil
}

// parseNumberList 解析逗号分隔的数字列表（表格列宽权重用）。
func parseNumberList(v string) ([]float64, error) {
	parts := splitList(v)
	if len(parts) == 0 {
		return nil, nil
	}
	out := make([]float64, 0, len(parts))
	for _, part := range parts {
		n, err := ParseNumber(part)
		if err != nil {
			return nil, fmt.Errorf("gui: %q is not a number", part)
		}
		if n < 0 {
			return nil, errors.New("gui: column widths must not be negative")
		}
		out = append(out, n)
	}
	return out, nil
}

// splitList 把逗号分隔的输入拆成切片，丢弃空白项。
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// AnnotationKindLabel 返回批注分类的中文名，供检查器列表使用。
func AnnotationKindLabel(k document.AnnotationKind) string {
	switch k {
	case document.AnnotationIntent:
		return "意图"
	case document.AnnotationBehavior:
		return "行为"
	case document.AnnotationConstraint:
		return "约束"
	case document.AnnotationDesignRef:
		return "设计引用"
	case document.AnnotationQuestion:
		return "待确认"
	}
	return string(k)
}

// AnnotationStatusLabel 返回批注状态的中文名。
func AnnotationStatusLabel(st document.AnnotationStatus) string {
	if st == document.StatusResolved {
		return "已解决"
	}
	return "未解决"
}

// AllAnnotationKinds 按 spec §3.4 的顺序列出批注分类，供新建批注时选择。
var AllAnnotationKinds = []document.AnnotationKind{
	document.AnnotationIntent,
	document.AnnotationBehavior,
	document.AnnotationConstraint,
	document.AnnotationDesignRef,
	document.AnnotationQuestion,
}
