package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPackAndUnpackRefuseOverwrite 目标已存在时默认拒绝（退出码 1），
// 并提示 --force；加 --force / -f 才覆盖。
func TestPackAndUnpackRefuseOverwrite(t *testing.T) {
	dir := t.TempDir()
	src := writeFixture(t, dir)
	dst := filepath.Join(dir, "out.wfp")

	if code, _, errOut := run(t, "", "pack", src, dst); code != ExitOK {
		t.Fatalf("first pack: code = %d err = %q", code, errOut)
	}
	first, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}

	// 第二次不写 --force：拒绝，退出码 1，文件字节不变。
	code, out, errOut := run(t, "", "pack", src, dst)
	if code != ExitError {
		t.Fatalf("second pack: code = %d (out=%q err=%q)", code, out, errOut)
	}
	if !strings.Contains(errOut, "--force") {
		t.Fatalf("stderr should mention --force: %q", errOut)
	}
	again, _ := os.ReadFile(dst)
	if string(again) != string(first) {
		t.Fatal("a refused pack still changed the target")
	}

	// --force 覆盖成功。
	if code, _, errOut := run(t, "", "pack", "--force", src, dst); code != ExitOK {
		t.Fatalf("pack --force: code = %d err = %q", code, errOut)
	}
	// -f 是同一个开关。
	if code, _, errOut := run(t, "", "pack", "-f", src, dst); code != ExitOK {
		t.Fatalf("pack -f: code = %d err = %q", code, errOut)
	}

	// unpack 侧一样：目标 JSON 已存在时拒绝，--force 才覆盖。
	back := filepath.Join(dir, "back.json")
	if code, _, errOut := run(t, "", "unpack", dst, back); code != ExitOK {
		t.Fatalf("unpack: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "unpack", dst, back); code != ExitError || !strings.Contains(errOut, "--force") {
		t.Fatalf("unpack overwrite: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, "", "unpack", "--force", dst, back); code != ExitOK {
		t.Fatalf("unpack --force: code = %d err = %q", code, errOut)
	}
}
