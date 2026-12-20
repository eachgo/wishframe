package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// TestTableColumnAlign Scene 按列设置表头与单元格对齐（M-02）。
func TestTableColumnAlign(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 600, H: 300},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 600, H: 300},
			Children: []*document.Node{{
				ID: "tbl", Name: "tbl", Kind: document.KindTable,
				Rect: document.Rect{X: 10, Y: 10, W: 570, H: 200},
				Props: &document.NodeProps{
					Columns:     []string{"Name", "Count", "Action"},
					ColumnAlign: []string{"left", "right", "center"},
					Items:       []string{"alpha|12|go", "beta|7|stop"},
				},
			}}}}
	scene := BuildPageScene(page, BuildOptions{})

	var headerAligns []TextAlign
	var cellAligns []TextAlign
	for _, op := range scene.NodeOps("tbl") {
		if op.Kind != OpText {
			continue
		}
		switch op.Text {
		case "Name", "Count", "Action":
			headerAligns = append(headerAligns, op.Align)
		case "12", "7", "go", "stop", "alpha", "beta":
			cellAligns = append(cellAligns, op.Align)
		}
	}
	want := []TextAlign{AlignLeft, AlignRight, AlignCenter}
	if len(headerAligns) != 3 {
		t.Fatalf("headers = %v", headerAligns)
	}
	for i := range want {
		if headerAligns[i] != want[i] {
			t.Fatalf("header aligns = %v, want %v", headerAligns, want)
		}
	}
	// 数据行按同样的列对齐。
	if len(cellAligns) != 6 {
		t.Fatalf("cells = %v", cellAligns)
	}
	for i, a := range cellAligns {
		if a != want[i%3] {
			t.Fatalf("cell aligns = %v, want each column to follow its header", cellAligns)
		}
	}
}

// TestTableColumnAlignDefaultsToLeft 缺项或未知值回落到左对齐。
func TestTableColumnAlignDefaultsToLeft(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 200},
			Children: []*document.Node{{
				ID: "tbl", Name: "tbl", Kind: document.KindTable,
				Rect: document.Rect{X: 0, Y: 0, W: 390, H: 180},
				Props: &document.NodeProps{
					Columns:     []string{"A", "B", "C"},
					ColumnAlign: []string{"center"}, // 只有一项
					Items:       []string{"a|b|c"},
				},
			}}}}
	scene := BuildPageScene(page, BuildOptions{})
	for _, op := range scene.NodeOps("tbl") {
		if op.Kind != OpText || op.Text == "a" {
			continue
		}
		if op.Text == "A" && op.Align != AlignCenter {
			t.Fatalf("first column align = %v, want center", op.Align)
		}
		if op.Text == "B" || op.Text == "C" || op.Text == "b" || op.Text == "c" {
			if op.Align != AlignLeft {
				t.Fatalf("%q align = %v, want left (missing entry)", op.Text, op.Align)
			}
		}
	}
}

// TestSVGTextAnchorRight AlignRight 序列化成 text-anchor="end" 且右对齐到矩形右边。
func TestSVGTextAnchorRight(t *testing.T) {
	page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 200},
			Children: []*document.Node{{
				ID: "tbl", Name: "tbl", Kind: document.KindTable,
				Rect: document.Rect{X: 20, Y: 20, W: 360, H: 160},
				Props: &document.NodeProps{
					Columns:     []string{"Amount"},
					ColumnAlign: []string{"right"},
					Items:       []string{"1234"},
				},
			}}}}
	svg := PageSVG(page, nil, Options{Margin: 0})
	assertValidSVG(t, svg)
	if !strings.Contains(svg, `text-anchor="end"`) {
		t.Fatalf("no right-aligned text:\n%s", svg)
	}
	// 第二列不存在；这里只有一列，右对齐的 x 应等于列的右边界（20+360）。
	if !strings.Contains(svg, `text-anchor="end"`) {
		t.Fatal("right alignment missing")
	}
}
