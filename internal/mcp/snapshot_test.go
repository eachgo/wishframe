package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
)

// rasterBackend 给测试后端加一层栅格化能力（模拟在线 GUI）。
type rasterBackend struct {
	*testBackend
	w, h int
}

var _ bridge.LiveRasterizer = rasterBackend{}

func (r rasterBackend) SnapshotPNG(_ context.Context, pageID string, scale float64) ([]byte, int, int, error) {
	return []byte("\x89PNG\r\n\x1a\nfake-pixels"), r.w, r.h, nil
}

// TestToolSnapshotSVGDefault 默认仍然是 SVG 文本。
func TestToolSnapshotSVGDefault(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})
	res := h.callTool(1, ToolSnapshot, map[string]any{"page": "main_window"})
	if res.IsError {
		t.Fatalf("snapshot = %s", res.text(t))
	}
	if res.Content[0].Type != "text" {
		t.Fatalf("content type = %q", res.Content[0].Type)
	}
	if !strings.Contains(res.text(t), `"format":"svg"`) {
		t.Fatalf("svg result = %s", res.text(t))
	}
}

// TestToolSnapshotPNGReturnsImageBlock PNG 走 MCP 原生 image 块 + 元数据文本块。
func TestToolSnapshotPNGReturnsImageBlock(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	rb := rasterBackend{testBackend: backend, w: 640, h: 480}
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(rb)}})

	res := h.callTool(1, ToolSnapshot, map[string]any{"format": "png", "scale": 2})
	if res.IsError {
		t.Fatalf("png snapshot = %s", res.text(t))
	}
	if len(res.Content) != 2 {
		t.Fatalf("content blocks = %d, want text + image", len(res.Content))
	}
	if res.Content[0].Type != "text" {
		t.Fatalf("first block = %q", res.Content[0].Type)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &meta); err != nil {
		t.Fatalf("metadata: %v (%s)", err, res.Content[0].Text)
	}
	for _, key := range []string{"page_id", "width", "height", "scale", "bytes"} {
		if _, ok := meta[key]; !ok {
			t.Fatalf("metadata lacks %q: %s", key, res.Content[0].Text)
		}
	}
	if meta["width"] != float64(640) || meta["scale"] != float64(2) {
		t.Fatalf("metadata = %v", meta)
	}

	img := res.Content[1]
	if img.Type != "image" || img.MimeType != "image/png" {
		t.Fatalf("image block = %+v", img)
	}
	raw, err := base64.StdEncoding.DecodeString(img.Data)
	if err != nil {
		t.Fatalf("image data is not base64: %v", err)
	}
	if !strings.HasPrefix(string(raw), "\x89PNG") {
		t.Fatalf("image data = %q", raw)
	}
}

// TestToolSnapshotPNGHeadlessIsToolError 无头模式回到 isError 结果（会话不断）。
func TestToolSnapshotPNGHeadlessIsToolError(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})
	res := h.callTool(1, ToolSnapshot, map[string]any{"format": "png"})
	if !res.IsError {
		t.Fatal("headless png snapshot succeeded")
	}
	if !strings.Contains(res.text(t), "svg") {
		t.Fatalf("error should suggest svg: %s", res.text(t))
	}
}

// TestToolSnapshotRejectsBadFormat 未知格式是工具错误（模型能读、会话继续）。
func TestToolSnapshotRejectsBadFormat(t *testing.T) {
	backend := newTestBackend(t, t.TempDir())
	h := newHarness(t, Config{Caller: handlerCaller{h: bridge.NewHandler(backend)}})
	res := h.callTool(1, ToolSnapshot, map[string]any{"format": "jpeg"})
	if !res.IsError {
		t.Fatal("jpeg snapshot succeeded")
	}
}
