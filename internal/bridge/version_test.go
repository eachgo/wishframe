package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestVersionDefault 默认版本号是发版真源，且非空。
func TestVersionDefault(t *testing.T) {
	if v := Version(); v != "0.5.0" {
		t.Fatalf("bridge.Version() = %q, want 0.5.0", v)
	}
	// ping 结果里必须带上同一个版本号。
	h := NewHandler(newTestBackend(t))
	_, raw := rpc(t, h, MethodPing, nil)
	var res PingResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Version != Version() {
		t.Fatalf("ping version = %q, Version() = %q", res.Version, Version())
	}
}

// TestVersionSetVersionOverrides 构建期注入覆盖默认值，空值不覆盖。
func TestVersionSetVersionOverrides(t *testing.T) {
	old := Version()
	t.Cleanup(func() { SetVersion(old) })

	SetVersion("1.2.3")
	if got := Version(); got != "1.2.3" {
		t.Fatalf("Version() = %q after SetVersion", got)
	}
	SetVersion("")
	if got := Version(); got != "1.2.3" {
		t.Fatalf("an empty SetVersion cleared the version (%q)", got)
	}
}

// TestVersionMatchesMygoJSON mygo.json 与代码里的默认版本必须是同一个数。
func TestVersionMatchesMygoJSON(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Skip("no caller info")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	data, err := os.ReadFile(filepath.Join(root, "mygo.json"))
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if manifest.Version != defaultVersion {
		t.Fatalf("mygo.json version = %q, code default = %q: bump both together",
			manifest.Version, defaultVersion)
	}
}
