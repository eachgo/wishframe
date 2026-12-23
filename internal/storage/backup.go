package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eachgo/wishframe/internal/document"
)

// 3 代滚动备份：主文件旁边常驻 .bak1（最新）/.bak2/.bak3（最旧）。
//
// 为什么是"复制而不是移动"：轮转发生在主保存**之前**，原文件必须一直在位——
// 万一接下来那次保存失败（磁盘满、盘被拔出），用户至少还有原文件和上一代备份，
// 而不是"原文件被改名为 .bak1、新文件没写成"这种两头空。
const MaxBackupGenerations = 3

// DefaultBackupDir 是"同目录写不进备份"时的本地兜底目录。
func DefaultBackupDir() string {
	if dir := strings.TrimSpace(os.Getenv("WISHFRAME_BACKUP_DIR")); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return ".wishframe-backups"
	}
	return filepath.Join(base, "wishframe", "backups")
}

// BackupResult 描述一次轮转的结果：降级与否、给用户的提示、写出的备份路径。
type BackupResult struct {
	// UsedFallback 表示同目录写不进去，备份降级到了 fallbackDir。
	UsedFallback bool `json:"used_fallback,omitempty"`
	// Warning 是可读的中文提示（成功且同目录时不设置）。
	Warning string `json:"warning,omitempty"`
	// Backups 是本次轮转后仍然存在的备份文件（最多 3 个，新的在前）。
	Backups []string `json:"backups,omitempty"`
}

// BackupEntry 是 ListBackups 的一行。
type BackupEntry struct {
	Path       string    `json:"path"`
	Generation int       `json:"generation"`
	ModTime    time.Time `json:"mod_time"`
	Size       int64     `json:"size"`
	IsFallback bool      `json:"is_fallback,omitempty"`
}

// bakPath 返回第 n 代备份的路径（1 = 最新）。
func bakPath(target string, n int) string { return fmt.Sprintf("%s.bak%d", target, n) }

// SaveWithBackup 先轮转旧备份，再用 store 原子保存新文档。
//
// 轮转失败绝不阻断主保存：备份是"多一层保险"，不是保存的前置条件。
func SaveWithBackup(store Store, path string, doc *document.Document, fallbackDir string) (BackupResult, error) {
	res := RotateBackups(path, fallbackDir)
	if err := store.Save(path, doc); err != nil {
		return res, err
	}
	return res, nil
}

// RotateBackups 把 targetPath 轮转进 .bak1–.bak3。
//
// 同目录正常时：bak1→bak2、bak2→bak3、删 bak3，然后把当前文件**复制**成
// bak1（复制 + 同目录临时文件 + 原子改名，避免半截备份）。同目录写不进去
// （只读挂载、权限、SMB 句柄占用、移动盘拔出）时降级到 fallbackDir：
// 按路径哈希分目录，同样保留三代并写 meta.json。
func RotateBackups(targetPath, fallbackDir string) BackupResult {
	var res BackupResult
	if strings.TrimSpace(targetPath) == "" {
		return res
	}
	if _, err := os.Stat(targetPath); err != nil {
		// 目标还不存在（首次保存）：没有可轮转的东西。
		return res
	}
	if err := rotateSameDirFn(targetPath); err == nil {
		res.Backups = existingBackups(targetPath)
		return res
	}
	// 同目录失败：降级。
	warn := fmt.Sprintf("备份未能写入原目录（%s），已改存到本地兜底目录", filepath.Base(targetPath))
	if fallbackDir == "" {
		fallbackDir = DefaultBackupDir()
	}
	if err := rotateFallback(targetPath, fallbackDir); err != nil {
		res.Warning = fmt.Sprintf("备份失败：%v（主文档仍然正常保存）", err)
		return res
	}
	res.UsedFallback = true
	res.Warning = warn
	res.Backups = existingFallbackBackups(targetPath, fallbackDir)
	return res
}

// rotateSameDirFn 让测试能确定性地模拟"同目录写不进去"（只读挂载、盘被拔出）。
// 生产路径永远指向 rotateSameDir。
var rotateSameDirFn = rotateSameDir

// rotateSameDir 在同目录做三代轮转。
func rotateSameDir(target string) error {
	// 最旧的一代先删（删不掉也无所谓，下一步会被覆盖）。
	_ = os.Remove(bakPath(target, MaxBackupGenerations))
	// 从最旧往新搬：bak2 → bak3，bak1 → bak2。
	for n := MaxBackupGenerations - 1; n >= 1; n-- {
		src, dst := bakPath(target, n), bakPath(target, n+1)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := renameRetry(src, dst); err != nil {
			return err
		}
	}
	// 当前文件复制成 bak1：复制而不是改名，主文件必须一直在位。
	return copyToRetry(target, bakPath(target, 1))
}

// rotateFallback 在本地兜底目录里做同样的事（按路径哈希分目录）。
func rotateFallback(target, fallbackDir string) error {
	dir := fallbackSubdir(target, fallbackDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "bak3"))
	for n := MaxBackupGenerations - 1; n >= 1; n-- {
		src := filepath.Join(dir, fmt.Sprintf("bak%d", n))
		dst := filepath.Join(dir, fmt.Sprintf("bak%d", n+1))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := renameRetry(src, dst); err != nil {
			return err
		}
	}
	if err := copyToRetry(target, filepath.Join(dir, "bak1")); err != nil {
		return err
	}
	meta := backupMeta{OriginalPath: target, UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "meta.json"), append(data, '\n'))
}

// backupMeta 是兜底目录里的说明文件。
type backupMeta struct {
	OriginalPath string `json:"original_path"`
	UpdatedAt    string `json:"updated_at"`
}

// backupSubdir 是某个目标路径在兜底目录下的子目录名。
func fallbackSubdir(target, fallbackDir string) string {
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = target
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(fallbackDir, hex.EncodeToString(sum[:4]))
}

// ListBackups 合并列出同目录与兜底目录里的备份，按时间倒序。
func ListBackups(targetPath, fallbackDir string) ([]BackupEntry, error) {
	if strings.TrimSpace(targetPath) == "" {
		return nil, nil
	}
	out := make([]BackupEntry, 0, MaxBackupGenerations*2)
	collect := func(path string, gen int, isFallback bool) {
		info, err := os.Stat(path)
		if err != nil {
			return
		}
		out = append(out, BackupEntry{
			Path: path, Generation: gen, ModTime: info.ModTime(),
			Size: info.Size(), IsFallback: isFallback,
		})
	}
	for n := 1; n <= MaxBackupGenerations; n++ {
		collect(bakPath(targetPath, n), n, false)
	}
	if fallbackDir == "" {
		fallbackDir = DefaultBackupDir()
	}
	dir := fallbackSubdir(targetPath, fallbackDir)
	for n := 1; n <= MaxBackupGenerations; n++ {
		collect(filepath.Join(dir, fmt.Sprintf("bak%d", n)), n, true)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out, nil
}

// existingBackups 返回同目录里真实存在的备份（新的在前）。
func existingBackups(target string) []string {
	out := make([]string, 0, MaxBackupGenerations)
	for n := 1; n <= MaxBackupGenerations; n++ {
		p := bakPath(target, n)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// existingFallbackBackups 返回兜底目录里真实存在的备份。
func existingFallbackBackups(target, fallbackDir string) []string {
	dir := fallbackSubdir(target, fallbackDir)
	out := make([]string, 0, MaxBackupGenerations)
	for n := 1; n <= MaxBackupGenerations; n++ {
		p := filepath.Join(dir, fmt.Sprintf("bak%d", n))
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// ── 写盘容错原语 ────────────────────────────────────────────────────────────

// retryDelays 是重命名的短退避：SMB / Windows 上文件句柄刚被释放、杀毒软件
// 正在扫描，这一瞬间的失败通常几十毫秒后就好了。
var retryDelays = []time.Duration{30 * time.Millisecond, 80 * time.Millisecond}

// renameRetry 带短退避重试的 os.Rename。
func renameRetry(oldPath, newPath string) error {
	var err error
	if err = os.Rename(oldPath, newPath); err == nil {
		return nil
	}
	for _, d := range retryDelays {
		time.Sleep(d)
		// 目标已存在的跨卷改名在某些系统上会失败：先删目标再试。
		if _, statErr := os.Stat(oldPath); statErr != nil {
			// 源已经不见了（多半是上一次其实成功了）：算成功。
			if _, dstErr := os.Stat(newPath); dstErr == nil {
				return nil
			}
		}
		if err = os.Rename(oldPath, newPath); err == nil {
			return nil
		}
	}
	return err
}

// copyToRetry 把 src 复制到 dst：先写同目录临时文件再原子改名，同样带重试。
func copyToRetry(src, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	in, err := os.Open(src)
	if err != nil {
		cleanup()
		return err
	}
	if _, err := io.Copy(tmp, in); err != nil {
		_ = in.Close()
		cleanup()
		return err
	}
	_ = in.Close()
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := renameRetry(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// writeAtomic 是同目录"临时文件 → Sync → Chmod → Rename"的通用写盘。
func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(name, 0o644); err != nil {
		return err
	}
	if err = renameRetry(name, path); err != nil {
		return err
	}
	return nil
}
