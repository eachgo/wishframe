package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSnapshotStateFlag P2-3：wf snapshot --state 只读按指定页面状态出图。
func TestSnapshotStateFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.wfp")
	if code, _, errOut := run(t, "", "new", path, "--page", "t", "--viewport", "320x200"); code != ExitOK {
		t.Fatalf("new: %d %q", code, errOut)
	}
	ops := `[
	 {"type":"add_node","page_id":"p_0001","node":{"id":"n_a","name":"base","kind":"container","rect":{"x":0,"y":0,"w":320,"h":200},
	   "children":[{"id":"n_a_txt","name":"base_text","kind":"text","rect":{"x":10,"y":10,"w":200,"h":20},"props":{"text":"BASE"}}]}},
	 {"type":"add_node","page_id":"p_0001","node":{"id":"n_b","name":"variant","kind":"container","rect":{"x":0,"y":0,"w":320,"h":200},
	   "children":[{"id":"n_b_txt","name":"variant_text","kind":"text","rect":{"x":10,"y":10,"w":200,"h":20},"props":{"text":"VARIANT"}}]}},
	 {"type":"set_state","page_id":"p_0001","state":{"name":"only_base","visible":["n_a"]},"activate":true}]`
	if code, _, errOut := run(t, "", "--file", path, "--headless", "patch", "--summary", "seed", "--ops", ops); code != ExitOK {
		t.Fatalf("patch: %d %q", code, errOut)
	}

	// 默认快照：页面 active_state=only_base → 只有 BASE。
	outDefault := filepath.Join(dir, "default.svg")
	if code, _, errOut := run(t, "", "--file", path, "--headless", "snapshot", "--out", outDefault); code != ExitOK {
		t.Fatalf("snapshot: %d %q", code, errOut)
	}
	data, _ := os.ReadFile(outDefault)
	if !strings.Contains(string(data), "BASE") || strings.Contains(string(data), "VARIANT") {
		t.Fatalf("default snapshot did not honor active_state:\n%s", data)
	}

	// --state only_base 只读出图，且回显 state。
	outState := filepath.Join(dir, "state.svg")
	code, stdout, errOut := run(t, "", "--file", path, "--headless", "snapshot", "--state", "only_base",
		"--out", outState)
	if code != ExitOK {
		t.Fatalf("snapshot --state: %d %q", code, errOut)
	}
	if !strings.Contains(stdout, `"state":"only_base"`) {
		t.Fatalf("meta lacks state echo: %q", stdout)
	}
	data, _ = os.ReadFile(outState)
	if !strings.Contains(string(data), "BASE") || strings.Contains(string(data), "VARIANT") {
		t.Fatalf("snapshot --state drew the wrong branch:\n%s", data)
	}
	// 只读：文档 active_state 与修订号不变，磁盘文件未被改写。
	code, out, _ := run(t, "", "--file", path, "--headless", "summary")
	if code != ExitOK || !strings.Contains(out, `"revision":1`) {
		t.Fatalf("snapshot --state changed the document: %q", out)
	}

	// 未知状态：清晰报错并列出可用状态。
	code, _, errOut = run(t, "", "--file", path, "--headless", "snapshot", "--state", "ghost", "--out", filepath.Join(dir, "x.svg"))
	if code == ExitOK {
		t.Fatal("unknown state succeeded")
	}
	if !strings.Contains(errOut, "only_base") {
		t.Fatalf("stderr should list available states: %q", errOut)
	}

	// PNG + --state 明确拒绝。
	code, _, errOut = run(t, "", "--file", path, "--headless", "snapshot", "--state", "only_base",
		"--format", "png", "--out", filepath.Join(dir, "x.png"))
	if code == ExitOK {
		t.Fatal("png + --state succeeded")
	}
	if !strings.Contains(strings.ToLower(errOut), "state") {
		t.Fatalf("stderr = %q", errOut)
	}
}
