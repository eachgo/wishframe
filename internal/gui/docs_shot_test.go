package gui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// README 主图：左 2/3 原生 GUI、右 1/3 终端回执。
//
// 只在显式要求时跑，产出 docs/screenshot.png：
//
//	WISHFRAME_DOCS_SHOT=1 go test ./internal/gui -run TestDocsScreenshot -v
//
// 为什么把它留在测试里而不是 scratch 脚本：图要能随时重生成，而且必须走真正的
// 渲染路径（ui.Tester 的 CPU 光栅 + 同一份 Scene IR），不能手拼一个假界面；
// 而 mygo 只允许出现在 internal/gui，所以生成器只能住在这里。
const (
	shotW = 1600
	shotH = 960
)

// TestDocsScreenshot 生成 docs/screenshot.png（16:10，缩到 README 宽度仍可读）。
func TestDocsScreenshot(t *testing.T) {
	if os.Getenv("WISHFRAME_DOCS_SHOT") == "" {
		t.Skip("set WISHFRAME_DOCS_SHOT=1 to regenerate docs/screenshot.png")
	}

	a := newTestApp(t)
	a.needFit = false
	a.ctl.Reset(releaseConsoleDoc(t))

	// 100% 缩放、平移到列表的操作列：主图要"看得清"，而不是把 1280 宽的
	// 整页缩成 40%。适应窗口留给用户自己按，截图里就按真实工作状态取景。
	leftW := shotW * 7 / 10
	app := ui.NewTester(a.View, float32(leftW), shotH)
	a.ctl.SetViewport(ViewportTransform{Zoom: 1, PanX: -560, PanY: -120})
	// 选中带跳转的「行1_回滚」：检查器里就会露出 link_page 下拉与「跳转」按钮，
	// 画布上那个节点也会画出 accent 跳转角标。
	a.ctl.Select("n_r3_rollback")
	app.Frame()
	left := app.Image()

	right := terminalPanel(shotW-leftW, shotH)

	canvas := image.NewRGBA(image.Rect(0, 0, shotW, shotH))
	draw.Draw(canvas, image.Rect(0, 0, leftW, shotH), left, image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(leftW, 0, shotW, shotH), right, image.Point{}, draw.Src)
	// 分屏处一条细线：两张图看起来是一张，而不是硬拼。
	for y := 0; y < shotH; y++ {
		canvas.Set(leftW, y, color.RGBA{0x33, 0x36, 0x3f, 0xff})
	}

	out := filepath.Join("..", "..", "docs", "screenshot.png")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(f, canvas); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d×%d, %d KB)", out, shotW, shotH, st.Size()>>10)
	if st.Size() > 500<<10 {
		t.Fatalf("screenshot is %d KB, want < 500 KB", st.Size()>>10)
	}
}

// releaseConsoleDoc 载入 testdata 里的真实样例（原型作者用 Wishframe 自己画的
// "研发版本发布与回滚控制台"），只补一处 M5 的跳转：
// 列表里的「行1_回滚」指向「回滚确认与审批」那一页。
//
// 主图用真实样例而不是临时拼的假界面：它本来就是仓库里能打开的文档，读者
// 可以 `go run ./cmd/wishframe testdata/release-console.wfp` 照着复现。
func releaseConsoleDoc(t *testing.T) *document.Document {
	t.Helper()
	doc, err := storage.OpenStore("../../testdata/release-console.wfp").Load("../../testdata/release-console.wfp")
	if err != nil {
		t.Fatalf("load the release-console sample: %v", err)
	}
	page, ok := doc.FindPage("p_0001")
	if !ok {
		t.Fatal("the sample lost its overview page")
	}
	// 每一行的「回滚」都指向确认页：这是真实交互（点任意一行的回滚都该走同一个
	// 确认弹窗），同时也让主图里能看见未选中行上的跳转角标。
	patched := 0
	for _, n := range allNodes(page.Root) {
		if strings.HasPrefix(n.Name, "行") && strings.HasSuffix(n.Name, "_回滚") {
			if n.Props == nil {
				n.Props = &document.NodeProps{}
			}
			n.Props.LinkPage = "p_rollback"
			patched++
		}
	}
	if patched == 0 {
		t.Fatal("the sample lost its per-row rollback buttons")
	}
	return doc
}

// allNodes 深度优先列出页面里的全部节点。
func allNodes(n *document.Node) []*document.Node {
	if n == nil {
		return nil
	}
	out := []*document.Node{n}
	for _, c := range n.Children {
		out = append(out, allNodes(c)...)
	}
	return out
}

// terminalPanel 画右 1/3 的终端回执：深色底、等宽字、几行真实命令输出。
//
// 字号按"缩到 README 宽度还能看清"调：正文 17px 等宽，注释 14px；再小就成噪点。
func terminalPanel(w, h int) *image.RGBA {
	lines := []termLine{
		{kind: termPrompt, text: "$ wf version"},
		{kind: termOut, text: "0.6.0"},
		{kind: termPrompt, text: "$ wf --file release.wfp check"},
		{kind: termJSON, text: `{"errors":0,"warnings":0,`},
		{kind: termJSON, text: ` "pages":[{"page_id":"p_0001"},`},
		{kind: termJSON, text: `          {"page_id":"p_rollback"}]}`},
		{kind: termPrompt, text: "$ wf snapshot --format png \\"},
		{kind: termPrompt, text: "     --scale 2 --out shot.png"},
		{kind: termJSON, text: `{"width":1800,"height":1280}`},
		{kind: termNote, text: "  ↑ 与画布同一份 Scene IR"},
	}

	view := func() {
		ui.Column().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical),
			s.Padding(28), s.Gap(9), s.Background(s.RGB(0x1b, 0x1d, 0x23)),
		)).Children(func() {
			// 三点暗示这是一扇终端窗口。
			ui.Row().Style(s.Of(s.Direction(s.Horizontal), s.Gap(8),
				s.Height(12), s.Align(s.Center))).Children(func() {
				terminalDot(s.RGB(0xe0, 0x6b, 0x5c))
				terminalDot(s.RGB(0xe0, 0xb3, 0x4c))
				terminalDot(s.RGB(0x5c, 0xc0, 0x6b))
			})
			ui.Text("wf · wishframe CLI / MCP").Style(s.Of(s.Font("Consolas"),
				s.FontSize(14), s.TextColor(s.RGB(0x7d, 0x84, 0x92))))
			for _, ln := range lines {
				ui.Text(ln.text).Style(s.Of(
					s.Font("Consolas"), s.FontSize(ln.size()), s.TextColor(ln.color()),
					// 等宽行不许折行：JSON 的缩进对齐靠的就是这一点。
					s.NoWrap(true), s.Height(ln.lineHeight()),
				))
			}
		})
	}
	tester := ui.NewTester(view, float32(w), float32(h))
	tester.Frame()
	if img := tester.Image(); img != nil {
		return img
	}
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

type termKind uint8

const (
	termPrompt termKind = iota
	termOut
	termJSON
	termNote
)

type termLine struct {
	kind termKind
	text string
}

func (l termLine) size() float32 {
	if l.kind == termNote {
		return 14
	}
	return 17
}

func (l termLine) lineHeight() float32 { return l.size() * 1.7 }

func (l termLine) color() s.Color {
	switch l.kind {
	case termPrompt:
		return s.RGB(0x7f, 0xd1, 0x8a)
	case termOut:
		return s.RGB(0xe8, 0xea, 0xee)
	case termJSON:
		return s.RGB(0x9d, 0xc4, 0xff)
	}
	return s.RGB(0x6b, 0x72, 0x80)
}

func terminalDot(c s.Color) {
	ui.Box().Style(s.Of(s.Width(11), s.Height(11), s.Radius(6), s.Background(c)))
}
