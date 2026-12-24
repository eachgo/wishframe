package gui

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// M4.1 回归护栏：把 P0 数据安全与 M4 渲染的修复钉死。

// ── P-301 / P-302：数值入口 ────────────────────────────────────────────────

func TestGuardNonFiniteGeometryRejected(t *testing.T) {
	bad := []string{"NaN", "nan", "Inf", "+Inf", "-Inf", "Infinity", "-Infinity"}
	for _, in := range bad {
		if _, err := ParseNumber(in); err == nil {
			t.Fatalf("ParseNumber(%q) accepted a non-finite value", in)
		}
	}
	// 有限值照常通过。
	for _, in := range []string{"0", "-12.5", "1e3", " 24 "} {
		if _, err := ParseNumber(in); err != nil {
			t.Fatalf("ParseNumber(%q): %v", in, err)
		}
	}

	// 走完整链路：输入框里塞 NaN 不会改文档，而且文档仍然可保存。
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	before := mustNodeIn(t, a.ctl, id).Rect

	a.geoDrafts[0].Set("NaN")
	a.geoDrafts[2].Set("Inf")
	a.commitGeometry()
	if got := mustNodeIn(t, a.ctl, id).Rect; !got.Equal(before) {
		t.Fatalf("geometry changed to %+v after a non-finite input", got)
	}

	path := filepath.Join(t.TempDir(), "after-nan.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatalf("document must stay saveable: %v", err)
	}
	if _, err := storage.NewJSONFileStore().Load(path); err != nil {
		t.Fatalf("saved file is not readable: %v", err)
	}
}

// TestGuardGeometryMinSize 宽高低于最小可点尺寸时明确报错，而不是静默把
// 用户的输入改写成 24×20（P-102）。
func TestGuardGeometryMinSize(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	node := mustNodeIn(t, a.ctl, id)
	before := node.Rect

	a.geoDrafts[0].Set(FormatNumber(node.Rect.X))
	a.geoDrafts[1].Set(FormatNumber(node.Rect.Y))
	a.geoDrafts[2].Set("1")
	a.geoDrafts[3].Set("2")
	a.commitGeometry()

	// 没有提交：几何保持原样，用户还能接着改。
	if got := mustNodeIn(t, a.ctl, id).Rect; !got.Equal(before) {
		t.Fatalf("geometry = %+v, want the declared %+v unchanged", got, before)
	}
	msg := a.fieldError(errW)
	if !strings.Contains(msg, "宽不能小于") || !strings.Contains(msg, "24") {
		t.Fatalf("width error = %q, want it to state the minimum", msg)
	}
	// 草稿不被改写（不是"悄悄夹到 24"）。
	if got := a.geoDrafts[2].Peek(); got != "1" {
		t.Fatalf("draft = %q, want the user's input kept", got)
	}

	// 改到合法值：错误消失，几何落地。
	a.geoDrafts[2].Set("120")
	a.geoDrafts[3].Set("40")
	if a.errorLooksFixed(errW, "120") {
		a.clearFieldError(errW)
	}
	a.commitGeometry()
	got := mustNodeIn(t, a.ctl, id).Rect
	if !nearly(got.W, 120) || !nearly(got.H, 40) {
		t.Fatalf("geometry = %+v, want 120x40", got)
	}
	if a.fieldError(errW) != "" || a.fieldError(errH) != "" {
		t.Fatalf("stale errors: %q / %q", a.fieldError(errW), a.fieldError(errH))
	}
}

// ── P-304：保存期间的并发事务 ──────────────────────────────────────────────

// racyStore 在"写盘"过程中触发一次回调，用来模拟保存窗口内落下的新事务。
type racyStore struct {
	doc    *document.Document
	onSave func()
	saves  int
}

func (s *racyStore) Load(string) (*document.Document, error) { return s.doc.Clone(), nil }

func (s *racyStore) Save(_ string, _ *document.Document) error {
	s.saves++
	if s.onSave != nil {
		s.onSave()
	}
	return nil
}

func TestGuardSaveKeepsDirtyOnConcurrentEdit(t *testing.T) {
	store := &racyStore{doc: NewDefaultDocument()}
	c := NewController(NewDefaultDocument(), store)
	if _, err := c.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	if !c.Dirty() {
		t.Fatal("editing should mark the document dirty")
	}
	id := c.SelectedNodeID()

	// 保存进行中，Bridge/智能体又落了一条事务。
	store.onSave = func() {
		_, _ = c.Bus().Apply(command.Transaction{
			Author:  document.AuthorAgent,
			Summary: "agent edits during the save",
			Ops: []command.Op{{
				Type: command.OpRename, PageID: c.PageID(), NodeID: id, Name: "renamed_mid_save",
			}},
		})
	}
	path := filepath.Join(t.TempDir(), "racy.wishframe.json")
	if err := c.SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	if !c.Dirty() {
		t.Fatal("a transaction that landed during the save must keep the document dirty")
	}
	if got := mustNode(t, c, id).Name; got != "renamed_mid_save" {
		t.Fatalf("name = %q", got)
	}

	// 没有并发编辑时，保存照常清脏。
	store.onSave = nil
	if err := c.SaveAs(path); err != nil {
		t.Fatalf("second SaveAs: %v", err)
	}
	if c.Dirty() {
		t.Fatal("a quiet save must clear the dirty flag")
	}
}

// ── U-101 / U-201 / U-110：未保存确认与另存为 ──────────────────────────────

// dirtyApp 返回一个"有一个未保存部件"的工作区与它的无头窗口。
func dirtyApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	if !a.ctl.Dirty() {
		t.Fatal("fixture should be dirty")
	}
	return a, tt
}

func TestGuardUnsavedConfirmOnNewAndOpen(t *testing.T) {
	for _, tc := range []struct {
		name  string
		click string
		want  string
	}{
		{"new", "新建", "新建空白文档后这些改动会丢失"},
		{"open", "打开…", "打开另一份文件后这些改动会丢失"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := dirtyApp(t)
			id := a.ctl.SelectedNodeID()
			rev := a.ctl.Revision()

			if err := tt.Click(tc.click); err != nil {
				t.Fatalf("click %s: %v", tc.click, err)
			}
			tt.Frame()
			if !tt.HasText("有未保存的改动") || !tt.HasText(tc.want) {
				t.Fatalf("confirm dialog missing: %v", tt.Texts())
			}
			// 取消：文档与撤销栈都不动。
			if err := tt.Click("取消"); err != nil {
				t.Fatalf("cancel: %v", err)
			}
			tt.Frame()
			if a.ctl.Revision() != rev {
				t.Fatalf("cancel changed the revision %d → %d", rev, a.ctl.Revision())
			}
			if _, ok := mustPage(t, a.ctl).FindNode(id); !ok {
				t.Fatal("cancel lost the node")
			}
			if a.pathOpen.Peek() {
				t.Fatal("cancel opened the path dialog")
			}

			// 再点一次，这次放弃改动：新建会换文档，打开会进入路径对话框。
			if err := tt.Click(tc.click); err != nil {
				t.Fatalf("click %s again: %v", tc.click, err)
			}
			tt.Frame()
			if err := tt.Click("放弃改动"); err != nil {
				t.Fatalf("discard: %v", err)
			}
			tt.Frame()
			if tc.name == "new" {
				if len(mustPage(t, a.ctl).Root.Children) != 0 {
					t.Fatal("discard then new did not reset the document")
				}
			} else if !a.pathOpen.Peek() {
				t.Fatal("discard then open did not ask for a path")
			}
		})
	}
}

func TestGuardSaveAsOverwriteConfirm(t *testing.T) {
	dir := t.TempDir()
	// 目标已存在，且名字带默认后缀：输入时省略后缀，验证自动补全 + 覆盖确认。
	existing := filepath.Join(dir, "taken.wfp")
	if err := storage.NewZipStore().Save(existing, NewDefaultDocument()); err != nil {
		t.Fatal(err)
	}

	a, tt := dirtyApp(t)
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("另存为…"); err != nil {
		t.Fatalf("open save dialog: %v", err)
	}
	tt.Frame()

	// 输入一个没有后缀的名字：先验证自动补全，再验证覆盖确认。
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(strings.TrimSuffix(existing, ".wfp"))
	tt.Frame()
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm path: %v", err)
	}
	tt.Frame()

	if !a.overwriteOK.Peek() {
		t.Fatal("an existing target must ask before overwriting")
	}
	if !tt.HasText("目标文件已存在") {
		t.Fatalf("no overwrite warning: %v", tt.Texts())
	}
	// 还没写：原文件内容不变。
	raw, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "button") {
		t.Fatal("the file was written before the overwrite was confirmed")
	}

	// 第二次点击才写入，并且补上了 .json 后缀。
	if err := tt.Click("覆盖已有文件"); err != nil {
		t.Fatalf("click overwrite: %v", err)
	}
	tt.Frame()
	if a.ctl.Path() != existing {
		t.Fatalf("path = %q, want the missing suffix appended to %q", a.ctl.Path(), existing)
	}
	if a.ctl.Dirty() {
		t.Fatal("the confirmed save should clear the dirty flag")
	}
	if _, err := storage.OpenStore(a.ctl.Path()).Load(a.ctl.Path()); err != nil {
		t.Fatalf("saved file is not readable: %v", err)
	}
}

// ── P-103 / C-116：失败与过时提示 ──────────────────────────────────────────

func TestGuardOpenFailureKeepsViewport(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	custom := ViewportTransform{Zoom: 2.5, PanX: -40, PanY: 25}
	a.ctl.SetViewport(custom)
	tt.Frame()
	before := a.ctl.Viewport()

	a.openPathDialog(pathModeOpen)
	tt.Frame()
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Type(filepath.Join(t.TempDir(), "missing.wishframe.json"))
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tt.Frame()

	after := a.ctl.Viewport()
	if !nearly(after.Zoom, before.Zoom) || !nearly(after.PanX, before.PanX) || !nearly(after.PanY, before.PanY) {
		t.Fatalf("failed open moved the viewport: %+v → %+v", before, after)
	}
	// 失败原因显示在对话框内部（U-103），而不是被弹层压暗的状态栏。
	if !a.pathOpen.Peek() {
		t.Fatal("the path dialog must stay open after a failure")
	}
	if !tt.HasText("找不到文件") {
		t.Fatalf("no inline error: %v", tt.Texts())
	}
}

func TestGuardSaveMessageClearsOnEdit(t *testing.T) {
	a, tt := dirtyApp(t)
	path := filepath.Join(t.TempDir(), "saved.wishframe.json")
	a.ctl.SetViewport(IdentityTransform())
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	a.notify("%s %s", savedPrefix, path)
	tt.Frame()
	if !tt.HasText(savedPrefix) {
		t.Fatalf("save message missing: %v", tt.Texts())
	}

	// 再编辑一次：过时的"已保存到 …"必须消失（C-116）。
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(savedPrefix) {
		t.Fatalf("stale save message survived an edit: %v", tt.Texts())
	}
	if a.msg.Peek() != "" {
		t.Fatalf("message = %q, want it cleared", a.msg.Peek())
	}
}

// ── V-301 / V-302 / N-210 / V-303 / N-101 ──────────────────────────────────

func TestGuardCJKTextWidth(t *testing.T) {
	// 全角：一个字宽约等于字号。
	cjk := textWidth("温控面板", 10, 1) / 4
	if ratio := float64(cjk) / 10; ratio < 0.90 || ratio > 1.10 {
		t.Fatalf("CJK rune width ratio = %.2f, want 0.90–1.10", ratio)
	}
	// 半角：拉丁字母明显更窄，且两种估算不能相同。
	latin := textWidth("abcd", 10, 1) / 4
	if !(latin > 0 && latin < cjk) {
		t.Fatalf("latin width %g should be narrower than CJK %g", latin, cjk)
	}
	// 缩放与宽度成正比。
	if !nearly(float64(textWidth("温控面板", 10, 2)), float64(cjk)*8) {
		t.Fatalf("zoom scaling is not linear: %g", textWidth("温控面板", 10, 2))
	}
	// 中英混排："温控"（2 个全角）+ "abcd"（4 个半角）。
	mixed := float64(textWidth("温控abcd", 10, 1))
	if !nearly(mixed, 2*10+4*0.55*10) {
		t.Fatalf("mixed width = %g", mixed)
	}
}

// renderWith 用给定页面渲染一张位图，便于比较"画了/没画"。
func renderWith(t *testing.T, page *document.Page) *image.RGBA {
	t.Helper()
	img, _ := renderCanvas(t, RenderState{
		Page:          page,
		Viewport:      IdentityTransform(),
		ComputedRects: document.ComputePageLayout(page),
	})
	return img
}

func pageWith(node *document.Node) *document.Page {
	return &document.Page{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{
			ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect:     document.Rect{W: 800, H: 600},
			Children: []*document.Node{node},
		},
	}
}

func TestGuardTableItemsAndToggleLabelDrawn(t *testing.T) {
	// 表格：有数据行与没有数据行必须画得不一样。
	table := func(items []string) *document.Node {
		return &document.Node{
			ID: "t", Name: "t", Kind: document.KindTable,
			Rect:  document.Rect{X: 20, Y: 20, W: 400, H: 200},
			Props: &document.NodeProps{Columns: []string{"Name", "Status"}, Items: items},
		}
	}
	empty := renderWith(t, pageWith(table(nil)))
	filled := renderWith(t, pageWith(table([]string{"Pump A", "Pump B"})))
	if sameImage(empty, filled) {
		t.Fatal("table items are not drawn")
	}

	// 开关：带标签与不带标签也必须不同（标签画在轨道右侧）。
	toggle := func(label string) *document.Node {
		return &document.Node{
			ID: "sw", Name: "sw", Kind: document.KindToggle,
			Rect:  document.Rect{X: 20, Y: 20, W: 200, H: 28},
			Props: &document.NodeProps{Label: label, Checked: true},
		}
	}
	bare := renderWith(t, pageWith(toggle("")))
	labelled := renderWith(t, pageWith(toggle("Cooling")))
	if sameImage(bare, labelled) {
		t.Fatal("toggle label is not drawn")
	}
}

func TestGuardSliderPropsRendered(t *testing.T) {
	// 滑杆的五个专属字段（label 是通用字段，与 value/min/max/direction 一起）。
	want := []string{propLabel, propMin, propMax, propValue, propDirection}
	got := PropsFields(document.KindSlider)
	for _, f := range want {
		found := false
		for _, g := range got {
			if g == f {
				found = true
			}
		}
		if !found {
			t.Fatalf("slider props missing %q: %v", f, got)
		}
		if a := newTestApp(t); a.propDrafts[f] == nil {
			t.Fatalf("no draft signal for %q", f)
		}
	}

	// 检查器里 5 个字段都出现，并且能真的改值。
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindSlider); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	for _, f := range want {
		if !tt.HasText(f) {
			t.Fatalf("inspector does not show %q: %v", f, tt.Texts())
		}
	}

	if err := tt.Focus("value 数值"); err != nil {
		t.Fatalf("focus value: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("25")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := mustNodeIn(t, a.ctl, id).Props.Value; !nearly(got, 25) {
		t.Fatalf("props.value = %g, want 25", got)
	}
}

func TestGuardPageSwitchFitsAndRestoresSelection(t *testing.T) {
	a := newTestApp(t)
	// 加第二个页面，并在两页上各放一个部件。
	doc := a.ctl.Document()
	doc.Pages = append(doc.Pages, document.Page{
		ID: "p_second", Name: "second_page",
		Viewport: document.Viewport{W: 2000, H: 1500},
		Root: &document.Node{
			ID: "n_s_root", Name: "second_root", Kind: document.KindContainer,
			Rect:      document.Rect{W: 2000, H: 1500},
			Children:  []*document.Node{{ID: "n_s_card", Name: "second_card", Kind: document.KindCard, Rect: document.Rect{W: 200, H: 120}}},
			Placement: nil,
		},
	})
	a.ctl.Reset(doc)

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 在第二页选中卡片。
	if err := a.ctl.SetPage("p_second"); err != nil {
		t.Fatal(err)
	}
	a.ctl.Select("n_s_card")
	tt.Frame()
	if a.ctl.SelectedNodeID() != "n_s_card" {
		t.Fatal("selection did not stick")
	}

	// 切回第一页，再切回来：选区恢复（N-105）。
	if err := a.ctl.SetPage("p_main"); err != nil {
		t.Fatal(err)
	}
	if a.ctl.SelectedNodeID() == "n_s_card" {
		t.Fatal("selection leaked across pages")
	}

	// 用 UI 的页面下拉切回第二页：既恢复选区，也重新适应窗口（N-101）。
	a.ctl.SetViewport(IdentityTransform())
	tt.Frame()
	a.pageChoice.Set("second_page")
	a.switchPage()
	tt.Frame()

	if a.ctl.PageID() != "p_second" {
		t.Fatalf("page = %q", a.ctl.PageID())
	}
	if a.ctl.SelectedNodeID() != "n_s_card" {
		t.Fatalf("selection = %q, want the remembered node", a.ctl.SelectedNodeID())
	}
	if zoom := a.ctl.Viewport().Zoom; math.Abs(zoom-1) < 1e-9 {
		t.Fatalf("page switch did not refit the viewport (zoom %g)", zoom)
	}

	// 记忆里的节点被删掉后，切回来落到页面根，而不是空选区。
	if err := a.ctl.SetPage("p_main"); err != nil {
		t.Fatal(err)
	}
	second, _ := mustPage(t, a.ctl).FindNode("x")
	_ = second
	a2 := a
	if err := a2.ctl.SetPage("p_second"); err != nil {
		t.Fatal(err)
	}
	a2.ctl.Select("n_s_card")
	if _, err := a2.ctl.DeleteSelected(); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := a2.ctl.SetPage("p_main"); err != nil {
		t.Fatal(err)
	}
	if err := a2.ctl.SetPage("p_second"); err != nil {
		t.Fatal(err)
	}
	if got := a2.ctl.SelectedNodeID(); got != "n_s_root" {
		t.Fatalf("selection after deleting the remembered node = %q, want the page root", got)
	}
}

// ── M4.1 补丁：取消保存不得回放旧动作 / 布局编辑不得抹字段 ──────────────────

// TestGuardPathCancelClearsPendingSave 取消"保存并继续"的路径框后，
// 之后手动另存为不能把早先的关窗动作用出来。
func TestGuardPathCancelClearsPendingSave(t *testing.T) {
	dir := t.TempDir()
	a, tt := dirtyApp(t) // 有未保存改动，且没有落地路径
	id := a.ctl.SelectedNodeID()

	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("a dirty document must not close silently")
	}
	tt.Frame()
	if !tt.HasText("有未保存的改动") {
		t.Fatalf("no confirm dialog: %v", tt.Texts())
	}

	// 保存并继续 → 没有路径 → 打开另存为对话框 → 取消。
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue: %v", err)
	}
	tt.Frame()
	if !a.pathOpen.Peek() {
		t.Fatal("saving without a path should ask for one")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("cancel path dialog: %v", err)
	}
	tt.Frame()
	if a.pendingAfterSave != nil {
		t.Fatal("cancelling the path dialog must drop the pending close")
	}

	// 手动另存为：文档照常保存，但绝不能被关闭。
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("另存为…"); err != nil {
		t.Fatalf("open save as: %v", err)
	}
	tt.Frame()
	target := filepath.Join(dir, "manual.wishframe.json")
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(target)
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm save as: %v", err)
	}
	tt.Frame()

	if closed {
		t.Fatal("the cancelled close action ran during a manual save")
	}
	if a.ctl.Dirty() {
		t.Fatal("the manual save should have written the file")
	}
	if _, ok := mustPage(t, a.ctl).FindNode(id); !ok {
		t.Fatal("the document was reset by a stale pending action")
	}
	if _, err := storage.NewJSONFileStore().Load(target); err != nil {
		t.Fatalf("saved file is not readable: %v", err)
	}
}

// TestGuardLayoutEditPreservesJustifyAndClip 改 gap/padding 不能抹掉 justify/clip，
// 而改 justify/clip 本身要能撤销与重做。
func TestGuardLayoutEditPreservesJustifyAndClip(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindContainer); err != nil {
		t.Fatal(err)
	}
	root := mustPage(t, a.ctl).Root.ID

	full := &document.Layout{
		Mode: document.LayoutRow, Gap: 8, Padding: 4,
		Align: document.AlignCenter, Justify: document.JustifySpaceBetween, Clip: true,
	}
	if _, err := a.ctl.SetNodeLayout(root, full); err != nil {
		t.Fatalf("SetNodeLayout: %v", err)
	}

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	a.ctl.Select(root)
	tt.Frame()

	// 只改 gap：justify 与 clip 必须原样保留。
	a.layoutGap.Set("20")
	a.commitLayout()
	tt.Frame()
	got := mustPage(t, a.ctl).Root.Layout
	if got == nil || got.Gap != 20 {
		t.Fatalf("layout = %+v, want gap 20", got)
	}
	if got.Justify != document.JustifySpaceBetween || !got.Clip {
		t.Fatalf("editing gap wiped fields: %+v", got)
	}

	// 同样的值再提交一次：不产生事务。
	rev := a.ctl.Revision()
	if _, err := a.ctl.SetNodeLayout(root, got.Clone()); err != ErrNoChange {
		t.Fatalf("repeat = %v, want ErrNoChange", err)
	}
	if a.ctl.Revision() != rev {
		t.Fatal("a no-op layout commit bumped the revision")
	}

	// 改 justify：可撤销、可重做。
	a.layoutJustify.Set(document.JustifyEnd)
	a.commitLayout()
	if got := mustPage(t, a.ctl).Root.Layout; got.Justify != document.JustifyEnd {
		t.Fatalf("justify = %q, want end", got.Justify)
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustPage(t, a.ctl).Root.Layout; got.Justify != document.JustifySpaceBetween {
		t.Fatalf("after undo justify = %q", got.Justify)
	}
	if _, err := a.ctl.Redo(); err != nil {
		t.Fatalf("redo: %v", err)
	}
	if got := mustPage(t, a.ctl).Root.Layout; got.Justify != document.JustifyEnd {
		t.Fatalf("after redo justify = %q", got.Justify)
	}

	// 关掉 clip：同样可撤销。
	a.layoutClip.Set(false)
	a.commitLayout()
	if got := mustPage(t, a.ctl).Root.Layout; got.Clip {
		t.Fatal("clip was not cleared")
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatalf("undo clip: %v", err)
	}
	if got := mustPage(t, a.ctl).Root.Layout; !got.Clip {
		t.Fatal("undo did not restore clip")
	}
	// 顺带确认对齐取值没有被动过。
	if got := mustPage(t, a.ctl).Root.Layout; got.Align != document.AlignCenter {
		t.Fatalf("align = %q, want center", got.Align)
	}
}

// ── 0.4.0：挂起动作不得残留（U-102 / U-205 / U-302 / P-107） ────────────────

// TestGuardEscClosingPathDialogDropsPending Esc 关掉的另存为对话框必须丢掉挂起的关窗，
// 之后一次正常另存为不能把窗口关掉。
func TestGuardEscClosingPathDialogDropsPending(t *testing.T) {
	dir := t.TempDir()
	a, tt := dirtyApp(t)
	id := a.ctl.SelectedNodeID()

	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("a dirty document must not close silently")
	}
	tt.Frame()
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue: %v", err)
	}
	tt.Frame()
	if !a.pathOpen.Peek() {
		t.Fatal("saving without a path should ask for one")
	}
	if a.pendingAfterSave == nil {
		t.Fatal("the pending close should be held while the dialog is open")
	}

	// Esc 关闭：Dialog 只把 pathOpen 置 false，不走"取消"按钮。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pathOpen.Peek() {
		t.Fatal("Escape did not close the dialog")
	}
	if a.pendingAfterSave != nil {
		t.Fatal("Escape closed the dialog but kept the pending close")
	}

	// 之后手动另存为：保存成功，但绝不能替用户关窗。
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("另存为…"); err != nil {
		t.Fatalf("open save as: %v", err)
	}
	tt.Frame()
	if a.pendingAfterSave != nil {
		t.Fatal("opening the dialog by hand must not resurrect a pending action")
	}
	target := filepath.Join(dir, "after-esc.wishframe.json")
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(target)
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm save as: %v", err)
	}
	tt.Frame()
	if closed {
		t.Fatal("the Esc-cancelled close ran during a manual save")
	}
	if a.ctl.Dirty() {
		t.Fatal("the manual save should have written the file")
	}
	if _, ok := mustPage(t, a.ctl).FindNode(id); !ok {
		t.Fatal("the document was replaced by a stale pending action")
	}
}

// TestGuardBackdropCloseDropsPending 点遮罩关闭同样要清算挂起动作。
func TestGuardBackdropCloseDropsPending(t *testing.T) {
	a, tt := dirtyApp(t)
	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("a dirty document must not close silently")
	}
	tt.Frame()
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue: %v", err)
	}
	tt.Frame()
	if !a.pathOpen.Peek() {
		t.Fatal("path dialog did not open")
	}

	// 点面板之外（左上角）就是遮罩。
	tt.ClickAt(ui.Point{X: 4, Y: 4})
	tt.Frame()
	if a.pathOpen.Peek() {
		t.Fatal("pressing the backdrop did not close the dialog")
	}
	if a.pendingAfterSave != nil {
		t.Fatal("the backdrop closed the dialog but kept the pending close")
	}

	// 再走一次"保存并继续"，这次老老实实保存：挂起动作必须照常执行一次。
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("still dirty")
	}
	tt.Frame()
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue again: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("文件路径"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(filepath.Join(t.TempDir(), "real.wishframe.json"))
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tt.Frame()
	if !closed {
		t.Fatal("a successful save-and-continue should have run the pending close")
	}
}

// TestGuardSaveAsFailureDropsPending 另存为写盘失败后必须清零挂起动作。
func TestGuardSaveAsFailureDropsPending(t *testing.T) {
	a, tt := dirtyApp(t)
	// 系统对话框"选"了一个父目录不存在的路径：写盘必然失败。
	bad := filepath.Join(t.TempDir(), "no-such-dir", "x.wishframe.json")
	a.pickSave = func(string) (string, error) { return bad, nil }
	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("dirty document must not close")
	}
	tt.Frame()
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue: %v", err)
	}
	tt.Frame()
	// 系统对话框在协程里返回；结果可能已经落地（失败 → 清掉挂起动作）。
	// 先直接验证同步失败分支，避免依赖协程时序。
	waitFor(t, tt, func() bool {
		return strings.Contains(a.msg.Peek(), "保存失败")
	})
	if a.pendingAfterSave != nil {
		t.Fatal("a failed save must drop the pending action")
	}
	if closed {
		t.Fatal("a failed save ran the pending close")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("the failing save created a file after all")
	}

	// 之后正常保存不能替用户关窗。
	target := filepath.Join(t.TempDir(), "later.wishframe.json")
	a.saveAsPicked(target)
	if closed {
		t.Fatal("the stale pending close survived a failed save")
	}
	if a.ctl.Dirty() {
		t.Fatal("the later save should have written the file")
	}
}

// TestGuardSampleOpensFromAnyWorkingDir 内置示例走 //go:embed：与工作目录无关。
func TestGuardSampleOpensFromAnyWorkingDir(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	a.openSample()
	tt.Frame()

	page, ok := a.ctl.Page()
	if !ok {
		t.Fatal("no page after opening the sample")
	}
	if len(page.Root.Children) == 0 {
		t.Fatal("the embedded sample came back empty")
	}
	// 示例是"未命名文档"：没有路径，第一次保存会询问位置。
	if a.ctl.Path() != "" {
		t.Fatalf("sample should open untitled, path = %q", a.ctl.Path())
	}
	if a.ctl.Dirty() {
		t.Fatal("a freshly opened sample must not be dirty")
	}
	if !tt.HasText("已打开内置示例") {
		t.Fatalf("no confirmation shown: %v", tt.Texts())
	}

	// 切到不存在 testdata/ 的目录也照样能打开：再打开一次做保证。
	a.openSample()
	tt.Frame()
	if p2, ok := a.ctl.Page(); !ok || len(p2.Root.Children) == 0 {
		t.Fatal("reopening the sample from another directory failed")
	}
}

// TestGuardSaveAsPickedFailureClearsPending 同步失败分支：SaveAs 报错时
// 必须立刻丢掉挂起动作，且绝不执行它（U-102 / U-205）。
func TestGuardSaveAsPickedFailureClearsPending(t *testing.T) {
	a, tt := dirtyApp(t)
	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("dirty document must not close")
	}
	tt.Frame()
	if err := tt.Click("保存并继续"); err != nil {
		t.Fatalf("save and continue: %v", err)
	}
	tt.Frame()
	if a.pendingAfterSave == nil {
		t.Fatal("pending action missing while the dialog is open")
	}

	bad := filepath.Join(t.TempDir(), "no-such-dir", "x.wishframe.json")
	a.saveAsPicked(bad)
	if a.pendingAfterSave != nil {
		t.Fatal("a failed save must drop the pending action")
	}
	if closed {
		t.Fatal("a failed save ran the pending close")
	}
	if !strings.Contains(a.msg.Peek(), "保存失败") {
		t.Fatalf("no failure feedback: %q", a.msg.Peek())
	}
	if !a.ctl.Dirty() {
		t.Fatal("a failed save must leave the document dirty")
	}
}

// ── 0.4.0：人类正在输入的草稿不被智能体刷新冲掉（P-303） ────────────────────

// TestGuardAgentRefreshKeepsTyping 人类正在改名字/几何时，智能体提交事务并触发
// refresh()，草稿区不能把人类已经敲进去的字冲回文档值。
func TestGuardAgentRefreshKeepsTyping(t *testing.T) {
	a, tt := dirtyApp(t)
	id := a.ctl.SelectedNodeID()
	tt.Frame()

	// 人类在"名称"框里打字，还没回车提交。
	if err := tt.Focus("部件名称"); err != nil {
		t.Fatalf("focus name: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("human_typing")
	if got := a.nameDraft.Peek(); got != "human_typing" {
		t.Fatalf("draft = %q", got)
	}
	// 几何框也留一个未提交的草稿（窄输入框没有独立无障碍名，
	// 这里按输入框实际写信号的方式模拟键入）。
	a.geoDrafts[0].Set("321")

	// 智能体改同一个部件的名字与位置（AuthorAgent → refresh 会跑）。
	if _, err := a.ctl.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent renames and moves the node",
		Ops: []command.Op{
			{Type: command.OpRename, PageID: a.ctl.PageID(), NodeID: id, Name: "agent_name"},
			{Type: command.OpMoveResize, PageID: a.ctl.PageID(), NodeID: id,
				Rect: &document.Rect{X: 777, Y: 88, W: 120, H: 40}},
		},
	}); err != nil {
		t.Fatalf("agent transaction: %v", err)
	}
	tt.Frame()

	// 草稿仍然是人类敲的字（智能体的值没有覆盖它）。
	if got := a.nameDraft.Peek(); got != "human_typing" {
		t.Fatalf("name draft was clobbered by the agent refresh: %q", got)
	}
	if got := a.geoDrafts[0].Peek(); got != "321" {
		t.Fatalf("x draft was clobbered by the agent refresh: %q", got)
	}
	// 文档里已经是智能体的值：草稿没被冲掉，但也没假装文档变了。
	if got := mustNode(t, a.ctl, id).Name; got != "agent_name" {
		t.Fatalf("document name = %q", got)
	}

	// 人类提交：文档接受人类的输入。
	a.commitName()
	if got := mustNode(t, a.ctl, id).Name; got != "human_typing" {
		t.Fatalf("committing the draft did not win: %q", got)
	}
}

// TestGuardAgentRefreshSyncsUntouchedDrafts 人类没有动过的字段照常跟随文档。
func TestGuardAgentRefreshSyncsUntouchedDrafts(t *testing.T) {
	a, tt := dirtyApp(t)
	id := a.ctl.SelectedNodeID()
	tt.Frame()

	if _, err := a.ctl.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent renames the node",
		Ops: []command.Op{
			{Type: command.OpRename, PageID: a.ctl.PageID(), NodeID: id, Name: "agent_only"},
			{Type: command.OpMoveResize, PageID: a.ctl.PageID(), NodeID: id,
				Rect: &document.Rect{X: 64, Y: 48, W: 90, H: 30}},
		},
	}); err != nil {
		t.Fatalf("agent transaction: %v", err)
	}
	a.refresh()

	if got := a.nameDraft.Peek(); got != "agent_only" {
		t.Fatalf("untouched name draft = %q, want the agent value", got)
	}
	if got := a.geoDrafts[0].Peek(); got != "64" {
		t.Fatalf("untouched x draft = %q, want 64", got)
	}

	// 切换选中部件后，草稿必须整体跟随新部件（不做"保留人类输入"的判断）。
	a.ctl.Select(mustPage(t, a.ctl).Root.ID)
	a.refresh()
	if got := a.geoDrafts[2].Peek(); got != FormatNumber(mustPage(t, a.ctl).Root.Rect.W) {
		t.Fatalf("after switching selection the draft did not follow: %q", got)
	}
}
