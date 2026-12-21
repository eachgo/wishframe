package document

import (
	"strings"
	"testing"
)

// TestValidatePageID 页面 ID 的规则只定义一处：非空、无控制字符、不以点开头、
// 无路径/保留字符。写进归档的条目名也来自它，所以读写必须共用同一份判断。
func TestValidatePageID(t *testing.T) {
	ok := []string{"p_main", "p_0001", "P-1", "工单台"}
	for _, id := range ok {
		if err := ValidatePageID(id); err != nil {
			t.Fatalf("ValidatePageID(%q) = %v, want nil", id, err)
		}
	}
	bad := []string{
		"", "a/b", `a\b`, "a:b", "a*b", "a?b", `a"b`, "a<b", "a>b", "a|b",
		".hidden", "a\x00b", "a\tb", "a\nb", "a\x1fb", "a\x7fb",
	}
	for _, id := range bad {
		if err := ValidatePageID(id); err == nil {
			t.Fatalf("ValidatePageID(%q) = nil, want an error", id)
		}
	}
}

// TestDocumentValidateRejectsBadPageID 校验层用的是同一份规则。
func TestDocumentValidateRejectsBadPageID(t *testing.T) {
	doc := NewDocument("t")
	doc.Pages = []Page{{
		ID: "p_a\x00b", Name: "a", Viewport: Viewport{W: 100, H: 100},
		Root: &Node{ID: "n_1", Name: "root", Kind: KindContainer, Rect: Rect{W: 100, H: 100}},
	}}
	err := doc.Validate()
	if err == nil || !strings.Contains(err.Error(), "control character") {
		t.Fatalf("Validate() = %v, want a control-character error", err)
	}
}
