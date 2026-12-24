package gui

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	wishframe "github.com/eachgo/wishframe"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// canvasPane 是中央画布：一块自绘的 Box，Draw 画线框，OnPointer 做直接操纵。
//
// 交互分工（与 spec §5.2 一致）：
//   - 左键：命中手柄 → 缩放；命中部件 → 选中并开始拖动；
//   - 空格 + 左键 / 中键：平移；
//   - 右键：选中部件并弹出"钉批注"；
//   - 滚轮：以指针为锚点缩放；
//   - 拖拽与缩放过程中只更新本地预览框，松手提交唯一一条事务。
func (a *App) canvasPane() {
	// 画布的光标随交互状态变化：平移中=抓握、按住空格=手掌、手柄上=方向箭头。
	// KeyDown 读的是 mygo 的"按住的键"信号（响应式），因此按下空格的那一帧
	// 就会重绘成手掌，松开立刻恢复，不需要额外轮询。
	ctx := ui.Current()
	cursor := s.Dynamic(func() s.Attr {
		return s.Cursor(a.canvasCursor(ctx))
	})
	box := ui.Box().
		Style(s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), cursor)).
		Role(ui.RoleRegion).
		// 区域必须有名字（U-301 / C-118）：空标签的地标在读屏里只是一串
		// "region"，用户不知道自己在哪。页面上下文放在 RoleDescription 里，
		// 名字保持稳定（"画布"），测试与快捷键提示都按这个名字找。
		Label(a11yCanvas).
		RoleDescription("线框画布：方向键微调选中部件（Shift 十像素），空格或中键平移，" +
			"Ctrl+R 开关标尺，Ctrl+G 开关网格").
		Focusable()
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		// 记下真实画布尺寸：首帧与"适应窗口"都依赖它。
		a.canvasW, a.canvasH = float64(r.W), float64(r.H)
		st := a.renderState()
		if a.needFit && r.W > 1 && r.H > 1 {
			st.Viewport = FitTransform(st.Page, float64(r.W), float64(r.H), FitPadding)
			a.needFit = false
			a.fitPending = st.Viewport
		}
		DrawCanvas(p, r, st)
	})
	// 空白文档时在画布中央给一张首屏引导卡（N-205 / V-204）。
	// 外层通到底层，因此卡片之外的地方照旧可以拖动、框选、平移。
	box.Children(func() {
		ui.Show(a.isBlankDocument, a.emptyGuide)
		// 预览中的提示条（U-202）：预览不写文档，画布上必须有一句"你在看
		// 的是预览"，否则改了属性看不到变化会以为工具坏了。
		ui.Show(a.previewing, a.previewBanner)
	})
	box.OnPointer(a.onCanvasPointer)
	// 不按键的移动只走 hover 通道（mygo 的 OnPointer 只在按键期间收到 Move），
	// 标尺指示线与"手柄上的缩放光标"都要靠它。
	box.OnPointerMove(func(x, y float32) { a.onCanvasHover(x, y) })
	box.OnHover(func(in bool) {
		if !in {
			a.pointerIn = false
			a.setHoverHandle(HandleNone)
			// 指针离开画布同样只做轻量更新：清掉标尺指示线并重绘。
			if snap := a.snap.Peek(); snap != nil {
				snap.PointerInCanvas = false
			}
			if a.canvas.Valid() {
				a.canvas.Repaint()
			}
		}
	})
	box.OnScroll(a.onCanvasScroll)
	box.OnKey(a.onCanvasKey)
	box.OnPinch(func(pn ui.Pinch) {
		if pn.Scale > 0 && pn.Scale != 1 {
			a.ctl.ZoomAt(float64(pn.X), float64(pn.Y), float64(pn.Scale))
		}
	})
	box.Ref(&a.canvas)

	// Draw 不订阅信号：状态一变就让画布重绘一次。
	ui.Effect(func() {
		a.snap.Get()
		box.Repaint()
	})

	// 首帧只为这次绘制临时算了一个自适应缩放；把它正式写进状态机，
	// 之后的指针坐标换算才与所见一致。帧循环在待办全部清空后自行停止。
	ui.OnFrame(func(ui.Frame) bool {
		if vp := a.fitPending; vp.Zoom > 0 {
			a.fitPending = ViewportTransform{}
			a.ctl.SetViewport(vp)
		}
		if a.needFit && a.canvasW > 1 && a.canvasH > 1 {
			a.needFit = false
			a.ctl.FitToPage(a.canvasW, a.canvasH)
		}
		a.fitTries++
		pending := a.needFit || a.fitPending.Zoom > 0
		if !pending && a.canvasW > 1 {
			return false
		}
		return a.fitTries < 8
	})
}

func (a *App) renderState() RenderState {
	snap := a.snap.Peek()
	if snap == nil {
		return RenderState{}
	}
	return snap.RenderState()
}

// canvasPoint 把元素内的指针坐标换算为画布坐标。
func (a *App) canvasPoint(x, y float64) (float64, float64) {
	snap := a.snap.Peek()
	if snap == nil {
		return 0, 0
	}
	return snap.VP.ScreenToCanvas(x, y)
}

// followLink 沿节点的 link_page 跳到目标页（Ctrl/⌘ + 点击的落点）。
//
// 切页会清掉选中态（SetPage 自己就是"换页 + 清选区"），所以点完不会留下
// 一个属于上一页的高亮框。目标无效时只提示、不改任何状态：原型里删掉一页
// 之后旧链接还在，点它不该把编辑器带进一个不存在的页面。
func (a *App) followLink(n *document.Node) {
	if n == nil {
		return
	}
	link := ""
	if n.Props != nil {
		link = strings.TrimSpace(n.Props.LinkPage)
	}
	if link == "" {
		a.notify("「%s」没有设置跳转页面（检查器 → 跳转页面）", n.Name)
		return
	}
	target, ok := a.ctl.Document().FindPage(link)
	if !ok {
		a.notify("「%s」指向的页面 %q 不存在，可在检查器里改或清空", n.Name, link)
		return
	}
	// 记下来源页，Alt+← 才能回来（同页不重复压栈）。
	a.pushNavBack(a.ctl.PageID())
	if err := a.ctl.SetPage(target.ID); err != nil {
		a.notifyErr("跳转失败：%s", humanError(err))
		return
	}
	// 与页列表、工具栏下拉共用同一套"切页之后"（N-301）。
	a.afterPageChanged(target.Name)
}

func (a *App) onCanvasPointer(ev ui.PointerEvent) {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		return
	}
	z := snap.VP.Normalized().Zoom
	cx, cy := a.canvasPoint(float64(ev.X), float64(ev.Y))

	switch ev.Kind {
	case ui.PointerPress:
		spaceHeld := ui.Current().KeyDown(ui.KeySpace)
		if ev.Button == 2 || (ev.Button == 0 && spaceHeld) {
			a.panning = true
			a.lastX, a.lastY = float64(ev.X), float64(ev.Y)
			return
		}
		if ev.Button == 1 {
			if node := HitTestNodeWithRects(snap.Page, snap.ComputedRects, cx, cy); node != nil {
				a.openPinDialog(node.ID)
			}
			return
		}
		if ev.Button != 0 {
			return
		}
		// Ctrl/⌘ + 点击：跟着 link_page 走一页。放在最前面，否则手柄与
		// 拖动会先把这个组合键吃掉。
		if ev.Mods&(ui.Ctrl|ui.Super) != 0 {
			if node := HitTestNodeWithRects(snap.Page, snap.ComputedRects, cx, cy); node != nil {
				a.followLink(node)
				return
			}
		}
		// 手柄优先：选中框下的角点/边点比部件本体更容易点中。
		// 选中框画在"实际落点"上，命中判断也用同一个矩形。
		if n := snap.SelectedNode; n != nil {
			shown := snap.RectOf(n)
			if h := HitTestHandle(shown, cx, cy, z); h != HandleNone {
				if err := a.ctl.BeginResizeAt(n.ID, h, cx, cy, shown); err != nil {
					a.notifyErr("开始缩放失败：%s", humanError(err))
				}
				return
			}
		}
		node := HitTestNodeWithRects(snap.Page, snap.ComputedRects, cx, cy)
		if node == nil {
			a.ctl.Select("")
			return
		}
		a.ctl.Select(node.ID)
		if err := a.ctl.BeginDrag(node.ID, cx, cy); err != nil {
			// 自动布局下位置由容器决定：告诉人类该动容器而不是子节点。
			if err == ErrAutoLayout {
				a.notify("该部件由容器的自动布局排布，改容器布局或在检查器里调尺寸")
			} else if err == ErrPageRoot {
				a.notify("页面根代表整页，不能拖动；请拖动具体的部件")
			} else {
				a.notifyErr("开始拖动失败：%s", humanError(err))
			}
		}

	case ui.PointerMove:
		// 标尺的指示线与悬停光标都跟着指针走：先记下来再处理拖拽。
		a.trackPointer(ev.X, ev.Y, cx, cy, z)
		if a.panning {
			a.ctl.PanBy(float64(ev.X)-a.lastX, float64(ev.Y)-a.lastY)
			a.lastX, a.lastY = float64(ev.X), float64(ev.Y)
			return
		}
		draft, dragging := a.ctl.Dragging()
		if !dragging {
			return
		}
		var err error
		switch draft.Mode {
		case DragMove:
			err = a.ctl.UpdateDrag(cx, cy)
		case DragResize:
			err = a.ctl.UpdateResize(cx, cy)
		}
		if err != nil {
			a.notifyErr("%s", humanError(err))
		}

	case ui.PointerRelease:
		a.panning = false
		a.setHoverHandle(HandleNone)
		draft, dragging := a.ctl.Dragging()
		if !dragging {
			return
		}
		var err error
		switch draft.Mode {
		case DragMove:
			_, err = a.ctl.CommitDrag()
		case DragResize:
			_, err = a.ctl.CommitResize()
		}
		if err != nil && err != ErrNoChange {
			a.notifyErr("%s", humanError(err))
		}

	case ui.PointerCancel:
		a.panning = false
		a.ctl.CancelDrag()
	}
}

// onCanvasHover 处理"没按键的指针移动"：更新标尺指示线与悬停光标。
//
// x/y 是画布元素内的像素（DIP），换算成画布坐标后交给 trackPointer。
func (a *App) onCanvasHover(x, y float32) {
	snap := a.snap.Peek()
	if snap == nil || snap.Page == nil {
		return
	}
	cx, cy := a.canvasPoint(float64(x), float64(y))
	a.trackPointer(x, y, cx, cy, snap.VP.Normalized().Zoom)
}

// canvasCursor 返回画布当前该显示的光标。
//
// 优先级：正在平移（含空格拖、中键拖）→ 抓握；按住空格准备平移 → 手掌；
// 悬停在选中部件的手柄上 → 对应方向的缩放箭头；其余是默认箭头。
func (a *App) canvasCursor(ctx *ui.Context) s.CursorShape {
	if a.panning {
		return s.CursorGrabbing
	}
	if ctx != nil && ctx.KeyDown(ui.KeySpace) {
		return s.CursorGrab
	}
	return handleCursor(Handle(a.hoverHandle.Peek()))
}

// handleCursor 把 8 向手柄映射成对应的缩放光标。
func handleCursor(h Handle) s.CursorShape {
	switch h {
	case HandleN, HandleS:
		return s.CursorResizeNS
	case HandleE, HandleW:
		return s.CursorResizeEW
	case HandleNW, HandleSE:
		return s.CursorResizeNWSE
	case HandleNE, HandleSW:
		return s.CursorResizeNESW
	}
	return s.CursorDefault
}

// setHoverHandle 更新悬停手柄（只在真的变了时写信号，避免鼠标移动刷爆重绘）。
func (a *App) setHoverHandle(h Handle) {
	if a.hoverHandle.Peek() == int(h) {
		return
	}
	a.hoverHandle.Set(int(h))
}

// trackPointer 记录指针在画布里的画布坐标，并刷新悬停手柄。
//
// 标尺的指示线与"手柄上的缩放光标"都读这两个状态；坐标只在四舍五入到
// 0.5px 后发生变化时才重绘，鼠标划过时的开销可以忽略。
func (a *App) trackPointer(sx, sy float32, cx, cy, zoom float64) {
	changed := !a.pointerIn ||
		math.Abs(a.pointerX-cx) >= 0.5 || math.Abs(a.pointerY-cy) >= 0.5
	a.pointerX, a.pointerY, a.pointerIn = cx, cy, true
	if changed {
		// V-305：悬停只更新快照里的指针字段并重绘画布，**不跑完整 refresh()**。
		// 完整刷新会 clone 文档、重算整页布局（1601 个节点约 10ms），鼠标每
		// 动一格都付这个代价就卡了。标尺指示线只读这三个字段，重绘足够。
		if snap := a.snap.Peek(); snap != nil {
			snap.PointerCanvasX, snap.PointerCanvasY = cx, cy
			snap.PointerInCanvas = true
		}
		if a.ctl.RulersEnabled() && a.canvas.Valid() {
			a.canvas.Repaint()
		}
	}
	snap := a.snap.Peek()
	if snap == nil || snap.SelectedNode == nil {
		a.setHoverHandle(HandleNone)
		return
	}
	a.setHoverHandle(HitTestHandle(snap.RectOf(snap.SelectedNode), cx, cy, zoom))
}

// onCanvasScroll 用滚轮以指针为锚点缩放；触控板捏合走 OnPinch。
func (a *App) onCanvasScroll(ev ui.ScrollEvent) bool {
	_, dy := ev.Distance()
	if dy == 0 {
		return false
	}
	factor := math.Pow(1.01, -float64(dy))
	a.ctl.ZoomAt(float64(ev.X), float64(ev.Y), factor)
	return true
}

// selectedNodeOrNil 返回当前选中部件（可能为 nil）。
func (a *App) selectedNodeOrNil() *document.Node {
	snap := a.snap.Peek()
	if snap == nil {
		return nil
	}
	return snap.SelectedNode
}

// 画布键盘微调的步长（像素）。
const (
	nudgeStep      = 1.0
	nudgeStepShift = 10.0
)

// onCanvasKey 处理画布的键盘操作：方向键微调选中部件（Shift 十倍步长）。
//
// 走 UpdateSelectedGeometry → 命令总线，因此每一次微调都是一个可撤销事务。
func (a *App) onCanvasKey(ev ui.KeyEvent) bool {
	// P-104：Alt+← 是页面返回、Ctrl/⌘ 组合留给全局快捷键——带修饰键的方向键
	// 不该被当成"微调 1px"。Shift 例外：它是 10px 步进的既定写法。
	if ev.Mods&(ui.Alt|ui.Ctrl|ui.Super) != 0 {
		return false
	}
	var dx, dy float64
	switch ev.Key {
	case ui.KeyLeft:
		dx = -1
	case ui.KeyRight:
		dx = 1
	case ui.KeyUp:
		dy = -1
	case ui.KeyDown:
		dy = 1
	default:
		return false
	}
	step := nudgeStep
	if ev.Mods&ui.Shift != 0 {
		step = nudgeStepShift
	}
	a.nudgeSelected(dx*step, dy*step)
	return true
}

// nudgeSelected 把选中部件按像素偏移移动一格。
func (a *App) nudgeSelected(dx, dy float64) {
	node := a.selectedNodeOrNil()
	if node == nil {
		a.notify("先选中一个部件，再用方向键微调")
		return
	}
	rect := node.Rect
	rect.X += dx
	rect.Y += dy
	if _, err := a.ctl.UpdateSelectedGeometry(rect); err != nil {
		if err == ErrNoChange {
			return
		}
		a.notifyErr("移动失败：%s", humanError(err))
	}
}

// isBlankDocument 报告当前页是不是"新建出来还没放东西"的空白文档。
func (a *App) isBlankDocument() bool {
	snap := a.snap.Get()
	return snap != nil && snap.Page != nil && snap.Page.Root != nil &&
		len(snap.Page.Root.Children) == 0
}

// previewing 报告画布当前是否在预览某个动态状态。
func (a *App) previewing() bool {
	snap := a.snap.Get()
	if snap == nil || snap.Page == nil {
		return false
	}
	return a.ctl.PreviewPageState(snap.PageID) != ""
}

// previewBanner 是画布顶部的"预览中"提示条。
//
// 它只占一条窄带、贴顶部居中，不遮挡页面内容；退出按钮让人不必回头去
// 工具栏下拉里找"默认"。
func (a *App) previewBanner() {
	ui.Column().
		Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.Padding(gapField))).
		PassThrough(true).
		Children(func() {
			ui.Row().
				Style(s.Of(s.Direction(s.Horizontal), s.Gap(gapField), s.Align(s.Center),
					s.Padding(gapTight, gapField), s.Radius(6),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))).
				Children(func() {
					ui.Text(func() string {
						return "预览中：" + a.ctl.PreviewPageState(a.ctl.PageID()) + "（不影响文档）"
					}).Style(descHintProse)
					ui.Button("退出预览").OnClick(func() {
						if err := a.ctl.SetPreviewPageState(a.ctl.PageID(), ""); err == nil {
							a.notify("已退出预览")
						}
					})
				})
		})
}

// emptyGuide 是新建空白文档时的首屏引导：说清两条上手路径，并给示例入口。
func (a *App) emptyGuide() {
	ui.Column().
		Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Align(s.Center), s.Justify(s.Center),
			s.Direction(s.Vertical), s.Padding(gapSection*2),
		)).
		PassThrough(true).
		Children(func() {
			ui.Column().
				Style(s.Of(
					s.Width(440), s.Padding(gapSection*2), s.Gap(gapSection), s.Direction(s.Vertical),
					s.Radius(10), s.Background(s.Palette.Background),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				)).
				Children(func() {
					// 首屏引导卡的层级：卡片标题 13px 半粗、小标题同号、
					// 正文 12px/1.5 倍行高（V-203 / N-201）——之前正文是 11px
					// 提示色，比按钮文字还小，看着像脚注。
					ui.Text("从这里开始搭第一张线框").Style(descTitle)
					ui.Text("点左侧「控件」托盘里的任一控件，它会插入到当前选中的容器或页面根。").
						Style(descProse)
					ui.Text("也可以交给智能体").Style(descTitle)
					ui.Text("在终端运行 wf（或接入 MCP），智能体就能读画布、按事务改布局。").
						Style(descProse)
					ui.Row().Style(rowSty).Children(func() {
						ui.PrimaryButton("打开示例").OnClick(a.openSample)
						ui.Button("打开文件…").OnClick(a.chooseOpen)
					})
					ui.Show(func() bool {
						a.recentsVersion.Get()
						return len(a.recentFiles) > 0
					}, func() {
						ui.Text("最近打开").Style(descEyebrow)
						a.recentRows(4, false)
					})
				})
		})
}

// openSample 打开编进二进制的示例原型（U-101 / C-113）。
//
// 示例来自 //go:embed（见模块根 sample.go），因此与当前工作目录无关：
// 发行版把 exe 放在 dist/ 或任意目录下运行都能打开。示例以"未命名文档"
// 的样子落到画布上，第一次保存会照常询问路径，不会偷偷写进安装目录。
func (a *App) openSample() {
	a.pendingAfterSave = nil
	doc, err := storage.DecodeJSON(wishframe.SampleDocument(), wishframe.SampleLabel)
	if err != nil {
		// 内嵌数据坏了说明构建有问题：别假装能打开，直接说清楚。
		a.notifyErr("内置示例无法解析：%s", humanError(err))
		return
	}
	a.guardUnsaved(confirmOpen, func() { a.openLoadedDocument(doc, wishframe.SampleLabel) })
}

// openLoadedDocument 把一份已经解码好的文档放到画布上（示例走这条路）。
//
// 与 openFile 的区别：没有磁盘路径，所以不进"最近打开"，也不会在未保存
// 的情况下把改动写回某个安装目录。
func (a *App) openLoadedDocument(doc *document.Document, label string) {
	a.ctl.Reset(doc)
	// 与 openFile 一致：换文档要丢掉上一份的返回栈，并退出只读的 Flow 视图。
	a.clearNavBack()
	a.flowMode.Set(false)
	a.discardDraft()
	a.saveError.Set("")
	a.refreshRecoveryCount()
	a.fitNow()
	a.notifyOK("已打开%s", label)
}

// openFile 打开一份文档并把视图调整到整页可见，同时记入"最近打开"。
//
// 所有打开入口（系统对话框、最近列表、内置示例、手动路径）最后都走这里，
// 因此命令行带路径启动与示例也会出现在最近列表里。
func (a *App) openFile(path string) error {
	if err := a.ctl.Open(path); err != nil {
		return err
	}
	// 换文档就是换上下文：返回栈、Flow 视图都回到初始状态，
	// 上一份文档的自动草稿也该收了（M6.1）。
	a.clearNavBack()
	a.flowMode.Set(false)
	a.discardDraft()
	a.saveError.Set("")
	a.refreshRecoveryCount()
	a.fitNow()
	a.rememberRecent(path)
	return nil
}
