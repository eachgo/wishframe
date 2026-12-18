package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/eachgo/wishframe/internal/document"
)

// JSONFileStore 把文档存成单文件 JSON（*.wishframe.json）：2 空格缩进、
// 末尾换行，便于 git diff 与人工 review。
type JSONFileStore struct{}

var _ Store = (*JSONFileStore)(nil)

// NewJSONFileStore 创建一个单文件 JSON 存储。
func NewJSONFileStore() *JSONFileStore { return &JSONFileStore{} }

// Load 读取并校验文档。JSON 损坏、存在多余尾随内容或校验不通过都会返回错误，
// 绝不把非法文档交给上层。
func (s *JSONFileStore) Load(path string) (*document.Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("storage: read %s: %w", path, err)
	}
	return DecodeJSON(data, path)
}

// DecodeJSON 从内存里的单文件 JSON 解出一份校验过的文档。
//
// source 只用于错误信息（可以是路径或"内置示例"这样的标签）。
// Load 与内嵌示例共用这一份解码逻辑：两条路都必须拒绝损坏、尾随数据与
// 校验不通过的文档。
func DecodeJSON(data []byte, source string) (*document.Document, error) {
	doc := &document.Document{}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(doc); err != nil {
		return nil, fmt.Errorf("storage: decode %s: %w", source, err)
	}
	if err := dec.Decode(new(struct{})); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("storage: %s has trailing data after the JSON document", source)
	}
	if err := doc.Validate(); err != nil {
		return nil, fmt.Errorf("storage: invalid document in %s: %w", source, err)
	}
	return doc, nil
}

// Save 校验并以原子方式写盘：同目录临时文件 → Write → Sync → Close →
// Chmod → os.Rename 覆盖目标。任何一步失败都会清理临时文件，目标文件保持
// 原样（要么是旧内容，要么是新内容，绝不会是被截断的半个文档）。
func (s *JSONFileStore) Save(path string, doc *document.Document) error {
	if doc == nil {
		return errors.New("storage: cannot save a nil document")
	}
	if err := doc.Validate(); err != nil {
		return fmt.Errorf("storage: refusing to save an invalid document: %w", err)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: encode document: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("storage: create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close() // 成功路径上已关闭，这里重复关闭是安全的
			_ = os.Remove(tmpName)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("storage: write temp file %s: %w", tmpName, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("storage: sync temp file %s: %w", tmpName, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("storage: close temp file %s: %w", tmpName, err)
	}
	if err = os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("storage: chmod temp file %s: %w", tmpName, err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("storage: rename %s to %s: %w", tmpName, path, err)
	}
	return nil
}
