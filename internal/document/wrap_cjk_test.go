package document

import (
	"strings"
	"testing"
)

// TestWrapLinesCJKLineStartProhibition 收尾标点不出现在行首（避头点）。
func TestWrapLinesCJKLineStartProhibition(t *testing.T) {
	// 每行容得下 10 个全角字（12px × 1em，宽 120px）：第 11 个字符是「，」，
	// 松的话它会成为新行首。
	lines := WrapLines("一二三四五六七八九十，十一", 12, 120)
	if len(lines) < 2 {
		t.Fatalf("expected a wrap: %q", lines)
	}
	for i, ln := range lines {
		if ln == "" {
			continue
		}
		r := []rune(ln)[0]
		if isClosingPunct(r) {
			t.Fatalf("line %d starts with closing punctuation %q: %q", i+1, r, lines)
		}
	}
	// 标点仍然在文本里（只是挂在上一行尾）。
	if !strings.Contains(strings.Join(lines, ""), "，") {
		t.Fatalf("the punctuation vanished: %q", lines)
	}

	// 一整组常见收尾标点都不该起头。
	for _, punct := range []rune("，。、；：！？）」】》”’") {
		text := "一二三四五六七八九十" + string(punct) + "十一"
		for _, ln := range WrapLines(text, 12, 120) {
			if ln != "" && []rune(ln)[0] == punct {
				t.Fatalf("line starts with %q: %q", punct, WrapLines(text, 12, 120))
			}
		}
	}
}

// TestWrapLinesCJKDoesNotLoseRunes 折行不丢字也不加字。
func TestWrapLinesCJKDoesNotLoseRunes(t *testing.T) {
	text := "仓库里的订单数据，来自支付网关的实时推送（每分钟一次）。"
	lines := WrapLines(text, 12, 100)
	var joined strings.Builder
	for _, ln := range lines {
		joined.WriteString(ln)
	}
	// 折行只在空格处裁掉尾随空格，这个文本没有空格，所以应当逐字相同。
	if joined.String() != text {
		t.Fatalf("wrapping lost characters:\n got %q\nwant %q", joined.String(), text)
	}
	// 行首禁则同样对体检生效：TextLines 数与 WrapLines 一致。
	if got, want := TextLines(text, 12, 100), len(lines); got != want {
		t.Fatalf("TextLines = %d, WrapLines gives %d", got, want)
	}
}
