package document

import "strings"

// 文本折行：画布快照（internal/render）与体检（本包）必须用同一套算法。
//
// 早先两处各写一份"按字符贪心"的实现，结果是一段中英混排的文字在快照里
// 折成 3 行、在体检里算成 2 行，两边的结论互相矛盾。这里只留一份：
// WrapLines 负责折，TextLines 只是数行数。
//
// 折行规则：
//  1. 先按 \n 分段落，每段独立折；
//  2. 逐字符累加宽度，放不下就换行（CJK 因此逐字断行，符合中文排版习惯）；
//  3. 换行点落在"ASCII 词块"中间、且这个词块本身不超过整行宽时，把这个词块
//     整体移到下一行——这样 sensevoice-small、whisper-large-v3 这类标识符
//     不会被从中间劈成两半；
//  4. 词块比整行还宽时按字符切分（否则永远放不下）。

// closingPunct 是"不能出现在行首"的收尾标点（CJK 避头点规则的基础集）。
//
// 中文排版里逗号、句号、右括号这类收尾标点如果被折行推到下一行开头，读起来
// 像句子断了一半。这里先兜住最常见的一批，让 SVG、画布与体检的行数一致。
var closingPunct = map[rune]bool{
	'，': true, '。': true, '、': true, '；': true, '：': true, '！': true, '？': true,
	'）': true, '」': true, '】': true, '》': true, '”': true, '’': true,
	'…': true, '％': true, '·': true,
}

// isClosingPunct 报告该字符是不是行首禁用的收尾标点。
func isClosingPunct(r rune) bool { return closingPunct[r] }

// wordBreakRunes 判断一个字符是否属于"不该被劈开的词块"：
// ASCII 字母、数字，以及标识符里常见的 - _ . 。
func wordBreakRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	case r == '-', r == '_', r == '.':
		return true
	}
	return false
}

// WrapLines 按估算宽度把文字折成若干行（每行都不超过 maxW，除非单个字符更宽）。
//
// size 是字号（像素），maxW 是可用宽度（像素）；maxW<=0 时不折行，只按 \n 分段。
// 返回值至少有一条元素（空串），便于调用方直接取 len。
func WrapLines(text string, size, maxW float64) []string {
	paragraphs := strings.Split(text, "\n")
	out := make([]string, 0, len(paragraphs))
	for _, para := range paragraphs {
		if para == "" {
			out = append(out, "")
			continue
		}
		if size <= 0 || maxW <= 0 {
			out = append(out, para)
			continue
		}
		out = append(out, wrapParagraph(para, size, maxW)...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// wrapParagraph 折一个段落（不含 \n）。
func wrapParagraph(para string, size, maxW float64) []string {
	runes := []rune(para)
	var lines []string
	start := 0 // 当前行的起始下标
	w := 0.0
	for i := 0; i < len(runes); i++ {
		rw := RuneEmWidth(runes[i]) * size
		if w+rw <= maxW || i == start {
			// 放得下，或这一行还什么都没有（单个字符再宽也只能放）。
			w += rw
			continue
		}
		// 放不下了：决定换行点。
		cut := i
		if isClosingPunct(runes[i]) && cut > start {
			// 避头点：把这一行的最后**一个**字符也带到下一行，让标点先落在
			// 行尾、下移的字符去行首（比让标点孤零零地起头好看得多）。
			cut--
		}
		if cut == i && wordBreakRune(runes[i]) {
			if wordStart := wordBlockStart(runes, start, i); wordStart > start {
				// 词块 = [wordStart, 词块结束)
				wordEnd := wordBlockEnd(runes, i)
				wordW := 0.0
				for _, r := range runes[wordStart:wordEnd] {
					wordW += RuneEmWidth(r) * size
				}
				if wordW <= maxW {
					cut = wordStart
				}
			}
		}
		lines = append(lines, strings.TrimRight(string(runes[start:cut]), " "))
		start = cut
		// 从新的行首重新累计宽度（被整体移到下一行的词块也要算进去）。
		w = 0
		for _, r := range runes[start : i+1] {
			w += RuneEmWidth(r) * size
		}
	}
	if start < len(runes) {
		lines = append(lines, strings.TrimRight(string(runes[start:]), " "))
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

// wordBlockStart 从当前行起点往回找词的开始位置。
//
// 只有当这一行确实以词块的一部分开头、且词块真的跨到了 i 时才返回，
// 否则返回 start（表示"不动"）。
func wordBlockStart(runes []rune, start, i int) int {
	if start >= i {
		return start
	}
	// 从 i 往回退到词块起点。
	j := i
	for j > start && wordBreakRune(runes[j-1]) {
		j--
	}
	return j
}

// wordBlockEnd 从 i 往后找词块的结束位置（不含）。
func wordBlockEnd(runes []rune, i int) int {
	j := i
	for j < len(runes) && wordBreakRune(runes[j]) {
		j++
	}
	return j
}

// TextLines 返回一段文字在给定宽度下会折成几行（至少 1 行）。
//
// 它直接数 WrapLines 的结果，因此"体检算出来的行数"与"快照画出来的行数"
// 永远一致——包括中英混排时词块整体换行的情况。
func TextLines(s string, size, maxW float64) int {
	if strings.TrimSpace(s) == "" {
		return 1
	}
	if maxW <= 0 || size <= 0 {
		return len(strings.Split(s, "\n"))
	}
	return len(WrapLines(s, size, maxW))
}

// linesHeight 是折行后的总高度：行数 × 字号 × 行距系数。
//
// 行距系数与渲染层一致（1.35），单点定义避免两边各写一个魔数。
func linesHeight(lines int, size float64) float64 {
	return float64(lines) * size * LineHeightFactor
}

// LineHeightFactor 是行高相对字号的比例（渲染与体检共用）。
const LineHeightFactor = 1.35
