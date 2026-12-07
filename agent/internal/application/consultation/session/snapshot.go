// Package session 定义咨询流程使用的会话快照及存储合同。
// 本文件保存会话 JSON 的原始字段，领域含义和资料更新规则由消费方负责。
package session

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SessionState 保存会话标识和原始 JSON 字段。
// 字段值以 JSON 原文保留，包含尚未迁移的嵌套字段。调用方持有会话锁后修改工作副本。
type SessionState struct {
	SessionID string
	fields    map[string]json.RawMessage
}

// NewSession 按旧版新会话的 JSON 默认值创建工作快照。
func NewSession(id string) *SessionState {
	return &SessionState{SessionID: id, fields: map[string]json.RawMessage{
		"active_focus":        json.RawMessage(`{}`),
		"Profile":             json.RawMessage(`{}`),
		"BaziResult":          json.RawMessage(`null`),
		"QimenResult":         json.RawMessage(`null`),
		"ZiWeiResult":         json.RawMessage(`null`),
		"ConversationStage":   json.RawMessage(`"collecting"`),
		"ConversationSummary": json.RawMessage(`""`),
		"LastUserQuestion":    json.RawMessage(`""`),
		"NeedsQimen":          json.RawMessage(`false`),
		"Subject":             json.RawMessage(`""`),
		"routing":             json.RawMessage(`{}`),
		"last_input":          json.RawMessage(`{}`),
		"execution":           json.RawMessage(`{"turn_context":{},"gate":{"admitted":false}}`),
		"domain_states":       json.RawMessage(`{"bazi":{},"qimen":{},"ziwei":{}}`),
		"manager_context":     json.RawMessage(`{}`),
		"domain_contexts":     json.RawMessage(`{"bazi":{},"qimen":{},"ziwei":{}}`),
	}}
}

// Field 返回指定字段的独立 JSON 副本；字段不存在时返回 false。
func (s *SessionState) Field(name string) (json.RawMessage, bool) {
	if s == nil {
		return nil, false
	}
	value, ok := s.fields[name]
	return append(json.RawMessage(nil), value...), ok
}

// SetField 设置一个完整 JSON 字段值；会话 ID 应通过 SessionID 设置。
func (s *SessionState) SetField(name string, value json.RawMessage) error {
	if strings.EqualFold(name, "SessionID") {
		return fmt.Errorf("session ID must be set through SessionID")
	}
	if !json.Valid(value) {
		return fmt.Errorf("invalid JSON field %q", name)
	}
	if s.fields == nil {
		s.fields = make(map[string]json.RawMessage)
	}
	s.fields[name] = append(json.RawMessage(nil), value...)
	return nil
}

// DeleteField 移除指定字段，调用方负责判断该字段是否允许省略。
func (s *SessionState) DeleteField(name string) {
	delete(s.fields, name)
}

// Clone 返回独立工作副本，nil 接收者返回 nil。
func (s *SessionState) Clone() *SessionState {
	if s == nil {
		return nil
	}
	copy := &SessionState{SessionID: s.SessionID, fields: make(map[string]json.RawMessage, len(s.fields))}
	for name, value := range s.fields {
		copy.fields[name] = append(json.RawMessage(nil), value...)
	}
	return copy
}

// UnmarshalJSON 从旧格式会话读取所有字段，包括未知字段。
func (s *SessionState) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("session snapshot must be a JSON object")
	}
	var identity struct{ SessionID string }
	if err := json.Unmarshal(data, &identity); err != nil {
		return err
	}
	for key := range fields {
		if strings.EqualFold(key, "SessionID") {
			delete(fields, key)
		}
	}
	s.SessionID = identity.SessionID
	s.fields = fields
	return nil
}

// MarshalJSON 按旧格式输出会话 ID 和原始字段。
func (s *SessionState) MarshalJSON() ([]byte, error) {
	fields := make(map[string]json.RawMessage, len(s.fields)+1)
	for name, value := range s.fields {
		fields[name] = value
	}
	id, err := json.Marshal(s.SessionID)
	if err != nil {
		return nil, err
	}
	fields["SessionID"] = id
	return json.Marshal(fields)
}
