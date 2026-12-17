package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// `wf new <path>`：不连 GUI、不需要既有文件，直接写出一份干净的原型。
//
// 用途是给智能体一个"从零开始"的入口：先 new，再 pack/编辑，或直接交给 GUI 打开。

// newOptions 是 wf new 的参数。
type newOptions struct {
	path     string
	title    string
	page     string
	viewport document.Viewport
	layout   document.Layout
}

// runNew 实现 `wf new <path> [--title T] [--page NAME] [--viewport WxH] [--layout MODE]`。
func (a *app) runNew() error {
	fs := a.flagSet("new")
	title := fs.String("title", "", "文档标题（默认取文件名）")
	page := fs.String("page", document.DefaultPageName, "首页名称")
	viewport := fs.String("viewport", "1280x800", "首页视口尺寸，形如 1280x800")
	layout := fs.String("layout", string(document.LayoutFree), "首页根容器排布：free | column | row | grid")
	if err := parseFlags(fs, a.opts.rest); err != nil {
		return usagef("new: %v", err)
	}
	if fs.NArg() != 1 {
		return usagef("new 需要且只需要一个参数：<path>（.wfp / .wishframe / .wishframe.json）")
	}

	opts := newOptions{path: fs.Arg(0), page: *page, title: *title}
	vp, err := parseViewport(*viewport)
	if err != nil {
		return err
	}
	opts.viewport = vp
	mode := document.LayoutMode(strings.TrimSpace(*layout))
	if !mode.Valid() {
		return usagef("new: --layout 只接受 free / column / row / grid，收到 %q", *layout)
	}
	opts.layout = document.Layout{Mode: mode}
	if strings.TrimSpace(opts.page) == "" {
		return usagef("new: --page 不能为空")
	}

	doc, err := buildNewDocument(opts)
	if err != nil {
		return err
	}
	path := opts.path
	if err := storage.OpenStore(path).Save(path, doc); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	format := "json"
	if storage.IsArchivePath(path) {
		format = "zip"
	}
	return a.printJSON(packResult{
		Target:     path,
		Format:     format,
		Revision:   doc.Revision,
		Pages:      len(doc.Pages),
		Bytes:      info.Size(),
		PageID:     doc.Pages[0].ID,
		RootNodeID: doc.Pages[0].Root.ID,
	})
}

// buildNewDocument 按选项造一份干净的文档（纯 Go，不碰磁盘）。
func buildNewDocument(opts newOptions) (*document.Document, error) {
	title := strings.TrimSpace(opts.title)
	if title == "" {
		base := filepath.Base(opts.path)
		base = strings.TrimSuffix(base, storage.ExtJSON)
		base = strings.TrimSuffix(base, filepath.Ext(base))
		title = base
	}
	if title == "" {
		title = "Untitled Wishframe"
	}

	doc := document.NewDocument(title)
	rootKind := document.KindContainer
	doc.Pages = []document.Page{{
		ID:       document.PageIDPrefix + "0001",
		Name:     opts.page,
		Viewport: opts.viewport,
		Root: &document.Node{
			ID:     document.NodeIDPrefix + "0001",
			Name:   opts.page + "_root",
			Kind:   rootKind,
			Rect:   document.Rect{W: opts.viewport.W, H: opts.viewport.H},
			Layout: opts.layout.Clone(),
		},
	}}
	if err := doc.Validate(); err != nil {
		return nil, fmt.Errorf("new: 生成的文档不合法：%w", err)
	}
	return doc, nil
}

// parseViewport 解析 "1280x800"（也接受 1280*800 与 1280×800）。
func parseViewport(raw string) (document.Viewport, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, sep := range []string{"×", "*"} {
		s = strings.ReplaceAll(s, sep, "x")
	}
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return document.Viewport{}, usagef("--viewport 需要形如 1280x800，收到 %q", raw)
	}
	w, errW := parsePositive(parts[0])
	h, errH := parsePositive(parts[1])
	if errW != nil || errH != nil {
		return document.Viewport{}, usagef("--viewport 需要两个正数，收到 %q", raw)
	}
	return document.Viewport{W: w, H: h}, nil
}

// parsePositive 解析正数（尺寸不允许 0 或负数或 NaN）。
func parsePositive(raw string) (float64, error) {
	var v float64
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%g", &v); err != nil {
		return 0, err
	}
	if v <= 0 {
		return 0, fmt.Errorf("not positive: %q", raw)
	}
	return v, nil
}
