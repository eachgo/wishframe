package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
)

// fakeRasterBackend 给 CLI 测试的后端加一层栅格化能力（模拟在线 GUI）。
type fakeRasterBackend struct {
	*testBackend
	data []byte
	w, h int
}

var _ bridge.LiveRasterizer = fakeRasterBackend{}

func (f fakeRasterBackend) SnapshotPNG(_ context.Context, pageID string, scale float64) ([]byte, int, int, error) {
	return f.data, f.w, f.h, nil
}

// TestSnapshotPNGHeadlessFailsClearly 无头模式没有栅格化后端：说清楚而不是空跑。
func TestSnapshotPNGHeadlessFailsClearly(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	code, out, errOut := run(t, "", "--file", path, "--headless", "snapshot", "--format", "png")
	if code == ExitOK {
		t.Fatalf("headless png snapshot succeeded: %q", out)
	}
	if !strings.Contains(errOut, "svg") {
		t.Fatalf("stderr should suggest svg: %q", errOut)
	}
	if strings.Contains(out, "base64") {
		t.Fatalf("stdout leaked a payload on failure: %q", out)
	}
}

// TestSnapshotFormatFlagValidated 非法 --format 是用法错误（退出码 2）。
func TestSnapshotFormatFlagValidated(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	code, _, errOut := run(t, "", "--file", path, "--headless", "snapshot", "--format", "webp")
	if code != ExitUsage {
		t.Fatalf("code = %d, want %d (%q)", code, ExitUsage, errOut)
	}
	if !strings.Contains(errOut, "svg") || !strings.Contains(errOut, "png") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// TestSnapshotPNGMetadataAndFile 用桩后端验证 PNG 的两种输出：
// 没有 --out 只回元数据 + base64 提示，有 --out 写出真正的 PNG 文件。
func TestSnapshotPNGMetadataAndFile(t *testing.T) {
	dir := t.TempDir()
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-but-binary")
	fake := fakeRasterBackend{testBackend: newTestBackend(t, t.TempDir()), data: pngBytes, w: 320, h: 200}
	discPath, _ := startLiveBridge(t, fake)

	// 没有 --out：JSON 元数据 + base64，绝不把二进制倒进终端。
	code, out, errOut := run(t, "", "--bridge", discPath, "snapshot",
		"--format", "png", "--scale", "2")
	if code != ExitOK {
		t.Fatalf("png metadata: code = %d err = %q", code, errOut)
	}
	var meta struct {
		Format  string  `json:"format"`
		PageID  string  `json:"page_id"`
		Width   int     `json:"width"`
		Height  int     `json:"height"`
		Scale   float64 `json:"scale"`
		Bytes   int     `json:"bytes"`
		Base64  string  `json:"base64"`
		Hint    string  `json:"hint"`
		Decoded string  `json:"-"`
	}
	if err := json.Unmarshal([]byte(out), &meta); err != nil {
		t.Fatalf("meta json: %v (%q)", err, out)
	}
	if meta.Format != "png" || meta.Width != 320 || meta.Height != 200 || meta.Scale != 2 {
		t.Fatalf("meta = %+v", meta)
	}
	if meta.Bytes != len(pngBytes) {
		t.Fatalf("bytes = %d, want %d", meta.Bytes, len(pngBytes))
	}
	if !strings.Contains(meta.Hint, "-o") {
		t.Fatalf("hint = %q, want it to mention -o", meta.Hint)
	}
	raw, err := base64.StdEncoding.DecodeString(meta.Base64)
	if err != nil || !bytes.Equal(raw, pngBytes) {
		t.Fatalf("base64 round trip: %v", err)
	}
	if strings.Contains(out, "\x89PNG") {
		t.Fatal("binary png leaked into stdout")
	}

	// 有 --out：写一个真正的二进制 PNG。
	pngPath := filepath.Join(dir, "shot.png")
	code, out, errOut = run(t, "", "--bridge", discPath, "snapshot",
		"--format", "png", "--out", pngPath)
	if code != ExitOK {
		t.Fatalf("png file: code = %d err = %q", code, errOut)
	}
	data, err := os.ReadFile(pngPath)
	if err != nil {
		t.Fatalf("png missing: %v", err)
	}
	if !bytes.Equal(data, pngBytes) {
		t.Fatalf("written bytes = %q", data)
	}
	var written struct {
		Path   string `json:"path"`
		Format string `json:"format"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Bytes  int    `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(out), &written); err != nil {
		t.Fatalf("meta json: %v (%q)", err, out)
	}
	if written.Path != pngPath || written.Format != "png" || written.Bytes != len(pngBytes) {
		t.Fatalf("meta = %+v", written)
	}
}

// TestVersionCommand wf version / --version 输出与 bridge.Version 一致。
func TestVersionCommand(t *testing.T) {
	code, out, errOut := run(t, "", "version")
	if code != ExitOK {
		t.Fatalf("wf version: code = %d err = %q", code, errOut)
	}
	if got := strings.TrimSpace(out); got != bridge.Version() {
		t.Fatalf("wf version = %q, want %q", got, bridge.Version())
	}
	code, out2, _ := run(t, "", "--version")
	if code != ExitOK || strings.TrimSpace(out2) != bridge.Version() {
		t.Fatalf("wf --version = %d %q", code, out2)
	}
	// 离线可用：不需要 --file，也不连 Bridge。
	if strings.Contains(out, "{") {
		t.Fatalf("version output is not a bare number: %q", out)
	}
}
