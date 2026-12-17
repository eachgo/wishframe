package cli

import "testing"

// 值型 flag 表：解析器要知道哪些 flag 后面跟一个独立取值，
// 缺了就会把 "wf snapshot --out a.svg" 里的 a.svg 当成位置参数。
func TestTakesValue(t *testing.T) {
	values := []string{
		"page", "file", "bridge", "ops", "ops-file", "summary", "since", "path",
		"title", "viewport", "layout", "name",
		"depth", "kind", "status", "out",
	}
	for _, name := range values {
		if !takesValue("--" + name) {
			t.Errorf("takesValue(--%s) = false, want true", name)
		}
		if !takesValue("-" + name) {
			t.Errorf("takesValue(-%s) = false, want true", name)
		}
	}
	// 布尔 flag 不带独立取值。
	for _, name := range []string{"headless", "help", "all", "check", "dry-run", "annotations"} {
		if takesValue("--" + name) {
			t.Errorf("takesValue(--%s) = true, want false", name)
		}
	}
}

// TestParseFlagsOrderInsensitive flag 与位置参数可以任意交错。
func TestParseFlagsOrderInsensitive(t *testing.T) {
	cases := []struct {
		name string
		args []string
		// 期望解析出来的值
		want map[string]string
		pos  []string
	}{
		{
			name: "snapshot out then page",
			args: []string{"--out", "a.svg", "--page", "p_main"},
			want: map[string]string{"out": "a.svg", "page": "p_main"},
		},
		{
			name: "page then out",
			args: []string{"--page", "p_main", "--out", "a.svg"},
			want: map[string]string{"page": "p_main", "out": "a.svg"},
		},
		{
			name: "annotations kind then status",
			args: []string{"--kind", "intent", "--status", "open"},
			want: map[string]string{"kind": "intent", "status": "open"},
		},
		{
			name: "tree depth kind page",
			args: []string{"--depth", "2", "--kind", "card", "--page", "p_main"},
			want: map[string]string{"depth": "2", "kind": "card", "page": "p_main"},
		},
		{
			name: "flags after a positional",
			args: []string{"sidebar_tree", "--page", "p_main"},
			want: map[string]string{"page": "p_main"},
			pos:  []string{"sidebar_tree"},
		},
		{
			name: "equals form mixed with spaced form",
			args: []string{"--out=b.svg", "--page", "p_main"},
			want: map[string]string{"out": "b.svg", "page": "p_main"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := (&app{}).flagSet("t")
			out := fs.String("out", "", "")
			page := fs.String("page", "", "")
			kind := fs.String("kind", "", "")
			status := fs.String("status", "", "")
			depth := fs.String("depth", "", "")
			if err := parseFlags(fs, tc.args); err != nil {
				t.Fatalf("parseFlags: %v", err)
			}
			got := map[string]string{
				"out": *out, "page": *page, "kind": *kind, "status": *status, "depth": *depth,
			}
			for key, want := range tc.want {
				if got[key] != want {
					t.Errorf("%s = %q, want %q", key, got[key], want)
				}
			}
			if len(tc.pos) > 0 {
				if fs.NArg() != len(tc.pos) {
					t.Fatalf("positionals = %d (%v), want %d", fs.NArg(), fs.Args(), len(tc.pos))
				}
				for i, want := range tc.pos {
					if fs.Arg(i) != want {
						t.Errorf("arg %d = %q, want %q", i, fs.Arg(i), want)
					}
				}
			}
		})
	}
	// 值里的空格不被拆开。
	fs := (&app{}).flagSet("t")
	out := fs.String("out", "", "")
	if err := parseFlags(fs, []string{"--out", "a b.svg"}); err != nil {
		t.Fatal(err)
	}
	if *out != "a b.svg" {
		t.Fatalf("out = %q", *out)
	}
	if fs.NArg() != 0 {
		t.Fatalf("positionals = %v, want none", fs.Args())
	}
}
