package document

import (
	"strings"
	"testing"
)

// TestCaptionBandNeverCutsText 极矮卡片不再画"穿在标题字中间"的分隔线（V-205）：
// 要么有装得下一行字的标题带，要么干脆没有带（渲染层改成内嵌标题）。
func TestCaptionBandNeverCutsText(t *testing.T) {
	for h := 8.0; h <= 200; h += 1 {
		n := &Node{ID: "n", Name: "n", Kind: KindCard,
			Rect:  Rect{W: 200, H: h},
			Props: &NodeProps{Label: "标题"}}
		bar := CaptionHeight(n)
		if bar == 0 {
			continue
		}
		// 有带就必须装得下一行 13px 字（上下各留 2px）。
		if bar < 17 {
			t.Fatalf("h=%.0f: caption band %.1f is too short for a 13px line", h, bar)
		}
		// 并且不能吃掉大半张卡片。
		if bar > h*0.6+0.5 {
			t.Fatalf("h=%.0f: caption band %.1f leaves no body", h, bar)
		}
	}
	// 20px 高的卡片：0.3*h=6 < 18，应当没有标题带（而不是切字的一条线）。
	short := &Node{ID: "n", Name: "n", Kind: KindCard, Rect: Rect{W: 100, H: 20},
		Props: &NodeProps{Label: "标题"}}
	if got := CaptionHeight(short); got != 0 {
		t.Fatalf("a 20px card has a %.1f px caption band; it would cut the title", got)
	}
}

// TestWideLatinDetectedAsOverflow 10 个 W 在窄按钮里必须报溢出（V-206）。
func TestWideLatinDetectedAsOverflow(t *testing.T) {
	wide := &Node{ID: "n", Name: "wide", Kind: KindButton, Rect: Rect{W: 60, H: 32},
		Props: &NodeProps{Label: "WWWWWWWWWW"}}
	issues := checkTextOverflow(wide, wide.Rect)
	if len(issues) == 0 {
		t.Fatal("WWWWWWWWWW in a 60px button reported no overflow")
	}
	if !strings.Contains(issues[0].Message, "裁剪") {
		t.Fatalf("message = %q", issues[0].Message)
	}
	narrow := &Node{ID: "n2", Name: "narrow", Kind: KindButton, Rect: Rect{W: 60, H: 32},
		Props: &NodeProps{Label: "iiiiiiiiii"}}
	if got := checkTextOverflow(narrow, narrow.Rect); len(got) != 0 {
		t.Fatalf("iiiiiiiiii in a 60px button reported overflow: %s", got[0].Message)
	}
	// 三档宽度必须真的不同（否则等于没细化）。
	if RuneEmWidth('W') <= RuneEmWidth('a') || RuneEmWidth('a') <= RuneEmWidth('i') {
		t.Fatalf("latin widths collapsed: W=%v a=%v i=%v",
			RuneEmWidth('W'), RuneEmWidth('a'), RuneEmWidth('i'))
	}
}
