package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 检查器补齐已建模的引擎属性：定位、占位符形状、按钮图文、分段默认项。

// TestGuardPlacementEditing 定位表单：能设、能改、能清，且都走命令总线可撤销。
func TestGuardPlacementEditing(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindCard); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 默认收起，但入口存在（定位是进阶项，折叠在检查器末尾）。
	if !tt.HasText("未设置定位") || !tt.HasText("设置定位…") {
		t.Fatalf("placement should start collapsed with an entry point: %v", tt.Texts())
	}
	a.placementOpen.Set(true)
	tt.Frame()

	// 选 overlay + 百分比宽度 + 底部居中锚点。
	a.placementPosition.Set(document.PlacementOverlay)
	a.placementWMode.Set(document.SizePercent)
	a.placementDrafts[pfWPct].Set("80")
	a.placementAnchor.Set(document.AnchorBottomCenter)
	a.placementDrafts[pfOffsetY].Set("-16")
	a.commitPlacement()

	got := mustNodeIn(t, a.ctl, id).Placement
	if got == nil || got.Position != document.PlacementOverlay || got.WMode != document.SizePercent ||
		got.WPct == nil || *got.WPct != 80 || got.Anchor != document.AnchorBottomCenter || got.OffsetY != -16 {
		t.Fatalf("placement = %+v", got)
	}

	// 撤销回到"没有定位"。
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatal(err)
	}
	if mustNodeIn(t, a.ctl, id).Placement != nil {
		t.Fatal("undo did not remove the placement")
	}
	if _, err := a.ctl.Redo(); err != nil {
		t.Fatal(err)
	}
	if mustNodeIn(t, a.ctl, id).Placement == nil {
		t.Fatal("redo lost the placement")
	}

	// 清除定位（按钮在折叠面板底部，直接走同一条动作）。
	a.clearPlacementFromInspector()
	tt.Frame()
	if mustNodeIn(t, a.ctl, id).Placement != nil {
		t.Fatal("clear did not remove the placement")
	}
}

// TestGuardPlacementRejectsBadNumbers 定位里的非法数值留在字段上并给出内联错误。
func TestGuardPlacementRejectsBadNumbers(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindCard); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	rev := a.ctl.Revision()
	a.placementOpen.Set(true)
	a.placementPosition.Set(document.PlacementOverlay)
	a.placementDrafts[pfWPct].Set("abc")
	a.commitPlacement()

	if a.ctl.Revision() != rev {
		t.Fatal("an invalid placement must not commit")
	}
	if got := a.fieldError(pfWPct); got == "" {
		t.Fatal("no inline error for the invalid percentage")
	}
	if mustNodeIn(t, a.ctl, id).Placement != nil {
		t.Fatal("placement leaked despite the invalid input")
	}
}

// TestGuardPlaceholderShapeSelector placeholder 的 shape 下拉真的改文档。
func TestGuardPlaceholderShapeSelector(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindPlaceholder); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("形状 shape") {
		t.Fatalf("inspector lacks the shape field: %v", tt.Texts())
	}
	a.propDrafts[propShape].Set(document.ShapeCapsule)
	if _, err := a.ctl.SetSelectedPropText(propShape, a.propDrafts[propShape].Peek()); err != nil {
		t.Fatalf("set shape: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.Shape; got != document.ShapeCapsule {
		t.Fatalf("shape = %q", got)
	}
	// 非法枚举被拒。
	if _, err := a.ctl.SetSelectedPropText(propShape, "star"); err == nil {
		t.Fatal("an unknown shape must be rejected")
	}
}

// TestGuardButtonIconAndArrange button 的 icon 与 arrange 两个字段都在，且能写。
func TestGuardButtonIconAndArrange(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindButton); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	for _, label := range []string{"图标 icon", "图文排布 arrange"} {
		if !tt.HasText(label) {
			t.Fatalf("inspector lacks %q: %v", label, tt.Texts())
		}
	}
	if _, err := a.ctl.SetSelectedPropText(propIcon, "play"); err != nil {
		t.Fatalf("set icon: %v", err)
	}
	if _, err := a.ctl.SetSelectedPropText(propArrange, document.ArrangeIconTop); err != nil {
		t.Fatalf("set arrange: %v", err)
	}
	props := mustNodeIn(t, a.ctl, id).Props
	if props.Icon != "play" || props.Arrange != document.ArrangeIconTop {
		t.Fatalf("props = %+v", props)
	}
	if _, err := a.ctl.SetSelectedPropText(propArrange, "icon_right"); err == nil {
		t.Fatal("an unknown arrange must be rejected")
	}
}

// TestGuardSegmentedActiveIndex segmented 的 active_index 可编辑且校验非负。
func TestGuardSegmentedActiveIndex(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindSegmented); err != nil {
		t.Fatal(err)
	}
	id := a.ctl.SelectedNodeID()
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	if !tt.HasText("默认选中 active_index") {
		t.Fatalf("inspector lacks active_index: %v", tt.Texts())
	}
	if _, err := a.ctl.SetSelectedPropNumber(propActiveIndex, 2); err != nil {
		t.Fatalf("set active_index: %v", err)
	}
	got := mustNodeIn(t, a.ctl, id).Props.ActiveIndex
	if got == nil || *got != 2 {
		t.Fatalf("active_index = %v", got)
	}
	if _, err := a.ctl.SetSelectedPropNumber(propActiveIndex, -3); err == nil {
		t.Fatal("a negative active_index must be rejected")
	}
	if _, err := a.ctl.Undo(); err != nil {
		t.Fatal(err)
	}
	// 撤销回到"没有指定"（v0.5 起 active_index 是指针，nil 表示沿用默认第一项）。
	if got := mustNodeIn(t, a.ctl, id).Props.ActiveIndex; got != nil {
		t.Fatalf("active_index after undo = %v, want nil", *got)
	}
	// 显式写 0 必须能被表达（曾经被 omitempty 吞掉）：渲染高亮第一项，JSON 里也在。
	if _, err := a.ctl.SetSelectedPropNumber(propActiveIndex, 0); err != nil {
		t.Fatalf("set active_index 0: %v", err)
	}
	if got := mustNodeIn(t, a.ctl, id).Props.ActiveIndex; got == nil || *got != 0 {
		t.Fatalf("active_index = %v, want an explicit 0", got)
	}
}
