// Package document 是愿型（Wishframe）的文档内核。
//
// 它定义语义文档模型（Document / Page / Node / Annotation）、由几何推导的
// 方位标签，以及跨修订号的差异计算（diff）。文档内核只描述数据与纯函数，
// 不做任何持久化或界面渲染：所有修改都必须经由 internal/command 的
// 统一命令总线提交，以保证 GUI 与智能体共享同一套原子事务与撤销历史。
//
// 本包遵守仓库约定：显式结构体 + JSON tag，不使用 map[string]any 承载文档数据。
package document
