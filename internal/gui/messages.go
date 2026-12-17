package gui

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

// 用户可见的错误文案。
//
// 命令总线与存储层返回的是给机器看英文（它们是协议的一部分，Bridge/CLI 直接
// 输出），GUI 面向人类，因此统一在这一层翻译成自然中文：字段旁的内联提示与
// 底部状态栏都走 humanError，避免同一个失败在两处说法不一。

// quotedName 抓取错误里第一个双引号包裹的名字（重名/未知节点都会带）。
var quotedName = regexp.MustCompile(`"([^"]+)"`)

// humanError 把错误翻成一句中文。认不出的错误保留原文，但去掉层的英文前缀
// （gui: / storage: / command: op N (xxx): ），保证仍有信息量。
func humanError(err error) string {
	if err == nil {
		return ""
	}

	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Sprintf("找不到文件：%s（请检查路径是否写对）", pathErr.Path)
		case errors.Is(err, fs.ErrPermission):
			return fmt.Sprintf("没有权限读写：%s", pathErr.Path)
		case errors.Is(err, fs.ErrExist):
			return fmt.Sprintf("目标已存在：%s", pathErr.Path)
		}
		return fmt.Sprintf("无法读写 %s：%v", pathErr.Path, pathErr.Err)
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
	}

	return cleanErrorPrefix(msg)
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
