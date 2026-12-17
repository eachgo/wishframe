package gui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

func newTestController(t *testing.T) *Controller {
	t.Helper()
	return NewDefaultController(storage.NewJSONFileStore())
}

func mustAddWidget(t *testing.T, c *Controller, kind document.NodeKind) string {
	t.Helper()
	if _, err := c.AddWidget(kind); err != nil {
		t.Fatalf("AddWidget(%s): %v", kind, err)
	}
	id := c.SelectedNodeID()
	if id == "" {
		t.Fatalf("AddWidget(%s) did not select the new node", kind)
	}
	return id
}

func mustNode(t *testing.T, c *Controller, id string) *document.Node {
	t.Helper()
	page, ok := c.Page()
	if !ok {
		t.Fatal("no page")
	}
	n, ok := page.FindNode(id)
	if !ok {
		t.Fatalf("node %q not found", id)
	}
	return n
}

func TestNewDefaultDocument(t *testing.T) {
	doc := NewDefaultDocument()
	if err := doc.Validate(); err != nil {
		t.Fatalf("default document invalid: %v", err)
	}
	if len(doc.Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(doc.Pages))
	}
	page := doc.Pages[0]
	if page.Name != DefaultPageName {
		t.Fatalf("page name = %q, want %q", page.Name, DefaultPageName)
	}
	if page.Viewport.W != DefaultWidth || page.Viewport.H != DefaultHeight {
		t.Fatalf("viewport = %gx%g", page.Viewport.W, page.Viewport.H)
	}
	if page.Root == nil || page.Root.Kind != document.KindContainer {
		t.Fatalf("root = %+v", page.Root)
	}
}

func TestAddWidgetCommitsThroughBus(t *testing.T) {
	c := newTestController(t)
	if c.Revision() != 0 {
		t.Fatalf("initial revision = %d, want 0", c.Revision())
	}

	id := mustAddWidget(t, c, document.KindButton)
	if c.Revision() != 1 {
		t.Fatalf("revision after add = %d, want 1", c.Revision())
	}
	n := mustNode(t, c, id)
	if n.Kind != document.KindButton {
		t.Fatalf("kind = %s", n.Kind)
	}
	if n.Name != "button" {
		t.Fatalf("name = %q, want button", n.Name)
	}
	if n.Props == nil || n.Props.Label != "Button" {
		t.Fatalf("props = %+v", n.Props)
	}

	// 第二个同类部件自动取名 button_2，不破坏"按名指代"的约定。
	second := mustAddWidget(t, c, document.KindButton)
	if got := mustNode(t, c, second).Name; got != "button_2" {
		t.Fatalf("second name = %q, want button_2", got)
	}

	// 撤销后回到没有部件、且选中的部件消失的状态。
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, ok := c.Page(); !ok {
		t.Fatal("page vanished after undo")
	}
	page, _ := c.Page()
	if _, ok := page.FindNode(second); ok {
		t.Fatal("second widget survived undo")
	}
	if c.SelectedNodeID() != "" {
		t.Fatalf("selection = %q, want cleared after undo of add", c.SelectedNodeID())
	}
}

func TestAddWidgetNestsInSelectedContainer(t *testing.T) {
	c := newTestController(t)
	containerID := mustAddWidget(t, c, document.KindContainer)
	mustAddWidget(t, c, document.KindButton)

	container := mustNode(t, c, containerID)
	if len(container.Children) != 1 {
		t.Fatalf("container children = %d, want 1", len(container.Children))
	}
	if container.Children[0].Kind != document.KindButton {
		t.Fatalf("nested kind = %s", container.Children[0].Kind)
	}
}

func TestDragCommitsExactlyOneUndoRecord(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	orig := mustNode(t, c, id).Rect
	revBefore := c.Revision()

	if err := c.BeginDrag(id, orig.X+10, orig.Y+10); err != nil {
		t.Fatalf("BeginDrag: %v", err)
	}
	// 拖拽过程中反复更新预览：期间不得产生任何事务。
	for i := 0; i < 5; i++ {
		if err := c.UpdateDrag(orig.X+10+float64(i)*8, orig.Y+10+float64(i)*8); err != nil {
			t.Fatalf("UpdateDrag: %v", err)
		}
		if c.Revision() != revBefore {
			t.Fatalf("preview bumped revision to %d", c.Revision())
		}
		draft, ok := c.Dragging()
		if !ok || draft.Mode != DragMove {
			t.Fatalf("draft = %+v ok=%v", draft, ok)
		}
	}
	want := document.Rect{X: orig.X + 42, Y: orig.Y + 42, W: orig.W, H: orig.H}
	if err := c.UpdateDrag(orig.X+52, orig.Y+52); err != nil {
		t.Fatalf("UpdateDrag: %v", err)
	}
	if _, err := c.CommitDrag(); err != nil {
		t.Fatalf("CommitDrag: %v", err)
	}
	if c.Revision() != revBefore+1 {
		t.Fatalf("revision = %d, want %d (one transaction)", c.Revision(), revBefore+1)
	}
	requireRect(t, mustNode(t, c, id).Rect, want)

	// 一次撤销就回到原位，且部件本身还在：说明整段拖拽只占用一条撤销记录。
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	requireRect(t, mustNode(t, c, id).Rect, orig)
	if !c.CanUndo() {
		t.Fatal("undo stack emptied: the drag must have left the add transaction")
	}
}

func TestDragWithoutMovementIsNotCommitted(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	rect := mustNode(t, c, id).Rect

	if err := c.BeginDrag(id, 5, 5); err != nil {
		t.Fatalf("BeginDrag: %v", err)
	}
	if _, err := c.CommitDrag(); err != ErrNoChange {
		t.Fatalf("CommitDrag = %v, want ErrNoChange", err)
	}
	rev := c.Revision()
	requireRect(t, mustNode(t, c, id).Rect, rect)
	if rev != c.Revision() {
		t.Fatal("no-op drag changed the revision")
	}
}

func TestDragSnapsToSiblingEdge(t *testing.T) {
	c := newTestController(t)
	left := mustAddWidget(t, c, document.KindText)
	leftRect := mustNode(t, c, left).Rect
	moving := mustAddWidget(t, c, document.KindButton)
	movingRect := mustNode(t, c, moving).Rect

	// 把按钮拖到"文本右边缘差 3 像素"的位置：吸附后左边缘应与文本右边缘对齐。
	targetX := leftRect.X + leftRect.W
	dx := targetX - movingRect.X - 3
	if err := c.BeginDrag(moving, movingRect.X+10, movingRect.Y+10); err != nil {
		t.Fatalf("BeginDrag: %v", err)
	}
	if err := c.UpdateDrag(movingRect.X+dx+10, movingRect.Y+10); err != nil {
		t.Fatalf("UpdateDrag: %v", err)
	}
	if guides := c.Guides(); !guideAt(guides, GuideVertical, targetX) {
		t.Fatalf("missing snap guide at %g: %+v", targetX, guides)
	}
	if _, err := c.CommitDrag(); err != nil {
		t.Fatalf("CommitDrag: %v", err)
	}
	if got := mustNode(t, c, moving).Rect.X; !nearly(got, targetX) {
		t.Fatalf("committed X = %g, want snapped %g", got, targetX)
	}
}

func TestDragSnapsToGrid(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindText)
	rect := mustNode(t, c, id).Rect
	c.SetGridEnabled(true)
	c.SetGridSize(8)

	if err := c.BeginDrag(id, rect.X+1, rect.Y+1); err != nil {
		t.Fatalf("BeginDrag: %v", err)
	}
	// 拖到 x = 21，网格吸附后应落在 8 的整数倍（24）上。
	if err := c.UpdateDrag(rect.X+6, rect.Y+1); err != nil {
		t.Fatalf("UpdateDrag: %v", err)
	}
	if _, err := c.CommitDrag(); err != nil {
		t.Fatalf("CommitDrag: %v", err)
	}
	got := mustNode(t, c, id).Rect.X
	if math.Mod(got, 8) != 0 {
		t.Fatalf("committed X = %g, want a multiple of 8", got)
	}
}

func TestResizeClampsToMinSizeAndCommitsOnce(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	orig := mustNode(t, c, id).Rect
	revBefore := c.Revision()

	if err := c.BeginResize(id, HandleW, orig.X, orig.Y+orig.H/2); err != nil {
		t.Fatalf("BeginResize: %v", err)
	}
	if err := c.UpdateResize(orig.X+1000, orig.Y+orig.H/2); err != nil {
		t.Fatalf("UpdateResize: %v", err)
	}
	draft, ok := c.Dragging()
	if !ok || draft.Mode != DragResize {
		t.Fatalf("draft = %+v ok=%v", draft, ok)
	}
	if !nearly(draft.Rect.W, MinNodeWidth) {
		t.Fatalf("preview width = %g, want MinNodeWidth", draft.Rect.W)
	}
	if _, err := c.CommitResize(); err != nil {
		t.Fatalf("CommitResize: %v", err)
	}
	if c.Revision() != revBefore+1 {
		t.Fatalf("revision = %d, want one transaction", c.Revision())
	}
	got := mustNode(t, c, id).Rect
	if !nearly(got.W, MinNodeWidth) {
		t.Fatalf("committed width = %g, want %g", got.W, MinNodeWidth)
	}
	if !nearly(got.X+got.W, orig.X+orig.W) {
		t.Fatalf("right edge moved: %g vs %g", got.X+got.W, orig.X+orig.W)
	}
}

func TestRenameRejectsDuplicateAndKeepsDocument(t *testing.T) {
	c := newTestController(t)
	first := mustAddWidget(t, c, document.KindButton)
	second := mustAddWidget(t, c, document.KindButton)
	secondName := mustNode(t, c, second).Name
	firstName := mustNode(t, c, first).Name
	rev := c.Revision()

	c.Select(second)
	if _, err := c.RenameSelected(firstName); err == nil {
		t.Fatal("renaming to a sibling's name must fail")
	}
	if c.Revision() != rev {
		t.Fatal("rejected rename must not commit anything")
	}
	if got := mustNode(t, c, second).Name; got != secondName {
		t.Fatalf("name = %q, want unchanged %q", got, secondName)
	}

	// 合法改名成功，并成为一条可撤销事务。
	c.Select(second)
	if _, err := c.RenameSelected("submit_button"); err != nil {
		t.Fatalf("RenameSelected: %v", err)
	}
	if got := mustNode(t, c, second).Name; got != "submit_button" {
		t.Fatalf("name = %q, want submit_button", got)
	}
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustNode(t, c, second).Name; got != secondName {
		t.Fatalf("after undo name = %q, want %q", got, secondName)
	}
}

func TestRenameEmptyNameRejected(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	c.Select(id)
	if _, err := c.RenameSelected("   "); err == nil {
		t.Fatal("blank name must be rejected")
	}
}

func TestDeleteSelectedRemovesAnnotations(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	if _, err := c.AddNodeAnnotation(id, document.AnnotationBehavior, "双击直接改名"); err != nil {
		t.Fatalf("AddNodeAnnotation: %v", err)
	}
	pageID := c.PageID()
	if got := c.AnnotationsFor(id, pageID); len(got) != 1 {
		t.Fatalf("annotations = %d, want 1", len(got))
	}

	c.Select(id)
	if _, err := c.DeleteSelected(); err != nil {
		t.Fatalf("DeleteSelected: %v", err)
	}
	page, _ := c.Page()
	if _, ok := page.FindNode(id); ok {
		t.Fatal("node still present after delete")
	}
	if got := c.AnnotationsFor(id, pageID); len(got) != 0 {
		t.Fatalf("annotations = %d, want 0 after delete", len(got))
	}
	if c.SelectedNodeID() != "" {
		t.Fatalf("selection = %q, want cleared", c.SelectedNodeID())
	}
}

func TestToggleAnnotationStatus(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	if _, err := c.AddNodeAnnotation(id, document.AnnotationQuestion, "这里要不要放分页？"); err != nil {
		t.Fatalf("AddNodeAnnotation: %v", err)
	}
	anns := c.AnnotationsFor(id, c.PageID())
	if len(anns) != 1 || anns[0].Status != document.StatusOpen {
		t.Fatalf("annotations = %+v", anns)
	}
	annID := anns[0].ID

	if _, err := c.ToggleAnnotationStatus(annID); err != nil {
		t.Fatalf("ToggleAnnotationStatus: %v", err)
	}
	anns = c.AnnotationsFor(id, c.PageID())
	if anns[0].Status != document.StatusResolved {
		t.Fatalf("status = %q, want resolved", anns[0].Status)
	}
	if _, err := c.ToggleAnnotationStatus(annID); err != nil {
		t.Fatalf("ToggleAnnotationStatus: %v", err)
	}
	anns = c.AnnotationsFor(id, c.PageID())
	if anns[0].Status != document.StatusOpen {
		t.Fatalf("status = %q, want open", anns[0].Status)
	}
}

func TestAnnotationRequiresBody(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindText)
	if _, err := c.AddNodeAnnotation(id, document.AnnotationIntent, "  "); err == nil {
		t.Fatal("empty body must be rejected")
	}
}

func TestSaveAndOpenRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "prototype.wishframe.json")

	c := newTestController(t)
	btn := mustAddWidget(t, c, document.KindButton)
	toolbar := mustAddWidget(t, c, document.KindToolbar)
	if _, err := c.AddNodeAnnotation(btn, document.AnnotationConstraint, "与工具栏右对齐"); err != nil {
		t.Fatalf("annotate: %v", err)
	}
	c.Select(toolbar)
	if _, err := c.RenameSelected("main_toolbar"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if err := c.SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	if c.Dirty() {
		t.Fatal("dirty after save")
	}
	if c.Path() != path {
		t.Fatalf("path = %q", c.Path())
	}

	if _, err := os.ReadFile(path); err != nil {
		t.Fatal(err)
	}

	reopened := newTestController(t)
	if err := reopened.Open(path); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if reopened.Dirty() {
		t.Fatal("dirty after open")
	}
	if reopened.Path() != path {
		t.Fatalf("path = %q", reopened.Path())
	}
	got, err := json.Marshal(reopened.Document())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("empty document json")
	}
	// 同一文档重新序列化后必须与写盘内容完全一致（revision 与顺序都稳定）。
	first, err := json.Marshal(c.Document())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(first) {
		t.Fatalf("round trip mismatch:\n saved: %s\n opened: %s", first, got)
	}
}

func TestSaveWithoutPathFails(t *testing.T) {
	c := newTestController(t)
	if err := c.Save(); err != ErrNoPath {
		t.Fatalf("Save = %v, want ErrNoPath", err)
	}
}

func TestOpenRebindsSubscriptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.wishframe.json")
	if err := NewDefaultController(storage.NewJSONFileStore()).SaveAs(path); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}

	c := newTestController(t)
	var events []command.Event
	unsub := c.Subscribe(func(ev command.Event) { events = append(events, ev) })
	defer unsub()

	if err := c.Open(path); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := c.AddWidget(document.KindTable); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1 after Open rebinding", len(events))
	}
	if events[0].Author != document.AuthorHuman {
		t.Fatalf("author = %q, want human", events[0].Author)
	}
}

func TestUndoRedoStackIsSharedWithAgent(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindText)
	orig := mustNode(t, c, id).Rect

	// 智能体提交的事务同样落在同一条撤销栈里。
	moved := document.Rect{X: orig.X + 200, Y: orig.Y + 120, W: orig.W, H: orig.H}
	if _, err := c.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent moves the caption",
		Ops: []command.Op{{
			Type: command.OpMoveResize, PageID: c.PageID(), NodeID: id, Rect: &moved,
		}},
	}); err != nil {
		t.Fatalf("agent tx: %v", err)
	}
	requireRect(t, mustNode(t, c, id).Rect, moved)

	if _, err := c.Undo(); err != nil {
		t.Fatalf("human undo: %v", err)
	}
	requireRect(t, mustNode(t, c, id).Rect, orig)

	if _, err := c.Redo(); err != nil {
		t.Fatalf("redo: %v", err)
	}
	requireRect(t, mustNode(t, c, id).Rect, moved)
}

func TestHighlightedIsCopied(t *testing.T) {
	c := newTestController(t)
	ids := []string{"n_0001"}
	c.SetHighlighted(ids)
	ids[0] = "mutated"
	if got := c.HighlightedNodeIDs(); len(got) != 1 || got[0] != "n_0001" {
		t.Fatalf("highlighted = %v", got)
	}
	c.ClearHighlighted()
	if got := c.HighlightedNodeIDs(); len(got) != 0 {
		t.Fatalf("highlighted = %v after clear", got)
	}
}

// ── M2：外部（Bridge / 智能体）直接提交事务 ─────────────────────────────────

// TestAgentTransactionViaBusUpdatesController 验证智能体绕过 GUI 直接向
// Bus 提交事务时，控制器会自动同步脏标记、选区和变更高亮。
func TestAgentTransactionViaBusUpdatesController(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	orig := mustNode(t, c, id).Rect

	// 人类保存一次，把脏标记清零。
	dir := t.TempDir()
	if err := c.SaveAs(filepath.Join(dir, "agent.wishframe.json")); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	if c.Dirty() {
		t.Fatal("dirty after save")
	}

	var notifications atomic.Int64
	unsub := c.OnChange(func() { notifications.Add(1) })
	defer unsub()

	moved := document.Rect{X: orig.X + 120, Y: orig.Y + 90, W: orig.W, H: orig.H}
	if _, err := c.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent drafts the header",
		Ops: []command.Op{{
			Type: command.OpMoveResize, PageID: c.PageID(), NodeID: id, Rect: &moved,
		}},
	}); err != nil {
		t.Fatalf("agent tx: %v", err)
	}

	if !c.Dirty() {
		t.Fatal("agent transaction must mark the document dirty")
	}
	// 高亮自动指向被改动的部件。
	got := c.HighlightedNodeIDs()
	if len(got) != 1 || got[0] != id {
		t.Fatalf("highlighted = %v, want [%s]", got, id)
	}
	at, summary := c.LastAgentActivity()
	if at.IsZero() || summary != "agent drafts the header" {
		t.Fatalf("agent activity = %v %q", at, summary)
	}
	// 状态只广播一次：控制器不重复通知，GUI 也只重绘一次。
	if n := notifications.Load(); n != 1 {
		t.Fatalf("notifications = %d, want 1", n)
	}

	// 人类的一次撤销就能把智能体的批量修改整条撤回。
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	requireRect(t, mustNode(t, c, id).Rect, orig)
}

// TestSelectionPrunedWhenAgentDeletesNode 智能体删掉选中部件后，选区必须清空，
// 否则检查器会拿着一个悬空 ID 崩掉。
func TestSelectionPrunedWhenAgentDeletesNode(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindButton)
	c.Select(id)

	if _, err := c.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: "agent removes the button",
		Ops:     []command.Op{{Type: command.OpDeleteNode, PageID: c.PageID(), NodeID: id}},
	}); err != nil {
		t.Fatalf("agent tx: %v", err)
	}
	if c.SelectedNodeID() != "" {
		t.Fatalf("selection = %q, want cleared", c.SelectedNodeID())
	}
	if _, ok := c.SelectedNode(); ok {
		t.Fatal("SelectedNode returned a deleted node")
	}
}

// TestHumanTransactionsDoNotHighlight 人类自己的修改不制造"智能体变更高亮"。
func TestHumanTransactionsDoNotHighlight(t *testing.T) {
	c := newTestController(t)
	if _, err := c.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	if got := c.HighlightedNodeIDs(); len(got) != 0 {
		t.Fatalf("highlighted = %v after a human edit, want none", got)
	}
}

// TestBridgeBackendAdapter Controller 通过轻量适配器满足 bridge.Backend。
func TestBridgeBackendAdapter(t *testing.T) {
	c := newTestController(t)
	var backend bridge.Backend = BridgeBackend{Controller: c}

	if backend.Bus() != c.Bus() {
		t.Fatal("Bus() must be the very same command bus")
	}
	path := filepath.Join(t.TempDir(), "via-bridge.wishframe.json")
	if backend.FilePath() != "" {
		t.Fatalf("FilePath = %q, want empty before saving", backend.FilePath())
	}
	if err := backend.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if backend.FilePath() != path || c.Path() != path {
		t.Fatalf("path = %q / %q, want %q", backend.FilePath(), c.Path(), path)
	}
	if c.Dirty() {
		t.Fatal("saving through the bridge must clear the dirty flag")
	}
	if err := backend.Save(""); err != nil {
		t.Fatalf("Save(\"\"): %v", err)
	}
}

// ── M3：自动布局与动态状态的编辑接口 ────────────────────────────────────────

func TestSetNodeLayoutValidation(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindContainer)
	root := mustPage(t, c).Root.ID

	if _, err := c.SetNodeLayout(id, nil); err == nil {
		t.Fatal("nil layout must be rejected")
	}
	if _, err := c.SetNodeLayout(id, &document.Layout{Mode: "diagonal"}); err == nil {
		t.Fatal("invalid mode must be rejected")
	}
	if _, err := c.SetNodeLayout(id, &document.Layout{Mode: document.LayoutRow, Gap: -1}); err == nil {
		t.Fatal("negative gap must be rejected")
	}
	if _, err := c.SetNodeLayout("n_ghost", &document.Layout{Mode: document.LayoutRow}); err == nil {
		t.Fatal("unknown node must be rejected")
	}

	// 合法设置会提交一条可撤销事务。
	rev := c.Revision()
	if _, err := c.SetNodeLayout(root, &document.Layout{
		Mode: document.LayoutRow, Gap: 8, Padding: 4, Align: document.AlignCenter,
	}); err != nil {
		t.Fatalf("SetNodeLayout: %v", err)
	}
	if c.Revision() != rev+1 {
		t.Fatalf("revision = %d, want one transaction", c.Revision())
	}
	got := mustPage(t, c).Root.Layout
	if got == nil || got.Mode != document.LayoutRow || got.Gap != 8 || got.Align != document.AlignCenter {
		t.Fatalf("layout = %+v", got)
	}

	// 同一套参数再设一次：没有变化，不产生事务。
	if _, err := c.SetNodeLayout(root, &document.Layout{
		Mode: document.LayoutRow, Gap: 8, Padding: 4, Align: document.AlignCenter,
	}); err != ErrNoChange {
		t.Fatalf("repeat = %v, want ErrNoChange", err)
	}
	if _, err := c.Undo(); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := mustPage(t, c).Root.Layout; got == nil || got.Mode != document.LayoutFree {
		t.Fatalf("after undo layout = %+v", got)
	}
}

func TestStateEditing(t *testing.T) {
	c := newTestController(t)
	panel := mustAddWidget(t, c, document.KindContainer)
	a := mustAddWidget(t, c, document.KindButton)
	// 插入后选中态变成按钮，先选回容器，第二个按钮才落在容器里。
	c.Select(panel)
	b := mustAddWidget(t, c, document.KindButton)
	c.Select(panel)
	pageID := c.PageID()

	// 未知状态不能激活。
	if _, err := c.SetActiveState(pageID, panel, "nope"); err == nil {
		t.Fatal("activating an unknown state must fail")
	}
	// 空名字不再报错：它是"回到无状态（默认）"的写法（U-202）。
	if _, err := c.SetActiveState(pageID, panel, "  "); err != nil {
		t.Fatalf("clearing the active state: %v", err)
	}

	// 新状态：只让 a 可见，并激活。
	ev, err := c.UpsertState(pageID, panel, document.NodeState{
		Name: "empty", Visible: []string{a}, Text: "Nothing",
	}, true)
	if err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	if ev.Revision == 0 {
		t.Fatal("state upsert did not commit")
	}
	states, active := c.NodeStates(pageID, panel)
	if len(states) != 1 || states[0].Name != "empty" || active != "empty" {
		t.Fatalf("states = %+v active = %q", states, active)
	}
	node := mustNode(t, c, panel)
	if len(document.VisibleChildren(node)) != 1 {
		t.Fatalf("visible children = %d, want 1", len(document.VisibleChildren(node)))
	}
	if got := document.EffectiveText(node); got != "Nothing" {
		t.Fatalf("override text = %q", got)
	}

	// 未知子节点必须被拒绝，避免状态引用悬空 ID。
	if _, err := c.UpsertState(pageID, panel, document.NodeState{
		Name: "broken", Visible: []string{"n_ghost"},
	}, false); err == nil {
		t.Fatal("unknown visible child must be rejected")
	}

	// 激活已有状态时不能丢掉 Visible / Text。
	if _, err := c.SetActiveState(pageID, panel, "empty"); err != nil {
		t.Fatalf("SetActiveState: %v", err)
	}
	states, _ = c.NodeStates(pageID, panel)
	if len(states[0].Visible) != 1 || states[0].Text != "Nothing" {
		t.Fatalf("activation dropped the definition: %+v", states[0])
	}

	bID := b
	if _, err := c.UpsertState(pageID, panel, document.NodeState{
		Name: "both", Visible: []string{a, bID},
	}, false); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	states, _ = c.NodeStates(pageID, panel)
	if len(states) != 2 {
		t.Fatalf("states = %d, want 2", len(states))
	}

	// 删除激活中的状态：激活值随之一并清空。
	if _, err := c.DeleteState(pageID, panel, "empty"); err != nil {
		t.Fatalf("DeleteState: %v", err)
	}
	states, active = c.NodeStates(pageID, panel)
	if len(states) != 1 || states[0].Name != "both" || active != "" {
		t.Fatalf("after delete states = %+v active = %q", states, active)
	}
	if _, err := c.DeleteState(pageID, panel, "empty"); err == nil {
		t.Fatal("deleting a missing state must fail")
	}
}

func TestPageLevelStates(t *testing.T) {
	c := newTestController(t)
	pageID := c.PageID()

	if _, err := c.UpsertState(pageID, "", document.NodeState{Name: "loading", Text: "Loading…"}, true); err != nil {
		t.Fatalf("UpsertState: %v", err)
	}
	states, active := c.NodeStates(pageID, "")
	if len(states) != 1 || active != "loading" {
		t.Fatalf("page states = %+v active = %q", states, active)
	}
	page := mustPage(t, c)
	if state, ok := document.ActivePageState(page); !ok || state.Name != "loading" {
		t.Fatalf("active page state = %+v ok=%v", state, ok)
	}
	if _, err := c.SetActiveState("p_ghost", "", "loading"); err == nil {
		t.Fatal("unknown page must fail")
	}
}

func TestBeginDragRefusedUnderAutoLayout(t *testing.T) {
	c := newTestController(t)
	panel := mustAddWidget(t, c, document.KindContainer)
	root := mustPage(t, c).Root.ID
	if _, err := c.SetNodeLayout(root, &document.Layout{Mode: document.LayoutColumn}); err != nil {
		t.Fatalf("SetNodeLayout: %v", err)
	}
	// panel 现在由 column 排布：位置由容器决定，拖动应当被明确拒绝。
	if err := c.BeginDrag(panel, 10, 10); err != ErrAutoLayout {
		t.Fatalf("BeginDrag = %v, want ErrAutoLayout", err)
	}
	// 缩放仍然允许（尺寸在自动布局里是有意义的）。
	rect := mustNode(t, c, panel).Rect
	if err := c.BeginResizeAt(panel, HandleE, rect.X+rect.W, rect.Y+rect.H/2, rect); err != nil {
		t.Fatalf("BeginResizeAt: %v", err)
	}
	if err := c.UpdateResize(rect.X+rect.W+50, rect.Y+rect.H/2); err != nil {
		t.Fatalf("UpdateResize: %v", err)
	}
	if _, err := c.CommitResize(); err != nil {
		t.Fatalf("CommitResize: %v", err)
	}
	if got := mustNode(t, c, panel).Rect.W; !nearly(got, rect.W+50) {
		t.Fatalf("width = %g, want %g", got, rect.W+50)
	}
}

// TestControllerOpensZipArchive GUI 也能打开 ZIP 归档：
// 存储按扩展名选择，Save 写回同一份归档。
func TestControllerOpensZipArchive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proto.wishframe")

	seed := NewDefaultDocument()
	seed.Pages[0].Root.Children = append(seed.Pages[0].Root.Children, &document.Node{
		ID: "n_0100", Name: "seed_label", Kind: document.KindText,
		Rect: document.Rect{X: 10, Y: 10, W: 120, H: 24},
	})
	if err := storage.NewZipStore().Save(path, seed); err != nil {
		t.Fatalf("save archive: %v", err)
	}

	c := newTestController(t)
	if err := c.Open(path); err != nil {
		t.Fatalf("Open archive: %v", err)
	}
	if c.Path() != path || c.Dirty() {
		t.Fatalf("path = %q dirty = %v", c.Path(), c.Dirty())
	}
	page, ok := c.Page()
	if !ok || len(page.Root.Children) != 1 {
		t.Fatalf("page = %+v ok=%v", page, ok)
	}

	// 编辑之后 Save 必须写回归档（而不是在别处生成一个 JSON）。
	c.Select(page.Root.ID)
	if _, err := c.AddWidget(document.KindButton); err != nil {
		t.Fatalf("AddWidget: %v", err)
	}
	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded, err := storage.NewZipStore().Load(path)
	if err != nil {
		t.Fatalf("reload archive: %v", err)
	}
	if got := len(reloaded.Pages[0].Root.Children); got != 2 {
		t.Fatalf("archive children = %d, want 2", got)
	}
	if reloaded.Revision != 1 {
		t.Fatalf("revision = %d, want 1", reloaded.Revision)
	}
}

// TestBeginDragAllowsOverlayChild 自动布局容器里的 overlay 子节点位置由自己决定，
// 因此必须允许拖动；流式子节点仍然拒绝。
func TestBeginDragAllowsOverlayChild(t *testing.T) {
	c := newTestController(t)
	panel := mustAddWidget(t, c, document.KindCard)
	root := mustPage(t, c).Root.ID
	if _, err := c.SetNodeLayout(root, &document.Layout{Mode: document.LayoutColumn}); err != nil {
		t.Fatalf("SetNodeLayout: %v", err)
	}

	// 流式：拒绝。
	if err := c.BeginDrag(panel, 10, 10); err != ErrAutoLayout {
		t.Fatalf("flow child BeginDrag = %v, want ErrAutoLayout", err)
	}

	// 叠层：允许。
	if _, err := c.SetPlacement(panel, &document.PlacementSpec{
		Position: document.PlacementOverlay, Anchor: document.AnchorBottomCenter,
	}); err != nil {
		t.Fatalf("SetPlacement: %v", err)
	}
	if err := c.BeginDrag(panel, 10, 10); err != nil {
		t.Fatalf("overlay child BeginDrag: %v", err)
	}
	if err := c.UpdateDrag(40, 60); err != nil {
		t.Fatalf("UpdateDrag: %v", err)
	}
	if _, err := c.CommitDrag(); err != nil {
		t.Fatalf("CommitDrag: %v", err)
	}
}

// TestSetPlacementCommitsAndClears 定位参数的编辑接口。
func TestSetPlacementCommitsAndClears(t *testing.T) {
	c := newTestController(t)
	id := mustAddWidget(t, c, document.KindCard)
	pageID := c.PageID()

	rev := c.Revision()
	if _, err := c.SetPlacement(id, &document.PlacementSpec{
		Position: document.PlacementOverlay,
		WMode:    document.SizePercent, WPct: f64ptr(50),
		Anchor: document.AnchorTopRight,
	}); err != nil {
		t.Fatalf("SetPlacement: %v", err)
	}
	if c.Revision() != rev+1 {
		t.Fatalf("revision = %d, want one transaction", c.Revision())
	}
	got := mustNode(t, c, id).Placement
	if got == nil || got.Anchor != document.AnchorTopRight || *got.WPct != 50 {
		t.Fatalf("placement = %+v", got)
	}

	// 相同参数再设一次：不产生事务。
	if _, err := c.SetPlacement(id, got.Clone()); err != ErrNoChange {
		t.Fatalf("repeat = %v, want ErrNoChange", err)
	}

	// 撤销 → 回到没有定位。
	if _, err := c.Undo(); err != nil {
		t.Fatal(err)
	}
	if mustNode(t, c, id).Placement != nil {
		t.Fatal("undo did not remove the placement")
	}

	// 清空接口（上面撤销后本来就是空的，先设再清）。
	if _, err := c.SetPlacement(id, &document.PlacementSpec{Anchor: document.AnchorCenter}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ClearPlacement(id); err != nil {
		t.Fatalf("ClearPlacement: %v", err)
	}
	if mustNode(t, c, id).Placement != nil {
		t.Fatal("ClearPlacement did not clear")
	}
	if _, err := c.ClearPlacement(id); err != ErrNoChange {
		t.Fatalf("clear twice = %v, want ErrNoChange", err)
	}
	_ = pageID
}

func f64ptr(v float64) *float64 { return &v }
