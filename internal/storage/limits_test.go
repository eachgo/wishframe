package storage

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// writeBomb 造一个"所有条目加起来超过整包上限"的归档。
//
// 每个条目单独都合法（远小于单条目上限），只有累计读数会超——正是整包
// 上限要拦的情况。
func writeBomb(t *testing.T, path string, entries int, size int) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	payload := strings.Repeat("x", size)
	for i := 0; i < entries; i++ {
		w, err := zw.Create(ZipPagesDir + "/page" + itoa(i) + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestArchiveTotalSizeLimit 解压总量超过上限时整包拒绝（B-02）。
func TestArchiveTotalSizeLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bomb.wfp")
	// 3 × 50 MiB = 150 MiB > 128 MiB；每一条都远小于 64 MiB。
	writeBomb(t, path, 3, 50<<20)

	_, err := NewZipStore().Load(path)
	if err == nil {
		t.Fatal("an oversized archive was unpacked")
	}
	if !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("error = %v, want ErrArchiveTooLarge", err)
	}
}

// TestArchiveEntrySizeLimit 单条目超限同样拒绝（原有的 64 MiB 线）。
func TestArchiveEntrySizeLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.wfp")
	// 带一份合法清单，这样流程会真的走到"解压那个超大条目"。
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(ZipManifestName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, `{"schema_version":"0.1","revision":1,"format":"`+
		ZipFormat+`","page_order":["p"]}`); err != nil {
		t.Fatal(err)
	}
	page, err := zw.Create(ZipPagesDir + "/p.json")
	if err != nil {
		t.Fatal(err)
	}
	// 写 65 MiB：每次 1 MiB，够 65 次即可（strings.Reader 读完就 EOF）。
	chunk := strings.Repeat("x", 1<<20)
	for i := 0; i < 65; i++ {
		if _, err := io.WriteString(page, chunk); err != nil {
			t.Fatalf("fill entry: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = NewZipStore().Load(path)
	if err == nil {
		t.Fatal("an oversized entry was unpacked")
	}
	if !strings.Contains(err.Error(), "limit") && !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("error = %v, want it to name the limit", err)
	}
}

// TestNormalArchiveStillLoads 上限之内的小包照常读（避免拦太狠）。
func TestNormalArchiveStillLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ok.wfp")
	doc := document.NewDocument("Limits Fixture")
	doc.Pages = []document.Page{{
		ID: "p", Name: "p", Viewport: document.Viewport{W: 400, H: 300},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 400, H: 300}},
	}}
	if err := NewZipStore().Save(path, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := NewZipStore().Load(path); err != nil {
		t.Fatalf("a normal archive failed to load: %v", err)
	}
}

// itoa 是 strconv.Itoa 的小包装。
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
