package gui

import (
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 工具栏与 21 种语义控件的统一矢量图标。
//
// 图标源自 IconMCP（https://iconmcp.com/，MIT 协议），统一 16×16 网格、
// 0.833 描边、圆头圆角 outline 风格，通过 currentColor 自动适配浅/深色主题。
// 内联在 GUI 包中，零外部运行期依赖，wf CLI 侧完全不引入。
var (
	// 新建（iconmcp: file-plus）
	iconNew = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M5.25 2 L9 2 L12.75 5.75 L12.75 12 C12.75 13.105 11.855 14 10.75 14 L5.25 14 C4.145 14 3.25 13.105 3.25 12 L3.25 4 C3.25 2.895 4.145 2 5.25 2 Z"/><path d="M9 2 L9 4.75 C9 5.302 9.448 5.75 10 5.75 L12.75 5.75"/><line x1="8" y1="7.75" x2="8" y2="11.75"/><line x1="6" y1="9.75" x2="10" y2="9.75"/></g></svg>`)
	// 打开（iconmcp: folder-open）
	iconOpen = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M1.609 13.188 L2.129 5.121 C2.197 4.069 3.071 3.25 4.125 3.25 L5.33 3.25 C5.914 3.25 6.469 3.505 6.849 3.948 L7.151 4.302 C7.531 4.745 8.086 5 8.67 5 L11.25 5 C11.802 5 12.25 5.448 12.25 6 L12.25 7"/><path d="M5.183 7 L12.785 7 C13.489 7 13.973 7.709 13.716 8.364 L12.249 12.114 C12.099 12.498 11.729 12.75 11.317 12.75 L3.715 12.75 C3.011 12.75 2.527 12.041 2.784 11.386 L4.251 7.636 C4.401 7.252 4.771 7 5.183 7 Z"/></g></svg>`)
	// 保存（iconmcp: save）
	iconSave = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M4.25 2.25 L10.75 2.25 L13.75 5.25 L13.75 11.75 C13.75 12.855 12.855 13.75 11.75 13.75 L4.25 13.75 C3.145 13.75 2.25 12.855 2.25 11.75 L2.25 4.25 C2.25 3.145 3.145 2.25 4.25 2.25 Z"/><path d="M4.75 13.75 L4.75 10.3 C4.75 9.858 5.108 9.5 5.55 9.5 L10.45 9.5 C10.892 9.5 11.25 9.858 11.25 10.3 L11.25 13.75"/><path d="M5 2.25 L5 4.45 C5 4.892 5.358 5.25 5.8 5.25 L8.95 5.25 C9.392 5.25 9.75 4.892 9.75 4.45 L9.75 2.25"/></g></svg>`)
	// 另存为（iconmcp: save-as）
	iconSaveAs = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M6.5 13.75 L4.25 13.75 C3.145 13.75 2.25 12.855 2.25 11.75 L2.25 4.25 C2.25 3.145 3.145 2.25 4.25 2.25 L10.75 2.25 L13.75 5.25 L13.75 6.5"/><path d="M5 2.25 L5 4.45 C5 4.892 5.358 5.25 5.8 5.25 L8.95 5.25 C9.392 5.25 9.75 4.892 9.75 4.45 L9.75 2.25"/><path d="M13.582 9.832 L13.668 9.918 C14.058 10.308 14.058 10.942 13.668 11.332 L10.918 14.082 C10.73 14.27 10.476 14.375 10.211 14.375 L9.125 14.375 L9.125 13.289 C9.125 13.024 9.23 12.77 9.418 12.582 L12.168 9.832 C12.558 9.442 13.192 9.442 13.582 9.832 Z"/></g></svg>`)
	// 撤销（iconmcp: undo）
	iconUndo = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2.75 6.5 H9.75 A3.5 3.5 0 0 1 9.75 13.5 H6.25"/><path d="M6 3.25 L2.75 6.5 L6 9.75"/></g></svg>`)
	// 重做（iconmcp: redo）
	iconRedo = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M13.25 6.5 H6.25 A3.5 3.5 0 0 0 6.25 13.5 H9.75"/><path d="M10 3.25 L13.25 6.5 L10 9.75"/></g></svg>`)
	// 网格（iconmcp: table-cells）
	iconGrid = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.25" width="11.5" height="11.5" rx="2"/><line x1="6" y1="2.25" x2="6" y2="13.75"/><line x1="10" y1="2.25" x2="10" y2="13.75"/><line x1="2.25" y1="6" x2="13.75" y2="6"/><line x1="2.25" y1="10" x2="13.75" y2="10"/></g></svg>`)
	// 适应窗口（iconmcp: zoom-fit）
	iconFit = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2.25 5.25 L2.25 3.75 C2.25 2.922 2.922 2.25 3.75 2.25 L5.25 2.25"/><path d="M10.75 2.25 L12.25 2.25 C13.078 2.25 13.75 2.922 13.75 3.75 L13.75 5.25"/><path d="M13.75 10.75 L13.75 12.25 C13.75 13.078 13.078 13.75 12.25 13.75 L10.75 13.75"/><path d="M5.25 13.75 L3.75 13.75 C2.922 13.75 2.25 13.078 2.25 12.25 L2.25 10.75"/><circle cx="7.5" cy="7.5" r="2.25"/><line x1="9.125" y1="9.125" x2="10.75" y2="10.75"/></g></svg>`)
	// 100% 复位（1:1，与 iconmcp 16×16 网格同口径）
	iconZoom = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.25" width="11.5" height="11.5" rx="2"/><path d="M5.1 6.5 L6.1 5.5 V10.5"/><path d="M8 7 V7.2"/><path d="M8 9 V9.2"/><path d="M9.9 6.5 L10.9 5.5 V10.5"/></g></svg>`)
	// 确认并清除 AI 高亮（iconmcp: delivery-ticks）
	iconSparkle = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M1.5 8.5 L3.75 10.75 L7.5 5.5"/><path d="M8 8.5 L10.25 10.75 L14 5.5"/></g></svg>`)

	// 最近打开（与本套同风格：16×16、0.833 描边、圆头）
	iconRecent = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><circle cx="8" cy="8" r="5.75"/><path d="M8 4.75 L8 8 L10.75 9.5"/></g></svg>`)
	// 内联报错（与本套同风格：16×16、圆头）：圆圈感叹号，报错除颜色外还有形状线索。
	// 体检（与本套同风格）：方框里一个对勾，检查通过的意思。
	// 更多（三个圆点）：把低频动作收进弹窗的入口。
	iconMore = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><circle cx="3.5" cy="8" r="1"/><circle cx="8" cy="8" r="1"/><circle cx="12.5" cy="8" r="1"/></g></svg>`)
	// 导出（iconmcp: download / share）：向下箭头落进托盘，示意"导出成文件"。
	iconExport = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M8 2.25 L8 9.75"/><path d="M5.25 7.25 L8 10 L10.75 7.25"/><path d="M2.75 11.25 L2.75 12.75 C2.75 13.302 3.198 13.75 3.75 13.75 L12.25 13.75 C12.802 13.75 13.25 13.302 13.25 12.75 L13.25 11.25"/></g></svg>`)
	// 恢复（iconmcp: rotate-ccw / history）：一个回转箭头，示意"回到上一份备份"。
	iconRecover = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M3.25 8a4.75 4.75 0 1 0 1.6-3.56"/><path d="M3.1 2.6 L3.1 5.4 L5.9 5.4"/><path d="M8 5.9 L8 8.2 L9.7 9.2"/></g></svg>`)
	// 流程（iconmcp: git-branch-ish 节点连线）：三个圆点 + 两条折线，示意页面跳转。
	iconFlow  = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="4.5" height="3.5" rx="1"/><rect x="9.25" y="9.75" width="4.5" height="3.5" rx="1"/><path d="M6.75 4.5 L11.5 4.5 C11.914 4.5 12.25 4.836 12.25 5.25 L12.25 9.75"/></g></svg>`)
	iconCheck = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.25" width="11.5" height="11.5" rx="2"/><path d="M5.1 8.2 7.1 10.1 10.9 5.9"/></g></svg>`)
	// 定位变更（与本套同风格）：十字准星。
	iconLocate = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><circle cx="8" cy="8" r="3.1"/><path d="M8 1.75V3.6M8 12.4v1.85M1.75 8H3.6M12.4 8h1.85"/></g></svg>`)
	// 标尺（与本套同风格）：尺身上的主刻度。
	iconRuler = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="1.75" y="5.25" width="12.5" height="5.5" rx="1"/><path d="M5 5.25v2.2M7.5 5.25v3.4M10 5.25v2.2M12.5 5.25v3.4"/></g></svg>`)
	// 网格延伸（与本套同风格）：方框+向外扩散的虚线点。
	iconExtend = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="4.75" y="4.75" width="6.5" height="6.5" rx="1"/><path d="M8 1.75v1.4M8 12.85v1.4M1.75 8h1.4M12.85 8h1.4M3.2 3.2l1 1M11.8 11.8l1 1M12.8 3.2l-1 1M4.2 11.8l-1 1"/></g></svg>`)
	iconError  = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.15" stroke-linecap="round" stroke-linejoin="round"><g><circle cx="8" cy="8" r="6.1"/><line x1="8" y1="4.9" x2="8" y2="8.8"/><line x1="8" y1="10.85" x2="8" y2="11.05"/></g></svg>`)

	// 21 种语义控件图标（用于左侧控件托盘与大纲树行首）。
	// 容器（iconmcp: frame）
	iconKindContainer = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><line x1="4.5" y1="1.75" x2="4.5" y2="14.25"/><line x1="11.5" y1="1.75" x2="11.5" y2="14.25"/><line x1="1.75" y1="4.5" x2="14.25" y2="4.5"/><line x1="1.75" y1="11.5" x2="14.25" y2="11.5"/></g></svg>`)
	// 分栏（iconmcp: layout-columns）
	iconKindSplitPane = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="11.5" height="10.5" rx="2"/><line x1="8" y1="2.75" x2="8" y2="13.25"/></g></svg>`)
	// 标签页（iconmcp: tabs）
	iconKindTabs = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="11.5" height="10.5" rx="2"/><path d="M7.25 2.75 L7.25 5 C7.25 5.552 7.698 6 8.25 6 L13.75 6"/><line x1="10.5" y1="2.75" x2="10.5" y2="6"/></g></svg>`)
	// 弹窗（iconmcp: modal）
	iconKindModal = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="11.5" height="10.5" rx="2"/><rect x="4.75" y="5.5" width="6.5" height="5" rx="1"/></g></svg>`)
	// 卡片（iconmcp: product-card）
	iconKindCard = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.75" y="1.75" width="10.5" height="12.5" rx="2"/><rect x="4.75" y="4" width="6.5" height="3.5" rx="1"/><line x1="4.75" y1="10.5" x2="8.5" y2="10.5"/></g></svg>`)
	// 按钮（iconmcp: button）
	iconKindButton = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="4.5" width="11.5" height="7" rx="2"/><line x1="5" y1="8" x2="11" y2="8"/></g></svg>`)
	// 输入框（iconmcp: text-input）
	iconKindInput = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="1.75" y="3.75" width="12.5" height="8.5" rx="2"/><line x1="5" y1="6.25" x2="5" y2="9.75"/></g></svg>`)
	// 文本域（iconmcp: textarea）
	iconKindTextarea = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="11.5" height="10.5" rx="2"/><line x1="4.75" y1="5.75" x2="11.25" y2="5.75"/><line x1="4.75" y1="8.25" x2="9.25" y2="8.25"/><line x1="11.75" y1="8.75" x2="8.75" y2="11.75"/><line x1="11.75" y1="11" x2="11" y2="11.75"/></g></svg>`)
	// 勾选框（iconmcp: checkbox-checked）
	iconKindCheckbox = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="3.25" y="3.25" width="9.5" height="9.5" rx="1"/><path d="M5.5 8.25 L7.25 10 L10.5 6.5"/></g></svg>`)
	// 开关（iconmcp: toggle-on）
	iconKindToggle = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="1.75" y="3.75" width="12.5" height="8.5" rx="4.25"/><circle cx="10" cy="8" r="1.75"/></g></svg>`)
	// 下拉框（iconmcp: dropdown）
	iconKindSelect = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="1.75" width="11.5" height="6.5" rx="2"/><path d="M8.25 4.25 L9.75 5.75 L11.25 4.25"/><line x1="2.75" y1="11" x2="13.25" y2="11"/><line x1="2.75" y1="13.75" x2="10.25" y2="13.75"/></g></svg>`)
	// 分段（iconmcp: segmented-control）
	iconKindSegmented = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="1.75" y="3.75" width="12.5" height="8.5" rx="2"/><rect x="4" y="6.25" width="4.25" height="3.5" rx="1"/><circle cx="11" cy="8" r="0.55" fill="currentColor" stroke="none"/></g></svg>`)
	// 滑杆（iconmcp: slider-horizontal）
	iconKindSlider = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><line x1="2.25" y1="8" x2="4" y2="8"/><circle cx="6.25" cy="8" r="2.25"/><line x1="8.5" y1="8" x2="13.75" y2="8"/></g></svg>`)
	// 文本（iconmcp: type）
	iconKindText = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2.75 4.25 L2.75 3.35 C2.75 3.019 3.019 2.75 3.35 2.75 L12.65 2.75 C12.981 2.75 13.25 3.019 13.25 3.35 L13.25 4.25"/><line x1="8" y1="2.75" x2="8" y2="13.25"/><line x1="6" y1="13.25" x2="10" y2="13.25"/></g></svg>`)
	// 工具栏（iconmcp: layout-header）
	iconKindToolbar = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.25" width="11.5" height="4" rx="1"/><path d="M2.25 8.5 L2.25 11.75 C2.25 12.855 3.145 13.75 4.25 13.75 L11.75 13.75 C12.855 13.75 13.75 12.855 13.75 11.75 L13.75 8.5"/></g></svg>`)
	// 状态栏（iconmcp: status-bar）
	iconKindStatusbar = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2.25 10 L2.25 4.75 C2.25 3.645 3.145 2.75 4.25 2.75 L11.75 2.75 C12.855 2.75 13.75 3.645 13.75 4.75 L13.75 10"/><path d="M2.25 10 L2.25 11.625 C2.25 12.522 2.978 13.25 3.875 13.25 L12.125 13.25 C13.022 13.25 13.75 12.522 13.75 11.625 L13.75 10 L2.25 10 Z"/><circle cx="4.625" cy="11.625" r="0.55" fill="currentColor" stroke="none"/><line x1="6.75" y1="11.625" x2="10.25" y2="11.625"/></g></svg>`)
	// 面包屑（iconmcp: breadcrumb）
	iconKindBreadcrumb = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2.75 4.75 L6.25 4.75 L8.5 8 L6.25 11.25 L2.75 11.25 C2.198 11.25 1.75 10.802 1.75 10.25 L1.75 5.75 C1.75 5.198 2.198 4.75 2.75 4.75 Z"/><path d="M8.75 4.75 L12 4.75 L14.25 8 L12 11.25 L8.75 11.25 L11 8 L8.75 4.75 Z"/></g></svg>`)
	// 列表（iconmcp: list-bullet）
	iconKindList = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><circle cx="2.75" cy="3.25" r="0.55" fill="currentColor" stroke="none"/><circle cx="2.75" cy="9.625" r="0.55" fill="currentColor" stroke="none"/><line x1="5.5" y1="3.25" x2="13.75" y2="3.25"/><line x1="5.5" y1="6.375" x2="11" y2="6.375"/><line x1="5.5" y1="9.625" x2="13.75" y2="9.625"/><line x1="5.5" y1="12.75" x2="10" y2="12.75"/></g></svg>`)
	// 表格（iconmcp: table）
	iconKindTable = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.75" width="11.5" height="10.5" rx="2"/><line x1="2.25" y1="6.25" x2="13.75" y2="6.25"/><line x1="2.25" y1="9.75" x2="13.75" y2="9.75"/><line x1="6.75" y1="2.75" x2="6.75" y2="13.25"/></g></svg>`)
	// 树形（iconmcp: tree-view）
	iconKindTree = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><rect x="2.25" y="2.25" width="3.5" height="3.5" rx="1"/><line x1="7.75" y1="4" x2="13.75" y2="4"/><path d="M4 5.75 V11.75 H6.5"/><line x1="4" y1="8" x2="6.5" y2="8"/><line x1="8.75" y1="8" x2="13.75" y2="8"/><line x1="8.75" y1="11.75" x2="13.75" y2="11.75"/></g></svg>`)
	// 占位符（iconmcp: image-placeholder）
	iconKindPlaceholder = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="0.833" stroke-linecap="round" stroke-linejoin="round"><g><path d="M2 4.5 L2 2.75 L4 2.75"/><path d="M12 2.75 L14 2.75 L14 4.5"/><path d="M14 11.5 L14 13.25 L12 13.25"/><path d="M4 13.25 L2 13.25 L2 11.5"/><line x1="6.75" y1="2.75" x2="9.25" y2="2.75"/><line x1="6.75" y1="13.25" x2="9.25" y2="13.25"/><line x1="2" y1="7" x2="2" y2="9"/><line x1="14" y1="7" x2="14" y2="9"/><circle cx="10.25" cy="6.25" r="0.55" fill="currentColor" stroke="none"/><path d="M4.75 10.5 L6.125 9.125 C6.884 8.366 8.116 8.366 8.875 9.125 L10.25 10.5"/></g></svg>`)
)

// KindIcon 返回指定语义控件对应的矢量图标。
func KindIcon(k document.NodeKind) *ui.SVG {
	switch k {
	case document.KindContainer:
		return iconKindContainer
	case document.KindSplitPane:
		return iconKindSplitPane
	case document.KindTabs:
		return iconKindTabs
	case document.KindModal:
		return iconKindModal
	case document.KindCard:
		return iconKindCard
	case document.KindButton:
		return iconKindButton
	case document.KindInput:
		return iconKindInput
	case document.KindTextarea:
		return iconKindTextarea
	case document.KindCheckbox:
		return iconKindCheckbox
	case document.KindToggle:
		return iconKindToggle
	case document.KindSelect:
		return iconKindSelect
	case document.KindSegmented:
		return iconKindSegmented
	case document.KindSlider:
		return iconKindSlider
	case document.KindText:
		return iconKindText
	case document.KindToolbar:
		return iconKindToolbar
	case document.KindStatusbar:
		return iconKindStatusbar
	case document.KindBreadcrumb:
		return iconKindBreadcrumb
	case document.KindList:
		return iconKindList
	case document.KindTable:
		return iconKindTable
	case document.KindTree:
		return iconKindTree
	case document.KindPlaceholder:
		return iconKindPlaceholder
	}
	return iconKindPlaceholder
}

// mustSVG 解析内联 SVG 字符串为 mygo 图标。
func mustSVG(raw string) *ui.SVG {
	return ui.MustParseSVG([]byte(raw))
}
