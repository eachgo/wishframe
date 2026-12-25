package document

import (
	"bytes"
	"encoding/json"
)

// UnmarshalJSON 严格解码状态：出现未知字段直接报错，并记录缺省字段的"出现
// 标记"，供命令层区分"没写"与"显式写空"（P2-2）。未知字段的校验沿用
// NodeProps 同一口径。
func (s *NodeState) UnmarshalJSON(data []byte) error {
	type alias NodeState
	var tmp alias
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tmp); err != nil {
		if m := unknownFieldPattern.FindStringSubmatch(err.Error()); m != nil {
			return &UnknownPropError{Key: m[1], Known: AllPropKeys()}
		}
		return err
	}
	var probe struct {
		Text    *string  `json:"text"`
		Visible []string `json:"visible"`
		Hidden  []string `json:"hidden"`
	}
	if err := json.Unmarshal(data, &probe); err == nil {
		tmp.textSet = probe.Text != nil
		tmp.visibleSet = probe.Visible != nil
		tmp.hiddenSet = probe.Hidden != nil
	}
	*s = NodeState(tmp)
	return nil
}

// SpecifiesText / SpecifiesVisible / SpecifiesHidden 报告这个状态显式提供了
// 哪些字段（P2-2）。直接构造的 Go 值按"非零即提供"处理：非空切片/非空文案
// 都视为显式给出；只有显式空列表才靠解码标记区分。
func (s NodeState) SpecifiesText() bool    { return s.textSet || s.Text != "" }
func (s NodeState) SpecifiesVisible() bool { return s.visibleSet || len(s.Visible) > 0 }
func (s NodeState) SpecifiesHidden() bool  { return s.hiddenSet || len(s.Hidden) > 0 }
