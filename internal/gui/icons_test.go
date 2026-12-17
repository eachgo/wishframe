package gui

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
)

// 图标体系（IconMCP 16×16 统一风格）的回归护栏。

// toolbarIcons 是工具栏的全部图标。名字与 app.go 里的变量一一对应。
func toolbarIcons() []struct {
	name string
	svg  *ui.SVG
} {
	return []struct {
		name string
		svg  *ui.SVG
	}{
		{"new", iconNew},
		{"open", iconOpen},
		{"save", iconSave},
		{"save-as", iconSaveAs},
		{"undo", iconUndo},
		{"redo", iconRedo},
		{"grid", iconGrid},
		{"fit", iconFit},
		{"zoom", iconZoom},
		{"sparkle", iconSparkle},
		{"recent", iconRecent},
	}
}

// TestGuardIconSetComplete 每一枚图标都解析成功（非 nil），
// 且 21 种语义控件都有对应的 KindIcon。
func TestGuardIconSetComplete(t *testing.T) {
	for _, ico := range toolbarIcons() {
		if ico.svg == nil {
			t.Fatalf("toolbar icon %q did not parse", ico.name)
		}
	}
	if len(toolbarIcons()) != 11 {
		t.Fatalf("toolbar icons = %d, want 11", len(toolbarIcons()))
	}
	seen := make(map[*ui.SVG]document.NodeKind, len(document.AllNodeKinds))
	for _, k := range document.AllNodeKinds {
		svg := KindIcon(k)
		if svg == nil {
			t.Fatalf("kind %q has no icon", k)
		}
		if prev, dup := seen[svg]; dup {
			t.Fatalf("kinds %q and %q share one SVG", prev, k)
		}
		seen[svg] = k
	}
	if len(seen) != 21 {
		t.Fatalf("distinct kind icons = %d, want 21", len(seen))
	}
	// 未知类型回落到占位符图标，而不是 nil。
	if KindIcon(document.NodeKind("nope")) == nil {
		t.Fatal("KindIcon of an unknown kind must fall back, not return nil")
	}
}

// renderIcons 把一组图标画进无头窗口，返回每个名字的墨迹数与像素签名。
//
// 每枚图标放在一个带 Label 的方框里，因此可以用 tt.Find(name) 精确取到它的矩形。
func renderIcons(t *testing.T, items []struct {
	name string
	svg  *ui.SVG
}) (map[string]int, map[string]string, *image.RGBA, *ui.Tester) {
	t.Helper()
	view := func() {
		ui.Column().Style(s.Of(s.Direction(s.Vertical), s.Background(s.Palette.Background))).Children(func() {
			for i := 0; i < len(items); i += 4 {
				ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(6))).Children(func() {
					for j := i; j < i+4 && j < len(items); j++ {
						it := items[j]
						ui.Box().
							Label(it.name).
							Style(s.Of(s.Width(34), s.Height(34), s.Align(s.Center), s.Justify(s.Center))).
							Children(func() {
								ui.Icon(it.svg).Style(s.Of(s.Width(22), s.Height(22)))
							})
					}
				})
			}
		})
	}
	tt := ui.NewTester(view, float32(4*40+10), float32((len(items)+3)/4*40+10))
	tt.Frame()
	img := tt.Image()

	ink := make(map[string]int, len(items))
	sigs := make(map[string]string, len(items))
	for _, it := range items {
		box, ok := tt.Find(it.name)
		if !ok {
			t.Fatalf("icon box %q not found", it.name)
		}
		ink[it.name] = inkIn(img, box)
		sigs[it.name] = cropSignature(img, box)
	}
	return ink, sigs, img, tt
}

// TestGuardToolbarIconsRender 每一枚工具栏图标都画出可见像素，且两两不同。
func TestGuardToolbarIconsRender(t *testing.T) {
	ink, sigs, _, _ := renderIcons(t, toolbarIcons())
	seen := make(map[string]string, len(sigs))
	for _, ico := range toolbarIcons() {
		if ink[ico.name] < 6 {
			t.Errorf("toolbar icon %q drew %d ink pixels, want at least 6", ico.name, ink[ico.name])
		}
		sig := sigs[ico.name]
		if prev, dup := seen[sig]; dup {
			t.Errorf("toolbar icons %q and %q render identically", prev, ico.name)
		}
		seen[sig] = ico.name
	}
}

// TestGuardKindIconsRender 21 枚控件图标每一枚都画出可见像素，且两两不同。
func TestGuardKindIconsRender(t *testing.T) {
	items := make([]struct {
		name string
		svg  *ui.SVG
	}, 0, len(document.AllNodeKinds))
	for _, k := range document.AllNodeKinds {
		items = append(items, struct {
			name string
			svg  *ui.SVG
		}{string(k), KindIcon(k)})
	}

	ink, sigs, _, _ := renderIcons(t, items)
	seen := make(map[string]string, len(sigs))
	for _, k := range document.AllNodeKinds {
		name := string(k)
		if ink[name] < 6 {
			t.Errorf("kind icon %q drew %d ink pixels, want at least 6", name, ink[name])
		}
		sig := sigs[name]
		if prev, dup := seen[sig]; dup {
			t.Errorf("kind icons %q and %q render identically", prev, name)
		}
		seen[sig] = name
	}
}

// TestGuardOutlineAndTrayUseIcons 大纲行首与控件托盘都换成了矢量图标：
// 托盘按钮仍可按中文名找到并插入，大纲行仍可按节点名聚焦。
func TestGuardOutlineAndTrayUseIcons(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.ctl.AddWidget(document.KindSlider); err != nil {
		t.Fatal(err)
	}
	node := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID())
	tt := ui.NewTester(a.View, AppWindowWidth, AppWindowHeight)
	tt.Frame()

	// 托盘：21 个按钮都按中文名存在。
	for _, k := range document.AllNodeKinds {
		if _, ok := tt.Find(KindLabel(k)); !ok {
			t.Fatalf("tray button %q missing", KindLabel(k))
		}
	}
	// 点托盘插入的仍是那个控件。
	before := a.ctl.Revision()
	if err := tt.Click(KindLabel(document.KindCard)); err != nil {
		t.Fatalf("click tray: %v", err)
	}
	tt.Frame()
	if a.ctl.Revision() != before+1 {
		t.Fatalf("tray click did not insert a widget (revision %d)", a.ctl.Revision())
	}
	if got := mustNodeIn(t, a.ctl, a.ctl.SelectedNodeID()).Kind; got != document.KindCard {
		t.Fatalf("inserted %q, want card", got)
	}

	// 大纲行仍可按节点名聚焦（用的是 Label，图标不参与命中）。
	if err := tt.Focus(node.Name); err != nil {
		t.Fatalf("focus outline row: %v", err)
	}
}
