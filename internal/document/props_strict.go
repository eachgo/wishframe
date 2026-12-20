package document

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// 属性解码的严格校验。
//
// 智能体写 props 时最容易犯的错是"编一个不存在的字段"（`color`、`size`、
// `align`…）。早先的实现把它静默丢掉并返回成功，于是 Agent 以为改了、人却
// 看不到任何变化。现在解码阶段就拒绝未知键，命令层再按 kind 校验一次。

// UnknownPropError 是"属性字段不在 schema 里"的错误。
type UnknownPropError struct {
	// Key 是出问题的字段名。
	Key string
	// Known 是当前 schema 认识的全部键。
	Known []string
}

// Error 给出可读的原因与合法键清单。
func (e *UnknownPropError) Error() string {
	return fmt.Sprintf("unknown property %q: valid properties are %s",
		e.Key, strings.Join(e.Known, ", "))
}

var unknownFieldPattern = regexp.MustCompile(`unknown field "([^"]+)"`)

// UnmarshalJSON 严格解析属性：出现 schema 之外的键立即报错，
// 而不是像 encoding/json 的默认行为那样静默丢弃。
func (p *NodeProps) UnmarshalJSON(data []byte) error {
	type alias NodeProps
	var tmp alias
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tmp); err != nil {
		if m := unknownFieldPattern.FindStringSubmatch(err.Error()); m != nil {
			return &UnknownPropError{Key: m[1], Known: AllPropKeys()}
		}
		return err
	}
	np := NodeProps(tmp)
	// 记录 link_page 是否显式出现：空串用于 merge 时清除跳转。
	var probe struct {
		LinkPage *string `json:"link_page"`
	}
	if err := json.Unmarshal(data, &probe); err == nil && probe.LinkPage != nil {
		np.linkPageSet = true
	}
	*p = np
	return nil
}

// PresentKeys 返回这份属性里"真正写了的"键，供按 kind 的合法性校验使用。
func (p *NodeProps) PresentKeys() []string {
	if p == nil {
		return nil
	}
	var out []string
	add := func(cond bool, key string) {
		if cond {
			out = append(out, key)
		}
	}
	add(p.Label != "", PropLabel)
	add(p.Text != "", PropText)
	add(p.Placeholder != "", PropPlaceholder)
	add(len(p.Items) > 0, PropItems)
	add(len(p.Columns) > 0, PropColumns)
	add(p.Direction != "", PropDirection)
	add(p.Ratio != 0, PropRatio)
	add(p.ActiveTab != "", PropActiveTab)
	add(p.Ref != "", PropRef)
	add(p.Disabled, PropDisabled)
	add(p.Checked, PropChecked)
	add(p.Shape != "", PropShape)
	add(p.Icon != "", PropIcon)
	add(p.Arrange != "", PropArrange)
	add(p.ActiveIndex != nil, PropActiveIndex)
	add(p.Value != 0, PropValue)
	add(p.Min != 0, PropMin)
	add(p.Max != 0, PropMax)
	add(p.FontSize != "", PropFontSize)
	add(p.FontWeight != "", PropFontWeight)
	add(len(p.ColumnWidths) > 0, PropColumnWidths)
	add(len(p.ColumnAlign) > 0, PropColumnAlign)
	add(p.SelectedRow != nil, PropSelectedRow)
	add(p.LinkPage != "" || p.linkPageSet, PropLinkPage)
	return out
}

// HasKey 报告某个属性键是否"写了值"（PresentKeys 的单个查询版本）。
func (p *NodeProps) HasKey(key string) bool {
	for _, k := range p.PresentKeys() {
		if k == key {
			return true
		}
	}
	return false
}
