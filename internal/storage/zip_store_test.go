package storage

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// zipFixture 构造一份两页、一条批注的文档。
func zipFixture(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("Archive Fixture")
	doc.Revision = 7
	doc.Meta = document.Meta{
		Title:       "Archive Fixture",
		Description: "两份页面 + 一条批注",
		DesignRefs:  []string{"docs/design.md"},
	}
	doc.Pages = []document.Page{
		{
			ID: "p_main", Name: "main_window", Viewport: document.Viewport{W: 1280, H: 800},
			Root: &document.Node{
				ID: "n_root", Name: "window_root", Kind: document.KindContainer,
				Rect: document.Rect{W: 1280, H: 800},
				Children: []*document.Node{
					{ID: "n_tb", Name: "top_toolbar", Kind: document.KindToolbar,
						Rect:  document.Rect{W: 1280, H: 44},
						Props: &document.NodeProps{Items: []string{"Open", "Save"}}},
				},
			},
		},
		{
			ID: "p_settings", Name: "settings_dialog", Viewport: document.Viewport{W: 640, H: 480},
			Root: &document.Node{
				ID: "n_dlg", Name: "settings_root", Kind: document.KindModal,
				Rect: document.Rect{W: 640, H: 480},
			},
		},
	}
	doc.Annotations = []document.Annotation{{
		ID: "a_0001", Author: document.AuthorHuman, Kind: document.AnnotationConstraint,
		Body: "工具栏与内容区左对齐", Status: document.StatusOpen,
		Target: document.AnnotationTarget{NodeID: "n_tb", PageID: "p_main"},
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return doc
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestZipRoundTrip 写出去再读回来必须与原文档完全一致。
func TestZipRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proto.wishframe")
	doc := zipFixture(t)

	if err := NewZipStore().Save(path, doc); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := NewZipStore().Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(mustJSON(t, got), mustJSON(t, doc)) {
		t.Fatalf("round trip mismatch:\n got: %s\nwant: %s", mustJSON(t, got), mustJSON(t, doc))
	}

	// 与单文件 JSON 互转也无损。
	jsonPath := filepath.Join(t.TempDir(), "proto.wishframe.json")
	if err := NewJSONFileStore().Save(jsonPath, got); err != nil {
		t.Fatalf("save json: %v", err)
	}
	fromJSON, err := NewJSONFileStore().Load(jsonPath)
	if err != nil {
		t.Fatalf("load json: %v", err)
	}
	if !reflect.DeepEqual(fromJSON, got) {
		t.Fatal("zip → json → doc lost data")
	}
}

// TestZipArchiveLayout 归档的物理布局必须与 spec §4 一致。
func TestZipArchiveLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proto.wishframe")
	doc := zipFixture(t)
	if err := NewZipStore().Save(path, doc); err != nil {
		t.Fatalf("Save: %v", err)
	}

	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()

	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	want := append([]string{ZipManifestName}, ArchivePageNames(doc)...)
	want = append(want, ZipAnnotationsName)
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("entries = %v, want %v", names, want)
	}

	// manifest 里有 schema_version / revision / meta / page_order，顺序即文档顺序。
	var manifest struct {
		SchemaVersion string        `json:"schema_version"`
		Revision      int64         `json:"revision"`
		Meta          document.Meta `json:"meta"`
		Format        string        `json:"format"`
		PageOrder     []string      `json:"page_order"`
	}
	readInto(t, path, ZipManifestName, &manifest)
	if manifest.SchemaVersion != document.SchemaVersion || manifest.Revision != 7 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if manifest.Format != ZipFormat {
		t.Fatalf("format = %q", manifest.Format)
	}
	if !reflect.DeepEqual(manifest.PageOrder, []string{"p_main", "p_settings"}) {
		t.Fatalf("page_order = %v", manifest.PageOrder)
	}
	if manifest.Meta.Title != "Archive Fixture" || len(manifest.Meta.DesignRefs) != 1 {
		t.Fatalf("meta = %+v", manifest.Meta)
	}

	// 每页一份独立 JSON，而且是 2 空格缩进的（便于 code review / diff）。
	raw := readRaw(t, path, ZipPagesDir+"/p_main.json")
	if !strings.Contains(string(raw), "\n  \"id\": \"p_main\"") {
		t.Fatalf("page json is not 2-space indented:\n%s", raw)
	}
	var page document.Page
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	if page.Name != "main_window" || page.Root == nil {
		t.Fatalf("page = %+v", page)
	}

	var anns annotationsFile
	readInto(t, path, ZipAnnotationsName, &anns)
	if len(anns.Annotations) != 1 || anns.Annotations[0].ID != "a_0001" {
		t.Fatalf("annotations = %+v", anns.Annotations)
	}
}

// TestZipSaveIsDeterministic 同一份文档两次保存得到同样的字节，
// 归档因此仍然适合进 Git。
func TestZipSaveIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.wishframe")
	b := filepath.Join(dir, "b.wishframe")
	doc := zipFixture(t)
	if err := NewZipStore().Save(a, doc); err != nil {
		t.Fatal(err)
	}
	if err := NewZipStore().Save(b, doc); err != nil {
		t.Fatal(err)
	}
	da, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	db, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(da, db) {
		t.Fatal("two saves of the same document differ; archive is not reproducible")
	}
}

// TestZipSaveRejectsInvalidAndKeepsTarget 保存非法文档时不得破坏已有文件。
func TestZipSaveRejectsInvalidAndKeepsTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keep.wishframe")
	if err := NewZipStore().Save(path, zipFixture(t)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// 空 id 的页面：Validate 失败。
	bad := zipFixture(t)
	bad.Pages[0].ID = ""
	if err := NewZipStore().Save(path, bad); err == nil {
		t.Fatal("saving an invalid document must fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a failed save modified the archive")
	}

	// 不安全页面 ID（会被当成路径片段）。
	bad2 := zipFixture(t)
	bad2.Pages[0].ID = "../escape"
	if err := NewZipStore().Save(path, bad2); err == nil {
		t.Fatal("unsafe page id must be rejected")
	}
	// 目标文件仍然可读。
	if _, err := NewZipStore().Load(path); err != nil {
		t.Fatalf("archive no longer valid: %v", err)
	}
	// 临时文件不残留。
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") || strings.HasSuffix(e.Name(), ".zip-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

// TestZipLoadRejectsZipSlip 含 `..` 或绝对路径的条目必须被拒绝。
func TestZipLoadRejectsZipSlip(t *testing.T) {
	for _, evil := range []string{"../evil.json", "/abs/evil.json", "pages/../../evil.json", `pages\evil.json`} {
		dir := t.TempDir()
		path := filepath.Join(dir, "evil.wishframe")
		writeRawArchive(t, path, map[string][]byte{ZipManifestName: []byte(`{"page_order":[]}`), evil: []byte("{}")})

		_, err := NewZipStore().Load(path)
		if !errors.Is(err, ErrUnsafeArchiveEntry) {
			t.Fatalf("entry %q: err = %v, want ErrUnsafeArchiveEntry", evil, err)
		}
	}
}

func TestZipLoadErrors(t *testing.T) {
	dir := t.TempDir()

	// 没有 manifest。
	noManifest := filepath.Join(dir, "nomanifest.wishframe")
	writeRawArchive(t, noManifest, map[string][]byte{ZipPagesDir + "/p.json": []byte(`{}`)})
	if _, err := NewZipStore().Load(noManifest); err == nil {
		t.Fatal("archive without manifest must fail")
	}

	// manifest 指向不存在的页面。
	missingPage := filepath.Join(dir, "missingpage.wishframe")
	writeRawArchive(t, missingPage, map[string][]byte{
		ZipManifestName: []byte(`{"schema_version":"0.1","revision":1,"page_order":["p_x"]}`),
	})
	if _, err := NewZipStore().Load(missingPage); err == nil {
		t.Fatal("missing page entry must fail")
	}

	// 清单里的 schema_version 不合法 → Validate 报错。
	badSchema := filepath.Join(dir, "badschema.wishframe")
	writeRawArchive(t, badSchema, map[string][]byte{
		ZipManifestName: []byte(`{"schema_version":"9.9","revision":1,"page_order":[]}`),
	})
	if _, err := NewZipStore().Load(badSchema); err == nil {
		t.Fatal("bad schema_version must fail")
	}

	// 不是 zip 文件。
	notZip := filepath.Join(dir, "notzip.wishframe")
	if err := os.WriteFile(notZip, []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewZipStore().Load(notZip); err == nil {
		t.Fatal("non-zip data must fail")
	}

	// 文件不存在。
	if _, err := NewZipStore().Load(filepath.Join(dir, "absent.wishframe")); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestZipSaveNilDocument(t *testing.T) {
	if err := NewZipStore().Save(filepath.Join(t.TempDir(), "x.wishframe"), nil); err == nil {
		t.Fatal("nil document must be rejected")
	}
}

// TestOpenStore 按扩展名选择实现。
func TestOpenStore(t *testing.T) {
	if _, ok := OpenStore("a.wishframe").(*ZipStore); !ok {
		t.Fatal("*.wishframe should use ZipStore")
	}
	if _, ok := OpenStore("a.WISHFRAME").(*ZipStore); !ok {
		t.Fatal("extension matching should be case insensitive")
	}
	if _, ok := OpenStore("a.wfp").(*ZipStore); !ok {
		t.Fatal("*.wfp should use ZipStore")
	}
	if _, ok := OpenStore("a.WFP").(*ZipStore); !ok {
		t.Fatal(".wfp matching should be case insensitive")
	}
	if _, ok := OpenStore("a.wishframe.json").(*JSONFileStore); !ok {
		t.Fatal("*.wishframe.json should use JSONFileStore")
	}
	if _, ok := OpenStore("plain.txt").(*JSONFileStore); !ok {
		t.Fatal("anything else should fall back to JSONFileStore")
	}
}

// TestZipEmptyDocument 没有批注、没有页面也要能往返（边界）。
func TestZipEmptyDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.wishframe")
	doc := document.NewDocument("Empty")
	if err := NewZipStore().Save(path, doc); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := NewZipStore().Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Pages) != 0 || len(got.Annotations) != 0 || got.Meta.Title != "Empty" {
		t.Fatalf("empty doc = %+v", got)
	}
}

// ── 测试辅助 ────────────────────────────────────────────────────────────────

func readRaw(t *testing.T, archivePath, name string) []byte {
	t.Helper()
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rc.Close() }()
		data, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	t.Fatalf("entry %q not found", name)
	return nil
}

func readInto(t *testing.T, archivePath, name string, v any) {
	t.Helper()
	if err := json.Unmarshal(readRaw(t, archivePath, name), v); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
}

// writeRawArchive 直接拼一个归档，用来构造恶意/损坏的输入。
func writeRawArchive(t *testing.T, path string, entries map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	for name, data := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// writeDuplicatedArchive 写一份含重复条目名的归档（map 表达不了，只能直接写）。
func writeDuplicatedArchive(t *testing.T, path string, name string, data []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	for i := 0; i < 2; i++ {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestZipLoadRejectsDuplicateEntries 同名条目让"读到哪一份"取决于解压器，
// 一个归档必须只有一种读法。
func TestZipLoadRejectsDuplicateEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dup.wishframe")
	writeDuplicatedArchive(t, path, "pages/p_x.json", []byte(`{}`))
	_, err := NewZipStore().Load(path)
	if err == nil || !strings.Contains(err.Error(), "duplicate entry") {
		t.Fatalf("err = %v, want a duplicate-entry error", err)
	}
}

// TestZipLoadRejectsBadFormat manifest.Format 必须是 wishframe-zip。
func TestZipLoadRejectsBadFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "badformat.wishframe")
	writeRawArchive(t, path, map[string][]byte{
		ZipManifestName: []byte(`{"schema_version":"0.1","revision":1,"format":"tar","page_order":[]}`),
	})
	_, err := NewZipStore().Load(path)
	if err == nil || !strings.Contains(err.Error(), "format") {
		t.Fatalf("err = %v, want a manifest-format error", err)
	}
	// 字符串"缺失"也算不对：旧包若没写 format，不会被当成合法归档悄悄读进来。
	missing := filepath.Join(t.TempDir(), "noformat.wishframe")
	writeRawArchive(t, missing, map[string][]byte{
		ZipManifestName: []byte(`{"schema_version":"0.1","revision":1,"page_order":[]}`),
	})
	if _, err := NewZipStore().Load(missing); err == nil {
		t.Fatal("a manifest without format was accepted")
	}
}

// TestZipLoadRejectsPageIDMismatch 条目名、page_order 与页面内声明的 ID 必须一致。
func TestZipLoadRejectsPageIDMismatch(t *testing.T) {
	docPath := filepath.Join(t.TempDir(), "mismatch.wishframe")
	page := `{"id":"p_other","name":"a","viewport":{"w":100,"h":100},"root":{"id":"n_1","name":"root","kind":"container","rect":{"w":100,"h":100}}}`
	writeRawArchive(t, docPath, map[string][]byte{
		ZipManifestName:         []byte(`{"schema_version":"0.1","revision":1,"format":"wishframe-zip","page_order":["p_declared"]}`),
		"pages/p_declared.json": []byte(page),
	})
	_, err := NewZipStore().Load(docPath)
	if err == nil || !strings.Contains(err.Error(), "page id") {
		t.Fatalf("err = %v, want a page-id mismatch error", err)
	}
}

// TestZipLoadRejectsControlCharPageID 控制字符页面 ID 写不进归档，也读不回来。
func TestZipLoadRejectsControlCharPageID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ctl.wishframe")
	writeRawArchive(t, path, map[string][]byte{
		ZipManifestName: []byte(`{"schema_version":"0.1","revision":1,"format":"wishframe-zip","page_order":["p_a\u0000b"]}`),
	})
	if _, err := NewZipStore().Load(path); err == nil {
		t.Fatal("a NUL page id was accepted")
	}
	// 文档层同样拒绝：写盘前就在 Validate 里挡住。
	doc := document.NewDocument("t")
	doc.Pages = []document.Page{{
		ID: "p_a\u0000b", Name: "a", Viewport: document.Viewport{W: 100, H: 100},
		Root: &document.Node{ID: "n_1", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 100, H: 100}},
	}}
	if err := NewZipStore().Save(filepath.Join(t.TempDir(), "x.wishframe"), doc); err == nil {
		t.Fatal("Save accepted a NUL page id")
	}
}
