package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// pageStateDoc 造一页：两个叠在同一块的根子容器，页面状态 only_base 只显示 n_a。
func pageStateDoc() *document.Document {
	doc := document.NewDocument("state")
	doc.Pages = []document.Page{{
		ID: "p_0001", Name: "t", Viewport: document.Viewport{W: 320, H: 200},
		States:      []document.NodeState{{Name: "only_base", Visible: []string{"n_a"}}},
		ActiveState: "only_base",
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 320, H: 200},
			Children: []*document.Node{
				{ID: "n_a", Name: "base", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200},
					Children: []*document.Node{{ID: "n_a_txt", Name: "base_text", Kind: document.KindText,
						Rect:  document.Rect{X: 10, Y: 10, W: 200, H: 20},
						Props: &document.NodeProps{Text: "BASE"}}}},
				{ID: "n_b", Name: "variant", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200},
					Children: []*document.Node{{ID: "n_b_txt", Name: "variant_text", Kind: document.KindText,
						Rect:  document.Rect{X: 10, Y: 10, W: 200, H: 20},
						Props: &document.NodeProps{Text: "VARIANT"}}}},
			}}},
	}
	return doc
}

// TestBuildPageSceneHonorsPageActiveState P1-1：页面级 active_state 必须作用到
// 渲染层（此前只有 GUI 的 previewPage 会把它搬到根节点上）。
func TestBuildPageSceneHonorsPageActiveState(t *testing.T) {
	page := &pageStateDoc().Pages[0]
	scene := BuildPageScene(page, BuildOptions{})
	var seen []string
	for _, op := range scene.Ops {
		if op.Kind == OpText {
			seen = append(seen, op.Text)
		}
	}
	joined := strings.Join(seen, "|")
	if !strings.Contains(joined, "BASE") {
		t.Fatalf("visible child BASE was not drawn: %q", joined)
	}
	if strings.Contains(joined, "VARIANT") {
		t.Fatalf("hidden variant was drawn although page.ActiveState=only_base: %q", joined)
	}
	if len(scene.NodeOps("n_b")) != 0 {
		t.Fatal("ops were emitted for the hidden variant node")
	}
}

// TestPageSVGAndHTMLHonorPageActiveState SVG 与离线 HTML 导出同样走页面状态。
func TestPageSVGAndHTMLHonorPageActiveState(t *testing.T) {
	doc := pageStateDoc()
	svg := PageSVG(&doc.Pages[0], nil, Options{Margin: 0})
	if !strings.Contains(svg, "BASE") || strings.Contains(svg, "VARIANT") {
		t.Fatalf("SVG did not honor page.ActiveState:\n%s", svg)
	}
	res := DocumentHTML(doc, HTMLOptions{IncludeAnnotations: false})
	// 只看页面 section 的渲染内容（内嵌 JSON 里没有文案），VARIANT 不该出现。
	if strings.Contains(res.HTML, "VARIANT") {
		t.Fatal("HTML export drew the hidden variant")
	}
	if !strings.Contains(res.HTML, "BASE") {
		t.Fatal("HTML export lost the visible page state content")
	}
}

// TestSwitchPageStateChangesRender 把页面状态切到另一个（或清空）时渲染跟着变。
func TestSwitchPageStateChangesRender(t *testing.T) {
	doc := pageStateDoc()
	page := &doc.Pages[0]
	// 清空激活态：两个变体都画（默认行为不变）。
	page.ActiveState = ""
	svg := PageSVG(page, nil, Options{Margin: 0})
	if !strings.Contains(svg, "BASE") || !strings.Contains(svg, "VARIANT") {
		t.Fatal("clearing page.ActiveState should show every child again")
	}
	// 换成只显示 n_b。
	page.States = append(page.States, document.NodeState{Name: "only_variant", Visible: []string{"n_b"}})
	page.ActiveState = "only_variant"
	svg = PageSVG(page, nil, Options{Margin: 0})
	if strings.Contains(svg, "BASE") || !strings.Contains(svg, "VARIANT") {
		t.Fatal("switching page.ActiveState did not switch the rendered branch")
	}
}

// TestWrappedTextKeepsFirstLineInTightBox P2-1：18px 文字放进 24px 高的框里，
// 不能因为 int(24/24.3)==0 而整段消失（与体检的 +0.5px 容差同一口径）。
func TestWrappedTextKeepsFirstLineInTightBox(t *testing.T) {
	for _, tc := range []struct {
		h    float64
		want bool
	}{
		{24, true},  // 24.3px 行高在 0.5px 容差内 → 画出第一行
		{25, true},  // 宽裕
		{10, false}, // 明显放不下 → 不画（体检会报 text_overflow）
	} {
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 320, H: 200},
			Root: &document.Node{ID: "r", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 320, H: 200},
				Children: []*document.Node{{ID: "n_t", Name: "t", Kind: document.KindText,
					Rect:  document.Rect{X: 10, Y: 10, W: 200, H: tc.h},
					Props: &document.NodeProps{Text: "DROPPED", FontSize: document.FontSizeLG}}}}}
		scene := BuildPageScene(page, BuildOptions{})
		var lines []string
		for _, op := range scene.NodeOps("n_t") {
			if op.Kind == OpText {
				lines = append(lines, op.Text)
			}
		}
		if got := len(lines) > 0; got != tc.want {
			t.Fatalf("h=%g: drew=%v (lines %v), want %v", tc.h, got, lines, tc.want)
		}
		if tc.want && !strings.Contains(strings.Join(lines, ""), "DROPPED") {
			t.Fatalf("h=%g: drew %v, want the text", tc.h, lines)
		}
	}
}
