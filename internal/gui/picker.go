package gui

import (
	"github.com/egoist/mygo"
)

// 原生文件对话框（U-102）。
//
// mygo.Dialog.Open / Save 会一直阻塞到用户关掉弹窗，而且只能在任意协程里调用
// （框架自己派发到主线程），因此 GUI 侧总是把它放进 goroutine，拿到结果再用
// ui.Context.Post 切回来。测试里注入 pickFile 假实现，避免 go test 弹系统窗口。
//
// 没注入实现时（无图形环境、或 batch 脚本里跑）打开/另存为自动退回手动输入
// 路径的弹窗——功能不丢，只是多点两下。

// WishframeFilters 是原生对话框的文件过滤器：默认只看原型文件。
func WishframeFilters() []mygo.FileFilter {
	return []mygo.FileFilter{{
		Name:       "Wishframe 原型（.wfp / .wishframe / .wishframe.json）",
		Extensions: []string{"wfp", "wishframe", "wishframe.json"},
	}}
}

// NativePickOpen 弹出系统的"打开"对话框，返回选中的路径；用户取消返回空串。
func NativePickOpen() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "打开原型文件",
		Message: "选择 .wfp 原型，或既有的 .wishframe / .wishframe.json 文件。",
		Filters: WishframeFilters(),
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// NativePickSave 弹出系统的"另存为"对话框。suggested 是预填路径。
// 用户取消返回空串；返回值可能没有后缀，调用方负责补全。
func NativePickSave(suggested string) (string, error) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "另存为",
		DefaultPath: suggested,
		ButtonLabel: "保存",
		Filters:     WishframeFilters(),
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// NativeFilePicker 打包两个原生对话框，交给 App.SetFilePicker。
func NativeFilePicker() (open func() (string, error), save func(string) (string, error)) {
	return NativePickOpen, NativePickSave
}
