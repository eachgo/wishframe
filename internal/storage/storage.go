// Package storage 抽象愿型（Wishframe）文档的物理持久化。
//
// 文档内核只认逻辑结构（document.Document），不感知物理形态：同一份内核既可
// 存成单文件 JSON（*.wishframe.json，可直接 git diff），也可在 M3 扩展出 ZIP
// 归档（*.wishframe）。所有实现都必须保证"读出来就一定能通过 Validate()"。
package storage

import (
	"github.com/eachgo/wishframe/internal/document"
)

// Store 是文档持久化的最小接口。
type Store interface {
	// Load 从 path 读取文档。实现必须对读到的内容执行 document.Validate()。
	Load(path string) (*document.Document, error)
	// Save 把文档写入 path，并在写入前执行 document.Validate()。
	// 实现必须是原子的：失败时不得留下半截文件或临时文件。
	Save(path string, doc *document.Document) error
}
