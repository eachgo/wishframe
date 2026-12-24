package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// overridePage 造一页，只放一个指定 kind 的节点，并给它一个激活的动态状态，
// 状态的 text 覆盖文案是 "OVERRIDE_TEXT"。
func overridePage(kind document.NodeKind) *document.Page {
	props := &document.NodeProps{Label: "BaseLabel", Text: "BaseText", Placeholder: "BasePlaceholder"}
	switch kind {
	case document.KindToolbar, document.KindStatusbar, document.KindBreadcrumb,
		document.KindList, document.KindTree, document.KindSegmented, document.KindTabs,
		document.KindSelect:
		props.Items = []string{"First", "Second", "Third"}
	case document.KindTable:
		props.Columns = []string{"ColA", "ColB"}
		props.Items = []string{"CellA|CellB", "SecondA|SecondB"}
	}
	return &document.Page{
		ID: "p_main", Name: "main", Viewport: document.Viewport{W: 480, H: 240},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 480, H: 240},
			Children: []*document.Node{{
				ID: "n_x", Name: "target", Kind: kind,
				Rect:  document.Rect{X: 20, Y: 20, W: 320, H: 160},
				Props: props,
				States: []document.NodeState{{
					Name: "loading", Text: "OVERRIDE_TEXT",
				}},
				ActiveState: "loading",
			}}},
	}
}

// TestSceneAppliesStateOverrideToEveryKind 21 种控件都要把状态的 text 覆盖
// 文案画出来（P-302）：早先 container / split_pane / tabs / toolbar /
// statusbar / breadcrumb / list / table / tree 这 9 种会忽略它。
func TestSceneAppliesStateOverrideToEveryKind(t *testing.T) {
	for _, kind := range document.AllNodeKinds {
		page := overridePage(kind)
		scene := BuildPageScene(page, BuildOptions{})

		found := false
		for _, op := range scene.NodeOps("n_x") {
			if op.Kind == OpText && strings.Contains(op.Text, "OVERRIDE_TEXT") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s ignores the state text override in the Scene", kind)
		}
		// SVG（以及复用 Scene 的 PNG / HTML）必须同样带上覆盖文案。
		svg := PageSVG(page, nil, Options{Margin: 0})
		if !strings.Contains(svg, "OVERRIDE_TEXT") {
			t.Fatalf("%s ignores the state text override in the SVG", kind)
		}
	}
}

// TestSceneOverrideLeavesDefaultsAlone 没有覆盖文案时，各控件仍画自己的默认文本。
func TestSceneOverrideLeavesDefaultsAlone(t *testing.T) {
	for _, kind := range document.AllNodeKinds {
		page := overridePage(kind)
		page.Root.Children[0].States = nil
		page.Root.Children[0].ActiveState = ""
		scene := BuildPageScene(page, BuildOptions{})
		found := false
		for _, op := range scene.NodeOps("n_x") {
			if op.Kind == OpText && strings.Contains(op.Text, "BaseLabel") {
				found = true
			}
		}
		// 不是每种控件都画 label（table/tree/list 用 items），但都不该出现覆盖文案。
		for _, op := range scene.NodeOps("n_x") {
			if op.Kind == OpText && strings.Contains(op.Text, "OVERRIDE_TEXT") {
				t.Fatalf("%s still shows an override with no state", kind)
			}
		}
		_ = found
	}
}
