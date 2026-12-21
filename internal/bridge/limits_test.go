package bridge

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestClientResponseTooLarge 超过上限的响应必须报明确的体积错误，而不是让
// JSON 解码报一句莫名其妙的 unexpected end of JSON input。
func TestClientResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 合法 JSON 外壳 + 一个超大的 result：模拟一个超大倍率的 PNG 快照。
		pad := base64.StdEncoding.EncodeToString(make([]byte, maxResponseBytes))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"page_id":"p","png_base64":"`))
		_, _ = w.Write([]byte(pad))
		_, _ = w.Write([]byte(`"}}`))
	}))
	defer srv.Close()

	c := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
	var out SnapshotResult
	err := c.Call(t.Context(), MethodSnapshot, SnapshotParams{Format: "png"}, &out)
	if err == nil {
		t.Fatal("an oversized response was accepted")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("error = %v, want it to name the size limit", err)
	}
	if strings.Contains(err.Error(), "unexpected end of JSON") {
		t.Fatalf("error leaked the decoder's confusion: %v", err)
	}
}
