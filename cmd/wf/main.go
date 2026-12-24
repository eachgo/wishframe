// Command wf 是愿型（Wishframe）的命令行工具，面向终端里的 Coding Agent。
//
// 默认模式：找到正在运行的 wishframe GUI，通过本地 Bridge 实时读写同一份文档
// （人类画布会立刻热更新，智能体的改动可以用 Ctrl+Z 撤回）。
// 无头模式：`wf --file <path> --headless ...` 直接在磁盘上的原型文件上执行，
// 事务成功后原子写回。
//
// 所有输都是紧凑 JSON，错误走 stderr 并返回非零退出码。
//
//	go run ./cmd/wf summary
//	go run ./cmd/wf --file testdata/sample.wishframe.json --headless tree
package main

import (
	"os"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/cli"
)

// buildVersion 由发布流水线注入（tag 去掉 v 前缀）：
//
//	go build -ldflags "-X main.buildVersion=0.6.0" ./cmd/wf
//
// 空值表示用 internal/bridge 里的默认版本号。
var buildVersion string

func main() {
	bridge.SetVersion(buildVersion)
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
