package render

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// badgeLabels 提取快照里徽标圆圈中的文字（drawBadge 用 10px 粗体白字）。
func badgeLabels(svg string) []string {
	re := regexp.MustCompile(`(?s)<text[^>]*font-size="10"[^>]*font-weight="700"[^>]*>([^<]*)</text>`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(svg, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestSnapshotBadgesFollowAnnotationOrder 徽标序号按批注列表顺序递增，
// 不再"每个部件都显示 1"（P0 #2）。
func TestSnapshotBadgesFollowAnnotationOrder(t *testing.T) {
	page := &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 600, H: 400},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 600, H: 400},
			Children: []*document.Node{
				{ID: "n_a", Name: "a", Kind: document.KindText, Rect: document.Rect{X: 10, Y: 10, W: 100, H: 30}},
				{ID: "n_b", Name: "b", Kind: document.KindText, Rect: document.Rect{X: 10, Y: 60, W: 100, H: 30}},
				{ID: "n_c", Name: "c", Kind: document.KindText, Rect: document.Rect{X: 10, Y: 110, W: 100, H: 30}},
			}}}
	anns := []document.Annotation{
		{ID: "a1", Target: document.AnnotationTarget{NodeID: "n_a"}, Status: document.StatusOpen, Body: "第一条"},
		{ID: "a2", Target: document.AnnotationTarget{NodeID: "n_b"}, Status: document.StatusOpen, Body: "第二条"},
		{ID: "a3", Target: document.AnnotationTarget{NodeID: "n_c"}, Status: document.StatusOpen, Body: "第三条"},
		// 已解决的批注不占号。
		{ID: "a4", Target: document.AnnotationTarget{NodeID: "n_a"}, Status: document.StatusResolved, Body: "旧"},
	}
	svg := PageSVG(page, anns, Options{Margin: 0, Annotations: true})
	labels := badgeLabels(svg)
	if len(labels) != 3 {
		t.Fatalf("badges = %v, want three for the three open annotations", labels)
	}
	for i, want := range []string{"1", "2", "3"} {
		if labels[i] != want {
			t.Fatalf("badge %d = %q, want %q (all badges: %v)", i, labels[i], want, labels)
		}
	}
}

// TestSnapshotBadgesSeveralOnOneNode 同一节点多条批注各占一号，彼此错开。
func TestSnapshotBadgesSeveralOnOneNode(t *testing.T) {
	page := &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300},
			Children: []*document.Node{
				{ID: "n_a", Name: "a", Kind: document.KindButton, Rect: document.Rect{X: 10, Y: 10, W: 200, H: 40}},
			}}}
	anns := []document.Annotation{
		{ID: "a1", Target: document.AnnotationTarget{NodeID: "n_a"}, Status: document.StatusOpen},
		{ID: "a2", Target: document.AnnotationTarget{NodeID: "n_a"}, Status: document.StatusOpen},
	}
	svg := PageSVG(page, anns, Options{Margin: 0, Annotations: true})
	labels := badgeLabels(svg)
	if len(labels) != 2 || labels[0] != "1" || labels[1] != "2" {
		t.Fatalf("badges = %v, want 1 and 2", labels)
	}
	// 两个徽标错开展示（x 不同），不叠在一起。
	re := regexp.MustCompile(`<text x="([0-9.]+)" y="[0-9.]+" font-size="10"`)
	xs := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(svg, -1) {
		x, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		xs[fmt.Sprintf("%.1f", x)] = true
	}
	if len(xs) < 2 {
		t.Fatalf("the two badges are drawn at the same place: %v", xs)
	}
}

// TestSnapshotPageLevelAnnotationNumbering 页面级批注接着节点批注的序号往下排。
func TestSnapshotPageLevelAnnotationNumbering(t *testing.T) {
	page := &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300},
			Children: []*document.Node{
				{ID: "n_a", Name: "a", Kind: document.KindText, Rect: document.Rect{X: 10, Y: 10, W: 100, H: 30}},
			}}}
	px, py := 10.0, 10.0
	anns := []document.Annotation{
		{ID: "a1", Target: document.AnnotationTarget{PageID: "p", X: &px, Y: &py}, Status: document.StatusOpen},
		{ID: "a2", Target: document.AnnotationTarget{NodeID: "n_a"}, Status: document.StatusOpen},
	}
	svg := PageSVG(page, anns, Options{Margin: 0, Annotations: true})
	labels := badgeLabels(svg)
	if len(labels) != 2 {
		t.Fatalf("badges = %v, want two", labels)
	}
	if !strings.Contains(strings.Join(labels, ","), "2") {
		t.Fatalf("badges = %v, want the page annotation and the node annotation numbered 1..2", labels)
	}
}

// TestIconSetMatchesDocument render 的图标表与 document.BuiltinIcons 一一对应。
func TestIconSetMatchesDocument(t *testing.T) {
	names := IconNames()
	if len(names) != len(document.BuiltinIcons) {
		t.Fatalf("render has %d icons, document lists %d", len(names), len(document.BuiltinIcons))
	}
	for _, name := range document.BuiltinIcons {
		if !HasIcon(name) {
			t.Fatalf("document lists %q but render has no path for it", name)
		}
	}
	for _, name := range names {
		if !document.IsBuiltinIcon(name) {
			t.Fatalf("render has %q but document does not list it", name)
		}
	}
}
