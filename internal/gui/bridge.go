package gui

import (
	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
)

// BridgeBackend 让 Controller 直接充当 bridge.Backend：Bridge 的 HTTP 协程
// 拿到的是同一个命令总线，因此智能体的每一次 tx.apply 都走人类同一套
// 撤销栈、diff 与校验，画布也会被 onBusEvent 自动刷新。
//
// 只有两处需要适配：FilePath 与带路径的 Save——GUI 侧的习惯叫法是
// Path() 与 Save()/SaveAs()，而协议侧统一成 FilePath()/Save(path)。
type BridgeBackend struct {
	*Controller
}

var _ bridge.Backend = BridgeBackend{}

// OwnsSavePath 标记"保存位置由桌面端决定"：实现了它，Bridge 就会拒绝
// 写往别的路径的 doc.save（换路径只能在 GUI 里"另存为"）。
func (b BridgeBackend) OwnsSavePath() bool { return true }

var _ bridge.LiveSaver = BridgeBackend{}

// SnapshotPNG（见 snapshot.go）让 GUI 后端同时是 Bridge 的栅格化能力：
// page.snapshot 的 format=png 只有在线会话才拿得到。
var _ bridge.LiveRasterizer = BridgeBackend{}

// FilePath 返回当前文档的落地路径，未保存时为空。
func (b BridgeBackend) FilePath() string { return b.Controller.Path() }

// Save 把当前文档写到 path；path 为空时写回当前文件。
//
// 换路径的请求在 Handler 层就被拒了（LiveSaver），所以这里只会收到空路径
// 或与当前路径相同的值；函数仍保留 SaveAs 分支，供内部调用与无头后端复用。
func (b BridgeBackend) Save(path string) error {
	if path == "" {
		return b.Controller.Save()
	}
	return b.Controller.SaveAs(path)
}

// Bus 返回命令总线（显式写出以便查看接口实现，避免依赖方法提升）。
func (b BridgeBackend) Bus() *command.Bus { return b.Controller.Bus() }
