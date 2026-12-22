package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// flowFixture 造两页文档：首页跳到详情页，详情页跳回，另有断链。
func flowFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "flow.wishframe.json")
	doc := &document.Document{
		SchemaVersion: document.SchemaVersion,
		Meta:          document.Meta{Title: "flow"},
		Pages: []document.Page{
			{ID: "p_a", Name: "首页", Viewport: document.Viewport{W: 600, H: 400},
				Root: &document.Node{ID: "n_a", Name: "a_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 600, H: 400},
					Children: []*document.Node{
						{ID: "n_go", Name: "go", Kind: document.KindButton,
							Rect:  document.Rect{X: 10, Y: 10, W: 80, H: 30},
							Props: &document.NodeProps{Label: "去详情", LinkPage: "p_b"}},
					}}},
			{ID: "p_b", Name: "详情", Viewport: document.Viewport{W: 600, H: 400},
				Root: &document.Node{ID: "n_b", Name: "b_root", Kind: document.KindContainer,
					Rect: document.Rect{W: 600, H: 400},
					Children: []*document.Node{
						{ID: "n_back", Name: "back", Kind: document.KindButton,
							Rect:  document.Rect{X: 10, Y: 10, W: 80, H: 30},
							Props: &document.NodeProps{Label: "返回", LinkPage: "p_a"}},
					}}},
		},
	}
	// 新文档没有历史，直接用存储层写盘。
	if err := storage.OpenStore(path).Save(path, doc); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestFlowCLIJSON 默认输出与 doc.flow 一致的 JSON。
func TestFlowCLIJSON(t *testing.T) {
	path := flowFixture(t)
	code, out, errOut := run(t, "", "--file", path, "--headless", "flow")
	if code != ExitOK {
		t.Fatalf("flow: code = %d err = %q", code, errOut)
	}
	var res struct {
		Format string             `json:"format"`
		Graph  document.FlowGraph `json:"graph"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json: %v (%q)", err, out)
	}
	if res.Format != "json" || len(res.Graph.Pages) != 2 || len(res.Graph.Edges) != 2 {
		t.Fatalf("res = %+v", res)
	}
}

// TestFlowCLIMermaid --mermaid 输出纯文本（不是 JSON）。
func TestFlowCLIMermaid(t *testing.T) {
	path := flowFixture(t)
	code, out, errOut := run(t, "", "--file", path, "--headless", "flow", "--mermaid")
	if code != ExitOK {
		t.Fatalf("flow --mermaid: code = %d err = %q", code, errOut)
	}
	if !strings.HasPrefix(out, "flowchart LR\n") {
		t.Fatalf("stdout = %q", out)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatal("--mermaid wrapped the text in JSON")
	}
	if !strings.Contains(out, "-->|") {
		t.Fatalf("no edges in:\n%s", out)
	}
}

// TestFlowCLIPageFilter --page 只留相关边。
func TestFlowCLIPageFilter(t *testing.T) {
	path := flowFixture(t)
	code, out, errOut := run(t, "", "--file", path, "--headless", "flow", "--page", "详情")
	if code != ExitOK {
		t.Fatalf("flow --page: code = %d err = %q", code, errOut)
	}
	var res struct {
		Page  string             `json:"page"`
		Graph document.FlowGraph `json:"graph"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Page != "p_b" {
		t.Fatalf("page = %q", res.Page)
	}
	if len(res.Graph.Pages) != 2 || len(res.Graph.Edges) != 2 {
		t.Fatalf("graph = %+v", res.Graph)
	}
}

// TestFlowCLIUnknownPage 未知页面报错并退出非零。
func TestFlowCLIUnknownPage(t *testing.T) {
	path := flowFixture(t)
	code, _, errOut := run(t, "", "--file", path, "--headless", "flow", "--page", "nope")
	if code == ExitOK {
		t.Fatal("an unknown page succeeded")
	}
	if !strings.Contains(errOut, "page") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// TestFlowCLIHelpOffline --help 在连 Bridge 之前返回。
func TestFlowCLIHelpOffline(t *testing.T) {
	code, out, _ := run(t, "", "flow", "--help")
	if code != ExitOK || !strings.Contains(out, "wf flow") {
		t.Fatalf("flow --help = %d %q", code, out)
	}
}
