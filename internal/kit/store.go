package kit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
)

// maxKitBytes 是单个控件集文件的读取上限。
//
// 一个控件就是一棵节点子树，几 MiB 已经能装下上百个复杂组合；更大的文件
// 更可能是搞错了对象（比如把整份原型当控件集导入）。
const maxKitBytes = 4 << 20

// Store 是全局控件集目录（PS 画笔模式）：每个控件集一个 `.wfkit.json`。
type Store struct{ dir string }

// NewStore 以指定目录创建 Store。
func NewStore(dir string) *Store { return &Store{dir: dir} }

// DefaultDir 返回全局控件集目录：优先 `WISHFRAME_KIT_DIR`，否则
// `<UserConfigDir>/wishframe/kits`（与 GUI 的最近打开等本地状态同级）。
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("WISHFRAME_KIT_DIR")); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		// 拿不到配置目录时退回当前工作目录下的 .wishframe-kits：宁可难看，
		// 也不要在"存为控件"时静默失败。
		return ".wishframe-kits"
	}
	return filepath.Join(base, "wishframe", "kits")
}

// Dir 返回这个 Store 使用的目录。
func (s *Store) Dir() string { return s.dir }

// path 返回某个控件集的绝对路径。
func (s *Store) path(kitID string) string { return filepath.Join(s.dir, kitID+Ext) }

// List 返回目录里的全部控件集摘要（按名字排序）。目录不存在时返回空切片。
func (s *Store) List() ([]KitSummary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []KitSummary{}, nil
		}
		return nil, fmt.Errorf("kit: read dir %s: %w", s.dir, err)
	}
	out := make([]KitSummary, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), Ext) {
			continue
		}
		k, err := s.load(filepath.Join(s.dir, e.Name()))
		if err != nil {
			// 单个坏文件不该让整个面板打不开：跳过它，其余照常列出。
			continue
		}
		out = append(out, k.Summary())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Get 读一个控件集。
func (s *Store) Get(kitID string) (Kit, error) {
	if strings.TrimSpace(kitID) == "" {
		return Kit{}, ErrKitNotFound
	}
	k, err := s.load(s.path(kitID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Kit{}, ErrKitNotFound
		}
		return Kit{}, err
	}
	if k.ID != kitID {
		return Kit{}, fmt.Errorf("kit: %s declares id %q, want %q", s.path(kitID), k.ID, kitID)
	}
	return k, nil
}

// FindStencil 在目录里按 (kitID, stencilID) 找控件；kitID 为空时全目录查找。
func (s *Store) FindStencil(kitID, stencilID string) (Kit, Stencil, error) {
	if kitID != "" {
		k, err := s.Get(kitID)
		if err != nil {
			return Kit{}, Stencil{}, err
		}
		for _, it := range k.Items {
			if it.ID == stencilID {
				return k, it, nil
			}
		}
		return Kit{}, Stencil{}, ErrStencilNotFound
	}
	list, err := s.List()
	if err != nil {
		return Kit{}, Stencil{}, err
	}
	for _, sum := range list {
		k, err := s.Get(sum.ID)
		if err != nil {
			continue
		}
		for _, it := range k.Items {
			if it.ID == stencilID {
				return k, it, nil
			}
		}
	}
	return Kit{}, Stencil{}, ErrStencilNotFound
}

// SaveKit 校验并原子写入一个控件集（不存在则新建）。
func (s *Store) SaveKit(k Kit) error {
	if k.Format == "" {
		k.Format = Format
	}
	k.UpdatedAt = nowStamp()
	if err := k.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("kit: create dir %s: %w", s.dir, err)
	}
	data, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return fmt.Errorf("kit: encode: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(s.path(k.ID), data)
}

// UpsertStencil 把一个控件写入（或替换到）指定控件集；控件集不存在时按需创建。
func (s *Store) UpsertStencil(kitID, kitName string, st Stencil) (Kit, error) {
	k, err := s.Get(kitID)
	if err != nil && !errors.Is(err, ErrKitNotFound) {
		return Kit{}, err
	}
	if errors.Is(err, ErrKitNotFound) {
		if strings.TrimSpace(kitName) == "" {
			kitName = kitID
		}
		k = New(kitID, kitName)
	}
	if strings.TrimSpace(kitName) != "" {
		k.Name = kitName
	}
	replaced := false
	for i := range k.Items {
		if k.Items[i].ID == st.ID {
			k.Items[i] = st
			replaced = true
			break
		}
	}
	if !replaced {
		k.Items = append(k.Items, st)
	}
	k.UpdatedAt = nowStamp()
	if err := s.SaveKit(k); err != nil {
		return Kit{}, err
	}
	return k, nil
}

// DeleteStencil 从一个控件集里删掉一个控件。
func (s *Store) DeleteStencil(kitID, stencilID string) error {
	k, err := s.Get(kitID)
	if err != nil {
		return err
	}
	kept := make([]Stencil, 0, len(k.Items))
	found := false
	for _, it := range k.Items {
		if it.ID == stencilID {
			found = true
			continue
		}
		kept = append(kept, it)
	}
	if !found {
		return ErrStencilNotFound
	}
	k.Items = kept
	return s.SaveKit(k)
}

// DeleteKit 删掉整个控件集文件（不存在时返回 ErrKitNotFound）。
func (s *Store) DeleteKit(kitID string) error {
	if _, err := s.Get(kitID); err != nil {
		return err
	}
	if err := os.Remove(s.path(kitID)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrKitNotFound
		}
		return fmt.Errorf("kit: remove %s: %w", s.path(kitID), err)
	}
	return nil
}

// Export 把一个控件集写到指定路径。目标已存在且 force 为假时报 ErrTargetExists。
func (s *Store) Export(kitID, destPath string, force bool) error {
	k, err := s.Get(kitID)
	if err != nil {
		return err
	}
	if !force {
		if _, err := os.Stat(destPath); err == nil {
			return ErrTargetExists
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("kit: stat %s: %w", destPath, err)
		}
	}
	data, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return fmt.Errorf("kit: encode: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("kit: create dir for %s: %w", destPath, err)
	}
	return writeFileAtomic(destPath, data)
}

// Import 读入一个 `.wfkit.json`。同 ID 已存在且 force 为假时报 ErrKitExists。
func (s *Store) Import(srcPath string, force bool) (Kit, error) {
	k, err := Load(srcPath)
	if err != nil {
		return Kit{}, err
	}
	if !force {
		if _, err := s.Get(k.ID); err == nil {
			// 带上读出来的 kit：调用方（CLI / GUI）才能说"已存在的是哪一个"，
			// 而不是打印一对空引号。
			return k, ErrKitExists
		} else if !errors.Is(err, ErrKitNotFound) {
			return Kit{}, err
		}
	}
	k.UpdatedAt = nowStamp()
	if err := s.SaveKit(k); err != nil {
		return Kit{}, err
	}
	return k, nil
}

// Load 严格读入并校验一个控件集文件（导出/导入与 Bridge 共用）。
func Load(path string) (Kit, error) {
	f, err := os.Open(path)
	if err != nil {
		return Kit{}, fmt.Errorf("kit: open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return Kit{}, fmt.Errorf("kit: stat %s: %w", path, err)
	}
	if info.Size() > maxKitBytes {
		return Kit{}, fmt.Errorf("kit: %s is %d bytes: %w", path, info.Size(), ErrKitTooLarge)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKitBytes+1))
	if err != nil {
		return Kit{}, fmt.Errorf("kit: read %s: %w", path, err)
	}
	if int64(len(data)) > maxKitBytes {
		return Kit{}, fmt.Errorf("kit: %s: %w", path, ErrKitTooLarge)
	}
	var k Kit
	dec := json.NewDecoder(strings.NewReader(string(data)))
	// 严格解码：拼错的字段会让"看起来导入了、其实是空的"，这在控件集里更糟
	// （用户会以为自己的控件没了）。
	dec.DisallowUnknownFields()
	if err := dec.Decode(&k); err != nil {
		return Kit{}, fmt.Errorf("kit: decode %s: %w", path, err)
	}
	if err := k.Validate(); err != nil {
		return Kit{}, fmt.Errorf("kit: %s: %w", path, err)
	}
	return k, nil
}

// load 是 Store 内部使用的读盘（路径由 Store 自己拼）。
func (s *Store) load(path string) (Kit, error) { return Load(path) }

// writeFileAtomic 原子写盘：同目录临时文件 → Sync → Close → Rename。
func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("kit: create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("kit: create temp for %s: %w", path, err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("kit: write %s: %w", name, err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("kit: sync %s: %w", name, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("kit: close %s: %w", name, err)
	}
	if err = os.Chmod(name, 0o644); err != nil {
		return fmt.Errorf("kit: chmod %s: %w", name, err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("kit: rename to %s: %w", path, err)
	}
	return nil
}

// ValidateNodeOwnership 供调用方快速判断"这些节点是不是属于同一个页面"。
//
// 提取时 node_ids 有可能混进别的页面的 ID（智能体按名猜的），提前报错比生成
// 一个缺节点的空模板好。
func ValidateNodeOwnership(page *document.Page, ids []string) error {
	if page == nil {
		return errors.New("kit: no page")
	}
	for _, id := range ids {
		if _, ok := page.FindNode(id); !ok {
			return fmt.Errorf("kit: node %q is not on page %q", id, page.ID)
		}
	}
	return nil
}
