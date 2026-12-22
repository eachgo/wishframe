package gui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eachgo/wishframe/internal/storage"
)

// 用户可见的错误文案。
//
// 命令总线与存储层返回的是给机器看英文（它们是协议的一部分，Bridge/CLI 直接
// 输出），GUI 面向人类，因此统一在这一层翻译成自然中文：字段旁的内联提示与
// 底部状态栏都走 humanError，避免同一个失败在两处说法不一。

// quotedName 抓取错误里第一个双引号包裹的名字（重名/未知节点都会带）。
var quotedName = regexp.MustCompile(`"([^"]+)"`)

// tempSegment 匹配原子写盘用的临时文件名片段（".x.wfp.zip-18374" / ".y.json.tmp-9"）。
// 随机后缀是实现细节，出现在给用户的报错里只会让人去找一个根本不存在的文件。
var tempSegment = regexp.MustCompile(`\.[^\\/\s:]*\.(?:tmp|zip)-[0-9A-Za-z]+`)

// humanError 把错误翻成一句中文。认不出的错误保留原文，但去掉层的英文前缀
// （gui: / storage: / command: op N (xxx): ），保证仍有信息量。
func humanError(err error) string {
	if err == nil {
		return ""
	}

	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		// 原子写盘会先写一份 ".x.wfp.zip-1234" 再改名：给用户的路径必须是
		// 他真正指定的那个文件，否则会出现"去修一个根本不存在的临时文件"（U-102）。
		shown := tempSegment.ReplaceAllString(pathErr.Path, "")
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Sprintf("找不到文件：%s（请检查路径是否写对）", shown)
		case errors.Is(err, fs.ErrPermission):
			return fmt.Sprintf("没有权限读写：%s", shown)
		case errors.Is(err, fs.ErrExist):
			return fmt.Sprintf("目标已存在：%s", shown)
		}
		return fmt.Sprintf("无法读写 %s：%v", shown, pathErr.Err)
	}

	// 解码失败：Reason 是中文原因，别把 encoding/json 的英文原文贴给用户。
	var decodeErr *storage.DecodeError
	if errors.As(err, &decodeErr) {
		return fmt.Sprintf("%s 读不出来：%s。%s",
			filepath.Base(decodeErr.Source), decodeErr.Problem, openNextStep(decodeErr.Problem))
	}

	msg := err.Error()
	first := ""
	if m := quotedName.FindStringSubmatch(msg); m != nil {
		first = m[1]
	}

	switch {
	case strings.Contains(msg, "duplicate node name"):
		return fmt.Sprintf("名称「%s」已被本页其它部件占用，请换一个", first)
	case strings.Contains(msg, "duplicate page name"):
		return fmt.Sprintf("页面名「%s」已被占用，请换一个", first)
	case strings.Contains(msg, "name cannot be empty"):
		return "名称不能为空"
	case strings.Contains(msg, "is not a finite number"):
		return "请输入有限的数值（不能是 NaN 或无穷大）"
	case strings.Contains(msg, "is not a number"):
		return "请输入数字"
	case strings.Contains(msg, "is not a numeric prop"):
		return "这个属性只接受数字"
	case strings.Contains(msg, "ratio must be between"):
		return "比例必须在 0 与 1 之间"
	case strings.Contains(msg, "is above max"):
		return "最小值不能大于最大值"
	case strings.Contains(msg, "must not be negative"):
		return "不能填负数"
	case strings.Contains(msg, "unknown node"):
		return "找不到这个部件，它可能已被删除"
	case strings.Contains(msg, "unknown parent"):
		return "找不到目标父容器"
	case strings.Contains(msg, "unknown page"):
		return "找不到这个页面"
	case strings.Contains(msg, "cannot be deleted"):
		return "页面根节点不能删除，请选择具体的部件"
	case strings.Contains(msg, "cannot be its own parent"),
		strings.Contains(msg, "would create a cycle"):
		return "不能把容器放进它自己的子树里"
	case strings.Contains(msg, "not a text prop"):
		return "这个属性不接受文本"
	case strings.Contains(msg, "state name is required"):
		return "请填写状态名"
	case strings.Contains(msg, "annotation body is required"):
		return "请填写批注内容"
	case strings.Contains(msg, "unknown dynamic state"), strings.Contains(msg, "state \"") &&
		strings.Contains(msg, "not found"):
		return "找不到这个动态状态"
	case strings.Contains(msg, "invalid layout mode"):
		return "不支持的布局模式"
	case strings.Contains(msg, "gap and padding"):
		return "间距与内边距不能为负"
	case strings.Contains(msg, "unknown visible child"), strings.Contains(msg, "lists unknown child"):
		return fmt.Sprintf("状态引用了不存在的子节点「%s」", first)
	case strings.Contains(msg, "no file path"):
		return "还没有保存路径，请先「另存为」"
	case strings.Contains(msg, "no such file or directory"), strings.Contains(msg, "cannot find the file"):
		return "文件不存在，请检查路径"
	case strings.Contains(msg, "refusing to save an invalid document"):
		return "文档当前不合法，已拒绝写入"
	case strings.Contains(msg, "unsupported schema_version"):
		return "这个文件来自更新/更旧的版本，当前版本读不了"
	// 文档校验失败：底层是英文机器消息，这里翻成"哪里不对 + 怎么办"。
	case strings.Contains(msg, "invalid document in "):
		return "文件结构不对：" + documentProblem(msg) +
			"。请用备份恢复，或让文件里缺的字段补齐后重新打开"
	case strings.Contains(msg, "has no "):
		return "这个压缩包不像 Wishframe 原型（缺了内部清单），请确认选对了文件"
	case strings.Contains(msg, "is missing "):
		return "这个原型包不完整（少了页面数据），请重新导出或换一个备份"
	case strings.Contains(msg, "not a zip"), strings.Contains(msg, "zip: not a valid"):
		return "这个文件不是有效的原型包（可能是别的格式或已损坏）"
	}

	// 走到这里说明没认出来：至少别把临时文件名与英文 JSON 原文泄露出去。
	clean := tempSegment.ReplaceAllString(cleanErrorPrefix(msg), "")
	if jsonReason := jsonReasonOf(msg); jsonReason != "" {
		return "文件内容不是有效的 JSON：" + jsonReason + "。可以用备份恢复，或修好后重新打开"
	}
	return clean
}

// humanSaveError 是"保存"上下文的错误文案（P-103）。
//
// 保存比打开多一种最常见的失败：目标目录还不存在（新机器、刚删掉的文件夹）。
// 那不是说"文件找不到"，而是"这个文件夹还没有"——照着"文件不存在"去排查
// 只会绕圈子。临时文件名同样要抹掉（U-102）。
func humanSaveError(err error) string {
	if err == nil {
		return ""
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && errors.Is(err, fs.ErrNotExist) {
		shown := tempSegment.ReplaceAllString(pathErr.Path, "")
		dir := filepath.Dir(shown)
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			return fmt.Sprintf("保存失败：上级目录不存在：%s（请先创建这个文件夹，或另选保存位置）", dir)
		}
		// 目录在、文件不在：说明是别的路径问题（比如刚好被删的父级软链）。
		return fmt.Sprintf("保存失败：目标路径不可写：%s", shown)
	}
	return humanError(err)
}

// openNextStep 给"文件读不出来"配一句明确的下一步，而不是只说失败。
func openNextStep(problem string) string {
	switch {
	case strings.Contains(problem, "空的"), strings.Contains(problem, "断了"),
		strings.Contains(problem, "截断"):
		return "这个文件没有写完，请找备份或重新导出"
	case strings.Contains(problem, "本来不是 JSON"), strings.Contains(problem, "非法字符"),
		strings.Contains(problem, "不是 Wishframe"):
		return "请确认选对了 .wfp / .wishframe.json 文件"
	case strings.Contains(problem, "类型不对"):
		return "可能是被手工改过，请对照 wf schema 修正后重新打开"
	case strings.Contains(problem, "多余内容"):
		return "删掉文档结束后那段多余内容再打开"
	}
	return "可以用备份恢复，或在编辑器里修好后重新打开"
}

// documentProblem 从校验错误里挑出"到底哪里不对"。
func documentProblem(msg string) string {
	switch {
	case strings.Contains(msg, "duplicate page name"):
		return "有重名的页面（页面名必须唯一）"
	case strings.Contains(msg, "duplicate node name"):
		return "同一页里有重名的部件（部件名在页内必须唯一）"
	case strings.Contains(msg, "no pages"), strings.Contains(msg, "at least one page"):
		return "一页都没有（原型至少需要一个页面）"
	case strings.Contains(msg, "unknown node kind"), strings.Contains(msg, "invalid kind"):
		return "有当前版本不认识的部件类型"
	case strings.Contains(msg, "id is required"), strings.Contains(msg, "no id"):
		return "有页面或部件缺少 id"
	case strings.Contains(msg, "unsupported schema_version"):
		return "schema 版本不被支持"
	}
	return "结构不符合当前版本的规范"
}

// jsonReasonOf 兜住"错误没被包装成 DecodeError"的情况（例如第三方调用路径）。
func jsonReasonOf(msg string) string {
	switch {
	case strings.Contains(msg, "unexpected end of JSON input"):
		return "内容在中途断了（文件被截断）"
	case strings.Contains(msg, "invalid character"):
		return "有非法字符（文件可能被别的程序改坏了）"
	case strings.Contains(msg, "cannot unmarshal"):
		return "有字段的类型不对"
	}
	return ""
}

// cleanErrorPrefix 去掉内部前缀，让认不出的错误至少还能读。
func cleanErrorPrefix(msg string) string {
	for _, prefix := range []string{"gui: ", "storage: ", "document: ", "command: "} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	// 形如 "op 2 (rename): ..." 的操作前缀对用户没有意义。
	if strings.HasPrefix(msg, "op ") {
		if i := strings.Index(msg, "): "); i >= 0 {
			msg = msg[i+3:]
		}
	}
	msg = strings.TrimPrefix(msg, "transaction rejected: ")
	return msg
}
