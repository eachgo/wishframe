package render

import (
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// htmlDoc 造两页：首页按钮跳详情页 + 一个断链按钮；详情页返回首页。
func htmlDoc() *document.Document {
	return &document.Document{
		SchemaVersion: document.SchemaVersion,
		Meta:          document.Meta{Title: "演示文档"},
		Pages: []document.Page{
			{ID: "p_a", Name: "首页", Viewport: document.Viewport{W: 320, H: 200},
				Root: &document.Node{ID: "n_a", Name: "a_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200},
					Children: []*document.Node{
						{ID: "n_go", Name: "go", Kind: document.KindButton,
							Rect:  document.Rect{X: 20, Y: 20, W: 120, H: 32},
							Props: &document.NodeProps{Label: "去详情", LinkPage: "p_b"}},
						{ID: "n_bad", Name: "bad", Kind: document.KindButton,
							Rect:  document.Rect{X: 20, Y: 70, W: 120, H: 32},
							Props: &document.NodeProps{Label: "去火星", LinkPage: "p_missing"}},
					}}},
			{ID: "p_b", Name: "详情页", Viewport: document.Viewport{W: 320, H: 200},
				Root: &document.Node{ID: "n_b", Name: "b_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 320, H: 200},
					Children: []*document.Node{
						{ID: "n_back", Name: "back", Kind: document.KindButton,
							Rect:  document.Rect{X: 20, Y: 20, W: 100, H: 32},
							Props: &document.NodeProps{Label: "返回", LinkPage: "p_a"}},
					}}},
		},
		Annotations: []document.Annotation{{
			ID: "a1", Target: document.AnnotationTarget{PageID: "p_a", NodeID: "n_go"},
			Author: document.AuthorHuman, Kind: document.AnnotationBehavior,
			Body: "点这里去详情", Status: document.StatusOpen,
		}},
	}
}

// TestDocumentHTMLStructure 导出结果的基本结构：单文件、有页面与热区、有外壳。
func TestDocumentHTMLStructure(t *testing.T) {
	res := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true})
	if res.PageCount != 2 {
		t.Fatalf("page count = %d, want 2", res.PageCount)
	}
	if res.HotspotCount != 3 {
		t.Fatalf("hotspot count = %d, want 3 (two on p_a, one on p_b)", res.HotspotCount)
	}
	out := res.HTML
	for _, want := range []string{
		"<!DOCTYPE html>", "<title>演示文档</title>",
		`class="wf-hotspot"`, `data-target="p_b"`, `data-broken="false"`,
		`data-target="p_missing"`, `data-broken="true"`,
		`role="button"`, `tabindex="0"`, `aria-label="去详情"`,
		`id="wf-page-select"`, `id="wf-back"`, `id="wf-hs-toggle"`,
		`id="wf-zoom-toggle"`, `id="wf-ann-toggle"`, `id="wf-ann-drawer"`,
		`type="application/json"`, `<svg`, "去详情",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("html lacks %q", want)
		}
	}
	// 两页的 section 都在，且第二页初始隐藏。
	if strings.Count(out, `class="wf-page"`) != 2 {
		t.Fatalf("sections = %d", strings.Count(out, `class="wf-page"`))
	}
	if !strings.Contains(out, `id="page-p_b" data-page="p_b" data-name="详情页" data-w="320" data-h="200" tabindex="-1" hidden`) {
		t.Fatal("the second page is not hidden initially")
	}
}

// TestDocumentHTMLEmpty 空文档优雅提示，不崩不产出空壳。
func TestDocumentHTMLEmpty(t *testing.T) {
	for _, doc := range []*document.Document{nil, document.NewDocument("空")} {
		res := DocumentHTML(doc, HTMLOptions{})
		if res.PageCount != 0 || res.HotspotCount != 0 {
			t.Fatalf("counts = %+v", res)
		}
		if !strings.Contains(res.HTML, "还没有页面") {
			t.Fatalf("empty html lacks the hint:\n%s", res.HTML)
		}
		if !strings.HasPrefix(res.HTML, "<!DOCTYPE html>") {
			t.Fatal("empty html is not a document")
		}
	}
}

// TestDocumentHTMLAnnotationsToggle IncludeAnnotations 关掉时不画角标也不出抽屉。
func TestDocumentHTMLAnnotationsToggle(t *testing.T) {
	with := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true})
	if !strings.Contains(with.HTML, `id="wf-ann-drawer"`) {
		t.Fatal("annotations enabled but no drawer")
	}
	if !strings.Contains(with.HTML, "点这里去详情") {
		t.Fatal("annotation body missing from the embedded JSON")
	}
	without := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: false})
	// CSS/JS 里仍然有这些标识符（同一套外壳），但**标记**里不能出现按钮/抽屉。
	if strings.Contains(without.HTML, `id="wf-ann-drawer"`) ||
		strings.Contains(without.HTML, `id="wf-ann-toggle"`) {
		t.Fatal("annotations disabled but the drawer is still there")
	}
	if strings.Contains(without.HTML, "点这里去详情") {
		t.Fatal("annotation body leaked although annotations were disabled")
	}
}

// TestDocumentHTMLTitleFallbacks 标题缺省：文档标题 → 通用标题。
func TestDocumentHTMLTitleFallbacks(t *testing.T) {
	doc := htmlDoc()
	doc.Meta.Title = ""
	res := DocumentHTML(doc, HTMLOptions{})
	if !strings.Contains(res.HTML, "<title>Wishframe 原型演示</title>") {
		t.Fatal("no fallback title")
	}
	res = DocumentHTML(htmlDoc(), HTMLOptions{Title: "自定义 <标题>"})
	if !strings.Contains(res.HTML, "<title>自定义 &lt;标题&gt;</title>") {
		t.Fatal("title was not escaped")
	}
}

// TestDocumentHTMLEscapesXSS 节点文本里的脚本载荷必须被转义或转成 <\/，不能变成真标签。
func TestDocumentHTMLEscapesXSS(t *testing.T) {
	doc := htmlDoc()
	doc.Pages[0].Name = `首页"><script>alert(1)</script>`
	doc.Pages[0].Root.Children[0].Props.Label = `</script><img src=x onerror=alert(1)>`
	doc.Annotations[0].Body = `</script><img src=x onerror=1>`
	res := DocumentHTML(doc, HTMLOptions{IncludeAnnotations: true})
	out := res.HTML
	// 载荷只允许作为**脚本块里的 JSON 文本**存在：浏览器不会把 <script
	// type="application/json"> 里的标签当 HTML 解析，而 `</` 已被转成 `<\/`，
	// 所以没有任何办法提前结束脚本块。
	for _, idx := range allIndexes(out, "<img") {
		if !insideScriptBlock(out, idx) {
			t.Fatalf("an unescaped <img> payload reached the markup at %d: %s", idx, snippetAt(out, idx))
		}
	}
	if strings.Contains(out, `</script><img`) {
		t.Fatal("a </script> payload was not neutralized")
	}
	if strings.Contains(out, "<script>alert(1)</script>") {
		t.Fatal("a script payload reached the output verbatim")
	}
	// 内嵌 JSON 里必须是 <\/ 形式（`</` 的转义）。
	if !strings.Contains(out, `<\/script>`) {
		t.Fatalf("embedded JSON does not escape </ as <\\/: %s", snippetAround(out, "onerror"))
	}
	// 页名进入 data-name 属性时走的是 HTML 转义，不能带出裸引号。
	if strings.Contains(out, `data-name="首页">`) {
		t.Fatal("the page name was not escaped in the attribute")
	}
}

// snippetAround 取 needle 附近的一小段，便于失败时定位。
func snippetAround(s, needle string) string {
	i := strings.Index(s, needle)
	if i < 0 {
		return "(not found)"
	}
	lo := i - 80
	if lo < 0 {
		lo = 0
	}
	hi := i + 80
	if hi > len(s) {
		hi = len(s)
	}
	return s[lo:hi]
}

// TestDocumentHTMLIsDeterministic 同一份文档两次导出字节完全相同。
func TestDocumentHTMLIsDeterministic(t *testing.T) {
	a := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true})
	b := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true})
	if a.HTML != b.HTML {
		t.Fatal("two exports of the same document differ")
	}
}

// TestDocumentHTMLHasNoExternalResources 导出的 HTML 不加载任何外部资源。
func TestDocumentHTMLHasNoExternalResources(t *testing.T) {
	out := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true}).HTML
	for _, bad := range []string{
		"<script src=", "<link ", "<img ", "<iframe", "@import",
		"url(http", "src=\"http", "src='http", "href=\"http", "href='http",
		"//cdn", "https://", "http://",
	} {
		if bad == "http://" || bad == "https://" {
			// xmlns="http://www.w3.org/2000/svg" 是命名空间字符串，不是资源加载；
			// 这里只允许它出现在 xmlns 里。
			for _, m := range allIndexes(out, bad) {
				window := out[maxInt(0, m-12):m]
				if !strings.HasSuffix(window, "xmlns=\"") {
					t.Fatalf("an external URL %q appeared at %d: %s", bad, m, snippetAt(out, m))
				}
			}
			continue
		}
		if strings.Contains(out, bad) {
			t.Fatalf("html loads an external resource via %q", bad)
		}
	}
}

// insideScriptBlock 报告 idx 是否落在某个 <script ...>...</script> 块内部。
func insideScriptBlock(s string, idx int) bool {
	open := strings.LastIndex(s[:idx], "<script")
	if open < 0 {
		return false
	}
	closeTag := strings.LastIndex(s[:idx], "</script>")
	return closeTag < open
}

func allIndexes(s, sub string) []int {
	var out []int
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			out = append(out, i)
		}
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func snippetAt(s string, i int) string {
	lo := i - 20
	if lo < 0 {
		lo = 0
	}
	hi := i + 40
	if hi > len(s) {
		hi = len(s)
	}
	return s[lo:hi]
}

// TestDocumentHTMLAccessibility A11y 细节（N-302）：切页后能移焦、提示可被读屏播报。
func TestDocumentHTMLAccessibility(t *testing.T) {
	out := DocumentHTML(htmlDoc(), HTMLOptions{IncludeAnnotations: true}).HTML
	for _, want := range []string{
		`tabindex="-1"`,
		"focus(",
		`role="status"`,
		`aria-live="polite"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("exported HTML lacks %q", want)
		}
	}
	// tabindex 必须落在每页的 section 上（不只是某个随机元素）。
	if strings.Count(out, `tabindex="-1"`) < 2 {
		t.Fatalf("not every page section is focusable: %s", out)
	}
}
