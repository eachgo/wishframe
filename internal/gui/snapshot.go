package gui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/render"
)

// PNG 位图快照（page.snapshot 的 format="png"）。
//
// 为什么只能在 GUI 进程里做：栅格化要 mygo 的绘制后端与文字排版（字形、字重、
// CJK 折行），而 wf / internal/render 是零 mygo 的纯 Go 层；因此这里用
// ui.NewTester 起一个**离屏窗口**，把同一份 Scene IR 画一遍再编码成 PNG。
// Scene 是唯一排版来源，所以位图与画布、与 SVG 快照三点一致。
//
// 线程安全与无副作用：每次抓取都在自己的离屏窗口里画一页的**克隆**，
// 不碰 Controller 的当前页、选区、缩放，也不改文档（Document() 本身就是深拷贝）。
// 全局串行化是必要的：mygo 的 Tester 会临时接管少量进程级状态
// （i18n 的测试 locale），并发抓取只会互相打架。

// snapshotMu 把位图抓取串行化（一次只存在一个离屏窗口）。
var snapshotMu sync.Mutex

// 位图尺寸上限：既防"scale=3 的 4K 页面"把内存吃光，也防调用方传入荒谬值。
const (
	maxRasterSide    = 8192
	maxRasterPixels  = 24 << 20 // 约 24 MP，RGBA 下 ~96 MiB
	maxSnapshotScale = bridge.SnapshotMaxScale
	minSnapshotScale = bridge.SnapshotMinScale
)

// SnapshotPNG 让 BridgeBackend 满足 bridge.LiveRasterizer。
func (b BridgeBackend) SnapshotPNG(ctx context.Context, pageID string, scale float64) ([]byte, int, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	doc := b.Controller.Document()
	page, ok := doc.FindPage(pageID)
	if !ok {
		return nil, 0, 0, fmt.Errorf("unknown page %q", pageID)
	}
	return RasterizePage(page, scale)
}

// RasterizePage 把一页线框画成 PNG。
//
// 输出是**纯页面内容**：页面背景 + 控件 + 文字，不含选中框、悬停框、标尺、
// 编辑器网格与批注角标——那些是编辑器的辅助层，不属于原型本身。
func RasterizePage(page *document.Page, scale float64) ([]byte, int, int, error) {
	if page == nil || page.Root == nil {
		return nil, 0, 0, fmt.Errorf("no page to rasterize")
	}
	if math.IsNaN(scale) || math.IsInf(scale, 0) {
		return nil, 0, 0, fmt.Errorf("scale must be a finite number")
	}
	if scale == 0 {
		scale = 1
	}
	if scale < minSnapshotScale || scale > maxSnapshotScale {
		return nil, 0, 0, fmt.Errorf("scale must be between %g and %g", minSnapshotScale, maxSnapshotScale)
	}
	w := int(math.Round(page.Viewport.W * scale))
	h := int(math.Round(page.Viewport.H * scale))
	switch {
	case w <= 0 || h <= 0:
		return nil, 0, 0, fmt.Errorf("page viewport %g×%g is empty", page.Viewport.W, page.Viewport.H)
	case w > maxRasterSide || h > maxRasterSide:
		return nil, 0, 0, fmt.Errorf("snapshot would be %d×%d pixels, wider than %d", w, h, maxRasterSide)
	case w*h > maxRasterPixels:
		return nil, 0, 0, fmt.Errorf("snapshot would be %d×%d pixels, above the %d megapixel limit",
			w, h, maxRasterPixels>>20)
	}

	scene := render.BuildPageScene(page, render.BuildOptions{
		IncludePageBg: true,
		Rects:         document.ComputePageLayout(page),
	})

	snapshotMu.Lock()
	defer snapshotMu.Unlock()

	img, err := drawSceneOffscreen(scene, float32(w), float32(h), float32(scale))
	if err != nil {
		return nil, 0, 0, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, 0, 0, fmt.Errorf("encode png: %w", err)
	}
	return buf.Bytes(), w, h, nil
}

// drawSceneOffscreen 在一个离屏窗口里把 Scene 画成位图。
//
// 缩放只在这一层做：Scene 里全是页面绝对坐标，toScreen 乘上 scale，
// 文字与线宽跟着 zoom 走（与画布上的缩放是同一套算法）。
func drawSceneOffscreen(scene *render.Scene, w, h, scale float32) (*image.RGBA, error) {
	tester := ui.NewTester(func() {
		ui.Box().
			Style(style.Of(style.Width(style.Fill), style.Height(style.Fill))).
			Draw(func(p *ui.Painter, r ui.Rect) {
				paintScene(p, scene, func(dr document.Rect) ui.Rect {
					return ui.Rect{
						X: float32(dr.X) * scale,
						Y: float32(dr.Y) * scale,
						W: float32(dr.W) * scale,
						H: float32(dr.H) * scale,
					}
				}, scale)
			})
	}, w, h)
	tester.Frame()
	img := tester.Image()
	if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
		return nil, fmt.Errorf("offscreen render produced no pixels")
	}
	return img, nil
}
