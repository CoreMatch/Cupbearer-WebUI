package models

// Message 是面向用户的结构化文案：前端按 code 查字典并用 params 插值，
// 未登记时回退 text（中文原文，调试与兜底两用）。code 为 snake_case，
// 命名与 MC-Contract docs/api/error-codes.md 风格一致。
type Message struct {
	// Code 是稳定的机器键（snake_case，按子系统前缀分组）。
	Code string `json:"code"`
	// Params 是字典插值参数（只放展示所需的标量或列表）。
	Params map[string]any `json:"params,omitempty"`
	// Text 是中文原文回退（与 code 对应同一模板，参数已代入）。
	Text string `json:"text,omitempty"`
}

// Msg 构造一个结构化文案。
func Msg(code string, text string, params map[string]any) Message {
	return Message{Code: code, Params: params, Text: text}
}

// Plain 构造一个未登记字典键的纯回退文案（原文照抄，前端直接显示 text）。
func Plain(text string) Message {
	return Message{Text: text}
}

// Ref 返回指针形态（配合 omitempty 的可选 Message 字段）；空文案返回 nil。
func (m Message) Ref() *Message {
	if m.Code == "" && m.Text == "" {
		return nil
	}
	return &m
}

// Text 是空安全取值：nil 指针返回空串。
func MessageText(m *Message) string {
	if m == nil {
		return ""
	}
	return m.Text
}
