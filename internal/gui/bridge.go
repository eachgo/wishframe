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

// FilePath 返回当前文档的落地路径，未保存时为空。
func (b BridgeBackend) FilePath() string { return b.Controller.Path() }

// Save 把当前文档写到 path；path 为空时写回当前文件。
// 成功后 GUI 的当前路径与脏标记都会跟着更新（由 WriteTo 统一处理）。
func (b BridgeBackend) Save(path string) error {
	if path == "" {
		return b.Controller.Save()
	}
	return b.Controller.SaveAs(path)
}

// Bus 返回命令总线（显式写出以便查看接口实现，避免依赖方法提升）。
func (b BridgeBackend) Bus() *command.Bus { return b.Controller.Bus() }
