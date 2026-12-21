package storage

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/eachgo/wishframe/internal/document"
)

// ZIP 归档的物理布局（doc/spec.md §4 方案 B）：
//
//	manifest.json        schema_version / revision / meta / page_order
//	pages/<page_id>.json 每页一份独立的 2 空格缩进 JSON
//	annotations.json     整本文档的批注
//
// 与单文件 JSON 相比，归档按页拆分、便于将来内嵌参考位图或快照；
// 与单文件 JSON 之间可以通过 `wf pack` / `wf unpack` 无损互转。
const (
	// ZipManifestName 是归档清单文件名。
	ZipManifestName = "manifest.json"
	// ZipPagesDir 是页面目录名。
	ZipPagesDir = "pages"
	// ZipAnnotationsName 是批注文件名。
	ZipAnnotationsName = "annotations.json"
	// ZipFormat 写在 manifest 里，便于将来识别与迁移。
	ZipFormat = "wishframe-zip"
)

// zipEntryTime 是归档里所有条目的固定时间戳。
//
// 固定时间戳让"同一份文档两次保存"产出完全相同的字节，归档因此仍然
// 可以进 Git 并保持空 diff（这是方案 A 才有的好处，这里刻意保住）。
var zipEntryTime = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// ErrUnsafeArchiveEntry 表示归档里出现了会逃出目标目录的条目名。
var ErrUnsafeArchiveEntry = errors.New("storage: unsafe entry name in archive")

// ErrArchiveTooLarge 表示解压后的总字节数（或单个条目）超过上限。
var ErrArchiveTooLarge = errors.New("storage: archive is too large to unpack")

// ZipManifest 是 manifest.json 的结构。显式字段而非 map，保证人机双方
// 对清单的理解一致，也让缺字段能在读盘时立刻发现。
type ZipManifest struct {
	SchemaVersion string        `json:"schema_version"`
	Revision      int64         `json:"revision"`
	Meta          document.Meta `json:"meta"`
	Format        string        `json:"format"`
	PageOrder     []string      `json:"page_order"`
}

// annotationsFile 是 annotations.json 的结构。
type annotationsFile struct {
	Annotations []document.Annotation `json:"annotations"`
}

// ZipStore 把文档存成标准 ZIP 多层级归档（*.wishframe）。
type ZipStore struct{}

var _ Store = (*ZipStore)(nil)

// NewZipStore 创建一个 ZIP 归档存储。
func NewZipStore() *ZipStore { return &ZipStore{} }

// 原型文件的后缀。
//
// `.wfp` 是给用户看的标准后缀（Wishframe Prototype，原生文件对话框默认只列它），
// `.wishframe` 是同一个 ZIP 归档的历史名字，`.wishframe.json` 是单文件 JSON。
// 三种都能打开，写入时按后缀决定形态。
const (
	ExtPrototype = ".wfp"
	ExtArchive   = ".wishframe"
	ExtJSON      = ".wishframe.json"
)

// IsArchivePath 报告该路径是否应当存成 ZIP 归档。
func IsArchivePath(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ExtPrototype) || strings.EqualFold(ext, ExtArchive)
}

// OpenStore 按扩展名选择存储实现：`.wfp` / `.wishframe` 走 ZIP 归档，
// 其余（典型是 `.wishframe.json`）走单文件 JSON。
//
// GUI 与 CLI 都只经它取存储，因此两种形态可以混用同一个 Controller / Bus。
func OpenStore(path string) Store {
	if IsArchivePath(path) {
		return NewZipStore()
	}
	return NewJSONFileStore()
}

// Load 读取归档并组装成文档，最后执行 document.Validate()。
//
// 任何越界条目名（绝对路径或含 ..）都会被直接拒绝：归档来自外部，
// 不能让它决定我们把文件写到哪。
func (s *ZipStore) Load(path string) (*document.Document, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("storage: open archive %s: %w", path, err)
	}
	defer func() { _ = r.Close() }()

	entries := make(map[string]*zip.File, len(r.File))
	var declared uint64
	for _, f := range r.File {
		if err := checkArchiveName(f.Name); err != nil {
			return nil, fmt.Errorf("storage: %s: %w", path, err)
		}
		// 同名条目在 ZIP 里是合法的，但"后写的覆盖先写的"会让清单、页面与
		// 批注的解析结果取决于解压器的遍历顺序——一个归档应当只有一种读法。
		if _, dup := entries[f.Name]; dup {
			return nil, fmt.Errorf("storage: archive %s has duplicate entry %q", path, f.Name)
		}
		// 先把"声明的解压体积"加总：一个几千条目的包在开始解压之前就该被拒，
		// 而不是等到内存已经吃掉一半。
		declared += f.UncompressedSize64
		if declared > maxTotalBytes {
			return nil, fmt.Errorf("storage: archive %s expands to more than %d MiB: %w",
				path, maxTotalBytes>>20, ErrArchiveTooLarge)
		}
		entries[f.Name] = f
	}

	manifestFile, ok := entries[ZipManifestName]
	if !ok {
		return nil, fmt.Errorf("storage: archive %s has no %s", path, ZipManifestName)
	}
	manifestData, err := readArchiveEntry(manifestFile)
	if err != nil {
		return nil, fmt.Errorf("storage: %s: %w", ZipManifestName, err)
	}
	var manifest ZipManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return nil, decodeError(ZipManifestName+" of "+path, err, manifestData)
	}
	if manifest.Format != ZipFormat {
		return nil, fmt.Errorf("storage: archive %s: manifest format = %q, want %q",
			path, manifest.Format, ZipFormat)
	}

	// 运行时的累计读数：zip 头里的 UncompressedSize64 是可以撒谎的，真正
	// 解出来的字节才能作数。
	read := int64(len(manifestData))
	doc := &document.Document{
		SchemaVersion: manifest.SchemaVersion,
		Revision:      manifest.Revision,
		Meta:          manifest.Meta,
		Pages:         make([]document.Page, 0, len(manifest.PageOrder)),
		Annotations:   []document.Annotation{},
	}
	for _, pageID := range manifest.PageOrder {
		name := ZipPagesDir + "/" + pageID + ".json"
		f, ok := entries[name]
		if !ok {
			return nil, fmt.Errorf("storage: archive %s is missing %s", path, name)
		}
		data, err := readArchiveEntry(f)
		if err != nil {
			return nil, fmt.Errorf("storage: %s: %w", name, err)
		}
		if read += int64(len(data)); read > maxTotalBytes {
			return nil, fmt.Errorf("storage: archive %s expands to more than %d MiB: %w",
				path, maxTotalBytes>>20, ErrArchiveTooLarge)
		}
		var page document.Page
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, decodeError(name+" of "+path, err, data)
		}
		// 文件名、page_order 与页面内声明的 ID 三处必须说的是同一页：
		// 写回时条目名取自 page.ID，读的时候对不上就是归档坏了或者被改过。
		if page.ID != pageID {
			return nil, fmt.Errorf("storage: archive %s: entry %s holds page id %q, want %q",
				path, name, page.ID, pageID)
		}
		doc.Pages = append(doc.Pages, page)
	}

	if f, ok := entries[ZipAnnotationsName]; ok {
		data, err := readArchiveEntry(f)
		if err != nil {
			return nil, fmt.Errorf("storage: %s: %w", ZipAnnotationsName, err)
		}
		if read += int64(len(data)); read > maxTotalBytes {
			return nil, fmt.Errorf("storage: archive %s expands to more than %d MiB: %w",
				path, maxTotalBytes>>20, ErrArchiveTooLarge)
		}
		var anns annotationsFile
		if err := json.Unmarshal(data, &anns); err != nil {
			return nil, decodeError(ZipAnnotationsName+" of "+path, err, data)
		}
		if anns.Annotations != nil {
			doc.Annotations = anns.Annotations
		}
	}

	if err := doc.Validate(); err != nil {
		return nil, fmt.Errorf("storage: invalid document in %s: %w", path, err)
	}
	return doc, nil
}

// Save 校验并以原子方式写出归档：同目录临时文件 → zip → Sync → Close →
// Chmod → Rename。失败时目标文件保持原样。
func (s *ZipStore) Save(path string, doc *document.Document) (err error) {
	if doc == nil {
		return errors.New("storage: cannot save a nil document")
	}
	if err := doc.Validate(); err != nil {
		return fmt.Errorf("storage: refusing to save an invalid document: %w", err)
	}
	for _, page := range doc.Pages {
		if err := checkPageID(page.ID); err != nil {
			return err
		}
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".zip-*")
	if err != nil {
		return fmt.Errorf("storage: create temp archive for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if err = writeArchive(tmp, doc); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("storage: sync %s: %w", path, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("storage: close %s: %w", path, err)
	}
	if err = os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("storage: chmod %s: %w", path, err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("storage: replace %s: %w", path, renameCause(err))
	}
	return nil
}

// writeArchive 把文档按固定顺序写进 w。
func writeArchive(w io.Writer, doc *document.Document) error {
	zw := zip.NewWriter(w)

	manifest := ZipManifest{
		SchemaVersion: doc.SchemaVersion,
		Revision:      doc.Revision,
		Meta:          doc.Meta.Clone(),
		Format:        ZipFormat,
		PageOrder:     make([]string, 0, len(doc.Pages)),
	}
	for _, p := range doc.Pages {
		manifest.PageOrder = append(manifest.PageOrder, p.ID)
	}
	if err := writeArchiveJSON(zw, ZipManifestName, manifest); err != nil {
		return err
	}
	for i := range doc.Pages {
		name := ZipPagesDir + "/" + doc.Pages[i].ID + ".json"
		if err := writeArchiveJSON(zw, name, doc.Pages[i]); err != nil {
			return err
		}
	}
	anns := annotationsFile{Annotations: doc.Annotations}
	if anns.Annotations == nil {
		anns.Annotations = []document.Annotation{}
	}
	if err := writeArchiveJSON(zw, ZipAnnotationsName, anns); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("storage: finalize archive: %w", err)
	}
	return nil
}

func writeArchiveJSON(zw *zip.Writer, name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: encode %s: %w", name, err)
	}
	data = append(data, '\n')
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: zipEntryTime}
	hdr.SetMode(0o644)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("storage: create %s: %w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("storage: write %s: %w", name, err)
	}
	return nil
}

// 归档解压上限：单条目与整包各一条线。
//
// 单条目防"一个超大 JSON 把堆吃光"，整包防"几千个 64 MiB 条目"——后者的
// 每一条都合法，加起来却不是。两者都只在解压时生效（写盘不管）。
const (
	maxEntryBytes = 64 << 20  // 64 MiB
	maxTotalBytes = 128 << 20 // 128 MiB
)

func readArchiveEntry(f *zip.File) ([]byte, error) {
	data, err := readEntryLimited(f, maxEntryBytes)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// readEntryLimited 读一个条目，最多 limit 字节（超出即报错，而不是截断）。
func readEntryLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	defer func() { _ = rc.Close() }()
	var buf bytes.Buffer
	// 归档来自外部，不跟它比内存：多读 1 字节即可判定"超限"。
	if _, err := io.Copy(&buf, io.LimitReader(rc, limit+1)); err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	if int64(buf.Len()) > limit {
		return nil, fmt.Errorf("entry %s exceeds the %d MiB limit", f.Name, limit>>20)
	}
	return buf.Bytes(), nil
}

// checkArchiveName 拒绝绝对路径、反斜杠与任何 `..` 段（zip slip）。
func checkArchiveName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", ErrUnsafeArchiveEntry)
	}
	if strings.ContainsAny(name, "\\\x00") {
		return fmt.Errorf("%w: %q", ErrUnsafeArchiveEntry, name)
	}
	if strings.HasPrefix(name, "/") || path.IsAbs(name) {
		return fmt.Errorf("%w: %q", ErrUnsafeArchiveEntry, name)
	}
	clean := path.Clean(name)
	if clean != name {
		return fmt.Errorf("%w: %q is not clean", ErrUnsafeArchiveEntry, name)
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." {
			return fmt.Errorf("%w: %q", ErrUnsafeArchiveEntry, name)
		}
	}
	return nil
}

// checkPageID 确保页面 ID 能安全地当作文件名片段。规则只有一处定义：
// document.ValidatePageID，存储层与文档校验共用它。
func checkPageID(id string) error {
	if err := document.ValidatePageID(id); err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	return nil
}

// ArchivePageNames 返回某份文档在归档里对应的页面条目名，供测试与工具复用。
func ArchivePageNames(doc *document.Document) []string {
	if doc == nil {
		return nil
	}
	out := make([]string, 0, len(doc.Pages))
	for _, p := range doc.Pages {
		out = append(out, ZipPagesDir+"/"+p.ID+".json")
	}
	return out
}
