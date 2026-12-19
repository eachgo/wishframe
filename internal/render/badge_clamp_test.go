package render

import (
	"math"
	"regexp"
	"strconv"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// TestBadgesStayInsideViewport 满宽节点右边缘的徽标圆被夹回视口内。
func TestBadgesStayInsideViewport(t *testing.T) {
	const w, h = 600.0, 400.0
	page := &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: w, H: h},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: w, H: h},
			// 满宽节点：右边缘正好落在视口边界上。
			Children: []*document.Node{{
				ID: "n_full", Name: "full", Kind: document.KindCard,
				Rect:  document.Rect{X: 0, Y: 0, W: w, H: 80},
				Props: &document.NodeProps{Label: "Full"},
			}}}}
	anns := []document.Annotation{{
		ID: "a1", Target: document.AnnotationTarget{NodeID: "n_full"}, Status: document.StatusOpen,
	}}
	svg := PageSVG(page, anns, Options{Margin: 0, Annotations: true})

	// 徽标文字（10px 粗体）的 x/y 决定圆的中心：都在 [badgeR+2, W-badgeR-2] 内。
	re := regexp.MustCompile(`<text x="([0-9.]+)" y="([0-9.]+)" font-size="10"`)
	matches := re.FindAllStringSubmatch(svg, -1)
	if len(matches) != 1 {
		t.Fatalf("badges = %d, want 1:\n%s", len(matches), svg)
	}
	x, err := strconv.ParseFloat(matches[0][1], 64)
	if err != nil {
		t.Fatal(err)
	}
	y, err := strconv.ParseFloat(matches[0][2], 64)
	if err != nil {
		t.Fatal(err)
	}
	// text 的 x 是圆心（text-anchor=middle），y 是基线。
	if x < badgeR+2-0.01 || x > w-badgeR-2+0.01 {
		t.Fatalf("badge centre x = %g, want within [%g, %g]", x, badgeR+2, w-badgeR-2)
	}
	if y < badgeR+2 || y > h-badgeR {
		t.Fatalf("badge baseline y = %g outside the viewport", y)
	}
}

// TestClampBadgeBounds clampBadge 的边界行为（含极小页面）。
func TestClampBadgeBounds(t *testing.T) {
	vp := document.Viewport{W: 600, H: 400}
	x, y := clampBadge(600, 0, vp) // 满宽节点右上角
	if x != vp.W-badgeR-2 || y != badgeR+2 {
		t.Fatalf("clamped = (%g, %g)", x, y)
	}
	x, y = clampBadge(-50, -50, vp)
	if x != badgeR+2 || y != badgeR+2 {
		t.Fatalf("negative input clamped = (%g, %g)", x, y)
	}
	// 页面比徽标还小：退化为居中，不产生负坐标。
	tiny := document.Viewport{W: 8, H: 8}
	x, y = clampBadge(3, 3, tiny)
	if x != tiny.W/2 || y != tiny.H/2 {
		t.Fatalf("tiny viewport clamped = (%g, %g)", x, y)
	}
	if math.IsNaN(x) || math.IsNaN(y) {
		t.Fatal("clamp produced NaN")
	}
}
