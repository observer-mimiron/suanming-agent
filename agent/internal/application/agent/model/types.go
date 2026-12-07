// Package model 定义应用消费的聊天消息和模型调用合同。
// 模型供应商和 HTTP 传输由基础设施实现。
package model

import "context"

// Message 表示一条 LLM 对话消息，包含角色和内容。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// TokenUsage 报告一次 LLM 调用的 Token 消耗（输入和输出）。
type TokenUsage struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// Chat 是所有 LLM 客户端必须实现的统一接口，支持流式和非流式生成。
type Chat interface {
	Stream(ctx context.Context, systemPrompt string, messages []Message, onText func(string)) error
	Generate(ctx context.Context, systemPrompt string, messages []Message) (string, TokenUsage, error)
}
