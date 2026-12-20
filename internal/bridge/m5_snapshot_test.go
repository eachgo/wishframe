package bridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// rasterBackend 给 stubBackend 加一层栅格化能力（模拟 GUI 后端）。
type rasterBackend struct {
	*stubBackend
	calls []rasterCall
	err   error
}

type rasterCall struct {
	page  string
	scale float64
}

var _ LiveRasterizer = rasterBackend{}

func (r rasterBackend) SnapshotPNG(_ context.Context, pageID string, scale float64) ([]byte, int, int, error) {
	if r.err != nil {
		return nil, 0, 0, r.err
	}
	// 假装画了一张 2×3 的图纸，内容无关紧要。
	return []byte("\x89PNG\r\n\x1a\nfake"), 200, 100, nil
}

// TestSnapshotDefaultsToSVG 不传 format 时行为与旧版一致。
func TestSnapshotDefaultsToSVG(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Inline: true})
	var res SnapshotResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Format != SnapshotFormatSVG {
		t.Fatalf("format = %q, want svg", res.Format)
	}
	if !strings.HasPrefix(res.SVG, "<svg") {
		t.Fatalf("svg = %q", res.SVG[:min(20, len(res.SVG))])
	}
	if res.PNGBase64 != "" || res.WidthPx != 0 {
		t.Fatalf("svg snapshot carries png fields: %+v", res)
	}
}

// TestSnapshotPNGUnavailable 无头后端没有栅格化能力时给出可执行的提示。
func TestSnapshotPNGUnavailable(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(b)
	req := mustRequest(t, MethodSnapshot, SnapshotParams{Format: "png"})
	resp := h.Handle(req)
	if resp.Error == nil {
		t.Fatal("headless backend produced a png")
	}
	if resp.Error.Code != CodeUnavailable {
		t.Fatalf("code = %d, want %d", resp.Error.Code, CodeUnavailable)
	}
	if !strings.Contains(resp.Error.Message, "svg") {
		t.Fatalf("message should point at svg: %q", resp.Error.Message)
	}
}

// TestSnapshotPNGOverRPC 注入栅格化后端后返回 base64 与像素尺寸。
func TestSnapshotPNGOverRPC(t *testing.T) {
	b := newTestBackend(t)
	rb := rasterBackend{stubBackend: b}
	h := NewHandler(rb)
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Format: "png", Scale: 2})
	var res SnapshotResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Format != SnapshotFormatPNG || res.Scale != 2 {
		t.Fatalf("format/scale = %q/%v", res.Format, res.Scale)
	}
	if res.WidthPx != 200 || res.HeightPx != 100 {
		t.Fatalf("pixels = %d×%d", res.WidthPx, res.HeightPx)
	}
	raw2, err := base64.StdEncoding.DecodeString(res.PNGBase64)
	if err != nil {
		t.Fatalf("png_base64: %v", err)
	}
	if !strings.HasPrefix(string(raw2), "\x89PNG") {
		t.Fatalf("decoded %q", raw2[:min(8, len(raw2))])
	}
	if res.SVG != "" {
		t.Fatal("png result should not carry svg text")
	}
}

// TestSnapshotScaleValidation NaN / Inf / 越界都算参数错误。
func TestSnapshotScaleValidation(t *testing.T) {
	b := newTestBackend(t)
	h := NewHandler(rasterBackend{stubBackend: b})
	for _, scale := range []float64{0.1, 5, -1} {
		resp := h.Handle(mustRequest(t, MethodSnapshot, SnapshotParams{Format: "png", Scale: scale}))
		if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
			t.Fatalf("scale %v: %+v", scale, resp.Error)
		}
	}
	// NaN / Inf 必须走同一个错误码，而不是把像素尺寸算成 NaN。
	for _, s := range []string{`{"format":"png","scale":"NaN"}`} {
		resp := h.Handle(Request{JSONRPC: JSONRPCVersion, ID: []byte("1"),
			Method: MethodSnapshot, Params: []byte(s)})
		if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
			t.Fatalf("%s: %+v", s, resp.Error)
		}
	}
	// scale 省略或 0 都是 1。
	for _, p := range []SnapshotParams{{Format: "png"}, {Format: "png", Scale: 0}} {
		_, raw := rpc(t, h, MethodSnapshot, p)
		var res SnapshotResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatal(err)
		}
		if res.Scale != 1 {
			t.Fatalf("scale = %v, want 1", res.Scale)
		}
	}
}

// TestSnapshotFormatValidation 未知 format 是参数错误。
func TestSnapshotFormatValidation(t *testing.T) {
	h := NewHandler(rasterBackend{stubBackend: newTestBackend(t)})
	resp := h.Handle(mustRequest(t, MethodSnapshot, SnapshotParams{Format: "pdf"}))
	if resp.Error == nil || resp.Error.Code != CodeInvalidParams {
		t.Fatalf("format pdf: %+v", resp.Error)
	}
	// 大小写与空白容错。
	_, raw := rpc(t, h, MethodSnapshot, SnapshotParams{Format: " PNG "})
	var res SnapshotResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Format != SnapshotFormatPNG {
		t.Fatalf("format = %q", res.Format)
	}
}

// TestSnapshotRasterizerError 栅格化失败时不要把半成品当成成功返回。
func TestSnapshotRasterizerError(t *testing.T) {
	h := NewHandler(rasterBackend{stubBackend: newTestBackend(t), err: errors.New("no text system")})
	resp := h.Handle(mustRequest(t, MethodSnapshot, SnapshotParams{Format: "png"}))
	if resp.Error == nil || resp.Error.Code != CodeUnavailable {
		t.Fatalf("rasterizer error: %+v", resp.Error)
	}
	if !strings.Contains(resp.Error.Message, "no text system") {
		t.Fatalf("message lost the cause: %q", resp.Error.Message)
	}
}
