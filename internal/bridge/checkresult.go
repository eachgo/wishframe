package bridge

import (
	"encoding/json"
	"fmt"

	"github.com/eachgo/wishframe/internal/document"
)

// CheckResult 把 doc.check 的返回归约成确定的形状：
//
//   - 单页请求（page 明确、没要 --all/--pages）且服务器确实只回了一页 → 单页
//     CheckReport（保持既有输出结构与退出码语义）；
//   - 其余情况 → 按页分组的 CheckSet，即使只有一页也不拆，调用方不必猜。
//
// 归约建立在 document.CheckSet 的宽容解码上（单页 CheckReport 会被包成一页的
// 集合），因此这里只看"解出来有几页"，不看客户端当初请求了什么——避免"客户端
// 按参数挑结构、服务端按文档挑结构"两边错位时静默输出空报告。
//
// single 表示调用方是否只要一页（请求里带了具体页面）。多页请求即使服务端只
// 回了一页，也保持 CheckSet 形状，免得调用方在两种形状之间分支。
func CheckResult(raw json.RawMessage, single bool) (any, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("doc.check 没有返回内容")
	}
	var set document.CheckSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, err
	}
	if set.Pages == nil {
		set.Pages = []document.CheckReport{}
	}
	if single && len(set.Pages) == 1 {
		return set.Pages[0], nil
	}
	return set, nil
}
