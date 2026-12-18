package document

import (
	"strings"
	"testing"
)

// ── 表格单元格逐格比较（P0 #1） ─────────────────────────────────────────────

// TestTableCellsCheckedPerColumn 五列表里常规中英混排的行不报错；
// 只有真的超出**那一列**的单元格才报，并指出行列。
func TestTableCellsCheckedPerColumn(t *testing.T) {
	page := &Page{
		ID: "p", Name: "p", Viewport: Viewport{W: 760, H: 600},
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 760, H: 600},
			Children: []*Node{{
				ID: "n_tbl", Name: "models", Kind: KindTable,
				Rect: Rect{X: 0, Y: 0, W: 750, H: 300},
				Props: &NodeProps{
					Columns: []string{"文件", "大小", "模型", "语言", "操作"},
					Items: []string{
						"meeting-2024-11-03.wav|12.4 MB|sensevoice-small|zh-CN|播放",
						"standup-2024-11-04.mp3|3.1 MB|whisper-large-v3|en-US|下载",
					},
				},
			}}},
	}
	report := CheckPage(page)
	for _, issue := range report.Issues {
		if issue.Kind == IssueTextOverflow {
			t.Fatalf("a regular 5-column row was reported: %s", issue.Message)
		}
	}

	// 单格真的超宽：报出所在行列与列头。
	page.Root.Children[0].Props.Items = []string{
		"a.wav|1 MB|" + strings.Repeat("x", 40) + "|zh|播放",
	}
	report = CheckPage(page)
	var hit *Issue
	for i := range report.Issues {
		if report.Issues[i].Kind == IssueTextOverflow {
			hit = &report.Issues[i]
		}
	}
	if hit == nil {
		t.Fatal("an over-wide cell was not reported")
	}
	if !strings.Contains(hit.Message, "第 1 行第 3 列") || !strings.Contains(hit.Message, "模型") {
		t.Fatalf("message = %q, want the row, column and header", hit.Message)
	}
	if !strings.Contains(hit.Detail, "col=3") || !strings.Contains(hit.Detail, "header=\"模型\"") {
		t.Fatalf("detail = %q", hit.Detail)
	}
}

// TestTableCellsWithoutSeparator 没有 | 的老写法仍然按单列检查。
func TestTableCellsWithoutSeparator(t *testing.T) {
	page := &Page{
		ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect: Rect{W: 400, H: 300},
			Children: []*Node{{
				ID: "n_tbl", Name: "tbl", Kind: KindTable,
				Rect:  Rect{W: 380, H: 200},
				Props: &NodeProps{Columns: []string{"A"}, Items: []string{"short"}},
			}}},
	}
	if r := CheckPage(page); !r.IsClean() {
		t.Fatalf("a short single-column row was reported: %+v", r.Issues)
	}
}

// ── 未知图标的警告（P1 #5a） ───────────────────────────────────────────────

// TestUnknownIconWarning 图标名不在内置清单里 → unknown_icon 警告；内置名不报。
func TestUnknownIconWarning(t *testing.T) {
	mk := func(icon string) *Page {
		return &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
			Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
				Rect: Rect{W: 400, H: 300},
				Children: []*Node{{
					ID: "n_btn", Name: "save", Kind: KindButton,
					Rect:  Rect{X: 10, Y: 10, W: 120, H: 32},
					Props: &NodeProps{Icon: icon, Arrange: ArrangeIconOnly},
				}}}}
	}
	bad := CheckPage(mk("sparkles"))
	found := false
	for _, issue := range bad.Issues {
		if issue.Kind == IssueUnknownIcon && issue.NodeID == "n_btn" {
			found = true
			if !strings.Contains(issue.Message, "sparkles") {
				t.Fatalf("message = %q", issue.Message)
			}
			if !strings.Contains(issue.Detail, "known=") {
				t.Fatalf("detail should list the known names: %q", issue.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("unknown icon not reported: %+v", bad.Issues)
	}
	if good := CheckPage(mk("check")); good.Counts[IssueUnknownIcon] > 0 {
		t.Fatalf("a built-in icon was reported: %+v", good.Issues)
	}
}

// TestBuiltinIconListMatchesRender render 的图标表与 document.BuiltinIcons 必须一致
// （见 internal/render 的同名测试，这里只锁住清单本身的形状）。
func TestBuiltinIconListShape(t *testing.T) {
	if len(BuiltinIcons) != 20 {
		t.Fatalf("BuiltinIcons = %d, want 20", len(BuiltinIcons))
	}
	seen := map[string]bool{}
	for _, name := range BuiltinIcons {
		if seen[name] {
			t.Fatalf("duplicate icon name %q", name)
		}
		seen[name] = true
		if !IsBuiltinIcon(name) {
			t.Fatalf("%q is not found by IsBuiltinIcon", name)
		}
	}
	if IsBuiltinIcon("nope") {
		t.Fatal("IsBuiltinIcon accepted an unknown name")
	}
}

// ── 中英混排折行（P1 #4） ──────────────────────────────────────────────────

// TestWrapLinesKeepsWordsWhole ASCII 标识符整体换行，不被从中间劈开。
func TestWrapLinesKeepsWordsWhole(t *testing.T) {
	const size = 12.0
	lines := WrapLines("模型 sensevoice-small 已加载", size, 150)
	for _, ln := range lines {
		if strings.HasSuffix(ln, "sense") || strings.HasPrefix(ln, "voice-small") {
			t.Fatalf("the identifier was split: %q", lines)
		}
	}
	// 标识符必须完整地出现在某一行里。
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "sensevoice-small") {
		t.Fatalf("the identifier was broken across lines: %q", lines)
	}
	// 每行都不超宽（除了单个字符比整行还宽的病态情况）。
	for _, ln := range lines {
		if w := TextWidthPx(ln, size); w > 150+0.5 {
			t.Fatalf("line %q is %.0f px wide, over the 150 limit", ln, w)
		}
	}
}

// TestWrapLinesSplitsOverlongWords 比整行还宽的词仍按字符切，不会溢出。
func TestWrapLinesSplitsOverlongWords(t *testing.T) {
	long := strings.Repeat("a", 60)
	lines := WrapLines(long, 12, 100)
	if len(lines) < 2 {
		t.Fatalf("an overlong word was not split: %q", lines)
	}
	for _, ln := range lines {
		if w := TextWidthPx(ln, 12); w > 100+0.5 {
			t.Fatalf("line %q is %.0f px wide", ln, w)
		}
	}
}

// TestTextLinesMatchesWrapLines 体检的行数估算与折行结果必须一致。
func TestTextLinesMatchesWrapLines(t *testing.T) {
	for _, tc := range []struct {
		text  string
		size  float64
		width float64
	}{
		{"模型 sensevoice-small 已加载，whisper-large-v3 备用", 12, 200},
		{"这是一段很长的中文说明文字，必须自动换行否则会横向溢出", 13, 150},
		{"line one\nline two\nline three", 12, 400},
		{"短", 12, 200},
	} {
		want := len(WrapLines(tc.text, tc.size, tc.width))
		if got := TextLines(tc.text, tc.size, tc.width); got != want {
			t.Fatalf("TextLines(%q) = %d, WrapLines gives %d", tc.text, got, want)
		}
	}
}

// ── 状态明细（P1 #5b） ─────────────────────────────────────────────────────

// TestStateSummaries 状态明细带名称、覆盖文案、visible 白名单与激活标记。
func TestStateSummaries(t *testing.T) {
	states := []NodeState{
		{Name: "empty", Text: "暂无数据", Visible: []string{"n_a"}},
		{Name: "loading"},
	}
	out := StateSummaries(states, "empty")
	if len(out) != 2 {
		t.Fatalf("summaries = %d", len(out))
	}
	if out[0].Name != "empty" || out[0].Text != "暂无数据" || !out[0].Active {
		t.Fatalf("first = %+v", out[0])
	}
	if len(out[0].Visible) != 1 || out[0].Visible[0] != "n_a" {
		t.Fatalf("visible whitelist lost: %+v", out[0])
	}
	if out[1].Active {
		t.Fatalf("second should not be active: %+v", out[1])
	}
	if StateSummaries(nil, "") != nil {
		t.Fatal("no states should summarize to nil")
	}
}

// TestSummaryAndTreeExposeStates summary 与 tree 都要能读回状态。
func TestSummaryAndTreeExposeStates(t *testing.T) {
	doc := NewDocument("states")
	doc.Pages = []Page{{
		ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
		States:      []NodeState{{Name: "empty", Visible: []string{"n_a"}}},
		ActiveState: "empty",
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect:        Rect{W: 400, H: 300},
			States:      []NodeState{{Name: "busy"}},
			ActiveState: "busy",
			Children: []*Node{{
				ID: "n_a", Name: "a", Kind: KindText, Rect: Rect{W: 100, H: 20},
			}},
		},
	}}
	sum := BuildSummary(doc)
	if len(sum.Pages) != 1 || len(sum.Pages[0].States) != 1 {
		t.Fatalf("page states missing from summary: %+v", sum.Pages)
	}
	if sum.Pages[0].States[0].Name != "empty" || !sum.Pages[0].States[0].Active {
		t.Fatalf("page state summary = %+v", sum.Pages[0].States[0])
	}
	tree := BuildPageTree(&doc.Pages[0], nil)
	if tree.ActiveState != "busy" || len(tree.States) != 1 || tree.States[0].Name != "busy" {
		t.Fatalf("node states missing from tree: %+v", tree)
	}
}
