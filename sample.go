// Package wishframe 是模块根包，目前只做一件事：把仓库自带的示例原型
// 编进二进制。
//
// 发行版里的 wishframe.exe 可能被放在任意工作目录下运行，而 testdata/ 不会
// 跟着一起发；「打开示例」若依赖相对路径就必然打不开（U-101 / C-113）。
// go:embed 只能嵌入本目录及以下的文件，示例又必须留在 testdata/ 供 CLI 测试
// 与文档引用，所以内嵌点放在模块根。
package wishframe

import _ "embed"

//go:embed testdata/sample.wishframe.json
var sampleDocument []byte

// SampleDocument 返回内置示例原型（单文件 JSON 形态）的原始字节。
// 调用方自己负责解码；返回的是共享切片，调用方不得修改。
func SampleDocument() []byte { return sampleDocument }

// SampleLabel 是内置示例在界面与错误信息里的名字。
const SampleLabel = "内置示例"
