// Command wishframe 启动愿型（Wishframe）的原生 GUI：三栏线框工作区。
//
// 用法：
//
//	go run ./cmd/wishframe                                  # 空白 main_window
//	go run ./cmd/wishframe testdata/sample.wishframe.json   # 直接打开原型
//
// 不传参数时打开一份 1280x800 的空白 main_window 文档；传入路径时从磁盘加载
// 该 *.wishframe.json（与 CLI、智能体共用同一套存储与命令总线实现）。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/gui"
)

func main() {
	path, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	app, err := gui.NewApp(path)
	if err != nil {
		log.Fatalf("wishframe: %v", err)
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     app.Title(),
			Width:     gui.AppWindowWidth,
			Height:    gui.AppWindowHeight,
			MinWidth:  gui.AppWindowMinW,
			MinHeight: gui.AppWindowMinH,
			StateKey:  "wishframe",
			Content:   ui.View(app.View),
		})
		// 文件名与未保存标记跟着文档状态走，原生标题栏始终说实话。
		app.OnTitle(win.SetTitle)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatalf("wishframe: %v", err)
	}
}

// parseArgs 解析可选的位置参数：一个 *.wishframe.json 路径。
func parseArgs(args []string) (string, error) {
	switch len(args) {
	case 0:
		return "", nil
	case 1:
		arg := args[0]
		if strings.HasPrefix(arg, "-") {
			return "", usageError(arg)
		}
		return filepath.Clean(arg), nil
	default:
		return "", usageError(strings.Join(args, " "))
	}
}

func usageError(arg string) error {
	return fmt.Errorf("wishframe: 无法识别的参数 %q\n用法: wishframe [file.wishframe.json]", arg)
}
