package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/eachgo/wishframe/internal/document"
)

// 自动草稿（防崩溃）：把"还没保存的东西"定期落到盘上，崩溃后能捞回来。
//
// 两条规则：
//   - 新建未保存的文档：草稿写进托管目录 recoveryDir，一个编辑会话一份
//     （untitled-<时间>-<随机>.wfp + .meta.json），保存/放弃时删除；
//   - 已保存的文档：草稿优先写在原文件同目录的 `.<base>.wf-autosave`，
//     网络盘/移动盘写不进去时降级到 recoveryDir 的 `fallback-<hash>.wfp`。
//
// 草稿**永远不会覆盖原文件**，也不会改变脏标记——它只是"多存一份"。

// DefaultRecoveryDir 返回托管恢复目录（可用 WISHFRAME_RECOVERY_DIR 覆盖）。
func DefaultRecoveryDir() string {
	if dir := strings.TrimSpace(os.Getenv("WISHFRAME_RECOVERY_DIR")); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return ".wishframe-recovery"
	}
	return filepath.Join(base, "wishframe", "recovery")
}

// DraftSuffix 是"已保存文档"的草稿文件名后缀（前面还有一层隐藏点）。
const DraftSuffix = ".wf-autosave"

// draftMeta 是草稿旁边那份说明文件的内容（恢复弹窗与 CLI 都用它）。
type draftMeta struct {
	SessionID    string `json:"session_id"`
	OriginalPath string `json:"original_path,omitempty"`
	Title        string `json:"title,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	PageCount    int    `json:"page_count"`
	Fallback     bool   `json:"fallback,omitempty"`
}

// RecoveryEntry 是"可以恢复的一份草稿"。
type RecoveryEntry struct {
	// Path 是草稿文件本身（.wfp）。
	Path string `json:"path"`
	// OriginalPath 是它对应的原文件（未命名草稿为空）。
	OriginalPath string `json:"original_path,omitempty"`
	// Untitled 表示这是"从来没保存过"的文档草稿。
	Untitled  bool      `json:"untitled,omitempty"`
	Fallback  bool      `json:"fallback,omitempty"`
	Title     string    `json:"title,omitempty"`
	PageCount int       `json:"page_count,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	ModTime   time.Time `json:"mod_time"`
	Size      int64     `json:"size"`
}

// ErrNoDraft 表示没有找到可恢复的草稿。
var ErrNoDraft = errors.New("storage: no recoverable draft")

// Draft 是一个编辑会话的自动草稿句柄。
type Draft struct {
	mu           sync.Mutex
	recoveryDir  string
	sessionID    string
	originalPath string
	title        string
	createdAt    string
	path         string
	metaPath     string
	usedFallback bool
}

// DraftResult 是一次自动草稿写盘的结果。
type DraftResult struct {
	Path         string `json:"path"`
	UsedFallback bool   `json:"used_fallback,omitempty"`
	Warning      string `json:"warning,omitempty"`
}

// NewDraft 为一次编辑会话创建草稿句柄（还不会写盘）。
//
// originalPath 为空表示"从未保存过的文档"：草稿放进 recoveryDir，并生成
// 唯一的会话文件；非空时优先原目录的隐藏文件。
func NewDraft(originalPath, recoveryDir, title string) (*Draft, error) {
	if recoveryDir == "" {
		recoveryDir = DefaultRecoveryDir()
	}
	d := &Draft{
		recoveryDir:  recoveryDir,
		sessionID:    newSessionID(),
		originalPath: originalPath,
		title:        title,
		createdAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if originalPath == "" {
		if err := os.MkdirAll(recoveryDir, 0o755); err != nil {
			return nil, fmt.Errorf("storage: create recovery dir: %w", err)
		}
		name := fmt.Sprintf("untitled-%s-%s.wfp", time.Now().UTC().Format("20060102-150405"), shortHash(d.sessionID))
		d.path = filepath.Join(recoveryDir, name)
		d.metaPath = d.path + ".meta.json"
	}
	return d, nil
}

// Path 返回草稿文件当前的落点（还没写过时对未命名文档是预定路径）。
func (d *Draft) Path() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.path
}

// Write 原子地写一份草稿。失败时自动降级到 recoveryDir；都失败只返回错误，
// 调用方（GUI）只提示、不打断编辑。
func (d *Draft) Write(doc *document.Document) (DraftResult, error) {
	if doc == nil {
		return DraftResult{}, errors.New("storage: cannot draft a nil document")
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	target := d.sameDirPathLocked()
	// 已保存文档：先试原目录。
	if d.originalPath != "" && target != "" {
		if err := NewZipStore().Save(target, doc); err == nil {
			d.path = target
			d.metaPath = target + ".meta.json"
			d.usedFallback = false
			if err := d.writeMetaLocked(doc, false); err != nil {
				// 元信息写不进去不影响草稿本身。
				_ = err
			}
			return DraftResult{Path: target}, nil
		}
		// 原目录不可写（只读/掉线/权限）：降级。
	}
	fallback, err := d.fallbackPathLocked()
	if err != nil {
		return DraftResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(fallback), 0o755); err != nil {
		return DraftResult{}, fmt.Errorf("storage: create fallback dir: %w", err)
	}
	if err := NewZipStore().Save(fallback, doc); err != nil {
		return DraftResult{}, err
	}
	wasFallback := d.usedFallback
	d.path = fallback
	d.metaPath = fallback + ".meta.json"
	d.usedFallback = true
	if err := d.writeMetaLocked(doc, true); err != nil {
		_ = err
	}
	res := DraftResult{Path: fallback, UsedFallback: true}
	if !wasFallback {
		// 只在"第一次降级"时给提示，避免每 30 秒刷一次状态栏。
		res.Warning = "原文件所在位置暂时写不进去，自动草稿已改存到本地恢复目录"
	}
	return res, nil
}

// Discard 删除这份草稿（正常保存、明确放弃时调用）。
func (d *Draft) Discard() {
	d.mu.Lock()
	defer d.mu.Unlock()
	paths := []string{d.path, d.metaPath}
	if p := d.sameDirPathLocked(); p != "" {
		paths = append(paths, p, p+".meta.json")
	}
	if fb, err := d.fallbackPathLocked(); err == nil {
		paths = append(paths, fb, fb+".meta.json")
	}
	for _, p := range paths {
		if p != "" {
			_ = os.Remove(p)
		}
	}
	d.path, d.metaPath = "", ""
}

// sameDirPathLocked 是"已保存文档"的草稿路径：`.<base>.wf-autosave`。
func (d *Draft) sameDirPathLocked() string {
	if d.originalPath == "" {
		return ""
	}
	dir := filepath.Dir(d.originalPath)
	base := filepath.Base(d.originalPath)
	return filepath.Join(dir, "."+base+DraftSuffix)
}

// fallbackPathLocked 是降级草稿路径：`fallback-<hash>.wfp`。
func (d *Draft) fallbackPathLocked() (string, error) {
	if d.originalPath == "" {
		// 未命名文档本来就落在 recoveryDir 的本会话文件里。
		if d.path != "" {
			return d.path, nil
		}
		return "", errors.New("storage: draft has no path yet")
	}
	abs, err := filepath.Abs(d.originalPath)
	if err != nil {
		abs = d.originalPath
	}
	return filepath.Join(d.recoveryDir, "fallback-"+pathHash(abs)+".wfp"), nil
}

// writeMetaLocked 写草稿旁边的说明文件。
func (d *Draft) writeMetaLocked(doc *document.Document, fallback bool) error {
	meta := draftMeta{
		SessionID:    d.sessionID,
		OriginalPath: d.originalPath,
		Title:        doc.Meta.Title,
		CreatedAt:    d.createdAt,
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		PageCount:    len(doc.Pages),
		Fallback:     fallback,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(d.metaPath, append(data, '\n'))
}

// FindRecoveryFor 找出"比磁盘上的原文件更新"的草稿。
//
// 原文件不存在或读不到（网络盘掉线）时，只要有降级草稿就算可恢复——
// 那正是最需要它的场景。
func FindRecoveryFor(originalPath, recoveryDir string) (*RecoveryEntry, error) {
	if strings.TrimSpace(originalPath) == "" {
		return nil, ErrNoDraft
	}
	if recoveryDir == "" {
		recoveryDir = DefaultRecoveryDir()
	}
	var candidates []RecoveryEntry
	abs, err := filepath.Abs(originalPath)
	if err != nil {
		abs = originalPath
	}
	sameDir := filepath.Join(filepath.Dir(originalPath), "."+filepath.Base(originalPath)+DraftSuffix)
	if entry, ok := entryFromPath(sameDir, false); ok {
		candidates = append(candidates, entry)
	}
	fallback := filepath.Join(recoveryDir, "fallback-"+pathHash(abs)+".wfp")
	if entry, ok := entryFromPath(fallback, true); ok {
		candidates = append(candidates, entry)
	}
	if len(candidates) == 0 {
		return nil, ErrNoDraft
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].ModTime.After(candidates[j].ModTime)
	})
	best := candidates[0]
	// 只有"比原文件新"才值得提示；原文件读不到时无条件返回降级草稿。
	if info, statErr := os.Stat(originalPath); statErr == nil {
		if !best.ModTime.After(info.ModTime()) {
			return nil, ErrNoDraft
		}
	} else if !best.Fallback {
		// 原文件不在、草稿也在原目录外：说明整块目录都没了，同目录草稿
		// 也读不到，这里其实不应命中；保守起见直接返回。
		return &best, nil
	}
	return &best, nil
}

// ListRecoveries 列出恢复目录里所有残留草稿（未命名与降级），按时间倒序。
func ListRecoveries(recoveryDir string) ([]RecoveryEntry, error) {
	if recoveryDir == "" {
		recoveryDir = DefaultRecoveryDir()
	}
	entries, err := os.ReadDir(recoveryDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("storage: read recovery dir: %w", err)
	}
	out := make([]RecoveryEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".wfp") {
			continue
		}
		full := filepath.Join(recoveryDir, name)
		entry, ok := entryFromPath(full, strings.HasPrefix(name, "fallback-"))
		if !ok {
			continue
		}
		entry.Untitled = strings.HasPrefix(name, "untitled-")
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out, nil
}

// LoadRecovery 读出一份草稿并做完整校验（坏草稿不该把恢复流程带崩）。
func LoadRecovery(entry RecoveryEntry) (*document.Document, error) {
	doc, err := NewZipStore().Load(entry.Path)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// DiscardRecovery 删除一份草稿及其说明文件。
func DiscardRecovery(entry RecoveryEntry) error {
	if entry.Path == "" {
		return ErrNoDraft
	}
	err1 := os.Remove(entry.Path)
	_ = os.Remove(entry.Path + ".meta.json")
	if err1 != nil && !errors.Is(err1, os.ErrNotExist) {
		return err1
	}
	return nil
}

// entryFromPath 把一个草稿文件变成 RecoveryEntry（含它旁边的 meta.json）。
func entryFromPath(path string, fallback bool) (RecoveryEntry, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return RecoveryEntry{}, false
	}
	entry := RecoveryEntry{
		Path: path, Fallback: fallback, ModTime: info.ModTime(), Size: info.Size(),
	}
	if data, err := os.ReadFile(path + ".meta.json"); err == nil {
		var meta draftMeta
		if json.Unmarshal(data, &meta) == nil {
			entry.OriginalPath = meta.OriginalPath
			entry.Title = meta.Title
			entry.PageCount = meta.PageCount
			entry.SessionID = meta.SessionID
			entry.Fallback = entry.Fallback || meta.Fallback
		}
	}
	return entry, true
}

// pathHash 返回路径的短哈希（8 字节十六进制），用于兜底文件名/目录名。
func pathHash(p string) string {
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:4])
}

// shortHash 把会话 ID 压成 4 个字符，够区分同一秒内的两个会话。
func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:2])
}

// newSessionID 生成一个会话 ID（时间 + 随机，够唯一且可读）。
func newSessionID() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
}
