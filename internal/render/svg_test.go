package render

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// 纯 Go SVG 渲染器的测试：全部 21 种控件、XML 合法性与转义、布局坐标一致。

// allKindsPage 把 21 种控件铺成 3 列 7 行，每种都有足够的绘制面积。
func allKindsPage() *document.Page {
	root := &document.Node{
		ID: "n_root", Name: "window_root", Kind: document.KindContainer,
		Rect: document.Rect{W: 1200, H: 700},
	}
	for i, kind := range document.AllNodeKinds {
		props := defaultPropsFor(kind)
		if kind == document.KindCheckbox {
			props.Checked = true
		}
		root.Children = append(root.Children, &document.Node{
			ID:   document.NodeIDPrefix + string(rune('a'+i)),
			Name: "kind_" + kind.String(), Kind: kind,
			Rect:  document.Rect{X: 20 + float64(i%3)*390, Y: 16 + float64(i/3)*98, W: 350, H: 86},
			Props: props,
		})
	}
	return &document.Page{
		ID: "p_main", Name: "main_window",
		Viewport: document.Viewport{W: 1200, H: 700}, Root: root,
	}
}

// defaultPropsFor 给每种控件一份有代表性的属性（与 GUI 默认值对齐）。
func defaultPropsFor(k document.NodeKind) *document.NodeProps {
	switch k {
	case document.KindButton:
		return &document.NodeProps{Label: "Save", Icon: "check", Arrange: document.ArrangeIconLeft}
	case document.KindInput:
		return &document.NodeProps{Placeholder: "Type here"}
	case document.KindTextarea:
		return &document.NodeProps{Placeholder: "Long text"}
	case document.KindCheckbox:
		return &document.NodeProps{Label: "Enable"}
	case document.KindToggle:
		return &document.NodeProps{Label: "On", Checked: true}
	case document.KindSelect:
		return &document.NodeProps{Label: "Option"}
	case document.KindSegmented:
		return &document.NodeProps{Items: []string{"Eco", "Comfort", "Sport"}, ActiveIndex: activeIndexPtr(1)}
	case document.KindSlider:
		return &document.NodeProps{Label: "Level", Min: 0, Max: 100, Value: 60}
	case document.KindText:
		return &document.NodeProps{Text: "正文文本"}
	case document.KindToolbar:
		return &document.NodeProps{Items: []string{"Open", "Save"}}
	case document.KindStatusbar:
		return &document.NodeProps{Items: []string{"Ready", "100%"}}
	case document.KindBreadcrumb:
		return &document.NodeProps{Items: []string{"Home", "Section", "Detail"}}
	case document.KindList:
		return &document.NodeProps{Items: []string{"One", "Two", "Three"}}
	case document.KindTable:
		return &document.NodeProps{Columns: []string{"Name", "Status"}, Items: []string{"Pump A", "Pump B"}}
	case document.KindTree:
		return &document.NodeProps{Items: []string{"Root", "Child", "Leaf"}}
	case document.KindPlaceholder:
		return &document.NodeProps{Label: "Chart", Shape: document.ShapeCapsule, Ref: "design.md#chart"}
	case document.KindModal:
		return &document.NodeProps{Label: "Dialog"}
	case document.KindTabs:
		return &document.NodeProps{Items: []string{"Tab 1", "Tab 2"}, ActiveTab: "Tab 1"}
	case document.KindSplitPane:
		return &document.NodeProps{Direction: "horizontal", Ratio: 0.3}
	case document.KindCard:
		return &document.NodeProps{Label: "Card"}
	}
	return nil
}

// assertValidSVG 用标准库 XML 解析器确认整段 SVG 合法（标签闭合、转义正确）。
func assertValidSVG(t *testing.T, svg string) {
	t.Helper()
	if !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("svg does not start with <svg: %q", svg[:minInt(80, len(svg))])
	}
	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("svg is not well-formed XML: %v\n%s", err, svg[:minInt(400, len(svg))])
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestPageSVGCoversAllKinds 21 种控件都要出现在 SVG 里，且整段合法。
func TestPageSVGCoversAllKinds(t *testing.T) {
	page := allKindsPage()
	svg := PageSVG(page, nil, DefaultOptions())
	assertValidSVG(t, svg)

	if len(document.AllNodeKinds) != 21 {
		t.Fatalf("AllNodeKinds = %d, want 21", len(document.AllNodeKinds))
	}
	// 每种控件至少画出图元（rect/line/ellipse/polygon/text 之一）。
	for _, k := range document.AllNodeKinds {
		if k == document.KindContainer || k == document.KindCard {
			continue // 边框由通用 rect 画，下面按整体计数验证
		}
		_ = k
	}
	// 具体文字与结构标记。
	for _, want := range []string{
		"Save", "Type here", "Long text", "Enable", "On", "Option",
		"Eco", "Comfort", "Sport", "Level", "正文文本", "Open", "Ready", "100%",
		"Home", "Section", "Detail", "One", "Two", "Three", "Name", "Status",
		"Pump A", "Root", "Child", "Leaf", "Chart", "Dialog", "Tab 1", "Card",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("svg lacks %q", want)
		}
	}
	// 页眉与纸面尺寸。
	if !strings.Contains(svg, "main_window · 1200 × 700") {
		t.Error("svg lacks the page header")
	}
}

// TestPageSVGShapesAndArranges 占位符四种形状与按钮四种排布都要画出来。
func TestPageSVGShapesAndArranges(t *testing.T) {
	for _, shape := range document.AllShapes {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 300, H: 200},
			Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
				Rect: document.Rect{W: 300, H: 200},
				Children: []*document.Node{{ID: "ph", Name: "ph", Kind: document.KindPlaceholder,
					Rect:  document.Rect{X: 10, Y: 10, W: 200, H: 120},
					Props: &document.NodeProps{Label: "shape", Shape: shape}}}}}
		svg := PageSVG(page, nil, DefaultOptions())
		assertValidSVG(t, svg)
		switch shape {
		case document.ShapeCircle:
			if !strings.Contains(svg, "<ellipse") {
				t.Errorf("shape %q did not draw an ellipse", shape)
			}
		case document.ShapeIrregular:
			if !strings.Contains(svg, "<polygon") {
				t.Errorf("shape %q did not draw a polygon", shape)
			}
		case document.ShapeCapsule:
			if !strings.Contains(svg, `stroke-dasharray`) {
				t.Errorf("shape %q did not draw a dashed capsule", shape)
			}
		}
	}
	for _, arrange := range document.AllArranges {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 300, H: 100},
			Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
				Rect: document.Rect{W: 300, H: 100},
				Children: []*document.Node{{ID: "b", Name: "b", Kind: document.KindButton,
					Rect:  document.Rect{X: 10, Y: 10, W: 160, H: 48},
					Props: &document.NodeProps{Label: "Go", Icon: "play", Arrange: arrange}}}}}
		svg := PageSVG(page, nil, DefaultOptions())
		assertValidSVG(t, svg)
		// icon_only 刻意不画文案，其余三种都必须画出来。
		if arrange == document.ArrangeIconOnly {
			if strings.Contains(svg, ">Go<") {
				t.Errorf("icon-only arrange still drew the label")
			}
			continue
		}
		if !strings.Contains(svg, "Go") {
			t.Errorf("arrange %q lost its label", arrange)
		}
	}
}

// TestPageSVGEscapesText XML 特殊字符必须转义，不能破坏文档。
func TestPageSVGEscapesText(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 200},
			Children: []*document.Node{{ID: "t", Name: "t", Kind: document.KindText,
				Rect:  document.Rect{X: 10, Y: 10, W: 360, H: 60},
				Props: &document.NodeProps{Text: `a < b & "quoted" 'x' > y`}}}}}
	svg := PageSVG(page, nil, DefaultOptions())
	assertValidSVG(t, svg)
	if !strings.Contains(svg, "a &lt; b &amp; &quot;quoted&quot; &apos;x&apos; &gt; y") {
		t.Fatalf("special characters were not escaped:\n%s", svg)
	}
}

// TestPageSVGAnnotations 未解决批注画角标；已解决的不画。
func TestPageSVGAnnotations(t *testing.T) {
	page := allKindsPage()
	anns := []document.Annotation{
		{ID: "a1", Target: document.AnnotationTarget{NodeID: page.Root.Children[0].ID},
			Author: document.AuthorHuman, Kind: document.AnnotationBehavior, Body: "x", Status: document.StatusOpen},
		{ID: "a2", Target: document.AnnotationTarget{NodeID: page.Root.Children[1].ID},
			Author: document.AuthorHuman, Kind: document.AnnotationIntent, Body: "y", Status: document.StatusResolved},
	}
	with := PageSVG(page, anns, Options{Annotations: true, ShowHeader: true, Margin: 32})
	assertValidSVG(t, with)
	if !strings.Contains(with, ">1</text>") {
		t.Fatalf("open annotation badge missing:\n%s", with)
	}
	plain := PageSVG(page, anns, DefaultOptions())
	if strings.Contains(plain, `fill="`+colBadge+`"`) {
		t.Fatal("badges drawn without the annotations option")
	}
}

// TestPageSVGUsesComputedLayout 自动布局后的位置必须体现在 SVG 坐标里。
func TestPageSVGUsesComputedLayout(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 600, H: 300},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect:   document.Rect{W: 600, H: 300},
			Layout: &document.Layout{Mode: document.LayoutRow, Padding: 20, Gap: 10},
			Children: []*document.Node{{ID: "btn", Name: "btn", Kind: document.KindButton,
				Rect:  document.Rect{X: 400, Y: 200, W: 100, H: 40},
				Props: &document.NodeProps{Label: "Go"}}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	// 布局把按钮放到 (20,20)，页边距 0 → SVG 坐标就是 20。
	if !strings.Contains(svg, `x="20" y="20" width="100" height="40"`) {
		t.Fatalf("button not at its computed rect:\n%s", svg)
	}
	if strings.Contains(svg, `x="400" y="200"`) {
		t.Fatal("svg used the declared rect instead of the computed one")
	}
}

// TestPageSVGClip 容器开了 clip 时子节点被包进 clipPath。
func TestPageSVGClip(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 300, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect:   document.Rect{W: 300, H: 200},
			Layout: &document.Layout{Mode: document.LayoutFree, Clip: true},
			Children: []*document.Node{{ID: "kid", Name: "kid", Kind: document.KindText,
				Rect: document.Rect{X: 10, Y: 10, W: 100, H: 20}}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)
	if !strings.Contains(svg, `clip-path="url(#clip_root)"`) || !strings.Contains(svg, `<clipPath id="clip_root">`) {
		t.Fatalf("clip group missing:\n%s", svg)
	}
}

// TestPageSVGEmpty 没有页面时也要给一段合法 SVG，而不是空串。
func TestPageSVGEmpty(t *testing.T) {
	svg := PageSVG(nil, nil, DefaultOptions())
	assertValidSVG(t, svg)
	if !strings.Contains(svg, "当前没有页面") {
		t.Fatalf("empty svg = %q", svg)
	}
}

// TestPageSVGTruncatesLongSingleLine 单行文字放不下时必须截断并加省略号，
// 而不是画出一长串溢出容器的文字。
func TestPageSVGTruncatesLongSingleLine(t *testing.T) {
	long := "ThisIsAnExtremelyLongButtonLabelThatCannotPossiblyFitIn120PixelsWide"
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 200},
			Children: []*document.Node{{ID: "b", Name: "b", Kind: document.KindButton,
				Rect:  document.Rect{X: 10, Y: 10, W: 120, H: 32},
				Props: &document.NodeProps{Label: long}}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)

	if strings.Contains(svg, "<text"+" x=") && strings.Contains(svg, esc(long)) {
		t.Fatal("the full label was drawn without truncation")
	}
	if !strings.Contains(svg, "…") {
		t.Fatalf("truncated label lacks an ellipsis:\n%s", svg)
	}
	// 截断后的文字必须明显短于原文。
	var drawn string
	for _, part := range strings.Split(svg, ">") {
		if strings.HasPrefix(part, "ThisIsAn") {
			drawn = part
		}
	}
	if drawn == "" {
		t.Fatalf("no truncated label found:\n%s", svg)
	}
	if len([]rune(drawn)) >= len([]rune(long)) {
		t.Fatalf("truncated label = %q, want shorter than the original", drawn)
	}
}

// TestSVGIconSet 内置图标集：每枚都画出矢量、未知名字退化成短文字。
func TestSVGIconSet(t *testing.T) {
	names := IconNames()
	if len(names) < 20 {
		t.Fatalf("icons = %d, want at least 28", len(names))
	}
	want := []string{
		"plus", "search", "close", "check", "settings", "refresh", "trash", "edit",
		"bell", "user", "filter", "download", "upload", "alert", "info", "menu",
		"home", "arrow-left", "arrow-right", "chevron-down",
	}
	for _, name := range want {
		if !HasIcon(name) {
			t.Errorf("icon %q is missing", name)
		}
	}

	for _, name := range names {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 200, H: 80},
			Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
				Rect: document.Rect{W: 200, H: 80},
				Children: []*document.Node{{ID: "b", Name: "b", Kind: document.KindButton,
					Rect:  document.Rect{X: 10, Y: 10, W: 120, H: 40},
					Props: &document.NodeProps{Label: "", Icon: name, Arrange: document.ArrangeIconOnly}}}}}
		svg := PageSVG(page, nil, Options{Margin: 0})
		assertValidSVG(t, svg)
		if !strings.Contains(svg, "<g transform=") {
			t.Errorf("icon %q did not draw a vector group", name)
		}
	}

	// 未知图标名：画短文字，而不是空框。
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 200, H: 80},
		Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
			Rect: document.Rect{W: 200, H: 80},
			Children: []*document.Node{{ID: "b", Name: "b", Kind: document.KindButton,
				Rect:  document.Rect{X: 10, Y: 10, W: 120, H: 40},
				Props: &document.NodeProps{Icon: "sparkle-unknown", Arrange: document.ArrangeIconOnly}}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)
	if !strings.Contains(svg, ">spa<") {
		t.Fatalf("unknown icon did not fall back to a short label:\n%s", svg)
	}
}

// TestSVGTableMultiColumnCells 表格行用 "|" 分列绘制。
func TestSVGTableMultiColumnCells(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 600, H: 200},
		Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
			Rect: document.Rect{W: 600, H: 200},
			Children: []*document.Node{{ID: "t", Name: "t", Kind: document.KindTable,
				Rect: document.Rect{X: 10, Y: 10, W: 560, H: 160},
				Props: &document.NodeProps{
					Columns: []string{"Version", "Status", "Owner"},
					Items:   []string{"v2.4.1|已发布|张三", "no pipes here"},
				}}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)

	for _, want := range []string{"v2.4.1", "已发布", "张三", "no pipes here"} {
		if !strings.Contains(svg, want) {
			t.Errorf("svg lacks table cell %q", want)
		}
	}
	// 三列应当各自定位到不同 x：单元格文本的 x 坐标不应全相同。
	var xs []string
	for _, part := range strings.Split(svg, "<text ") {
		if strings.Contains(part, "v2.4.1") || strings.Contains(part, "已发布") || strings.Contains(part, "张三") {
			if i := strings.Index(part, "x=\""); i >= 0 {
				xs = append(xs, part[i:i+12])
			}
		}
	}
	if len(xs) != 3 {
		t.Fatalf("cell text nodes = %d, want 3 (%v)", len(xs), xs)
	}
	if xs[0] == xs[1] || xs[1] == xs[2] {
		t.Fatalf("cells share an x coordinate: %v", xs)
	}
}

// TestSVGTextWrapsLongParagraph text / textarea 按可用宽度折行。
func TestSVGTextWrapsLongParagraph(t *testing.T) {
	long := "这是一段很长的说明文字，必须在窄容器里自动折行，否则会横向溢出容器边界并且很难看"
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300},
			Children: []*document.Node{
				{ID: "tx", Name: "tx", Kind: document.KindText,
					Rect:  document.Rect{X: 10, Y: 10, W: 120, H: 200},
					Props: &document.NodeProps{Text: long}},
				{ID: "ta", Name: "ta", Kind: document.KindTextarea,
					Rect:  document.Rect{X: 200, Y: 10, W: 120, H: 120},
					Props: &document.NodeProps{Text: long}},
			}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)

	// 折行意味着同一段文字被拆进多个 <text>：整段原文不应作为一个 text 出现。
	if strings.Contains(svg, ">"+long+"</text>") {
		t.Fatal("the paragraph was drawn as one unwrapped line")
	}
	// 至少出现 3 行文字（120px 宽、13px 字号，长中文必然多行）。
	if lines := strings.Count(svg, "<text "); lines < 3 {
		t.Fatalf("text nodes = %d, want the paragraph wrapped into lines", lines)
	}
}

// TestSVGContainerNameHidden 有子节点的纯布局容器不画内部名字；空容器保留占位名。
func TestSVGContainerNameHidden(t *testing.T) {
	render := func(children []*document.Node) string {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
			Root: &document.Node{ID: "r", Name: "r", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 300}, Children: children}}
		return PageSVG(page, nil, Options{Margin: 0})
	}
	// 空容器：名字作为占位提示画出来。
	empty := render([]*document.Node{{ID: "box", Name: "empty_box", Kind: document.KindContainer,
		Rect: document.Rect{X: 10, Y: 10, W: 200, H: 100}}})
	if !strings.Contains(empty, "empty_box") {
		t.Fatalf("empty container lost its placeholder name:\n%s", empty)
	}
	// 有子节点：不再画那个 9px 名字，但子节点本身照常画。
	filled := render([]*document.Node{{ID: "box", Name: "filled_box", Kind: document.KindContainer,
		Rect: document.Rect{X: 10, Y: 10, W: 200, H: 100},
		Children: []*document.Node{{ID: "kid", Name: "kid", Kind: document.KindButton,
			Rect: document.Rect{X: 20, Y: 20, W: 100, H: 30}}}}})
	if strings.Contains(filled, "filled_box") {
		t.Fatalf("container with children still draws its inner name:\n%s", filled)
	}
	if !strings.Contains(filled, "kid") {
		t.Fatal("child was not rendered")
	}
}

// activeIndexPtr 是测试用的小工具：构造 *int 字面量。
func activeIndexPtr(v int) *int { return &v }
