// 本文件属于模型基础设施，提供测试使用的无操作聊天实现。
// 不连接供应商，也不参与业务结果判断。
package modelclient

import (
	"context"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/model"
)

// NoopClient 是 Chat 接口的 No-op 实现，专用于测试。
// 可通过 GenerateFn 注入自定义行为；未设置时返回结构化默认值。
type NoopClient struct {
	GenerateFn func(ctx context.Context, systemPrompt string, messages []model.Message) (string, model.TokenUsage, error)
}

func (n *NoopClient) Stream(_ context.Context, _ string, _ []model.Message, _ func(string)) error {
	return nil
}

func (n *NoopClient) Generate(ctx context.Context, systemPrompt string, messages []model.Message) (string, model.TokenUsage, error) {
	if n.GenerateFn != nil {
		return n.GenerateFn(ctx, systemPrompt, messages)
	}
	return `{"action":"followup"}`, model.TokenUsage{}, nil
}
