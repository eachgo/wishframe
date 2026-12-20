package gui

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/png"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// snapshotFixture 造一页有按钮、表格与跳转角标的页面。
func snapshotFixture() *document.Page {
	return &document.Page{ID: "p_a", Name: "page_a", Viewport: document.Viewport{W: 200, H: 120},
		Root: &document.Node{ID: "root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 200, H: 120},
			Children: []*document.Node{
				{ID: "btn", Name: "go", Kind: document.KindButton,
					Rect:  document.Rect{X: 10, Y: 10, W: 100, H: 30},
					Props: &document.NodeProps{Label: "确定", LinkPage: "p_b"}},
				{ID: "tbl", Name: "tbl", Kind: document.KindTable,
					Rect: document.Rect{X: 10, Y: 50, W: 180, H: 60},
					Props: &document.NodeProps{Columns: []string{"名称", "值"},
						ColumnAlign: []string{"left", "right"},
						Items:       []string{"苹果|12"}}},
			}}}
}

// pngSize 从 IHDR 里读出像素尺寸（不依赖解码器，能发现"写了但尺寸不对"）。
func pngSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	if len(data) < 24 {
		t.Fatalf("png is %d bytes", len(data))
	}
	w := int(binary.BigEndian.Uint32(data[16:20]))
	h := int(binary.BigEndian.Uint32(data[20:24]))
	return w, h
}

// TestRasterizePagePNG 位图是合法 PNG，尺寸跟着 scale 走。
func TestRasterizePagePNG(t *testing.T) {
	data, w, h, err := RasterizePage(snapshotFixture(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("not a png: % x", data[:8])
	}
	if w != 200 || h != 120 {
		t.Fatalf("returned %d×%d", w, h)
	}
	if pw, ph := pngSize(t, data); pw != 200 || ph != 120 {
		t.Fatalf("IHDR says %d×%d", pw, ph)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 120 {
		t.Fatalf("decoded %d×%d", b.Dx(), b.Dy())
	}

	data2, w2, h2, err := RasterizePage(snapshotFixture(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if w2 != 400 || h2 != 240 {
		t.Fatalf("scale 2 returned %d×%d", w2, h2)
	}
	if pw, ph := pngSize(t, data2); pw != 400 || ph != 240 {
		t.Fatalf("scale 2 IHDR says %d×%d", pw, ph)
	}
	if bytes.Equal(data, data2) {
		t.Fatal("2× looks byte-identical to 1×")
	}
}

// TestRasterizePageRejectsBadInput 非法倍率与超限尺寸报错而不是硬算。
func TestRasterizePageRejectsBadInput(t *testing.T) {
	for _, scale := range []float64{-1, 0.1, 3.01, 1e9} {
		if _, _, _, err := RasterizePage(snapshotFixture(), scale); err == nil {
			t.Fatalf("scale %v was accepted", scale)
		}
	}
	if _, _, _, err := RasterizePage(nil, 1); err == nil {
		t.Fatal("a nil page was rasterized")
	}
	// 0 等于默认 1（协议层也这么归一化）。
	if _, w, h, err := RasterizePage(snapshotFixture(), 0); err != nil || w != 200 || h != 120 {
		t.Fatalf("scale 0: %d×%d %v", w, h, err)
	}
}

// TestSnapshotPNGDoesNotDisturbTheApp 抓图不动当前页、不动选区、不动视口。
func TestSnapshotPNGDoesNotDisturbTheApp(t *testing.T) {
	a := linkFixture(t, "")
	target := a.ctl.Document().Pages[1]
	if _, err := a.ctl.SetSelectedPropText(propLinkPage, target.ID); err != nil {
		t.Fatal(err)
	}
	pageBefore := a.ctl.PageID()
	selBefore := a.ctl.SelectedNodeID()
	revBefore := a.ctl.Revision()
	vpBefore := a.ctl.Viewport()

	data, w, h, err := BridgeBackend{Controller: a.ctl}.SnapshotPNG(context.Background(), pageBefore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) || w == 0 || h == 0 {
		t.Fatalf("bad png (%d bytes, %d×%d)", len(data), w, h)
	}
	if got := a.ctl.PageID(); got != pageBefore {
		t.Fatalf("the snapshot switched the page to %q", got)
	}
	if got := a.ctl.SelectedNodeID(); got != selBefore {
		t.Fatalf("the snapshot changed the selection to %q", got)
	}
	if got := a.ctl.Revision(); got != revBefore {
		t.Fatalf("the snapshot bumped the revision to %d", got)
	}
	if got := a.ctl.Viewport(); got != vpBefore {
		t.Fatalf("the snapshot moved the viewport")
	}
	// 抓的可以是别的页：那一页的尺寸才对。
	other := a.ctl.Document().Pages[1]
	if _, _, _, err := (BridgeBackend{Controller: a.ctl}).SnapshotPNG(context.Background(), other.ID, 1); err != nil {
		t.Fatalf("snapshot of a background page: %v", err)
	}
	if got := a.ctl.PageID(); got != pageBefore {
		t.Fatalf("background snapshot switched the page to %q", got)
	}
	if _, _, _, err := (BridgeBackend{Controller: a.ctl}).SnapshotPNG(context.Background(), "p_ghost", 1); err == nil {
		t.Fatal("snapshot of an unknown page succeeded")
	}
}
