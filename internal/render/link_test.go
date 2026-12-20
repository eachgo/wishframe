package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

func linkPageFixture(link string) *document.Page {
	return &document.Page{ID: "p_a", Name: "page_a", Viewport: document.Viewport{W: 300, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 300, H: 200},
			Children: []*document.Node{{
				ID: "btn", Name: "go_checkout", Kind: document.KindButton,
				Rect:  document.Rect{X: 20, Y: 20, W: 120, H: 32},
				Props: &document.NodeProps{Label: "去结算", LinkPage: link},
			}}}}
}

// TestSceneLinkBadge 有 link_page 时 Scene 里多出 accent 圆与白色箭头。
func TestSceneLinkBadge(t *testing.T) {
	page := linkPageFixture("p_b")
	with := BuildPageScene(page, BuildOptions{})

	var circles, chevrons int
	for _, op := range with.NodeOps("btn") {
		switch op.Kind {
		case OpCircle:
			if op.Fill == ColorAccent {
				circles++
				// 角标贴右上角，且在节点矩形内。
				if op.CX <= 20+120-11 || op.CX > 20+120-3 || op.CY < 20 || op.CY > 20+11+3 {
					t.Fatalf("link badge at (%v,%v) is not tucked into the top-right corner", op.CX, op.CY)
				}
			}
		case OpPolygon:
			if !op.Closed && op.Stroke == ColorOnBadge {
				chevrons++
			}
		}
	}
	if circles != 1 || chevrons != 1 {
		t.Fatalf("circles=%d chevrons=%d, want one accent dot and one white arrow", circles, chevrons)
	}
}

// TestSceneNoLinkNoBadge 没有 link_page 时既不多画一个 op（既有 SVG 零漂移）。
func TestSceneNoLinkNoBadge(t *testing.T) {
	plain := BuildPageScene(linkPageFixture(""), BuildOptions{})
	with := BuildPageScene(linkPageFixture("p_b"), BuildOptions{})
	if len(with.Ops)-len(plain.Ops) != 2 {
		t.Fatalf("link_page added %d ops, want exactly 2 (dot + arrow)", len(with.Ops)-len(plain.Ops))
	}
	for _, op := range plain.Ops {
		if op.Kind == OpCircle && op.Fill == ColorAccent {
			t.Fatal("a page without link_page still draws a link badge")
		}
	}
}

// TestSVGLinkBadge SVG 里同样出现跳转角标，且只出现在带 link_page 的页。
func TestSVGLinkBadge(t *testing.T) {
	svg := PageSVG(linkPageFixture("p_b"), nil, Options{Margin: 0})
	assertValidSVG(t, svg)
	if !strings.Contains(svg, `data-node-id="btn"`) {
		t.Fatal("button missing from svg")
	}
	// accent 圆 + 白色折线都在 btn 这个分组里。
	start := strings.Index(svg, `data-node-id="btn"`)
	end := strings.Index(svg[start:], "</g>")
	group := svg[start : start+end]
	if !strings.Contains(group, "<ellipse") {
		t.Fatalf("no accent dot in the button group:\n%s", group)
	}
	if !strings.Contains(group, `stroke="#ffffff"`) {
		t.Fatalf("no white arrow in the button group:\n%s", group)
	}
	plain := PageSVG(linkPageFixture(""), nil, Options{Margin: 0})
	if strings.Contains(plain, "<ellipse") {
		t.Fatal("a page without link_page renders a badge")
	}
}
