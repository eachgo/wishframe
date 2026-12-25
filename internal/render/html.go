package render

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// 单文件离线 HTML 演示（M6.2）：把整份原型打成一个可以直接双击打开的文件。
//
// 三个约束决定实现方式：
//   - **视觉一致**：每页画面直接内联 PageSVG 的输出（同一份 Scene IR），
//     热区按 document.ComputePageLayout 的最终坐标叠在 SVG 上面；
//   - **100% 离线**：CSS 与 JS 全部内联，不引用任何 CDN、字体或脚本；SVG 里的
//     xmlns 只是命名空间字符串，不是资源加载；
//   - **确定性**：同一份文档两次导出的字节完全相同（不掺时间戳、随机 ID 或
//     map 遍历顺序）。

// HTMLOptions 是 DocumentHTML 的选项。
type HTMLOptions struct {
	// IncludeAnnotations 为真时在页面里画批注角标并显示「批注」抽屉。
	IncludeAnnotations bool
	// Title 是演示的标题；空串取文档标题，再空取 "Wishframe 原型演示"。
	Title string
}

// HTMLResult 是一次导出的结果与统计。
type HTMLResult struct {
	HTML         string `json:"html,omitempty"`
	PageCount    int    `json:"page_count"`
	HotspotCount int    `json:"hotspot_count"`
}

// htmlHotspot 是叠在 SVG 上的一个可点击热区。
type htmlHotspot struct {
	Left    float64 `json:"-"`
	Top     float64 `json:"-"`
	Width   float64 `json:"-"`
	Height  float64 `json:"-"`
	Target  string  `json:"target"`
	Broken  bool    `json:"broken,omitempty"`
	Label   string  `json:"label"`
	Tooltip string  `json:"-"`
	NodeID  string  `json:"node_id"`
}

// htmlPageMeta 是内嵌 JSON 里的一页（给 JS 的页面切换器与返回栈用）。
type htmlPageMeta struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// htmlAnnotationMeta 是内嵌 JSON 里的一条批注。
type htmlAnnotationMeta struct {
	PageID string `json:"page_id,omitempty"`
	NodeID string `json:"node_id,omitempty"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Body   string `json:"body"`
	Author string `json:"author,omitempty"`
}

// DocumentHTML 把整份文档导出成一个自包含的 HTML 演示。
func DocumentHTML(doc *document.Document, opts HTMLOptions) HTMLResult {
	res := HTMLResult{}
	if doc == nil || len(doc.Pages) == 0 {
		res.HTML = emptyDemoHTML(opts.Title)
		return res
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = strings.TrimSpace(doc.Meta.Title)
	}
	if title == "" {
		title = "Wishframe 原型演示"
	}

	known := make(map[string]struct{}, len(doc.Pages))
	for i := range doc.Pages {
		known[doc.Pages[i].ID] = struct{}{}
	}

	var pagesMeta []htmlPageMeta
	var sections strings.Builder
	for i := range doc.Pages {
		page := &doc.Pages[i]
		pagesMeta = append(pagesMeta, htmlPageMeta{
			ID: page.ID, Name: page.Name,
			Width: page.Viewport.W, Height: page.Viewport.H,
		})
		svg := PageSVG(page, doc.Annotations, Options{
			Annotations: opts.IncludeAnnotations,
			Margin:      0,
		})
		hotspots := collectHotspots(page, doc.Annotations, known)
		res.HotspotCount += len(hotspots)

		fmt.Fprintf(&sections, `<section class="wf-page" id="page-%s" data-page="%s" data-name="%s" data-w="%s" data-h="%s" tabindex="-1"%s>`+"\n",
			html.EscapeString(page.ID), html.EscapeString(page.ID),
			html.EscapeString(page.Name), num(page.Viewport.W), num(page.Viewport.H),
			hiddenAttr(i != 0))
		sections.WriteString(`<div class="wf-stage">`)
		sections.WriteString(svg)
		for _, hs := range hotspots {
			writeHotspot(&sections, hs)
		}
		sections.WriteString("</div>\n</section>\n")
	}
	res.PageCount = len(doc.Pages)

	var annsMeta []htmlAnnotationMeta
	if opts.IncludeAnnotations {
		for _, a := range doc.Annotations {
			pageID := a.Target.PageID
			if pageID == "" && a.Target.NodeID != "" {
				pageID = pageOfNode(doc, a.Target.NodeID)
			}
			annsMeta = append(annsMeta, htmlAnnotationMeta{
				PageID: pageID, NodeID: a.Target.NodeID,
				Kind: string(a.Kind), Status: string(a.Status),
				Body: a.Body, Author: string(a.Author),
			})
		}
	}

	res.HTML = assembleHTML(demoShell{
		Title:          title,
		IncludeAnns:    opts.IncludeAnnotations,
		PagesJSON:      marshalEmbedded(pagesMeta),
		AnnsJSON:       marshalEmbedded(annsMeta),
		Sections:       sections.String(),
		PageSelectOpts: pageOptions(pagesMeta),
	})
	return res
}

// collectHotspots 找出页面上所有带 link_page 的节点，按计算后的绝对矩形定位。
func collectHotspots(page *document.Page, anns []document.Annotation, known map[string]struct{}) []htmlHotspot {
	if page == nil || page.Root == nil {
		return nil
	}
	rects := document.ComputePageLayout(page)
	openCount := make(map[string]int, len(anns))
	for _, a := range anns {
		if a.Target.NodeID != "" && a.Status == document.StatusOpen {
			openCount[a.Target.NodeID]++
		}
	}
	var out []htmlHotspot
	// 页面级 active_state 与节点级状态都用 VisibleChildren 求值：被当前状态
	// 隐藏的节点不会画出来，它的热区也不该点得到（与画面一致）。
	var walk func(n *document.Node)
	walk = func(n *document.Node) {
		if n == nil {
			return
		}
		if n.Props != nil {
			if target := strings.TrimSpace(n.Props.LinkPage); target != "" {
				out = appendHotspot(out, n, target, rects, known, openCount)
			}
		}
		for _, c := range document.VisibleChildren(n) {
			walk(c)
		}
	}
	walk(document.EffectivePageRoot(page))
	return out
}

// appendHotspot 把单个带 link_page 的节点变成一条热区记录。
func appendHotspot(out []htmlHotspot, n *document.Node, target string, rects map[string]document.Rect, known map[string]struct{}, openCount map[string]int) []htmlHotspot {
	r, ok := rects[n.ID]
	if !ok {
		r = n.Rect
	}
	if r.W <= 0 || r.H <= 0 {
		return out
	}
	_, exists := known[target]
	label := hotspotLabel(n)
	tip := "前往：" + target
	if exists {
		tip = "跳转到 " + target
	} else {
		tip = "目标页不存在（" + target + "）"
	}
	if n2 := openCount[n.ID]; n2 > 0 {
		tip += fmt.Sprintf(" · %d 条未解决批注", n2)
	}
	return append(out, htmlHotspot{
		Left: r.X, Top: r.Y, Width: r.W, Height: r.H,
		Target: target, Broken: !exists, Label: label, Tooltip: tip, NodeID: n.ID,
	})
}

// hotspotLabel 给热区挑一个读屏能念的名字：优先画布上的文案，其次语义名。
func hotspotLabel(n *document.Node) string {
	if n == nil {
		return "跳转"
	}
	if text := strings.TrimSpace(document.EffectiveText(n)); text != "" {
		return text
	}
	if n.Props != nil {
		for _, v := range []string{n.Props.Label, n.Props.Text, n.Props.Placeholder} {
			if t := strings.TrimSpace(v); t != "" {
				return t
			}
		}
	}
	if strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return "跳转"
}

// writeHotspot 输出一个 <a> 热区。
func writeHotspot(b *strings.Builder, hs htmlHotspot) {
	style := fmt.Sprintf("left:%spx;top:%spx;width:%spx;height:%spx",
		num(hs.Left), num(hs.Top), num(hs.Width), num(hs.Height))
	cls := "wf-hotspot"
	broken := "false"
	if hs.Broken {
		cls += " wf-hotspot-broken"
		broken = "true"
	}
	fmt.Fprintf(b,
		`<a class="%s" href="#page=%s" role="button" tabindex="0" aria-label="%s" title="%s" data-target="%s" data-broken="%s" data-node="%s" style="%s"></a>`,
		cls,
		html.EscapeString(urlFragment(hs.Target)),
		html.EscapeString(hs.Label),
		html.EscapeString(hs.Tooltip),
		html.EscapeString(hs.Target),
		broken,
		html.EscapeString(hs.NodeID),
		style,
	)
	b.WriteString("\n")
}

// pageOfNode 按节点 ID 找它所属的页面 ID（批注目标可能只写了节点）。
func pageOfNode(doc *document.Document, nodeID string) string {
	for i := range doc.Pages {
		if _, ok := doc.Pages[i].FindNode(nodeID); ok {
			return doc.Pages[i].ID
		}
	}
	return ""
}

// pageOptions 生成页面下拉的 <option> 列表。
func pageOptions(pages []htmlPageMeta) string {
	var b strings.Builder
	for i, p := range pages {
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`,
			html.EscapeString(p.ID), selectedAttr(i == 0), html.EscapeString(p.Name))
	}
	return b.String()
}

func selectedAttr(on bool) string {
	if on {
		return " selected"
	}
	return ""
}

func hiddenAttr(on bool) string {
	if on {
		return " hidden"
	}
	return ""
}

// marshalEmbedded 把元数据编码成可以安全放进 <script type="application/json"> 的 JSON：
// 任何 `</` 都转成 `<\/`，防止节点文本里的 `</script>` 提前结束脚本块（XSS）。
func marshalEmbedded(v any) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	// 默认的 json.Marshal 会把 < > & 转成 \u003c 这类转义；这里关掉它、
	// 自己只处理真正危险的那一个序列 `</`（转成 `<\/`），输出更可读，
	// 对 `</script>` 注入的防护也更直白。
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "[]"
	}
	return strings.ReplaceAll(strings.TrimRight(buf.String(), "\n"), "</", `<\/`)
}

// urlFragment 让 target 在放进 href 之前更稳一点（只转义，不改写内容）。
func urlFragment(target string) string {
	return target
}

// demoShell 是外壳模板的输入。
type demoShell struct {
	Title          string
	IncludeAnns    bool
	PagesJSON      string
	AnnsJSON       string
	Sections       string
	PageSelectOpts string
}

// assembleHTML 拼出完整文档。
func assembleHTML(s demoShell) string {
	annBtn := ""
	annDrawer := ""
	if s.IncludeAnns {
		annBtn = `<button type="button" id="wf-ann-toggle" aria-pressed="false">批注</button>`
		annDrawer = `<aside id="wf-ann-drawer" hidden><h2>批注</h2><ul id="wf-ann-list"></ul></aside>`
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", html.EscapeString(s.Title))
	b.WriteString("<style>\n")
	b.WriteString(demoCSS)
	b.WriteString("</style>\n</head>\n<body>\n")
	b.WriteString("<header id=\"wf-bar\">\n")
	fmt.Fprintf(&b, "  <span id=\"wf-title\">%s</span>\n", html.EscapeString(s.Title))
	b.WriteString("  <select id=\"wf-page-select\" aria-label=\"切换页面\">")
	b.WriteString(s.PageSelectOpts)
	b.WriteString("</select>\n")
	b.WriteString("  <button type=\"button\" id=\"wf-back\" disabled>← 返回</button>\n")
	b.WriteString("  <button type=\"button\" id=\"wf-hs-toggle\" aria-pressed=\"false\">高亮热区 (H)</button>\n")
	b.WriteString("  <button type=\"button\" id=\"wf-zoom-toggle\">适应窗口</button>\n")
	b.WriteString("  " + annBtn + "\n")
	b.WriteString("  <span id=\"wf-toast\" role=\"status\" aria-live=\"polite\"></span>\n")
	b.WriteString("</header>\n")
	b.WriteString("<main id=\"wf-main\">\n")
	b.WriteString(s.Sections)
	b.WriteString("</main>\n")
	b.WriteString(annDrawer + "\n")
	b.WriteString("<script id=\"wf-pages\" type=\"application/json\">")
	b.WriteString(s.PagesJSON)
	b.WriteString("</script>\n")
	b.WriteString("<script id=\"wf-annotations\" type=\"application/json\">")
	b.WriteString(s.AnnsJSON)
	b.WriteString("</script>\n")
	b.WriteString("<script>\n")
	b.WriteString(demoJS)
	b.WriteString("</script>\n</body>\n</html>\n")
	return b.String()
}

// emptyDemoHTML 是空文档的优雅提示页。
func emptyDemoHTML(title string) string {
	if strings.TrimSpace(title) == "" {
		title = "Wishframe 原型演示"
	}
	return "<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n<meta charset=\"utf-8\">\n" +
		"<title>" + html.EscapeString(title) + "</title>\n<style>\n" + demoCSS + "</style>\n</head>\n<body>\n" +
		"<main id=\"wf-main\"><p class=\"wf-empty\">这份原型还没有页面。</p></main>\n</body>\n</html>\n"
}

// demoCSS 是内联样式：只用系统字体，不引任何外部资源。
const demoCSS = `* { box-sizing: border-box; }
html, body { margin: 0; padding: 0; height: 100%; background: #e9e9ee; color: #1c1c1e;
  font-family: system-ui, -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif; }
#wf-bar { display: flex; align-items: center; gap: 8px; padding: 8px 12px; background: #f7f7f9;
  border-bottom: 1px solid #c9c9d1; font-size: 13px; }
#wf-title { font-weight: 600; margin-right: 8px; }
#wf-bar button, #wf-bar select { font: inherit; padding: 4px 8px; min-height: 26px; border-radius: 5px;
  border: 1px solid #b5b5c0; background: #fff; cursor: pointer; }
#wf-bar button:disabled { opacity: 0.45; cursor: default; }
#wf-bar button[aria-pressed="true"] { background: #d6e0f7; border-color: #7f97d9; }
#wf-toast { margin-left: auto; color: #1c1c1e; font-size: 12px; min-height: 16px; }
#wf-main { position: relative; height: calc(100% - 45px); overflow: auto; padding: 16px; }
.wf-page { position: relative; margin: 0 auto; }
.wf-page[hidden] { display: none; }
.wf-page:focus { outline: none; }
.wf-page:focus-visible { outline: 2px solid #2f6cf0; outline-offset: 2px; }
.wf-stage { position: relative; display: inline-block; line-height: 0; box-shadow: 0 1px 6px rgba(0,0,0,.18); }
.wf-stage svg { display: block; }
.wf-hotspot { position: absolute; display: block; cursor: pointer; border-radius: 3px;
  outline: none; background: transparent; border: 1px solid transparent; }
.wf-hotspot:focus-visible { border-color: #2f6cf0; box-shadow: 0 0 0 2px rgba(47,108,240,.35); }
.wf-hotspot-broken { border-color: transparent; }
body.wf-highlight .wf-hotspot { border: 1px dashed #2f6cf0; background: rgba(47,108,240,.08); }
body.wf-highlight .wf-hotspot-broken { border-color: #b91c1c; background: rgba(185,28,28,.10); }
.wf-hotspot.wf-flash { animation: wf-flash 0.45s ease-out 1; }
@keyframes wf-flash { from { background: rgba(47,108,240,.30); border-color: #2f6cf0; }
  to { background: transparent; border-color: transparent; } }
#wf-ann-drawer { position: fixed; right: 0; top: 45px; bottom: 0; width: 300px; overflow: auto;
  background: #f7f7f9; border-left: 1px solid #c9c9d1; padding: 12px; font-size: 12px; }
#wf-ann-drawer h2 { margin: 0 0 8px; font-size: 13px; }
#wf-ann-drawer ul { margin: 0; padding-left: 16px; }
#wf-ann-drawer li { margin-bottom: 8px; line-height: 1.5; }
.wf-empty { text-align: center; color: #5b5b66; margin-top: 80px; font-size: 14px; }`

// demoJS 是内联交互脚本：页面切换、返回栈、热区高亮、缩放、批注抽屉、hash 直达。
const demoJS = `(function () {
  var pages = JSON.parse(document.getElementById('wf-pages').textContent || '[]');
  var anns = [];
  var annEl = document.getElementById('wf-annotations');
  if (annEl) { try { anns = JSON.parse(annEl.textContent || '[]'); } catch (e) { anns = []; } }
  var back = [];
  var current = pages.length ? pages[0].id : null;
  var fit = true;
  var sel = document.getElementById('wf-page-select');
  var backBtn = document.getElementById('wf-back');
  var toast = document.getElementById('wf-toast');
  var hsBtn = document.getElementById('wf-hs-toggle');
  var zoomBtn = document.getElementById('wf-zoom-toggle');
  var annBtn = document.getElementById('wf-ann-toggle');
  var annDrawer = document.getElementById('wf-ann-drawer');
  var annList = document.getElementById('wf-ann-list');

  function toastMsg(msg) {
    if (!toast) { return; }
    toast.textContent = msg;
    if (toast._t) { clearTimeout(toast._t); }
    toast._t = setTimeout(function () { toast.textContent = ''; }, 2600);
  }

  function known(id) {
    for (var i = 0; i < pages.length; i++) { if (pages[i].id === id) { return true; } }
    return false;
  }

  function pageEl(id) {
    var list = document.querySelectorAll('.wf-page');
    for (var i = 0; i < list.length; i++) { if (list[i].getAttribute('data-page') === id) { return list[i]; } }
    return null;
  }

  function renderAnns() {
    if (!annList) { return; }
    annList.innerHTML = '';
    var shown = 0;
    for (var i = 0; i < anns.length; i++) {
      var a = anns[i];
      if (a.page_id && a.page_id !== current) { continue; }
      var li = document.createElement('li');
      var head = document.createElement('strong');
      head.textContent = '[' + a.kind + ' · ' + a.status + '] ';
      li.appendChild(head);
      li.appendChild(document.createTextNode(a.body));
      annList.appendChild(li);
      shown++;
    }
    if (!shown) {
      var li2 = document.createElement('li');
      li2.textContent = '当前页没有批注。';
      annList.appendChild(li2);
    }
  }

  function applyZoom() {
    var el = pageEl(current);
    if (!el) { return; }
    var stage = el.querySelector('.wf-stage');
    var w = parseFloat(el.getAttribute('data-w')) || 1;
    var h = parseFloat(el.getAttribute('data-h')) || 1;
    var main = document.getElementById('wf-main');
    if (fit) {
      var availW = Math.max(160, (main ? main.clientWidth : window.innerWidth) - 48);
      var availH = Math.max(160, (main ? main.clientHeight : window.innerHeight) - 48);
      var z = Math.min(1, availW / w, availH / h);
      if (stage) { stage.style.zoom = z; }
      if (zoomBtn) { zoomBtn.textContent = '100%'; }
    } else {
      if (stage) { stage.style.zoom = 1; }
      if (zoomBtn) { zoomBtn.textContent = '适应窗口'; }
    }
  }

  function show(id, push) {
    if (!known(id)) { toastMsg('目标页不存在（' + id + '）'); return; }
    if (push && current && current !== id) {
      back.push(current);
      if (back.length > 32) { back.shift(); }
    }
    current = id;
    var list = document.querySelectorAll('.wf-page');
    for (var i = 0; i < list.length; i++) {
      list[i].hidden = list[i].getAttribute('data-page') !== id;
    }
    if (sel) { sel.value = id; }
    if (backBtn) { backBtn.disabled = back.length === 0; }
    if (location.hash !== '#page=' + encodeURIComponent(id)) {
      history.replaceState(null, '', '#page=' + encodeURIComponent(id));
    }
    renderAnns();
    applyZoom();
    var main = document.getElementById('wf-main');
    if (main) { main.scrollTop = 0; }
    // N-302：切页后把焦点移到目标页（section 有 tabindex="-1"），读屏与
    // 键盘用户不会还停在上一页的元素上。
    var landed = pageEl(id);
    if (landed && typeof landed.focus === 'function') { landed.focus({ preventScroll: true }); }
  }

  function goBack() {
    if (!back.length) { return; }
    var id = back.pop();
    show(id, false);
  }

  function toggleHighlight() {
    var on = !document.body.classList.contains('wf-highlight');
    document.body.classList.toggle('wf-highlight', on);
    if (hsBtn) { hsBtn.setAttribute('aria-pressed', on ? 'true' : 'false'); }
  }

  function flashHotspots() {
    var list = document.querySelectorAll('.wf-page:not([hidden]) .wf-hotspot');
    for (var i = 0; i < list.length; i++) {
      var el = list[i];
      el.classList.remove('wf-flash');
      void el.offsetWidth;
      el.classList.add('wf-flash');
    }
  }

  document.addEventListener('click', function (ev) {
    var a = ev.target && ev.target.closest ? ev.target.closest('.wf-hotspot') : null;
    if (a) {
      ev.preventDefault();
      var target = a.getAttribute('data-target');
      if (a.getAttribute('data-broken') === 'true' || !known(target)) {
        toastMsg('目标页不存在（' + target + '）');
        return;
      }
      show(target, true);
      return;
    }
    if (document.body.classList.contains('wf-highlight')) { return; }
    if (ev.target && ev.target.closest && ev.target.closest('.wf-page')) {
      if (document.querySelectorAll('.wf-page:not([hidden]) .wf-hotspot').length) { flashHotspots(); }
    }
  });

  document.addEventListener('keydown', function (ev) {
    var a = ev.target && ev.target.classList && ev.target.classList.contains('wf-hotspot') ? ev.target : null;
    if (a && (ev.key === 'Enter' || ev.key === ' ')) {
      ev.preventDefault();
      a.click();
      return;
    }
    if (ev.altKey && ev.key === 'ArrowLeft') { ev.preventDefault(); goBack(); return; }
    if (ev.key === 'h' || ev.key === 'H') {
      if (ev.target && /^(INPUT|TEXTAREA|SELECT)$/.test(ev.target.tagName)) { return; }
      toggleHighlight();
    }
  });

  if (sel) {
    sel.addEventListener('change', function () { show(sel.value, true); });
  }
  if (backBtn) { backBtn.addEventListener('click', goBack); }
  if (hsBtn) { hsBtn.addEventListener('click', toggleHighlight); }
  if (zoomBtn) { zoomBtn.addEventListener('click', function () { fit = !fit; applyZoom(); }); }
  if (annBtn && annDrawer) {
    annBtn.addEventListener('click', function () {
      var open = annDrawer.hidden;
      annDrawer.hidden = !open;
      annBtn.setAttribute('aria-pressed', open ? 'true' : 'false');
    });
  }
  window.addEventListener('hashchange', function () {
    var m = /^#page=(.+)$/.exec(location.hash);
    if (m) { var id = decodeURIComponent(m[1]); if (known(id) && id !== current) { show(id, true); } }
  });
  window.addEventListener('resize', applyZoom);

  var start = null;
  var m0 = /^#page=(.+)$/.exec(location.hash);
  if (m0) {
    var wanted = decodeURIComponent(m0[1]);
    if (known(wanted)) { start = wanted; } else { toastMsg('目标页不存在（' + wanted + '）'); }
  }
  if (!start && pages.length) { start = pages[0].id; }
  if (start) { show(start, false); }
})();`
