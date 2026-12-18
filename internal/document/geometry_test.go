package document

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// 页面体检的四类检测与文本宽度估算。

func TestCheckOverlapsAndFloatingExclusion(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 600, H: 400},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindContainer, Rect: Rect{X: 10, Y: 10, W: 200, H: 100}},
			{ID: "b", Name: "b", Kind: KindButton, Rect: Rect{X: 100, Y: 60, W: 100, H: 80}},
			// overlay 浮层压在 a 上不算"重叠"。
			{ID: "dock", Name: "dock", Kind: KindCard, Rect: Rect{X: 20, Y: 20, W: 100, H: 40},
				Placement: &PlacementSpec{Position: PlacementOverlay, Anchor: AnchorBottomCenter}},
			// 百分比定位同样视为浮动。
			{ID: "pct", Name: "pct", Kind: KindCard, Rect: Rect{X: 10, Y: 10, W: 100, H: 40},
				Placement: &PlacementSpec{WPct: f64(20), HPct: f64(10)}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 600, H: 400}, Root: root}
	report := CheckPage(page)

	if report.Counts[IssueOverlaps] != 1 {
		t.Fatalf("overlaps = %d, want 1 (a∩b only): %+v", report.Counts[IssueOverlaps], report.Issues)
	}
	var overlap Issue
	for _, is := range report.Issues {
		if is.Kind == IssueOverlaps {
			overlap = is
		}
	}
	if overlap.NodeID != "a" || overlap.Pair != "b" {
		t.Fatalf("overlap pair = %s/%s", overlap.NodeID, overlap.Pair)
	}
	// a=(10,10,200,100) 与 b=(100,60,100,80) 的交集 = 100 x 50 = 5000。
	if overlap.Area != 5000 {
		t.Fatalf("overlap area = %g, want 5000", overlap.Area)
	}
}

func TestCheckOutOfParentAndViewport(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 300},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			// 完全在内：干净。
			{ID: "ok", Name: "ok", Kind: KindButton, Rect: Rect{X: 10, Y: 10, W: 100, H: 40}},
			// 超出父容器右边 50、下边 20 → 70。
			{ID: "spill", Name: "spill", Kind: KindText, Rect: Rect{X: 350, Y: 280, W: 100, H: 40}},
			// 也超出视口（视口只有 400x300）。
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300}, Root: root}
	report := CheckPage(page)

	var parent, viewport *Issue
	for i := range report.Issues {
		switch report.Issues[i].Kind {
		case IssueOutOfParent:
			parent = &report.Issues[i]
		case IssueOutOfViewport:
			viewport = &report.Issues[i]
		}
	}
	if parent == nil || parent.NodeID != "spill" {
		t.Fatalf("out_of_parent missing: %+v", report.Issues)
	}
	if parent.Overflow != 70 {
		t.Fatalf("out_of_parent overflow = %g, want 70", parent.Overflow)
	}
	if viewport == nil || viewport.NodeID != "spill" {
		t.Fatalf("out_of_viewport missing: %+v", report.Issues)
	}
	if viewport.Overflow != 70 {
		t.Fatalf("out_of_viewport overflow = %g, want 70", viewport.Overflow)
	}
}

func TestCheckTextOverflow(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 800, H: 600},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			// 单行按钮：中文 6 字 × 12px = 72px，可用 100-12=88 → 放得下。
			{ID: "btn_ok", Name: "btn_ok", Kind: KindButton, Rect: Rect{X: 10, Y: 10, W: 100, H: 32},
				Props: &NodeProps{Label: "保存更改"}},
			// 按钮放不下：20 个中文 × 12 = 240px，可用 60-12=48。
			{ID: "btn_over", Name: "btn_over", Kind: KindButton, Rect: Rect{X: 10, Y: 50, W: 60, H: 32},
				Props: &NodeProps{Label: "这是一个非常长的按钮文案需要被裁剪"}},
			// 表格：3 列挤在 150px 里，列头放不下；且 5 行数据只显示得下 2 行。
			{ID: "tbl", Name: "tbl", Kind: KindTable, Rect: Rect{X: 10, Y: 100, W: 150, H: 80},
				Props: &NodeProps{
					Columns: []string{"Column Name", "Status", "Updated"},
					Items:   []string{"row1", "row2", "row3", "row4", "row5"},
				}},
			// 文本：窄框 + 长文本，需要多行但高度不够。
			{ID: "txt", Name: "txt", Kind: KindText, Rect: Rect{X: 200, Y: 10, W: 60, H: 20},
				Props: &NodeProps{Text: "这是一段会折成很多行但容器只有一行的文本"}},
			// 分段：三个档位挤在 90px 里。
			{ID: "seg", Name: "seg", Kind: KindSegmented, Rect: Rect{X: 200, Y: 50, W: 90, H: 32},
				Props: &NodeProps{Items: []string{"Comfort", "Sport", "Eco"}}},
			// 列表：5 项只有 2 行高。
			{ID: "lst", Name: "lst", Kind: KindList, Rect: Rect{X: 400, Y: 10, W: 200, H: 50},
				Props: &NodeProps{Items: []string{"a", "b", "c", "d", "e"}}},
			// 面包屑：三级放不下。
			{ID: "crumb", Name: "crumb", Kind: KindBreadcrumb, Rect: Rect{X: 400, Y: 70, W: 80, H: 24},
				Props: &NodeProps{Items: []string{"Home", "Workspace", "Detail"}}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 800, H: 600}, Root: root}
	report := CheckPage(page)

	byNode := map[string][]Issue{}
	for _, is := range report.Issues {
		if is.Kind == IssueTextOverflow {
			byNode[is.NodeID] = append(byNode[is.NodeID], is)
		}
	}
	if len(byNode["btn_ok"]) != 0 {
		t.Errorf("short button flagged: %+v", byNode["btn_ok"])
	}
	for _, id := range []string{"btn_over", "tbl", "txt", "seg", "lst", "crumb"} {
		if len(byNode[id]) == 0 {
			t.Errorf("node %q has no text_overflow issue", id)
		}
	}
	// 每条都要带可读的中文说明与 node_id。
	for _, is := range report.Issues {
		if is.NodeID == "" || is.Message == "" {
			t.Errorf("issue lacks node_id or message: %+v", is)
		}
		if is.Severity != SeverityWarning && is.Severity != SeverityError && is.Severity != SeverityInfo {
			t.Errorf("issue has odd severity %q", is.Severity)
		}
	}
}

func TestTextWidthMetrics(t *testing.T) {
	// 全角 1em、拉丁 0.55em、空格 0.28em。
	if got := TextWidthPx("温控面板", 10); got != 40 {
		t.Fatalf("CJK width = %g, want 40", got)
	}
	if got := TextWidthPx("abcd", 10); got != 22 {
		t.Fatalf("latin width = %g, want 22", got)
	}
	if got := TextWidthPx(" ", 10); math.Abs(got-2.8) > 1e-9 {
		t.Fatalf("space width = %g, want 2.8", got)
	}
	// 折行：30px 宽、10px 字号，6 个中文 → 2 行。
	if lines := TextLines("温控面板测试", 10, 30); lines != 2 {
		t.Fatalf("lines = %d, want 2", lines)
	}
	// 显式换行符至少多一行。
	if lines := TextLines("a\nb", 10, 100); lines != 2 {
		t.Fatalf("explicit newline lines = %d, want 2", lines)
	}
}

func TestCheckCleanPage(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 300},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindButton, Rect: Rect{X: 10, Y: 10, W: 120, H: 32},
				Props: &NodeProps{Label: "Save"}},
			{ID: "b", Name: "b", Kind: KindButton, Rect: Rect{X: 10, Y: 60, W: 120, H: 32},
				Props: &NodeProps{Label: "Cancel"}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300}, Root: root}
	report := CheckPage(page)
	if !report.IsClean() {
		t.Fatalf("clean page reported %+v", report.Issues)
	}
	if report.Errors != 0 || report.Warnings != 0 {
		t.Fatalf("counts = %d/%d", report.Errors, report.Warnings)
	}
	// nil 页面不 panic。
	if r := CheckPage(nil); !r.IsClean() {
		t.Fatalf("nil page = %+v", r)
	}
}

func TestCheckUsesComputedLayout(t *testing.T) {
	// 声明位置不重叠，但 row 布局把它们放重叠？——这里验证体检读的是计算后的坐标：
	// 两个子项声明在 (0,0) 完全重叠，但 row 把它们排开，因此不该报重叠。
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 100},
		Layout: &Layout{Mode: LayoutRow, Gap: 10},
		Children: []*Node{
			{ID: "a", Name: "a", Kind: KindButton, Rect: Rect{X: 0, Y: 0, W: 100, H: 40}},
			{ID: "b", Name: "b", Kind: KindButton, Rect: Rect{X: 0, Y: 0, W: 100, H: 40}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 100}, Root: root}
	report := CheckPage(page)
	if report.Counts[IssueOverlaps] != 0 {
		t.Fatalf("layout-separated nodes reported as overlapping: %+v", report.Issues)
	}
	// 反过来：声明在内、但自由布局里被推到父容器外面的子节点必须报出来。
	root2 := &Node{ID: "r2", Name: "r2", Kind: KindContainer,
		Rect:   Rect{W: 200, H: 100},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			{ID: "wide", Name: "wide", Kind: KindButton, Rect: Rect{X: 150, Y: 0, W: 100, H: 40}},
		}}
	page2 := &Page{ID: "p2", Name: "p2", Viewport: Viewport{W: 200, H: 100}, Root: root2}
	report2 := CheckPage(page2)
	if report2.Counts[IssueOutOfParent] == 0 {
		t.Fatalf("a child hanging out of its parent should be reported: %+v", report2.Issues)
	}
	if !strings.Contains(report2.Issues[0].Message, "超出") {
		t.Fatalf("message = %q", report2.Issues[0].Message)
	}
}

// TestCheckIconOnlyButtonSkipsLabel icon_only 的按钮不画文案，不该报文字溢出。
func TestCheckIconOnlyButtonSkipsLabel(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 400, H: 300},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			// 极长 label + icon_only：宽度放不下，但因为不画文案所以不算问题。
			{ID: "icon_btn", Name: "icon_btn", Kind: KindButton,
				Rect:  Rect{X: 10, Y: 10, W: 40, H: 32},
				Props: &NodeProps{Label: "这是一个非常长的按钮文案", Icon: "check", Arrange: ArrangeIconOnly}},
			// 同一段文案、text_only：必须报。
			{ID: "text_btn", Name: "text_btn", Kind: KindButton,
				Rect:  Rect{X: 10, Y: 60, W: 40, H: 32},
				Props: &NodeProps{Label: "这是一个非常长的按钮文案"}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300}, Root: root}
	report := CheckPage(page)

	var iconHits, textHits int
	for _, is := range report.Issues {
		if is.Kind != IssueTextOverflow {
			continue
		}
		switch is.NodeID {
		case "icon_btn":
			iconHits++
		case "text_btn":
			textHits++
		}
	}
	if iconHits != 0 {
		t.Fatalf("icon_only button reported %d text issues", iconHits)
	}
	if textHits == 0 {
		t.Fatal("text_only button with the same label was not flagged")
	}
}

// TestCheckCaptionCollision 容器的标题带被直接子节点压住时要报出来，并给出留白。
func TestCheckCaptionCollision(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect:   Rect{W: 600, H: 400},
		Layout: &Layout{Mode: LayoutFree},
		Children: []*Node{
			// 卡片：标题带 = min(26, 0.3*200) = 26，子节点从 y=10 开始 → 压住 16px。
			{ID: "card", Name: "card", Kind: KindCard, Rect: Rect{X: 20, Y: 20, W: 300, H: 200},
				Props: &NodeProps{Label: "Detail"},
				Children: []*Node{
					{ID: "clash", Name: "clash", Kind: KindText, Rect: Rect{X: 30, Y: 30, W: 200, H: 20}},
				}},
			// 标题带下方留够空白的卡片：干净。
			{ID: "ok_card", Name: "ok_card", Kind: KindCard, Rect: Rect{X: 340, Y: 20, W: 240, H: 200},
				Props: &NodeProps{Label: "Clean"},
				Children: []*Node{
					{ID: "below", Name: "below", Kind: KindText, Rect: Rect{X: 350, Y: 60, W: 200, H: 20}},
				}},
			// modal 一定有标题栏（28px），子节点压住它。
			{ID: "modal", Name: "modal", Kind: KindModal, Rect: Rect{X: 20, Y: 240, W: 300, H: 140},
				Props: &NodeProps{Label: "Confirm"}, Children: []*Node{
					{ID: "m_child", Name: "m_child", Kind: KindButton, Rect: Rect{X: 30, Y: 250, W: 100, H: 30}},
				}},
		}}
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 600, H: 400}, Root: root}
	report := CheckPage(page)

	hits := map[string]Issue{}
	for _, is := range report.Issues {
		if is.Kind == IssueCaptionCollision {
			hits[is.NodeID] = is
		}
	}
	clash, ok := hits["clash"]
	if !ok {
		t.Fatalf("no caption_collision for the card child: %+v", report.Issues)
	}
	// 子项 y=30..50，标题带 20..46 → 压进 16px。
	if clash.Overflow != 16 {
		t.Fatalf("intrusion = %g, want 16", clash.Overflow)
	}
	if clash.Pair != "card" {
		t.Fatalf("pair = %q, want the container", clash.Pair)
	}
	if !strings.Contains(clash.Message, "顶部留白") || !strings.Contains(clash.Detail, "needed_top_padding=16") {
		t.Fatalf("message/detail = %q / %q", clash.Message, clash.Detail)
	}
	if _, ok := hits["below"]; ok {
		t.Fatal("a child below the caption band was flagged")
	}
	if _, ok := hits["m_child"]; !ok {
		t.Fatal("modal caption band collision was missed")
	}
}

// TestCaptionHeightMatchesRenderer 标题带高度只在真有标题带时非零。
func TestCaptionHeightMatchesRenderer(t *testing.T) {
	// card：0.3*200 = 60 → min(26, 60) = 26。
	card := &Node{ID: "c", Name: "c", Kind: KindCard, Rect: Rect{W: 300, H: 200},
		Props: &NodeProps{Label: "x"}}
	if got := CaptionHeight(card); got != 26 {
		t.Fatalf("card caption height = %g, want 26", got)
	}
	// 很矮的 card：0.3*20 = 6 < 8 → 不画标题带。
	short := &Node{ID: "s", Name: "s", Kind: KindCard, Rect: Rect{W: 300, H: 20},
		Props: &NodeProps{Label: "x"}}
	if got := CaptionHeight(short); got != 0 {
		t.Fatalf("short card caption height = %g, want 0", got)
	}
	// modal：min(28, h)。
	modal := &Node{ID: "m", Name: "m", Kind: KindModal, Rect: Rect{W: 300, H: 200}}
	if got := CaptionHeight(modal); got != 28 {
		t.Fatalf("modal caption height = %g, want 28", got)
	}
	// 其它 kind 没有标题带。
	if got := CaptionHeight(&Node{ID: "t", Name: "t", Kind: KindText, Rect: Rect{H: 100}}); got != 0 {
		t.Fatalf("text caption height = %g, want 0", got)
	}
	if got := CaptionHeight(nil); got != 0 {
		t.Fatalf("nil caption height = %g", got)
	}
}

// TestTableRowCells 表格行用 "|" 分隔单元格，没有分隔符时保持单列。
func TestTableRowCells(t *testing.T) {
	got := TableRowCells("v2.4.1|已发布|张三|查看", 4)
	want := []string{"v2.4.1", "已发布", "张三", "查看"}
	if len(got) != len(want) {
		t.Fatalf("cells = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cell %d = %q, want %q", i, got[i], want[i])
		}
	}
	// 没有分隔符：整行只占第一列（旧写法）。
	if got := TableRowCells("only one column", 3); len(got) != 1 || got[0] != "only one column" {
		t.Fatalf("single cell = %v", got)
	}
	// 单元格两侧空白被裁掉；超出的单元格丢弃。
	if got := TableRowCells(" a | b | c | d ", 3); len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("trim/clip = %v", got)
	}
	// 列数非法时不崩。
	if got := TableRowCells("a|b", 0); got != nil {
		t.Fatalf("zero columns = %v", got)
	}
}

// TestCheckSetUnmarshalToleratesSingleReport 解码层同时吃两种返回形态：
// 按页分组的 CheckSet，以及只有一页时的 CheckReport。
func TestCheckSetUnmarshalToleratesSingleReport(t *testing.T) {
	single := `{"revision":7,"page_id":"p_a","page_name":"a","viewport":{"w":100,"h":100},
		"issues":[{"kind":"out_of_viewport","severity":"warning","node_id":"n1","message":"m"}],
		"counts":{"out_of_viewport":1},"errors":0,"warnings":1}`
	var set CheckSet
	if err := json.Unmarshal([]byte(single), &set); err != nil {
		t.Fatalf("single report: %v", err)
	}
	if set.Revision != 7 || len(set.Pages) != 1 || set.Pages[0].PageID != "p_a" {
		t.Fatalf("wrapped = %+v", set)
	}
	if set.Warnings != 1 || set.Errors != 0 {
		t.Fatalf("aggregates = errors %d warnings %d", set.Errors, set.Warnings)
	}
	if set.Pages[0].Counts[IssueOutOfViewport] != 1 {
		t.Fatalf("counts lost: %v", set.Pages[0].Counts)
	}

	// 本来就是集合：原样解出，不重复包裹。
	grouped := `{"revision":9,"pages":[{"page_id":"p_a","issues":[],"counts":{}},
		{"page_id":"p_b","issues":[],"counts":{}}],"errors":0,"warnings":0}`
	var two CheckSet
	if err := json.Unmarshal([]byte(grouped), &two); err != nil {
		t.Fatalf("grouped: %v", err)
	}
	if len(two.Pages) != 2 || two.Pages[1].PageID != "p_b" || two.Revision != 9 {
		t.Fatalf("grouped = %+v", two)
	}

	// 空集合：pages 保持空切片（不是 nil），输出永远是 [] 而不是 null。
	var empty CheckSet
	if err := json.Unmarshal([]byte(`{"revision":1,"pages":[]}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Pages == nil {
		t.Fatal("pages decoded as nil, want an empty slice")
	}

	// 往返：编码回来仍是 CheckSet 形态。
	raw, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"pages"`) {
		t.Fatalf("re-encoded set has no pages: %s", raw)
	}
	if err := json.Unmarshal([]byte(`not json`), &set); err == nil {
		t.Fatal("garbage decoded without an error")
	}
}
