package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// savedDirtyApp 造一份"已落盘但又有改动"的窗口，附带 tester。
func savedDirtyApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t)
	path := filepath.Join(t.TempDir(), "doc.wishframe.json")
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	return a, tt
}

// ── P-102：保存前先提交检查器草稿 ───────────────────────────────────────────

// TestSaveFlushesInspectorDraft 在"图层名"里改了名但没失焦，直接 Ctrl+S：
// 盘上必须是新名字。
func TestSaveFlushesInspectorDraft(t *testing.T) {
	a, tt := savedDirtyApp(t)
	path := a.ctl.Path()
	id := a.ctl.SelectedNodeID()

	if err := tt.Focus("部件名称"); err != nil {
		t.Fatalf("focus name field: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("renamed_without_blur")
	// 不失焦、不回车，直接保存。
	a.save()
	tt.Frame()

	if got := mustNodeIn(t, a.ctl, id).Name; got != "renamed_without_blur" {
		t.Fatalf("in-memory name = %q, the draft was not committed", got)
	}
	doc, err := storage.OpenStore(path).Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	node := findNodeAnywhere(doc, id)
	if node == nil || node.Name != "renamed_without_blur" {
		t.Fatalf("on-disk name = %v, want the draft text", node)
	}
}

// findNodeAnywhere 在整份文档里按 ID 找节点。
func findNodeAnywhere(doc *document.Document, id string) *document.Node {
	for i := range doc.Pages {
		if n, ok := doc.Pages[i].FindNode(id); ok {
			return n
		}
	}
	return nil
}

// ── C-202：保存失败状态 ─────────────────────────────────────────────────────

// TestSaveFailureMarksStatusAndBlocksClose 写盘失败后状态栏不能再说"已保存"，
// 关窗也要拦住。
func TestSaveFailureMarksStatusAndBlocksClose(t *testing.T) {
	a, tt := savedDirtyApp(t)
	// 把当前文件换成同名目录：再保存就会失败，而且不是 ErrNoPath。
	path := a.ctl.Path()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}

	a.save()
	tt.Frame()
	if !a.ctl.SaveFailed() {
		t.Fatal("a failed save did not mark the controller")
	}
	if got := a.savedLabel(); !strings.Contains(got, "保存失败") {
		t.Fatalf("saved label = %q, want it to say the save failed", got)
	}
	closed := false
	if a.RequestClose(func() { closed = true }) {
		t.Fatal("RequestClose allowed closing after a failed save")
	}
	if closed {
		t.Fatal("the close callback ran despite the guard")
	}

	// 换回可写路径，保存成功后一切恢复正常（先删掉那个目录占位）。
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	a.save()
	tt.Frame()
	if a.ctl.SaveFailed() {
		t.Fatal("a successful save left the failure flag set")
	}
	if got := a.savedLabel(); strings.Contains(got, "保存失败") {
		t.Fatalf("saved label still says failure: %q", got)
	}
}

// ── U-102 / P-103：保存错误文案 ─────────────────────────────────────────────

// TestHumanSaveErrorMentionsParentDir 目标目录不存在时要说"上级目录"，并且
// 文案里不能出现原子写盘的临时文件名。
func TestHumanSaveErrorMentionsParentDir(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-dir", "x.wishframe.json")
	err := os.WriteFile(missing, []byte("x"), 0o600)
	msg := humanSaveError(err)
	if !strings.Contains(msg, "上级目录") {
		t.Fatalf("message = %q, want it to name the missing parent directory", msg)
	}
	for _, bad := range []string{".zip-", ".tmp-"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("message leaks a temp file name: %q", msg)
		}
	}
}

// TestHumanErrorScrubsTempName 通用分支同样不许泄露临时文件名。
func TestHumanErrorScrubsTempName(t *testing.T) {
	err := &os.PathError{Op: "rename", Path: "/tmp/.x.wfp.zip-1234", Err: os.ErrInvalid}
	msg := humanError(err)
	if strings.Contains(msg, ".zip-") {
		t.Fatalf("message leaks the temp file: %q", msg)
	}
}

// ── C-204：换文档清空智能体记录 ─────────────────────────────────────────────

// TestReplaceDocumentClearsAgentLog 新建/打开文档后，"最近变更"不能还留着
// 上一份文档的记录。
func TestReplaceDocumentClearsAgentLog(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	// 直接经总线提交，模拟智能体写入（作者记为 agent）。
	id := a.ctl.SelectedNodeID()
	if _, err := a.ctl.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent rename",
		Ops:     []command.Op{{Type: command.OpRename, NodeID: id, Name: "agent_renamed"}},
	}); err != nil {
		t.Fatal(err)
	}
	if len(a.ctl.AgentChanges()) == 0 {
		t.Fatal("an agent transaction was not recorded")
	}
	a.ctl.Reset(NewDefaultDocument())
	if got := a.ctl.AgentChanges(); len(got) != 0 {
		t.Fatalf("agent log survived a document swap: %+v", got)
	}
	at, summary := a.ctl.LastAgentActivity()
	if !at.IsZero() || summary != "" {
		t.Fatalf("last agent activity survived: %v %q", at, summary)
	}
}

// ── P-302：errorLooksFixed 的边界 ──────────────────────────────────────────

// TestErrorLooksFixedBounds 明确的越界值不能被当成"已修好"。
func TestErrorLooksFixedBounds(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		key, draft string
		want       bool
	}{
		{errLayout, "-1", false},
		{errLayout, "2", true},
		{errLayout, "1.5", false},
		{propErrorKey(propRatio), "-0.1", false},
		{propErrorKey(propRatio), "1.2", false},
		{propErrorKey(propRatio), "0.5", true},
		{propErrorKey(pfXPct), "-5", false},
		{propErrorKey(pfXPct), "25", true},
		{errW, "10", false},
		{errW, "40", true},
	}
	for _, c := range cases {
		a.setFieldError(c.key, "错误")
		if got := a.errorLooksFixed(c.key, c.draft); got != c.want {
			t.Fatalf("errorLooksFixed(%q, %q) = %v, want %v", c.key, c.draft, got, c.want)
		}
		a.clearFieldError(c.key)
	}
}

// ── V-302：8 类体检都有中文名 ──────────────────────────────────────────────

// TestIssueKindLabelsCoverAll 8 类诊断必须有中文名，不能把英文 kind 直接
// 甩给用户。
func TestIssueKindLabelsCoverAll(t *testing.T) {
	kinds := []string{
		document.IssueOverlaps, document.IssueOutOfParent, document.IssueOutOfViewport,
		document.IssueTextOverflow, document.IssueCaptionCollision, document.IssueUnknownIcon,
		document.IssueStaleStateRef, document.IssueBrokenLink,
	}
	if len(kinds) != 8 {
		t.Fatalf("expected 8 issue kinds, got %d", len(kinds))
	}
	for _, k := range kinds {
		if got := issueKindLabel(k); got == k || got == "" {
			t.Fatalf("issue %q has no Chinese label (got %q)", k, got)
		}
	}
}

// ── V-301：标尺指针进入快照 ────────────────────────────────────────────────

// TestPointerReachesSnapshot 指针位置必须写进快照，否则标尺指示线在真实
// app 里永不出现。
func TestPointerReachesSnapshot(t *testing.T) {
	a := newTestApp(t)
	a.pointerX, a.pointerY, a.pointerIn = 123, 45, true
	a.refresh()
	snap := a.snap.Peek()
	if snap == nil || !snap.PointerInCanvas || snap.PointerCanvasX != 123 || snap.PointerCanvasY != 45 {
		t.Fatalf("snapshot pointer = %+v in=%v", snap, snap.PointerInCanvas)
	}
}

// ── P-306 / V-304：快捷键护栏与常驻 benchmark ──────────────────────────────

// TestGuardSaveOpenShortcuts 三个文件类快捷键都要真的绑定到动作上。
func TestGuardSaveOpenShortcuts(t *testing.T) {
	a, tt := savedDirtyApp(t)
	path := a.ctl.Path()
	if _, err := a.ctl.AddWidget(document.KindText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	if a.ctl.Dirty() {
		t.Fatal("Ctrl+S did not save")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}

	// Ctrl+Shift+S 打开另存为对话框（不写盘）。
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	tt.Frame()
	if !a.pathOpen.Peek() || a.pathMode.Peek() != pathModeSave {
		t.Fatalf("Ctrl+Shift+S did not open save-as (open=%v mode=%q)",
			a.pathOpen.Peek(), a.pathMode.Peek())
	}
	a.pathOpen.Set(false)
	tt.Frame()

	// Ctrl+O 打开"打开文件"对话框。
	tt.Key(ui.Cmd, ui.KeyO)
	tt.Frame()
	if !a.pathOpen.Peek() || a.pathMode.Peek() != pathModeOpen {
		t.Fatalf("Ctrl+O did not open the open dialog (open=%v mode=%q)",
			a.pathOpen.Peek(), a.pathMode.Peek())
	}
}

// BenchmarkBuildSnapshot 是常驻基准：一次快照构建的成本（每帧都跑）。
func BenchmarkBuildSnapshot(b *testing.B) {
	c := NewDefaultController(storage.NewJSONFileStore())
	doc := c.Document()
	// 一页 40 个部件，接近真实原型的量级。
	for i := 0; i < 40; i++ {
		if _, err := c.AddWidget(document.KindButton); err != nil {
			b.Fatal(err)
		}
	}
	_ = doc
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = buildSnapshot(c)
	}
}

// BenchmarkFrameRenderAfterSelect 是"真实整帧"基准（C-301）：选中一个部件后
// 连 **Image() 光栅化** 一起算，才能捕捉绘制回归（布局基准只看几何）。
func BenchmarkFrameRenderAfterSelect(b *testing.B) {
	c := NewDefaultController(storage.NewJSONFileStore())
	a := NewAppWithController(c)
	a.needFit = false
	c.SetViewport(IdentityTransform())
	for i := 0; i < 20; i++ {
		if _, err := c.AddWidget(document.KindButton); err != nil {
			b.Fatal(err)
		}
	}
	id := c.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Select(id)
		tt.Frame()
		_ = tt.Image() // 真正的光栅化：把绘制成本算进来
	}
}

// BenchmarkFrameAfterSelect 是常驻基准：选中一个部件后重绘一帧的成本
// （只含布局与场景重建，不含 Image() 光栅化，便于与整帧基准对比）。
func BenchmarkFrameAfterSelect(b *testing.B) {
	c := NewDefaultController(storage.NewJSONFileStore())
	a := NewAppWithController(c)
	a.needFit = false
	c.SetViewport(IdentityTransform())
	for i := 0; i < 20; i++ {
		if _, err := c.AddWidget(document.KindButton); err != nil {
			b.Fatal(err)
		}
	}
	id := c.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Select(id)
		tt.Frame()
	}
}
