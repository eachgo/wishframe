package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// TestCanvasFontTierPixels 画布上的字号档位真的改变了墨迹面积（v0.5 #1）。
func TestCanvasFontTierPixels(t *testing.T) {
	render := func(props *document.NodeProps) (int, ui.Rect) {
		r := document.Rect{X: 20, Y: 20, W: 320, H: 80}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 200},
				Children: []*document.Node{{
					ID: "n_kpi", Name: "kpi", Kind: document.KindText, Rect: r, Props: props,
				}}}}
		img, box := renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		region := ui.Rect{X: box.X + float32(r.X), Y: box.Y + float32(r.Y), W: float32(r.W), H: float32(r.H)}
		return inkIn(img, region), region
	}

	small, _ := render(&document.NodeProps{Text: "42%"})
	big, _ := render(&document.NodeProps{Text: "42%", FontSize: document.FontSizeXL})
	if big <= small {
		t.Fatalf("xl text drew %d ink pixels, md drew %d — the tier was ignored", big, small)
	}
}

// TestCanvasTableSelectionPixels 选中行在画布上有可见高亮（v0.5 #2）。
func TestCanvasTableSelectionPixels(t *testing.T) {
	render := func(selected *int) (*ui.Rect, int) {
		r := document.Rect{X: 20, Y: 20, W: 320, H: 160}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 200},
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 400, H: 200},
				Children: []*document.Node{{
					ID: "n_tbl", Name: "tbl", Kind: document.KindTable, Rect: r,
					Props: &document.NodeProps{
						Columns:     []string{"A", "B"},
						Items:       []string{"a1|b1", "a2|b2"},
						SelectedRow: selected,
					},
				}}}}
		img, box := renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		// 第 2 行（index 1）的数据区：表头 26 + 行高 24。
		region := ui.Rect{
			X: box.X + float32(r.X) + 1, Y: box.Y + float32(r.Y) + 26 + 24 + 1,
			W: 100, H: 20,
		}
		return &region, inkIn(img, region)
	}
	_, plain := render(nil)
	row := 1
	_, highlighted := render(&row)
	// 选中行既要换底色，文字也加粗：墨迹量必然不同（这里只锁"确实变了"）。
	if highlighted == plain {
		t.Fatalf("the selected row looks identical to an unselected one (%d ink pixels)", plain)
	}
}

// TestInspectorShowsFontAndTableFields 检查器为新增属性给出编辑控件。
func TestInspectorShowsFontAndTableFields(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	for _, label := range []string{"列宽权重 column_widths", "选中行 selected_row"} {
		if !tt.HasText(label) && !tt.HasText(label+"（逗号分隔）") {
			t.Fatalf("inspector lacks %q: %v", label, tt.Texts())
		}
	}

	// 文本类控件有字号/字重下拉。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("字号 font_size") {
		t.Fatalf("inspector lacks the font size field: %v", tt.Texts())
	}
	if !tt.HasText("字重 font_weight") {
		t.Fatalf("inspector lacks the font weight field: %v", tt.Texts())
	}
}

// TestInspectorFontTierCommit 从检查器改字号会落到文档里，并可撤销。
func TestInspectorFontTierCommit(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	before := mustNodeIn(t, a.ctl, id).Props.FontSize

	if _, err := a.ctl.SetSelectedPropText(propFontSize, document.FontSizeXL); err != nil {
		t.Fatalf("set font size: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.FontSize; got != document.FontSizeXL {
		t.Fatalf("font_size = %q, want xl", got)
	}
	// 非法档位被拒绝，文档不变。
	if _, err := a.ctl.SetSelectedPropText(propFontSize, "huge"); err == nil {
		t.Fatal("an invalid tier was accepted")
	}
	if got := mustNodeIn(t, a.ctl, id).Props.FontSize; got != document.FontSizeXL {
		t.Fatalf("rejected value leaked into the document: %q", got)
	}
	// 撤销回到原值。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.FontSize; got != before {
		t.Fatalf("undo did not restore font_size: %q", got)
	}
}

// TestInspectorTableSelection 选中行通过检查器数值字段提交（-1 = 无）。
func TestInspectorTableSelection(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindTable); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.SetSelectedPropNumber(propSelectedRow, 1); err != nil {
		t.Fatalf("set selected row: %v", err)
	}
	props := mustNodeIn(t, a.ctl, id).Props
	if props.SelectedRow == nil || *props.SelectedRow != 1 {
		t.Fatalf("selected_row = %v", props.SelectedRow)
	}
	// -1 表示清空（而不是"选中第 -1 行"）。
	if _, err := a.ctl.SetSelectedPropNumber(propSelectedRow, -1); err != nil {
		t.Fatalf("clear selected row: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.SelectedRow; got != nil {
		t.Fatalf("selected_row = %v, want nil", got)
	}
}

// intPtr 是测试用的小工具：构造 *int 字面量。
func intPtr(v int) *int { return &v }

// TestTextWeightTiersDistinct 三个字重档在画布上真的不同（medium 不再被压成 normal）。
func TestTextWeightTiersDistinct(t *testing.T) {
	ink := func(props *document.NodeProps) int {
		r := document.Rect{X: 20, Y: 20, W: 240, H: 60}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 300, H: 120},
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 300, H: 120},
				Children: []*document.Node{{
					ID: "n_t", Name: "t", Kind: document.KindText, Rect: r, Props: props,
				}}}}
		img, box := renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		return inkIn(img, ui.Rect{X: box.X + 20, Y: box.Y + 20, W: 240, H: 60})
	}
	normal := ink(&document.NodeProps{Text: "Weight"})
	medium := ink(&document.NodeProps{Text: "Weight", FontWeight: document.FontWeightMedium})
	bold := ink(&document.NodeProps{Text: "Weight", FontWeight: document.FontWeightBold})
	// 只有 bold 必须真的更粗：medium(500) 是否与 normal 不同取决于所在机器的
	// 字体栈——DejaVu / 多数 Linux 默认字体没有 500 档，mygo 会落到最近的可用
	// 字面，于是 medium == normal 是**正确**降级而不是缺陷（CI 上就是这样）。
	// 墨迹只断言单调不减 + bold 严格更粗；档位映射本身由
	// TestSceneWeightTiersAreDistinct 在样式层（与字体无关）守住。
	if normal > medium || medium > bold {
		t.Fatalf("weights are not monotonic: normal=%d medium=%d bold=%d", normal, medium, bold)
	}
	if bold <= normal {
		t.Fatalf("bold is not heavier than normal: normal=%d bold=%d", normal, bold)
	}
}

// TestPlaceholderFollowsFontTier 占位符的文字跟随 font_size（不再写死 11px）。
func TestPlaceholderFollowsFontTier(t *testing.T) {
	ink := func(props *document.NodeProps) int {
		r := document.Rect{X: 20, Y: 20, W: 260, H: 120}
		page := &document.Page{ID: "p", Name: "p", Viewport: document.Viewport{W: 300, H: 200},
			Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
				Rect: document.Rect{W: 300, H: 200},
				Children: []*document.Node{{
					ID: "n_ph", Name: "ph", Kind: document.KindPlaceholder, Rect: r, Props: props,
				}}}}
		img, box := renderCanvas(t, RenderState{
			Page: page, Viewport: IdentityTransform(),
			ComputedRects: document.ComputePageLayout(page),
		})
		return inkIn(img, ui.Rect{X: box.X + 20, Y: box.Y + 20, W: 260, H: 120})
	}
	base := ink(&document.NodeProps{Label: "Chart"})
	large := ink(&document.NodeProps{Label: "Chart", FontSize: document.FontSizeXL})
	if large <= base {
		t.Fatalf("the placeholder label ignored font_size: %d vs %d ink pixels", large, base)
	}
}

// TestSceneWeightTiersAreDistinct 字重档位到 mygo 字重的映射必须严格递增。
//
// 这条测试与字体无关（只看映射函数），因此它才是"medium 不再被压成 normal"
// 的稳定回归守卫；像素层的 TestTextWeightTiersDistinct 只要求 bold 更粗，
// 因为 medium 是否可用取决于运行机器的字体栈。
func TestSceneWeightTiersAreDistinct(t *testing.T) {
	normal := sceneWeight(document.ResolvedFontWeight(&document.NodeProps{}))
	medium := sceneWeight(document.ResolvedFontWeight(&document.NodeProps{
		FontWeight: document.FontWeightMedium}))
	bold := sceneWeight(document.ResolvedFontWeight(&document.NodeProps{
		FontWeight: document.FontWeightBold}))
	if !(normal < medium && medium < bold) {
		t.Fatalf("weight tiers collapsed: normal=%v medium=%v bold=%v", normal, medium, bold)
	}
	// 三个档位都必须命中 mygo 的具名字重，而不是 Quirks 里的零值。
	if normal == 0 || medium == 0 || bold == 0 {
		t.Fatalf("a weight tier mapped to zero: %v %v %v", normal, medium, bold)
	}
}
