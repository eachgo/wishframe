package document

import (
	"encoding/json"
	"strings"
	"testing"
)

func linkDoc(link string) *Document {
	return &Document{
		SchemaVersion: SchemaVersion,
		Pages: []Page{
			{ID: "p_a", Name: "home", Viewport: Viewport{W: 400, H: 300},
				Root: &Node{ID: "n_1", Name: "root", Kind: KindContainer,
					Rect: Rect{W: 400, H: 300},
					Children: []*Node{{
						ID: "n_2", Name: "go", Kind: KindButton,
						Rect:  Rect{X: 10, Y: 10, W: 100, H: 30},
						Props: &NodeProps{Label: "去结账", LinkPage: link},
					}}}},
			{ID: "p_b", Name: "checkout", Viewport: Viewport{W: 400, H: 300},
				Root: &Node{ID: "n_3", Name: "root", Kind: KindContainer,
					Rect: Rect{W: 400, H: 300}}},
		},
	}
}

// TestLinkPageStrictDecode link_page 是 schema 里的字段，拼错会被拒绝并给出候选。
func TestLinkPageStrictDecode(t *testing.T) {
	var p NodeProps
	if err := json.Unmarshal([]byte(`{"link_page":"p_b"}`), &p); err != nil {
		t.Fatalf("link_page rejected: %v", err)
	}
	if p.LinkPage != "p_b" {
		t.Fatalf("link_page = %q", p.LinkPage)
	}
	err := json.Unmarshal([]byte(`{"linkpage":"p_b"}`), &p)
	if err == nil {
		t.Fatal("a misspelled key was accepted")
	}
	// 错误里带上正确写法，模型才知道怎么改。
	if !strings.Contains(err.Error(), "link_page") {
		t.Fatalf("error does not offer the correct key: %v", err)
	}
	if !KnownProp(PropLinkPage) {
		t.Fatal("link_page is not in the prop catalog")
	}
	// 所有 kind 都接受它（它是通用字段，不是某个控件专属）。
	for _, k := range AllNodeKinds {
		if !KindSupportsProp(k, PropLinkPage) {
			t.Fatalf("kind %s does not accept link_page", k)
		}
	}
}

// TestLinkPagePresenceAndClone PresentKeys / Clone 都要带上它。
func TestLinkPagePresenceAndClone(t *testing.T) {
	p := &NodeProps{LinkPage: "p_b"}
	if !p.HasKey(PropLinkPage) {
		t.Fatal("PresentKeys misses link_page")
	}
	if (&NodeProps{}).HasKey(PropLinkPage) {
		t.Fatal("an empty link_page should not be present")
	}
	cp := p.Clone()
	cp.LinkPage = "p_c"
	if p.LinkPage != "p_b" {
		t.Fatal("Clone shares the link target")
	}
}

// TestCheckBrokenLink 指向存在的页面放行，指向不存在的报一条 warning。
func TestCheckBrokenLink(t *testing.T) {
	set, err := CheckPages(linkDoc("p_b"), []string{"p_a"})
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[IssueBrokenLink]; n != 0 {
		t.Fatalf("a valid link produced %d broken_link issues", n)
	}

	set, err = CheckPages(linkDoc("p_gone"), []string{"p_a"})
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[IssueBrokenLink]; n != 1 {
		t.Fatalf("broken_link count = %d, want 1 (%+v)", n, set.Pages[0].Issues)
	}
	issue := firstIssue(set.Pages[0], IssueBrokenLink)
	if issue == nil {
		t.Fatal("no broken_link issue")
	}
	if issue.NodeID != "n_2" || issue.Severity != SeverityWarning {
		t.Fatalf("issue = %+v", issue)
	}
	if !strings.Contains(issue.Message, "p_gone") {
		t.Fatalf("message does not name the target: %q", issue.Message)
	}
}

// TestCheckBrokenLinkOnAnyPage 单页体检拿得到整份文档的页面集合：
// 在第 2 页上体检也能发现"指向第 1 页以外的页面"的链接。
func TestCheckBrokenLinkOnAnyPage(t *testing.T) {
	doc := linkDoc("p_a") // 存在，但 p_b 那一页上没有任何节点
	doc.Pages[1].Root.Children = []*Node{{
		ID: "n_4", Name: "back", Kind: KindButton,
		Rect:  Rect{X: 10, Y: 10, W: 80, H: 30},
		Props: &NodeProps{Label: "返回", LinkPage: "p_a"},
	}}
	set, err := CheckPages(doc, []string{"p_b"})
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[IssueBrokenLink]; n != 0 {
		t.Fatalf("cross-page link flagged as broken: %+v", set.Pages[0].Issues)
	}

	doc.Pages[1].Root.Children[0].Props.LinkPage = "p_nowhere"
	set, err = CheckPages(doc, []string{"p_b"})
	if err != nil {
		t.Fatal(err)
	}
	if n := set.Pages[0].Counts[IssueBrokenLink]; n != 1 {
		t.Fatalf("broken link on a non-first page not caught (count=%d)", n)
	}
}

// TestCheckPageWithoutDocSkipsLinks 只有一页、不知道文档时宁可不报也不误报。
func TestCheckPageWithoutDocSkipsLinks(t *testing.T) {
	doc := linkDoc("p_gone")
	report := CheckPage(&doc.Pages[0])
	if n := report.Counts[IssueBrokenLink]; n != 0 {
		t.Fatalf("CheckPage invented %d broken links without a page set", n)
	}
	// 显式传入页面 ID 时就能判定。
	report = CheckPageKnown(&doc.Pages[0], []string{"p_a", "p_b"})
	if n := report.Counts[IssueBrokenLink]; n != 1 {
		t.Fatalf("CheckPageKnown count = %d, want 1", n)
	}
}

func firstIssue(r CheckReport, kind string) *Issue {
	for i := range r.Issues {
		if r.Issues[i].Kind == kind {
			return &r.Issues[i]
		}
	}
	return nil
}

// TestLinkPageExplicitEmptyIsPresent 显式写 "" 会被记录成"出现过"，
// merge 才可能用它清除跳转（否则空串与省略无法区分）。
func TestLinkPageExplicitEmptyIsPresent(t *testing.T) {
	var p NodeProps
	if err := json.Unmarshal([]byte(`{"label":"x","link_page":""}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.HasKey(PropLinkPage) {
		t.Fatal("explicit empty link_page is not marked present")
	}
	var q NodeProps
	if err := json.Unmarshal([]byte(`{"label":"x"}`), &q); err != nil {
		t.Fatal(err)
	}
	if q.HasKey(PropLinkPage) {
		t.Fatal("an omitted link_page is marked present")
	}
}
