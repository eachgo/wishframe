package gui

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── V-201：四档字阶，标题与正文有明确级差 ──────────────────────────────────

func TestAuditV201TypographyTiers(t *testing.T) {
	want := []float32{16, 14, 13, 11}
	if len(FontTiers) != len(want) {
		t.Fatalf("FontTiers = %v, want %v", FontTiers, want)
	}
	for i := range want {
		if FontTiers[i] != want[i] {
			t.Fatalf("FontTiers[%d] = %g, want %g (all: %v)", i, FontTiers[i], want[i], FontTiers)
		}
	}
	if fontHeading-fontBody < 3 {
		t.Fatalf("heading %g vs body %g: the gap must be at least 3px", fontHeading, fontBody)
	}
	if fontBody-fontCaption < 2 {
		t.Fatalf("body %g vs caption %g: too close to tell apart", fontBody, fontCaption)
	}
	if fontSection-fontBody < 1 {
		t.Fatalf("section %g vs body %g: section must be larger", fontSection, fontBody)
	}
}

// ── C-100 / V-301：1080×720 下工具栏零溢出、核心入口带中文标签 ──────────────

func TestAuditV301ToolbarFits1080(t *testing.T) {
	for _, mode := range []string{"standby", "active", "paused"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("WISHFRAME_RECOVERY_DIR", dir)
			// 放一份残留草稿：恢复按钮会变成带计数的胶囊（最宽形态）。
			draft, err := storage.NewDraft("", dir, "崩溃前")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := draft.Write(NewDefaultDocument()); err != nil {
				t.Fatal(err)
			}

			a := NewAppWithLoad("")
			if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
				t.Fatal(err)
			}
			a.SetBridge("127.0.0.1:54321")
			switch mode {
			case "active":
				a.NoteBridgeActivity(time.Now())
			case "paused":
				a.toggleAgentPaused()
			}
			tt := ui.NewTester(a.View, 1080, 720)
			tt.Frame()

			tb, ok := tt.Find("工具栏")
			if !ok {
				t.Fatal("toolbar missing")
			}
			if tb.W > 1080.5 {
				t.Fatalf("toolbar is %g wide, want ≤ 1080", tb.W)
			}

			type item struct {
				name string
				x, w float64
			}
			var items []item
			for _, ai := range tt.AccessAll() {
				if ai.Bounds.W <= 0 || ai.Bounds.Y >= tb.H {
					continue
				}
				// 只看工具栏里的可交互控件（按钮 / 切换 / 下拉），静态标签不算。
				switch ai.Role {
				case ui.RoleButton, ui.RoleToggleButton, ui.RoleComboBox, ui.RolePopUpButton:
				default:
					continue
				}
				if ai.Name == "工具栏" {
					continue
				}
				x, w := float64(ai.Bounds.X), float64(ai.Bounds.W)
				if x < 0 {
					t.Fatalf("%s starts at x=%g < 0", ai.Name, x)
				}
				if x+w > 1080.5 {
					t.Fatalf("%s overflows the 1080px window: x=%g w=%g right=%g",
						ai.Name, x, w, x+w)
				}
				items = append(items, item{ai.Name, x, w})
			}
			if len(items) < 8 {
				t.Fatalf("only %d toolbar controls found: %+v", len(items), items)
			}
			// 没有横向重叠。
			sort.Slice(items, func(i, j int) bool { return items[i].x < items[j].x })
			for i := 1; i < len(items); i++ {
				prev, cur := items[i-1], items[i]
				if prev.x+prev.w > cur.x+0.5 {
					t.Fatalf("toolbar controls overlap: %q [%g..%g] vs %q [%g..%g]",
						prev.name, prev.x, prev.x+prev.w, cur.name, cur.x, cur.x+cur.w)
				}
			}

			// 高频核心入口带可读中文标签（无障碍名即可读，且状态胶囊明确）。
			texts := strings.Join(tt.Texts(), "|")
			for _, label := range []string{"保存", "导出 HTML", "恢复", "流程", "智能体状态"} {
				if !strings.Contains(texts, label) {
					t.Fatalf("core toolbar entry %q missing: %s", label, texts)
				}
			}
			wantStatus := map[string]string{
				"standby": "Bridge 待命",
				"active":  "Bridge 活跃",
				"paused":  "Bridge 已暂停",
			}[mode]
			if !tt.HasText(wantStatus) {
				t.Fatalf("status capsule = %v, want %q", tt.Texts(), wantStatus)
			}
			// 可见标签：保存 / 导出 / 恢复 / 流程 这几个高频按钮都画了短中文标签。
			for _, visible := range []string{"保存", "导出", "流程"} {
				if !tt.HasText(visible) {
					t.Fatalf("visible label %q missing", visible)
				}
			}
		})
	}
}

// ── C-101：页面与「当前页状态」的父子层级 ──────────────────────────────────

func TestAuditC101PageStateHierarchy(t *testing.T) {
	a := newTestApp(t)
	first := mustPage(t, a.ctl)
	if _, err := a.ctl.UpsertState(first.ID, "", document.NodeState{Name: "loading"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.AddPage("checkout"); err != nil {
		t.Fatal(err)
	}
	second := mustPage(t, a.ctl)
	if _, err := a.ctl.UpsertState(second.ID, "", document.NodeState{Name: "empty"}, false); err != nil {
		t.Fatal(err)
	}
	if err := a.ctl.SetPage(first.ID); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 状态区标题写明归属当前页；包含可点的「默认」基线与状态项。
	if !tt.HasText("当前页状态 · " + first.Name) {
		t.Fatalf("state group does not name its page: %v", tt.Texts())
	}
	if !tt.HasText("默认") || !tt.HasText("loading") {
		t.Fatalf("state chips missing: %v", tt.Texts())
	}
	// 点状态项：切到该预览（不写文档）。
	if err := tt.Click("loading"); err != nil {
		t.Fatalf("click loading chip: %v", err)
	}
	tt.Frame()
	if got := a.ctl.PreviewPageState(first.ID); got != "loading" {
		t.Fatalf("preview state = %q, want loading", got)
	}
	// 点「默认」：一键回到基线。
	if err := tt.Click("默认"); err != nil {
		t.Fatalf("click 默认 chip: %v", err)
	}
	tt.Frame()
	if got := a.ctl.PreviewPageState(first.ID); got != "" {
		t.Fatalf("preview state = %q after 默认, want cleared", got)
	}

	// 切页：标题与状态列表立即换成新页面的。
	if err := a.ctl.SetPage(second.ID); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	tt.Frame()
	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "当前页状态 · checkout") {
		t.Fatalf("state group did not follow the page switch: %s", texts)
	}
	if !tt.HasText("empty") {
		t.Fatalf("new page's states missing: %v", tt.Texts())
	}
	if tt.HasText("loading") {
		t.Fatalf("previous page's state leaked into the new page: %v", tt.Texts())
	}
	// 页面状态弹窗里说明"只覆盖当前页、不复制页面"。
	a.pageStateOpen.Set(true)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "不复制页面") {
		t.Fatalf("page-state dialog lacks the explaining sentence: %v", tt.Texts())
	}
}

var _ = fmt.Sprintf
