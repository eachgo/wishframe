package storage

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// HMI 综合示例的守护测试：文件必须永远可加载、可校验、布局正确、可归档往返。

const hmiSamplePath = "../../testdata/hmi_cards.wishframe.json"

func loadHMI(t *testing.T) *document.Document {
	t.Helper()
	if _, err := os.Stat(hmiSamplePath); err != nil {
		t.Fatalf("HMI sample missing: %v", err)
	}
	doc, err := NewJSONFileStore().Load(hmiSamplePath)
	if err != nil {
		t.Fatalf("load HMI sample: %v", err)
	}
	return doc
}

func TestHMISampleLoadsAndValidates(t *testing.T) {
	doc := loadHMI(t)
	if err := doc.Validate(); err != nil {
		t.Fatalf("HMI sample is invalid: %v", err)
	}
	if doc.Revision != 3 {
		t.Fatalf("revision = %d, want 3", doc.Revision)
	}
	if len(doc.Pages) != 1 || doc.Pages[0].Name != "hmi_dashboard" {
		t.Fatalf("pages = %+v", doc.Pages)
	}
	if len(doc.Annotations) != 3 {
		t.Fatalf("annotations = %d, want 3", len(doc.Annotations))
	}
}

// TestHMISampleCoversNewKinds 示例必须真的用到 M4 的新控件与新属性。
func TestHMISampleCoversNewKinds(t *testing.T) {
	doc := loadHMI(t)
	page := &doc.Pages[0]

	kinds := make(map[document.NodeKind]int)
	shapes := make(map[string]int)
	arranges := make(map[string]int)
	placements := 0
	document.WalkNodes(page.Root, func(n *document.Node) bool {
		kinds[n.Kind]++
		if n.Placement != nil {
			placements++
		}
		if n.Props != nil {
			shapes[n.Props.Shape]++
			arranges[n.Props.Arrange]++
		}
		return true
	})

	for _, want := range []document.NodeKind{
		document.KindCard, document.KindSegmented, document.KindSlider, document.KindPlaceholder,
	} {
		if kinds[want] == 0 {
			t.Errorf("sample does not use kind %q", want)
		}
	}
	if shapes[document.ShapeCapsule] < 5 {
		t.Errorf("capsule shapes = %d, want 5 tank cards", shapes[document.ShapeCapsule])
	}
	if shapes[document.ShapeIrregular] == 0 {
		t.Error("sample does not use an irregular placeholder")
	}
	if arranges[document.ArrangeIconLeft] == 0 {
		t.Error("sample does not use an icon+text button")
	}
	if placements < 5 {
		t.Errorf("nodes with placement = %d, want at least 5", placements)
	}
}

func rectNear(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func wantRect(t *testing.T, got, want document.Rect) {
	t.Helper()
	if !rectNear(got.X, want.X) || !rectNear(got.Y, want.Y) ||
		!rectNear(got.W, want.W) || !rectNear(got.H, want.H) {
		t.Fatalf("rect = %+v, want %+v", got, want)
	}
}

func nodeByID(t *testing.T, doc *document.Document, id string) *document.Node {
	t.Helper()
	n, ok := doc.Pages[0].FindNode(id)
	if !ok {
		t.Fatalf("node %q missing", id)
	}
	return n
}

// TestHMISampleLayout 五种 fill 均分、右侧出血与底部悬浮 Dock 都要算对。
func TestHMISampleLayout(t *testing.T) {
	doc := loadHMI(t)
	rects := document.ComputePageLayout(&doc.Pages[0])

	// 5 张卡在 1232 宽、gap 16 的行里均分；fill 份额四舍五入到 0.5px
	// （1232-64)/5 = 233.6 → 233.5，避免 233.59999999999997 这类噪声。
	innerW := 1232.0
	cellW := math.Round((innerW-4*16)/5*2) / 2
	for i, id := range []string{"n_tank_1", "n_tank_2", "n_tank_3", "n_tank_4", "n_tank_5"} {
		want := document.Rect{
			X: 24 + float64(i)*(cellW+16),
			Y: 64,
			W: cellW,
			H: 420, // align: stretch 撑满内容区高度
		}
		wantRect(t, rects[id], want)
	}
	// 相邻卡片之间正好留 16px。
	if gap := rects["n_tank_2"].X - (rects["n_tank_1"].X + rects["n_tank_1"].W); !rectNear(gap, 16) {
		t.Fatalf("gap between tanks = %g, want 16", gap)
	}

	// 控制卡片里的百分比定位。
	card := nodeByID(t, doc, "n_ctrl").Rect // (24,520,700,220)
	seg := rects["n_mode"]
	wantRect(t, seg, document.Rect{
		X: card.X + card.W*0.03,
		Y: card.Y + card.H*0.10,
		W: card.W * 0.42,
		H: nodeByID(t, doc, "n_mode").Rect.H,
	})

	// 趋势图：center-right 锚点 + 40% 宽 + 右移 24 → 出血到卡片右侧。
	trend := rects["n_trend"]
	if !rectNear(trend.W, card.W*0.40) || !rectNear(trend.H, card.H*0.92) {
		t.Fatalf("trend size = %+v", trend)
	}
	if !rectNear(trend.X+trend.W, card.X+card.W+24) {
		t.Fatalf("trend right edge = %g, want card right edge + 24 = %g",
			trend.X+trend.W, card.X+card.W+24)
	}
	if trend.X < card.X+card.W-trend.W {
		t.Fatalf("trend is not anchored to the right edge: %+v", trend)
	}

	// Dock：bottom-center + offset_y 26 → 悬浮在卡片下沿之外。
	dock := rects["n_dock"]
	if !rectNear(dock.W, card.W*0.60) {
		t.Fatalf("dock width = %g, want 60%% of the card", dock.W)
	}
	if !rectNear(dock.X, card.X+(card.W-dock.W)/2) {
		t.Fatalf("dock is not horizontally centred: %+v", dock)
	}
	if !rectNear(dock.Y+dock.H, card.Y+card.H+26) {
		t.Fatalf("dock bottom = %g, want card bottom + 26 = %g",
			dock.Y+dock.H, card.Y+card.H+26)
	}
}

// TestHMISampleDoesNotMutateAST 布局求解不得改动声明的几何。
func TestHMISampleDoesNotMutateAST(t *testing.T) {
	doc := loadHMI(t)
	before := doc.Pages[0].Root.Clone()
	document.ComputePageLayout(&doc.Pages[0])

	var walk func(a, b *document.Node)
	walk = func(a, b *document.Node) {
		if !a.Rect.Equal(b.Rect) {
			t.Fatalf("node %q rect changed: %+v → %+v", a.ID, a.Rect, b.Rect)
		}
		for i := range a.Children {
			walk(a.Children[i], b.Children[i])
		}
	}
	walk(before, doc.Pages[0].Root)
}

// TestHMISampleArchiveRoundTrip 归档往返无损（含 placement 的 *float64）。
func TestHMISampleArchiveRoundTrip(t *testing.T) {
	doc := loadHMI(t)
	path := filepath.Join(t.TempDir(), "hmi.wishframe")

	if err := NewZipStore().Save(path, doc); err != nil {
		t.Fatalf("Save: %v", err)
	}
	back, err := NewZipStore().Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	a, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("archive round trip changed the document:\n%s\n%s", a, b)
	}

	// 布局结果也必须一致。
	ra := document.ComputePageLayout(&doc.Pages[0])
	rb := document.ComputePageLayout(&back.Pages[0])
	for id, want := range ra {
		if got := rb[id]; !got.Equal(want) {
			t.Fatalf("node %q moved after the round trip: %+v → %+v", id, want, got)
		}
	}
}
