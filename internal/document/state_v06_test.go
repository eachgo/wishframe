package document

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestHiddenExclusionSemantics visible/hidden/都空的三种语义。
func TestHiddenExclusionSemantics(t *testing.T) {
	root := &Node{ID: "r", Name: "r", Kind: KindContainer,
		Rect: Rect{W: 400, H: 300},
		Children: []*Node{
			{ID: "n_a", Name: "a", Kind: KindText, Rect: Rect{W: 100, H: 20}},
			{ID: "n_b", Name: "b", Kind: KindText, Rect: Rect{W: 100, H: 20}},
			{ID: "n_c", Name: "c", Kind: KindText, Rect: Rect{W: 100, H: 20}},
		}}
	ids := func(n *Node) []string {
		var out []string
		for _, c := range VisibleChildren(n) {
			out = append(out, c.ID)
		}
		return out
	}

	// 没有状态：全部显示。
	root.ActiveState = ""
	if got := ids(root); len(got) != 3 {
		t.Fatalf("no state: %v", got)
	}
	// visible 白名单：只显示列出的。
	root.States = []NodeState{{Name: "only_a", Visible: []string{"n_a"}}}
	root.ActiveState = "only_a"
	if got := ids(root); len(got) != 1 || got[0] != "n_a" {
		t.Fatalf("visible: %v", got)
	}
	// hidden 黑名单：隐藏列出的，其余显示。
	root.States = []NodeState{{Name: "no_b", Hidden: []string{"n_b"}}}
	root.ActiveState = "no_b"
	if got := ids(root); len(got) != 2 || got[0] != "n_a" || got[1] != "n_c" {
		t.Fatalf("hidden: %v", got)
	}
	// 两者都空：全部显示。
	root.States = []NodeState{{Name: "all", Text: "hi"}}
	root.ActiveState = "all"
	if got := ids(root); len(got) != 3 {
		t.Fatalf("both empty: %v", got)
	}
}

// TestStateHiddenRoundTrip JSON 往返、Clone 独立、summary 回显。
func TestStateHiddenRoundTrip(t *testing.T) {
	raw := `{"name":"lean","hidden":["n_1","n_2"]}`
	var st NodeState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Hidden) != 2 {
		t.Fatalf("hidden = %v", st.Hidden)
	}
	cp := st.Clone()
	cp.Hidden[0] = "changed"
	if st.Hidden[0] != "n_1" {
		t.Fatal("Clone shares the hidden slice")
	}
	// 旧状态（没有 hidden）仍然可解。
	var old NodeState
	if err := json.Unmarshal([]byte(`{"name":"old","visible":["n_1"]}`), &old); err != nil {
		t.Fatalf("old state no longer decodes: %v", err)
	}
	if old.Hidden != nil {
		t.Fatalf("hidden should stay nil: %v", old.Hidden)
	}
	// 未设置时不写出这个键。
	data, err := json.Marshal(NodeState{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hidden") {
		t.Fatalf("hidden was written although unset: %s", data)
	}
	// summary 回显。
	sums := StateSummaries([]NodeState{{Name: "lean", Hidden: []string{"n_2"}}}, "lean")
	if len(sums) != 1 || len(sums[0].Hidden) != 1 || sums[0].Hidden[0] != "n_2" || !sums[0].Active {
		t.Fatalf("summary = %+v", sums)
	}
}

// TestStaleStateRefWarning 删掉子节点后，状态里的引用会被体检报出来。
func TestStaleStateRefWarning(t *testing.T) {
	page := &Page{ID: "p", Name: "p", Viewport: Viewport{W: 400, H: 300},
		Root: &Node{ID: "n_root", Name: "root", Kind: KindContainer,
			Rect:        Rect{W: 400, H: 300},
			ActiveState: "lean",
			States: []NodeState{{
				Name:    "lean",
				Visible: []string{"n_gone"},
				Hidden:  nil,
			}},
			Children: []*Node{
				{ID: "n_a", Name: "a", Kind: KindText, Rect: Rect{W: 100, H: 20}},
			}}}

	report := CheckPage(page)
	var hit *Issue
	for i := range report.Issues {
		if report.Issues[i].Kind == IssueStaleStateRef {
			hit = &report.Issues[i]
		}
	}
	if hit == nil {
		t.Fatalf("no stale_state_ref issue: %+v", report.Issues)
	}
	if !strings.Contains(hit.Message, "n_gone") || !strings.Contains(hit.Message, "lean") {
		t.Fatalf("message = %q", hit.Message)
	}
	if !strings.Contains(hit.Detail, "field=visible") {
		t.Fatalf("detail = %q", hit.Detail)
	}

	// 引用有效时不报。
	page.Root.States[0].Visible = []string{"n_a"}
	if r := CheckPage(page); r.Counts[IssueStaleStateRef] > 0 {
		t.Fatalf("a valid reference was reported: %+v", r.Issues)
	}
}

// TestActiveIndexPointerRoundTrip 显式 0 保留、未设置不写、Clone 独立。
func TestActiveIndexPointerRoundTrip(t *testing.T) {
	zero := 0
	p := NodeProps{Items: []string{"A", "B"}, ActiveIndex: &zero}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"active_index":0`) {
		t.Fatalf("active_index:0 was dropped: %s", data)
	}
	cp := p.Clone()
	*cp.ActiveIndex = 1
	if *p.ActiveIndex != 0 {
		t.Fatal("Clone shares the active_index pointer")
	}
	// 未设置时不写键。
	unset, err := json.Marshal(NodeProps{Items: []string{"A", "B"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(unset), "active_index") {
		t.Fatalf("active_index written although unset: %s", unset)
	}
	// 解析显式 0。
	var back NodeProps
	if err := json.Unmarshal([]byte(`{"items":["A"],"active_index":0}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.ActiveIndex == nil || *back.ActiveIndex != 0 {
		t.Fatalf("decoded active_index = %v", back.ActiveIndex)
	}
	// 渲染取值：nil 回落到 def，显式 1 生效。
	if got := ActiveIndexOr(&NodeProps{}, 3, 0); got != 0 {
		t.Fatalf("default = %d", got)
	}
	one := 1
	if got := ActiveIndexOr(&NodeProps{ActiveIndex: &one}, 3, 0); got != 1 {
		t.Fatalf("explicit = %d", got)
	}
	// 越界回落到 def。
	nine := 9
	if got := ActiveIndexOr(&NodeProps{ActiveIndex: &nine}, 3, 0); got != 0 {
		t.Fatalf("out of range = %d", got)
	}
}
