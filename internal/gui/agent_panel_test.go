package gui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
)

// ── 智能体协作信任控件（C-204 / C-207 / C-206） ─────────────────────────────

// agentEdit 让"智能体"改一次选中的部件（AuthorAgent 的事务）。
func agentEdit(t *testing.T, a *App, id, summary string) {
	t.Helper()
	if _, err := a.ctl.Bus().Apply(command.Transaction{
		Author:  document.AuthorAgent,
		Summary: summary,
		Ops: []command.Op{
			{Type: command.OpRename, PageID: a.ctl.PageID(), NodeID: id, Name: "renamed_by_agent"},
		},
	}); err != nil {
		t.Fatalf("agent transaction: %v", err)
	}
}

// TestAgentChangesListAndLocate 最近变更列表可定位（C-207）。
func TestAgentChangesListAndLocate(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	agentEdit(t, a, id, "tighten the toolbar")

	changes := a.ctl.AgentChanges()
	if len(changes) != 1 {
		t.Fatalf("changes = %d, want 1", len(changes))
	}
	if changes[0].Summary != "tighten the toolbar" || changes[0].PageName != mustPage(t, a.ctl).Name {
		t.Fatalf("change = %+v", changes[0])
	}
	if len(changes[0].NodeIDs) != 1 || changes[0].NodeIDs[0] != id {
		t.Fatalf("changed nodes = %v, want %q", changes[0].NodeIDs, id)
	}

	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 工具栏出现"定位变更"，点一下选中被改的部件。
	a.ctl.Select(mustPage(t, a.ctl).Root.ID)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("open more: %v", err)
	}
	if err := tt.Click("定位变更"); err != nil {
		t.Fatalf("locate button: %v", err)
	}
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != id {
		t.Fatalf("selection = %q, want the changed node", got)
	}

	// 连接面板里也有变更列表，条目本身可点。
	a.agentOpen.Set(true)
	tt.Frame()
	if !tt.HasText("最近变更") {
		t.Fatalf("agent panel has no change list: %v", tt.Texts())
	}
	a.ctl.Select(mustPage(t, a.ctl).Root.ID)
	tt.Frame()
	if err := tt.Click("定位变更：tighten the toolbar"); err != nil {
		t.Fatalf("click change row: %v", err)
	}
	tt.Frame()
	if got := a.ctl.SelectedNodeID(); got != id {
		t.Fatalf("selection = %q, want the changed node", got)
	}
	if a.agentOpen.Peek() {
		t.Fatal("the agent panel should close after locating")
	}
}

// TestAgentChangesCap 变更记录只保留最近 N 条。
func TestAgentChangesCap(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	for i := 0; i < AgentChanges+3; i++ {
		agentEdit(t, a, id, "edit")
	}
	if got := len(a.ctl.AgentChanges()); got != AgentChanges {
		t.Fatalf("changes = %d, want %d", got, AgentChanges)
	}
	// 最新的一条排在最前。
	if got := a.ctl.AgentChanges()[0].Revision; got != a.ctl.Revision() {
		t.Fatalf("first change rev = %d, want the latest %d", got, a.ctl.Revision())
	}
}

// TestAgentPauseToggle 暂停/恢复开关：状态可见、Bridge 写入被拒。
func TestAgentPauseToggle(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if a.ctl.AgentPaused() {
		t.Fatal("agents start paused")
	}
	a.agentOpen.Set(true)
	tt.Frame()
	if !tt.HasText("当前：接收中") {
		t.Fatalf("panel does not show the gate state: %v", tt.Texts())
	}

	if err := tt.Click("暂停接收改动"); err != nil {
		t.Fatalf("pause: %v", err)
	}
	tt.Frame()
	if !a.ctl.AgentPaused() {
		t.Fatal("pause did not take effect")
	}
	if !tt.HasText("当前：已暂停") {
		t.Fatalf("panel does not show the paused state: %v", tt.Texts())
	}
	// 状态栏常驻显示暂停。
	if !tt.HasText("⏸ 已暂停接收智能体改动") {
		t.Fatalf("status bar does not show the pause: %v", tt.Texts())
	}

	// 暂停期间 Bridge 写入被拒，读取照常。
	h := bridge.NewHandler(BridgeBackend{Controller: a.ctl})
	ops := []command.Op{{Type: command.OpRename, PageID: a.ctl.PageID(),
		NodeID: mustPage(t, a.ctl).Root.ID, Name: "should_not_apply"}}
	params, err := json.Marshal(bridge.ApplyParams{
		Summary: "x", Ops: ops,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := h.Handle(bridge.Request{
		JSONRPC: bridge.JSONRPCVersion, ID: json.RawMessage("1"),
		Method: bridge.MethodApply, Params: params,
	})
	if resp.Error == nil {
		t.Fatal("a paused backend accepted an agent write")
	}
	if !strings.Contains(resp.Error.Message, "暂停") {
		t.Fatalf("error = %q, want it to explain the pause", resp.Error.Message)
	}
	// 读接口不受影响。
	if read := h.Handle(bridge.Request{
		JSONRPC: bridge.JSONRPCVersion, ID: json.RawMessage("2"), Method: bridge.MethodSummary,
	}); read.Error != nil {
		t.Fatalf("reads broke while paused: %+v", read.Error)
	}

	// 恢复。
	if err := tt.Click("恢复接收改动"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	tt.Frame()
	if a.ctl.AgentPaused() {
		t.Fatal("resume did not take effect")
	}
	if tt.HasText("⏸ 已暂停接收智能体改动") {
		t.Fatal("the pause notice survived the resume")
	}
}

// ── 持久保存指示（C-112）与发现文件禁用（C-210） ──────────────────────────

// TestSavedIndicatorPersists 状态栏常驻"已保存 / 未保存改动 / 未命名"。
func TestSavedIndicatorPersists(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 没有落地路径：未命名。
	if !tt.HasText("未命名") {
		t.Fatalf("no untitled indicator: %v", tt.Texts())
	}

	path := t.TempDir() + "/saved.wishframe.json"
	if err := a.ctl.SaveAs(path); err != nil {
		t.Fatalf("save as: %v", err)
	}
	a.refresh()
	tt.Frame()
	if !tt.HasText("已保存") {
		t.Fatalf("no saved indicator after saving: %v", tt.Texts())
	}

	// 再改一笔：立刻变成"未保存改动"。
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	tt.Frame()
	if !tt.HasText("未保存改动") {
		t.Fatalf("no dirty indicator after editing: %v", tt.Texts())
	}
	// 这条指示不依赖那个会消失的状态栏消息。
	a.msg.Set("")
	a.refresh()
	tt.Frame()
	if !tt.HasText("未保存改动") {
		t.Fatal("the save indicator vanished with the transient message")
	}
}

// TestCopyDiscoveryDisabledWithoutPath 没有发现文件时按钮禁用（C-210）。
func TestCopyDiscoveryDisabledWithoutPath(t *testing.T) {
	a := newTestApp(t)
	a.agentOpen.Set(true)
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if a.bridgeDiscAt != "" {
		t.Fatalf("fixture has a discovery path: %q", a.bridgeDiscAt)
	}
	// 禁用状态下点击不该写剪贴板、也不该说"已复制"。
	a.msg.Set("")
	_ = tt.Click("复制发现文件路径")
	tt.Frame()
	if strings.Contains(a.msg.Peek(), "已复制") {
		t.Fatalf("an empty discovery path was reported as copied: %q", a.msg.Peek())
	}

	// 有路径时按钮可用。
	a.bridgeDiscAt = "/tmp/wishframe-1234.json"
	a.refresh()
	tt.Frame()
	if err := tt.Click("复制发现文件路径"); err != nil {
		t.Fatalf("copy with a path: %v", err)
	}
	tt.Frame()
	if !strings.Contains(a.msg.Peek(), "已复制发现文件路径") {
		t.Fatalf("copy did not report success: %q", a.msg.Peek())
	}
}
