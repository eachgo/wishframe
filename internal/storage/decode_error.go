package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// DecodeError 是"文件读得出来、但解不成文档"的错误。
//
// 它同时照顾两类读者：Reason 是给用户看的中文（GUI 直接显示这句，不显示
// encoding/json 的英文原文），Err 保留原始错误供日志与测试断言。JSON 的
// 原文报错对用户毫无意义——"invalid character 'h' in literal true" 既没说是
// 哪个文件，也没说下一步该做什么。
type DecodeError struct {
	// Source 是被解析的东西：文件路径，或"内置示例"这类标签。
	Source string
	// Problem 是一句中文原因（语法错误、类型不对、内容被截断……）。
	Problem string
	// Err 是原始错误（可空）。
	Err error
}

func (e *DecodeError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("storage: decode %s: %s", e.Source, e.Problem)
}

// Unwrap 让 errors.Is/As 仍然能看到 encoding/json 的原始错误。
func (e *DecodeError) Unwrap() error { return e.Err }

// decodeError 把一次解码失败包成 DecodeError。data 用于算出行号，
// 流式解码（从 zip 条目读出的数据）同样可传原始字节。
func decodeError(source string, err error, data []byte) error {
	// 已经是 DecodeError（内层先报的）就不再套一层。
	var de *DecodeError
	if errors.As(err, &de) {
		return err
	}
	return &DecodeError{Source: source, Problem: decodeProblem(err, data), Err: err}
}

// decodeProblem 把编码/校验失败翻成一句中文原因。
func decodeProblem(err error, data []byte) string {
	if err == nil {
		return "内容不符合预期（没有更具体的说明）"
	}
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return withPosition("JSON 语法错误（多半是少了引号、逗号或括号不配对）", data, syn.Offset)
	}
	var typ *json.UnmarshalTypeError
	if errors.As(err, &typ) {
		where := "文档"
		if typ.Field != "" {
			where = "字段 " + typ.Field
		}
		return fmt.Sprintf("%s 的类型不对：期望 %s，实际是 %s", where, typ.Type.String(), typ.Value)
	}
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return withPosition("内容在中途断了（文件被截断或没写完）", data, -1)
	}

	msg := err.Error()
	switch {
	case strings.Contains(msg, "unexpected end of JSON input"),
		strings.Contains(msg, "unexpected EOF"):
		return withPosition("内容在中途断了（文件被截断或没写完）", data, -1)
	case strings.Contains(msg, "invalid character"):
		return "JSON 里有非法字符（这个文件不是 Wishframe 原型，或已被别的程序改坏）"
	case strings.Contains(msg, "trailing data"),
		strings.Contains(msg, "after top-level value"):
		return "JSON 文档结束后还有多余内容（可能粘贴时多带了一段）"
	case strings.Contains(msg, "cannot unmarshal"):
		return "有字段的类型不对（可能是老版本写的文件）"
	}
	// 认不出的：至少把英文原文留在括号里，别丢信息。
	return strings.TrimSpace(msg)
}

// withPosition 在原因后面补上"第 N 行"——JSON 文件是人手写的，行号比字节偏移有用。
func withPosition(problem string, data []byte, offset int64) string {
	if len(data) == 0 {
		if strings.Contains(problem, "断了") {
			return "文件是空的（0 字节）"
		}
		return problem
	}
	if offset <= 0 {
		return problem
	}
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	line := 1
	for _, b := range data[:offset] {
		if b == '\n' {
			line++
		}
	}
	return fmt.Sprintf("%s，大约在第 %d 行", problem, line)
}
