package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/kit"
)

// `wf kit` 子命令组：自定义控件集（PS 画笔模式的命令行版）。
//
// 分成两半：
//   - list / show / export / import / delete 只碰全局控件集目录，**离线可用**，
//     不需要 GUI 也不需要 --file；
//   - save / stamp 要读文档（提取节点 / 放置节点），因此走正常会话（Live 或
//     `--file --headless`）。

// kitNeedsSession 报告这次 `wf kit ...` 是否必须连上文档。
func kitNeedsSession(rest []string) bool {
	for _, arg := range rest {
		switch arg {
		case "save", "stamp":
			return true
		case "--":
			return false
		}
		if !strings.HasPrefix(arg, "-") {
			// 第一个位置参数就是子命令。
			return arg == "save" || arg == "stamp"
		}
	}
	return false
}

// kitStore 返回要操作的控件集库（与 Bridge 用同一套目录规则）。
func (a *app) kitStore() *kit.Store { return kit.NewStore(kit.DefaultDir()) }

// runKitOffline 处理不需要文档的 kit 子命令。
func (a *app) runKitOffline() error {
	if len(a.opts.rest) == 0 {
		return usagef("kit 需要子命令：list | show | export | import | delete")
	}
	sub := a.opts.rest[0]
	fs := a.flagSet("kit " + sub)
	force := fs.Bool("force", false, "覆盖已存在的目标文件 / 控件集")
	fs.BoolVar(force, "f", false, "覆盖（同 --force）")
	if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
		return usagef("kit %s: %v", sub, err)
	}
	store := a.kitStore()

	switch sub {
	case "list":
		list, err := store.List()
		if err != nil {
			return err
		}
		if list == nil {
			list = []kit.KitSummary{}
		}
		return a.printJSON(map[string]any{
			"dir":   store.Dir(),
			"count": len(list),
			"kits":  list,
		})

	case "show":
		if fs.NArg() < 1 {
			return usagef("kit show 需要 <kit_id> [stencil_id]")
		}
		k, err := store.Get(fs.Arg(0))
		if err != nil {
			return err
		}
		if fs.NArg() >= 2 {
			for _, it := range k.Items {
				if it.ID == fs.Arg(1) {
					return a.printJSON(it)
				}
			}
			return fmt.Errorf("kit: no stencil %q in kit %q", fs.Arg(1), k.ID)
		}
		return a.printJSON(k)

	case "export":
		if fs.NArg() != 2 {
			return usagef("kit export 需要 <kit_id> <out" + kit.Ext + ">")
		}
		dest := fs.Arg(1)
		if err := store.Export(fs.Arg(0), dest, *force); err != nil {
			return err
		}
		info, statErr := os.Stat(dest)
		var size int64
		if statErr == nil {
			size = info.Size()
		}
		return a.printJSON(map[string]any{"kit_id": fs.Arg(0), "path": dest, "bytes": size})

	case "import":
		if fs.NArg() != 1 {
			return usagef("kit import 需要 <in" + kit.Ext + ">")
		}
		k, err := store.Import(fs.Arg(0), *force)
		if err != nil {
			if errors.Is(err, kit.ErrKitExists) {
				return fmt.Errorf("kit: 控件集 %q 已存在（要覆盖请加 --force）", k.ID)
			}
			return err
		}
		return a.printJSON(map[string]any{
			"kit_id": k.ID, "name": k.Name, "count": len(k.Items), "dir": store.Dir(),
		})

	case "delete":
		if fs.NArg() < 1 {
			return usagef("kit delete 需要 <kit_id> [stencil_id]")
		}
		kitID := fs.Arg(0)
		if fs.NArg() >= 2 {
			if err := store.DeleteStencil(kitID, fs.Arg(1)); err != nil {
				return err
			}
			return a.printJSON(map[string]any{"kit_id": kitID, "stencil_id": fs.Arg(1), "deleted": "stencil"})
		}
		if err := store.DeleteKit(kitID); err != nil {
			return err
		}
		return a.printJSON(map[string]any{"kit_id": kitID, "deleted": "kit"})

	default:
		return usagef("未知的 kit 子命令 %q（可用：list show export import delete save stamp）", sub)
	}
}

// validateKitSessionArgs 在连 Bridge / 读 --file **之前**先检查必需参数：
// 少写了 --name 或 --nodes 是用法错误（退出码 2），不该表现为"没有在线 GUI"。
func (a *app) validateKitSessionArgs() error {
	sub := ""
	if len(a.opts.rest) > 0 {
		sub = a.opts.rest[0]
	}
	fs := a.flagSet("kit " + sub)
	switch sub {
	case "save":
		nodes := fs.String("nodes", "", "")
		name := fs.String("name", "", "")
		// 其余参数在这里也要声明，否则标准库 flag 会因为"未定义的 flag"报错。
		for _, f := range []string{"page", "kit", "kit-name", "desc", "tags"} {
			fs.String(f, "", "")
		}
		if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
			return usagef("kit save: %v", err)
		}
		if strings.TrimSpace(*name) == "" {
			return usagef("kit save 需要 --name")
		}
		if len(splitComma(*nodes)) == 0 {
			return usagef("kit save 需要 --nodes（节点 ID，逗号分隔）")
		}
	case "stamp":
		stencil := fs.String("stencil", "", "")
		for _, f := range []string{"page", "kit", "parent"} {
			fs.String(f, "", "")
		}
		fs.Float64("x", 0, "")
		fs.Float64("y", 0, "")
		if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
			return usagef("kit stamp: %v", err)
		}
		if strings.TrimSpace(*stencil) == "" {
			return usagef("kit stamp 需要 --stencil")
		}
	}
	return nil
}

// runKitSession 处理需要文档的两个子命令。
func (a *app) runKitSession(sess *session) error {
	sub := ""
	if len(a.opts.rest) > 0 {
		sub = a.opts.rest[0]
	}
	switch sub {
	case "save":
		fs := a.flagSet("kit save")
		page := fs.String("page", "", "来源页面（单页文档可省略）")
		nodes := fs.String("nodes", "", "要提取的节点 ID，逗号分隔（含其子树）")
		name := fs.String("name", "", "控件名称（必填）")
		kitID := fs.String("kit", kit.DefaultKitID, "要写入的控件集 ID")
		kitName := fs.String("kit-name", "", "控件集显示名（新建时用）")
		desc := fs.String("desc", "", "用途说明")
		tags := fs.String("tags", "", "标签，逗号分隔")
		if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
			return usagef("kit save: %v", err)
		}
		if strings.TrimSpace(*name) == "" {
			return usagef("kit save 需要 --name")
		}
		ids := splitComma(*nodes)
		if len(ids) == 0 {
			return usagef("kit save 需要 --nodes（节点 ID，逗号分隔）")
		}
		var out map[string]any
		if err := sess.call(bridge.MethodKitSave, bridge.KitSaveParams{
			KitID: *kitID, KitName: *kitName, Page: *page, NodeIDs: ids,
			Name: *name, Description: *desc, Tags: splitComma(*tags),
		}, &out); err != nil {
			return err
		}
		return a.printJSON(out)

	case "stamp":
		fs := a.flagSet("kit stamp")
		page := fs.String("page", "", "目标页面（单页文档可省略）")
		kitID := fs.String("kit", "", "控件集 ID（省略则全库查找）")
		stencil := fs.String("stencil", "", "控件 ID（必填）")
		x := fs.Float64("x", 0, "落点 X（省略则自动找空位）")
		y := fs.Float64("y", 0, "落点 Y")
		parent := fs.String("parent", "", "父容器 ID（省略用页面根）")
		if err := parseFlags(fs, a.opts.rest[1:]); err != nil {
			return usagef("kit stamp: %v", err)
		}
		if strings.TrimSpace(*stencil) == "" {
			return usagef("kit stamp 需要 --stencil")
		}
		var out bridge.KitStampResult
		if err := sess.call(bridge.MethodKitStamp, bridge.KitStampParams{
			Page: *page, KitID: *kitID, StencilID: *stencil,
			X: *x, Y: *y, ParentID: *parent,
		}, &out); err != nil {
			return err
		}
		if err := autosave(sess, a); err != nil {
			return err
		}
		return a.printJSON(out)

	default:
		return usagef("未知的 kit 子命令 %q", sub)
	}
}

// splitComma 把 "a, b ,c" 拆成去空白、去空的列表。
func splitComma(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// autosave 在无头模式下把改动写回磁盘（Live 模式由 GUI 自己决定何时保存）。
func autosave(sess *session, a *app) error {
	if sess.mode != ModeHeadless {
		return nil
	}
	if err := sess.call(bridge.MethodSave, bridge.SaveParams{}, nil); err != nil {
		return fmt.Errorf("saved changes could not be written: %w", err)
	}
	_ = a
	return nil
}

// kitPathHint 是给"忘了写后缀"的用户的提示（导出/导入共用）。
func kitPathHint(path string) string {
	if strings.HasSuffix(strings.ToLower(path), kit.Ext) {
		return path
	}
	return filepath.Clean(path) + kit.Ext
}
