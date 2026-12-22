// Command wishframe 启动愿型（Wishframe）的原生 GUI：三栏线框工作区，
// 同时在 127.0.0.1 上开启面向智能体的本地 Bridge。
//
// 用法：
//
//	go run ./cmd/wishframe                                  # 空白 main_window
//	go run ./cmd/wishframe testdata/sample.wishframe.json   # 直接打开原型
//	go run ./cmd/wishframe --no-bridge                      # 只开 GUI，不开 Bridge
//
// 启动成功后会在原型文件所在目录（未打开文件时是当前工作目录）写入
// .wf-bridge.json（权限 0600），`wf` CLI 与其它终端 Agent 据此连上来读写同一份文档。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/gui"
)

// buildVersion 由发布流水线注入（tag 去掉 v 前缀）：
//
//	go build -ldflags "-X main.buildVersion=0.5.0" ./cmd/wishframe
//
// 空值表示用 internal/bridge 里的默认版本号；bridge.ping 与发现文件都读它。
var buildVersion string

func main() {
	bridge.SetVersion(buildVersion)
	opts, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if opts.showVersion {
		// 一行版本号，与 wf version / bridge.ping 同源。
		fmt.Println(bridge.Version())
		return
	}
	if opts.help {
		fmt.Print(usage)
		return
	}

	// U-105：文件不存在或损坏时不再直接退出，而是以空白文档启动并把原因
	// 留在状态栏——用户至少还能新建、打开正确的文件。
	app := gui.NewAppWithLoad(opts.path)

	var srv *bridge.Server
	// win / ready 用于处理文件关联的冷启动竞态：macOS 会在 WhenReady **之前**
	// 发 OnOpenFile（双击 .wfp 启动时就是这样）。窗口没建好之前先把路径暂存，
	// 就绪后立刻补上打开动作。
	var win *mygo.Window
	var ready bool
	var pendingPath string

	// openedFromCLI 记录"命令行已经打开过的那份文件"：OnOpenFile 对同一个文件
	// 的重复通知不该再加载一次（会平白重置视图与脏标记）。
	openedFromCLI := opts.path

	mygo.App.OnOpenFile(func(path string) {
		if !ready || win == nil {
			pendingPath = path
			return
		}
		if gui.SameDocumentPath(path, app.Controller().Path()) {
			// 已经打开的那份：只把窗口提到前面。
			win.Focus()
			return
		}
		app.OpenExternalFile(path)
		win.Focus()
	})

	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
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
		// 窗口已就绪：补上冷启动期间收到的文件（双击 .wfp 启动）。
		ready = true
		if pendingPath != "" {
			if !gui.SameDocumentPath(pendingPath, openedFromCLI) {
				app.OpenExternalFile(pendingPath)
			}
			pendingPath = ""
		}
		// 原生打开/另存为对话框（U-102）：不注入时 App 会退回手动输入路径。
		open, save := gui.NativeFilePicker(win)
		app.SetFilePicker(open, save)

		// 关窗前把关：有未保存改动就先弹确认，用户确认/保存成功后才真正关闭。
		win.OnClose(func(e *mygo.CloseEvent) {
			if app.RequestClose(func() { win.Close() }) {
				return
			}
			e.PreventDefault()
		})

		if opts.noBridge {
			log.Printf("wishframe: bridge disabled (--no-bridge)")
			return
		}
		started, startErr := bridge.Start(gui.BridgeBackend{Controller: app.Controller()}, bridgeDir(app))
		if startErr != nil {
			// Bridge 起不来不该拖垮 GUI：人照样能画，只是智能体暂时连不上。
			// 失败原因要留到界面上（C-203），不能只写日志。
			log.Printf("wishframe: bridge unavailable: %v", startErr)
			app.SetBridgeError(startErr)
			return
		}
		started.OnActivity(app.NoteBridgeActivity)
		app.AttachBridge(started.Discovery(), started.DiscoveryPath())
		// 另存为换目录时由 Server 自己迁移发现文件（C-209）。
		app.SetDiscoveryRelocator(started.RelocateDiscovery)
		srv = started
		log.Printf("wishframe: bridge on %s · discovery %s", started.Addr(), started.DiscoveryPath())
	})

	runErr := mygo.App.Run()

	// 退出时删掉发现文件，别给 CLI 留一个指向死端口的残骸。
	if srv != nil {
		if err := srv.Close(); err != nil {
			log.Printf("wishframe: bridge close: %v", err)
		}
	}
	if runErr != nil {
		log.Fatalf("wishframe: %v", runErr)
	}
}

// options 是命令行选项。
type options struct {
	path        string
	noBridge    bool
	help        bool
	showVersion bool
}

const usage = `用法: wishframe [--no-bridge] [--version] [file.wishframe.json]

  file.wishframe.json  从磁盘加载的原型文件（省略则打开空白 main_window）
  --no-bridge          不启动本地 Bridge（智能体将无法实时连接）
  -v, --version        打印版本号（一行，与 wf version 同源）
  -h, --help           显示本帮助

Bridge 只监听 127.0.0.1 的随机端口，并把地址与随机 token 写进
.wf-bridge.json（权限 0600），供 wf CLI 与其它终端 Agent 连接。
`

// parseArgs 解析全局选项与可选的位置参数。
func parseArgs(args []string) (options, error) {
	var opts options
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--no-bridge" || arg == "-no-bridge":
			opts.noBridge = true
		case arg == "-h" || arg == "--help" || arg == "-help":
			opts.help = true
		case arg == "-v" || arg == "--version" || arg == "-version":
			opts.showVersion = true
		case arg == "--":
			continue
		case strings.HasPrefix(arg, "-"):
			return options{}, usageError(arg)
		case opts.path != "":
			return options{}, usageError(strings.Join(args, " "))
		default:
			opts.path = filepath.Clean(arg)
		}
	}
	return opts, nil
}

// bridgeDir 决定发现文件落在哪：优先跟随已打开文件，其次是当前工作目录。
func bridgeDir(app *gui.App) string {
	if path := app.Controller().Path(); path != "" {
		return filepath.Dir(path)
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func usageError(arg string) error {
	return fmt.Errorf("wishframe: 无法识别的参数 %q\n%s", arg, usage)
}
