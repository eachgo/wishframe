package bridge

import (
	"encoding/json"
	"fmt"

	"github.com/eachgo/wishframe/internal/document"
)

// CheckResult 把 doc.check 的返回解成按页分组的报告。
//
// 当前 Bridge 只会回 CheckSet，但**旧版 Bridge** 在单页请求时会回单页
// CheckReport。document.CheckSet 的 UnmarshalJSON 对两种形态都成立（单页报告
// 会被包成一页的集合），因此这里不按调用方的参数去猜，而是看解出来是什么——
// 客户端与服务端版本错位时也不会解出一份空报告。
func CheckResult(raw json.RawMessage) (document.CheckSet, error) {
	if len(raw) == 0 {
		return document.CheckSet{}, fmt.Errorf("doc.check 没有返回内容")
	}
	var set document.CheckSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return document.CheckSet{}, err
	}
	if set.Pages == nil {
		set.Pages = []document.CheckReport{}
	}
	return set, nil
}
