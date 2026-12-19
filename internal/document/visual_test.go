package document

import (
	"encoding/json"
	"strings"
	"testing"
)

// ── 文本视觉层级（v0.5 #1） ────────────────────────────────────────────────

// TestFontTierDefaults 省略字号/字重时保持 v0.4 的行为。
func TestFontTierDefaults(t *testing.T) {
	if got := ResolvedFontSize(KindText, &NodeProps{}); got != 13 {
		t.Fatalf("text default size = %g, want 13", got)
	}
	if got := ResolvedFontSize(KindButton, nil); got != 12 {
		t.Fatalf("button default size = %g, want 12", got)
	}
	if got := ResolvedFontWeight(&NodeProps{}); got != 400 {
		t.Fatalf("default weight = %d, want 400", got)
	}
	// 显式档位覆盖默认。
	if got := ResolvedFontSize(KindText, &NodeProps{FontSize: "xl"}); got != 24 {
		t.Fatalf("xl = %g, want 24", got)
	}
	if got := ResolvedFontWeight(&NodeProps{FontWeight: "bold"}); got != 700 {
		t.Fatalf("bold = %d", got)
	}
	// 非法档位不 panic，回落到默认。
	if got := ResolvedFontSize(KindText, &NodeProps{FontSize: "huge"}); got != 13 {
		t.Fatalf("unknown tier = %g", got)
	}
}

// TestFontPropsRoundTrip JSON 往返 + 严格解码 + 按 kind 的合法性。
func TestFontPropsRoundTrip(t *testing.T) {
	raw := `{"text":"KPI 42%","font_size":"xl","font_weight":"bold"}`
	var p NodeProps
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if p.FontSize != "xl" || p.FontWeight != "bold" {
		t.Fatalf("decoded = %+v", p)
	}
	back, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(back), `"font_size":"xl"`) {
		t.Fatalf("encoding lost the tier: %s", back)
	}
	// 旧文档（没有新字段）仍然能解。
	if err := json.Unmarshal([]byte(`{"text":"hi"}`), &p); err != nil {
		t.Fatalf("old props no longer decode: %v", err)
	}
	// 未知字号键拼错 → 严格解码报错。
	if err := json.Unmarshal([]byte(`{"fontSize":"xl"}`), &p); err == nil {
		t.Fatal("a misspelled prop key was accepted")
	}
	// 合法性与 kind 支持。
	if !ValidFontSize("lg") || ValidFontSize("xxl") {
		t.Fatal("ValidFontSize")
	}
	if !KindSupportsProp(KindText, PropFontSize) || !KindSupportsProp(KindCard, PropFontWeight) {
		t.Fatal("text/card should accept the font props")
	}
	if KindSupportsProp(KindTable, PropFontSize) {
		t.Fatal("table should not accept font_size")
	}
	if !KnownProp(PropFontSize) || !KnownProp(PropColumnWidths) {
		t.Fatal("new props must be in the catalog")
	}
}

// TestTextOverflowUsesFontTier 字号档位参与行高估算：放大后同样的文案装不下。
func TestTextOverflowUsesFontTier(t *testing.T) {
	mk := func(size string) *Page {
		return &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
			Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
				Rect: Rect{W: 400, H: 300},
				Children: []*Node{{
					ID: "n_kpi", Name: "kpi", Kind: KindText,
					Rect:  Rect{X: 0, Y: 0, W: 200, H: 40},
					Props: &NodeProps{Text: strings.Repeat("指标数值 ", 6), FontSize: size},
				}}}}
	}
	small := CheckPage(mk("md"))
	large := CheckPage(mk("xl"))
	if small.Counts[IssueTextOverflow] > 0 {
		t.Fatalf("md text should fit: %+v", small.Issues)
	}
	if large.Counts[IssueTextOverflow] == 0 {
		t.Fatal("xl text should no longer fit in the same box")
	}
}

// ── 表格列宽与选中行（v0.5 #2） ────────────────────────────────────────────

// TestTableColumnWidths 权重分配、等宽回落与"加起来正好等于总宽"。
func TestTableColumnWidths(t *testing.T) {
	eq := TableColumnWidths(300, 3, nil)
	for i, w := range eq {
		if w != 100 {
			t.Fatalf("equal column %d = %g", i, w)
		}
	}
	weighted := TableColumnWidths(600, 3, []float64{3, 1, 2})
	want := []float64{300, 100, 200}
	for i := range want {
		if weighted[i] != want[i] {
			t.Fatalf("weighted = %v, want %v", weighted, want)
		}
	}
	// 长度不匹配 / 含非正数 → 等宽。
	for _, bad := range [][]float64{{1, 2}, {1, 0, 1}, {-1, 1, 1}} {
		got := TableColumnWidths(300, 3, bad)
		if got[0] != 100 || got[1] != 100 || got[2] != 100 {
			t.Fatalf("weights %v = %v, want equal", bad, got)
		}
	}
	// 舍入误差被最后一列吸收。
	sum := 0.0
	for _, w := range TableColumnWidths(100, 3, []float64{1, 1, 1}) {
		sum += w
	}
	if sum < 99.999 || sum > 100.001 {
		t.Fatalf("columns sum to %g, want 100", sum)
	}
}

// TestTableSelectedRow 选中行解析：nil/-1 越界都是"没有选中"，第 0 行能表达。
func TestTableSelectedRow(t *testing.T) {
	if got := TableSelectedRow(nil, 3); got != -1 {
		t.Fatalf("nil props = %d", got)
	}
	minusOne := -1
	if got := TableSelectedRow(&NodeProps{SelectedRow: &minusOne}, 3); got != -1 {
		t.Fatalf("-1 = %d", got)
	}
	zero := 0
	if got := TableSelectedRow(&NodeProps{SelectedRow: &zero}, 3); got != 0 {
		t.Fatalf("row 0 = %d (must be expressible)", got)
	}
	out := 9
	if got := TableSelectedRow(&NodeProps{SelectedRow: &out}, 3); got != -1 {
		t.Fatalf("out of range = %d", got)
	}
}

// TestTableCellChecksUseColumnWidths 逐格检查按实际列宽：窄列报、宽列不报。
func TestTableCellChecksUseColumnWidths(t *testing.T) {
	const longModel = "sensevoice-small-v2"
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 620, H: 300},
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 620, H: 300},
			Children: []*Node{{
				ID: "n_tbl", Name: "models", Kind: KindTable,
				Rect: Rect{W: 600, H: 200},
				Props: &NodeProps{
					Columns:      []string{"文件", "模型"},
					ColumnWidths: []float64{3, 1}, // 450 / 150
					Items:        []string{"a.wav|" + longModel},
				},
			}}}}
	// 列宽 450：模型名放得下。
	if r := CheckPage(page); r.Counts[IssueTextOverflow] > 0 {
		t.Fatalf("the wide column should fit: %+v", r.Issues)
	}
	// 收窄那一列：必须报，且指出是第 2 列。
	page.Root.Children[0].Props.ColumnWidths = []float64{1, 3} // 150 / 450
	props := page.Root.Children[0].Props
	props.Items = []string{longModel + strings.Repeat("x", 40) + "|ok"}
	r := CheckPage(page)
	var hit *Issue
	for i := range r.Issues {
		if r.Issues[i].Kind == IssueTextOverflow {
			hit = &r.Issues[i]
		}
	}
	if hit == nil {
		t.Fatal("an over-wide cell in the narrow column was not reported")
	}
	if !strings.Contains(hit.Message, "第 1 行第 1 列") {
		t.Fatalf("message = %q", hit.Message)
	}
}

// TestNewPropsAreOptionalForOldDocuments 旧 .wfp 里的 props 不含新字段时仍然合法。
func TestNewPropsAreOptionalForOldDocuments(t *testing.T) {
	page := Page{
		ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 400, H: 300},
			Children: []*Node{
				{ID: "n_t", Name: "t", Kind: KindText, Rect: Rect{W: 100, H: 20},
					Props: &NodeProps{Text: "hi"}},
				{ID: "n_tbl", Name: "tbl", Kind: KindTable, Rect: Rect{W: 200, H: 100},
					Props: &NodeProps{Columns: []string{"A"}, Items: []string{"x"}}},
			},
		},
	}
	doc := NewDocument("old")
	doc.Pages = []Page{page}
	if err := doc.Validate(); err != nil {
		t.Fatalf("an old-style document no longer validates: %v", err)
	}
	// 序列化时不写空的新字段（保持旧文件形状）。
	data, err := json.Marshal(doc.Pages[0].Root.Children[0].Props)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"font_size", "font_weight", "column_widths", "selected_row"} {
		if strings.Contains(string(data), key) {
			t.Fatalf("%q was written although unset: %s", key, data)
		}
	}
}

// intPtrDoc 是测试用的小工具：构造 *int 字面量。
func intPtrDoc(v int) *int { return &v }
