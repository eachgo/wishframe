package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eachgo/wishframe/internal/storage"
)

// TestHumanErrorHidesInternals 给用户看的报错里不许出现临时文件名与英文 JSON 原文
// （U-103 / P-101 / U-104）。
func TestHumanErrorHidesInternals(t *testing.T) {
	// 1. 写盘失败：底层 PathError 里带着 ".x.wfp.zip-18374" 这种临时名。
	dir := t.TempDir()
	store := storage.NewZipStore()
	if err := store.Save(filepath.Join(dir, "ok.wfp"), NewDefaultDocument()); err != nil {
		t.Fatal(err)
	}
	// 目标是一个目录：写盘必然失败。
	target := filepath.Join(dir, "adir.wfp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	err := store.Save(target, NewDefaultDocument())
	if err == nil {
		t.Fatal("saving onto a directory should fail")
	}
	msg := humanError(err)
	if tempSegment.MatchString(msg) {
		t.Fatalf("human message leaks a temp file name: %q", msg)
	}
	if strings.Contains(msg, ".zip-") || strings.Contains(msg, ".tmp-") {
		t.Fatalf("human message leaks a temp suffix: %q", msg)
	}

	// 2. JSON 解析失败：不许把 encoding/json 的英文原文贴出来。
	cases := []struct {
		name    string
		content string
		wantSub string
		noSub   string
	}{
		{"truncated", `{"schema_version":"0.1","pages":[`,
			"断了", "unexpected"},
		{"not json", "this is not json at all",
			"JSON 语法错误", "invalid character"},
		{"empty", "",
			"空的", "EOF"},
		{"trailing", `{"schema_version":"0.1","pages":[],"annotations":[]} {"x":1}`,
			"多余内容", "trailing data"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "broken.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, loadErr := storage.NewJSONFileStore().Load(path)
			if loadErr == nil {
				t.Fatal("loading a broken file must fail")
			}
			msg := humanError(loadErr)
			if !strings.Contains(msg, tc.wantSub) {
				t.Fatalf("message = %q, want %q", msg, tc.wantSub)
			}
			if strings.Contains(msg, tc.noSub) {
				t.Fatalf("message = %q leaks %q", msg, tc.noSub)
			}
			// 每条都要带明确的下一步（做法写在这几个说法里）。
			next := []string{"备份", "确认选对", "重新打开", "修好", "删掉"}
			hasNext := false
			for _, want := range next {
				if strings.Contains(msg, want) {
					hasNext = true
				}
			}
			if !hasNext {
				t.Fatalf("message = %q has no next step", msg)
			}
			// 文件名要留着，用户要知道是哪个文件坏了。
			if !strings.Contains(msg, "broken.json") {
				t.Fatalf("message = %q lost the file name", msg)
			}
		})
	}
}

// TestHumanErrorValidation 文档校验失败翻成"哪里不对"。
func TestHumanErrorValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	content := `{"schema_version":"0.1","pages":[{"id":"p","name":"page",
		"viewport":{"w":100,"h":100},
		"root":{"id":"n1","name":"r","kind":"text","rect":{"x":0,"y":0,"w":1,"h":1},
		        "children":[{"id":"n2","name":"r","kind":"text","rect":{"x":0,"y":0,"w":1,"h":1}}]}}],
		"annotations":[]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := storage.NewJSONFileStore().Load(path)
	if err == nil {
		t.Fatal("a document with duplicate node names must not load")
	}
	msg := humanError(err)
	if !strings.Contains(msg, "已被本页其它部件占用") {
		t.Fatalf("message = %q, want it to name the duplicate", msg)
	}
	if strings.Contains(msg, "duplicate node name") || strings.Contains(msg, "invalid document") {
		t.Fatalf("message = %q leaks machine text", msg)
	}
}

// TestHumanErrorTempScrubber 兜底：认不出的错误也不能带临时文件名。
func TestHumanErrorTempScrubber(t *testing.T) {
	err := fmt.Errorf("storage: replace C:/x/proto.wfp: " +
		"rename C:/x/.proto.wfp.zip-18374 C:/x/proto.wfp: Access is denied")
	msg := humanError(err)
	if strings.Contains(msg, "18374") || strings.Contains(msg, ".zip-") {
		t.Fatalf("temp file name survived: %q", msg)
	}
	if !strings.Contains(msg, "proto.wfp") {
		t.Fatalf("the real target disappeared: %q", msg)
	}

	// 包不完整 / 不是压缩包：给出下一步而不是英文原文。
	for _, raw := range []string{
		"storage: archive /x/a.wfp has no manifest.json",
		"storage: archive /x/a.wfp is missing pages/p_main.json",
		"zip: not a valid zip file",
	} {
		msg := humanError(errors.New(raw))
		for _, leak := range []string{"manifest", "is missing", "not a valid", "pages/"} {
			if strings.Contains(msg, leak) {
				t.Fatalf("%q → %q leaks %q", raw, msg, leak)
			}
		}
	}
}
