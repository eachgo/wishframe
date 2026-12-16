package gui

import "github.com/eachgo/wishframe/internal/document"

// KindHostsChildren 报告该控件能否作为容器接收新插入的子部件。
// 控件托盘据此决定"插入到当前选中容器"还是"插入到页面根"。
func KindHostsChildren(k document.NodeKind) bool {
	switch k {
	case document.KindContainer, document.KindSplitPane, document.KindTabs, document.KindModal,
		document.KindCard, document.KindToolbar, document.KindStatusbar:
		return true
	}
	return false
}

// KindLabel 返回控件的中文显示名，供大纲、检查器与控件托盘使用。
func KindLabel(k document.NodeKind) string {
	switch k {
	case document.KindContainer:
		return "容器"
	case document.KindSplitPane:
		return "分栏"
	case document.KindTabs:
		return "标签页"
	case document.KindModal:
		return "弹窗"
	case document.KindCard:
		return "卡片"
	case document.KindButton:
		return "按钮"
	case document.KindInput:
		return "输入框"
	case document.KindTextarea:
		return "文本域"
	case document.KindCheckbox:
		return "勾选框"
	case document.KindToggle:
		return "开关"
	case document.KindSelect:
		return "下拉框"
	case document.KindSegmented:
		return "分段"
	case document.KindSlider:
		return "滑杆"
	case document.KindText:
		return "文本"
	case document.KindToolbar:
		return "工具栏"
	case document.KindStatusbar:
		return "状态栏"
	case document.KindBreadcrumb:
		return "面包屑"
	case document.KindList:
		return "列表"
	case document.KindTable:
		return "表格"
	case document.KindTree:
		return "树形"
	case document.KindPlaceholder:
		return "占位符"
	}
	return k.String()
}

// defaultSize 返回新插入部件的默认尺寸。尺寸刻意按控件的最小可用形态取值，
// 保证线框一眼可辨，又不会在 1280x800 页面上铺满。
func defaultSize(k document.NodeKind) (w, h float64) {
	switch k {
	case document.KindContainer:
		return 320, 220
	case document.KindSplitPane:
		return 360, 200
	case document.KindTabs:
		return 360, 220
	case document.KindModal:
		return 420, 280
	case document.KindCard:
		return 320, 220
	case document.KindButton:
		return 96, 32
	case document.KindInput:
		return 200, 32
	case document.KindTextarea:
		return 240, 96
	case document.KindCheckbox:
		return 140, 24
	case document.KindToggle:
		return 64, 28
	case document.KindSelect:
		return 200, 32
	case document.KindSegmented:
		return 240, 32
	case document.KindSlider:
		return 240, 40
	case document.KindText:
		return 200, 24
	case document.KindToolbar:
		return 320, 36
	case document.KindStatusbar:
		return 320, 24
	case document.KindBreadcrumb:
		return 280, 24
	case document.KindList:
		return 240, 160
	case document.KindTable:
		return 320, 160
	case document.KindTree:
		return 220, 200
	case document.KindPlaceholder:
		return 240, 160
	}
	return 160, 80
}

// defaultProps 返回新插入部件的初始语义属性，让线框立刻有可读的占位文案。
func defaultProps(k document.NodeKind) *document.NodeProps {
	switch k {
	case document.KindButton:
		return &document.NodeProps{Label: "Button"}
	case document.KindInput:
		return &document.NodeProps{Placeholder: "Text"}
	case document.KindTextarea:
		return &document.NodeProps{Placeholder: "Long text"}
	case document.KindCheckbox:
		return &document.NodeProps{Label: "Option"}
	case document.KindToggle:
		return &document.NodeProps{Label: "On"}
	case document.KindSelect:
		return &document.NodeProps{Label: "Option"}
	case document.KindSegmented:
		return &document.NodeProps{
			Items:     []string{"Mode A", "Mode B", "Mode C"},
			Direction: "horizontal",
		}
	case document.KindSlider:
		return &document.NodeProps{Label: "Level", Min: 0, Max: 100, Value: 50}
	case document.KindCard:
		return &document.NodeProps{Label: "Card"}
	case document.KindText:
		return &document.NodeProps{Text: "Text block"}
	case document.KindToolbar:
		return &document.NodeProps{Items: []string{"Open", "Save"}}
	case document.KindStatusbar:
		return &document.NodeProps{Items: []string{"Ready", "100%"}}
	case document.KindBreadcrumb:
		return &document.NodeProps{Items: []string{"Home", "Section", "Detail"}}
	case document.KindList:
		return &document.NodeProps{Items: []string{"Item 1", "Item 2", "Item 3"}}
	case document.KindTable:
		return &document.NodeProps{Columns: []string{"Name", "Status", "Updated"}}
	case document.KindTree:
		return &document.NodeProps{Items: []string{"Folder", "Sub item"}}
	case document.KindTabs:
		return &document.NodeProps{Items: []string{"Tab 1", "Tab 2"}, ActiveTab: "Tab 1"}
	case document.KindModal:
		return &document.NodeProps{Label: "Dialog"}
	case document.KindSplitPane:
		return &document.NodeProps{Direction: "horizontal", Ratio: 0.3}
	case document.KindPlaceholder:
		return &document.NodeProps{Label: "Placeholder"}
	}
	return nil
}

// PropsFields 返回某个控件在检查器里可编辑的 props 字段名，
// 用于按 kind 决定显示哪些输入框。
func PropsFields(k document.NodeKind) []string {
	switch k {
	case document.KindButton, document.KindCheckbox, document.KindToggle,
		document.KindSelect, document.KindModal, document.KindPlaceholder:
		return []string{"label", "ref", "checked", "disabled"}
	case document.KindInput, document.KindTextarea:
		return []string{"placeholder", "label", "disabled"}
	case document.KindText:
		return []string{"text"}
	case document.KindToolbar, document.KindStatusbar, document.KindBreadcrumb,
		document.KindList, document.KindTree, document.KindTabs:
		return []string{"items", "active_tab"}
	case document.KindTable:
		return []string{"columns", "items"}
	case document.KindSplitPane:
		return []string{"direction", "ratio"}
	case document.KindContainer, document.KindCard:
		return []string{"label"}
	case document.KindSegmented:
		return []string{"items", "direction"}
	case document.KindSlider:
		return []string{"label", "min", "max", "value", "direction"}
	}
	return []string{"label", "text"}
}
