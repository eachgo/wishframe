package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// visualPage 搭一页：大字 KPI + 一张带列宽/选中行的表。
func visualPage(props *document.NodeProps, table *document.NodeProps) *document.Page {
	return &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 800, H: 600},
			Children: []*document.Node{
				{ID: "n_kpi", Name: "kpi", Kind: document.KindText,
					Rect: document.Rect{X: 20, Y: 20, W: 300, H: 60}, Props: props},
				{ID: "n_tbl", Name: "orders", Kind: document.KindTable,
					Rect: document.Rect{X: 20, Y: 100, W: 600, H: 220}, Props: table},
			}},
	}
}

// TestSnapshotFontTier SVG 里真的用了档位对应的字号与字重（v0.5 #1）。
func TestSnapshotFontTier(t *testing.T) {
	small := PageSVG(visualPage(&document.NodeProps{Text: "42%"}, nil), nil, Options{Margin: 0})
	if !strings.Contains(small, `font-size="13"`) {
		t.Fatalf("default text should stay 13px:\n%s", small)
	}
	big := PageSVG(visualPage(&document.NodeProps{
		Text: "42%", FontSize: document.FontSizeXL, FontWeight: document.FontWeightBold,
	}, nil), nil, Options{Margin: 0})
	if !strings.Contains(big, `font-size="24"`) {
		t.Fatalf("xl text should be 24px:\n%s", big)
	}
	if !strings.Contains(big, `font-weight="700"`) {
		t.Fatalf("bold text should be 700:\n%s", big)
	}
	// 字号变大后折行更早，行数不少于小字号（这里只锁"确实变了"）。
	if big == small {
		t.Fatal("the snapshot ignored font_size")
	}
}

// TestSnapshotTableColumnWidthsAndRows 列宽权重、斑马纹与选中行（v0.5 #2）。
func TestSnapshotTableColumnWidthsAndRows(t *testing.T) {
	table := &document.NodeProps{
		Columns:      []string{"文件", "大小", "模型"},
		ColumnWidths: []float64{3, 1, 2},
		Items:        []string{"a.wav|12 MB|x", "b.mp3|3 MB|y", "c.mp4|9 MB|z"},
	}
	svg := PageSVG(visualPage(nil, table), nil, Options{Margin: 0})

	// 列头 x 坐标按权重排开：600 * 3/6 = 300、*1/6 = 100。
	for _, want := range []string{`x="326"`, `x="426"`} {
		if !strings.Contains(svg, want) {
			t.Fatalf("weighted header position %s missing:\n%s", want, svg)
		}
	}
	// 奇偶斑马纹：第 2 行（index 1）有淡底。
	if !strings.Contains(svg, colRowStripe) {
		t.Fatal("no zebra stripe on odd rows")
	}
	// 没有选中行时不该出现选中底色。
	if strings.Contains(svg, colRowSelected) {
		t.Fatal("a selection band appeared without selected_row")
	}

	// 选中第 0 行：出现选中底色，且斑马纹仍在（第 2 行）。
	row := 0
	table.SelectedRow = &row
	svg = PageSVG(visualPage(nil, table), nil, Options{Margin: 0})
	if !strings.Contains(svg, colRowSelected) {
		t.Fatal("selected_row=0 did not highlight anything")
	}
	if !strings.Contains(svg, colRowStripe) {
		t.Fatal("the zebra stripe disappeared when a row was selected")
	}
}

// TestSnapshotTableColumnWidthsFallBack 列宽长度不匹配时退回等宽。
func TestSnapshotTableColumnWidthsFallBack(t *testing.T) {
	table := &document.NodeProps{
		Columns:      []string{"A", "B"},
		ColumnWidths: []float64{1, 1, 1, 1}, // 4 个权重配 2 列 → 等宽
		Items:        []string{"x|y"},
	}
	svg := PageSVG(visualPage(nil, table), nil, Options{Margin: 0})
	// 600/2 = 300 → 第二列从 x=326 起。
	if !strings.Contains(svg, `x="326"`) {
		t.Fatalf("equal-width fallback missing:\n%s", svg)
	}
}
