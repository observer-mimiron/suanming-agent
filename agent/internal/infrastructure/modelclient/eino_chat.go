// 本文件属于模型基础设施，将 Eino 聊天模型适配为应用的聊天合同。
// 消息与用量映射保留供应商响应，业务提示与结论由调用方负责。
package modelclient

import (
	"context"
	"io"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/model"
)

// EinoChat 是 Chat 接口的 Eino 实现，包装 einomodel.ToolCallingChatModel 以支持流式和非流式调用。
type EinoChat struct {
	model einomodel.ToolCallingChatModel
}

// NewEinoChat 创建一个包装给定 Eino ToolCallingChatModel 的 Chat 实例。
func NewEinoChat(model einomodel.ToolCallingChatModel) *EinoChat {
	return &EinoChat{model: model}
}

// IsEinoChat 判断一个 Chat 实例是否由 EinoChat 实现（底层为 Eino 框架）。
func IsEinoChat(chat model.Chat) bool {
	_, ok := chat.(*EinoChat)
	return ok
}

func (c *EinoChat) Stream(ctx context.Context, systemPrompt string, messages []model.Message, onText func(string)) error {
	stream, err := c.model.Stream(ctx, toEinoMessages(systemPrompt, messages))
	if err != nil {
		return err
	}
	defer stream.Close()

	for {
		chunk, err := stream.Recv()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if chunk == nil || chunk.ReasoningContent != "" || chunk.Content == "" {
			continue
		}
		onText(chunk.Content)
	}
}

func (c *EinoChat) Generate(ctx context.Context, systemPrompt string, messages []model.Message) (string, model.TokenUsage, error) {
	msg, err := c.model.Generate(ctx, toEinoMessages(systemPrompt, messages))
	if err != nil {
		return "", model.TokenUsage{}, err
	}
	return msg.Content, toTokenUsage(msg), nil
}

func toEinoMessages(systemPrompt string, messages []model.Message) []*schema.Message {
	out := make([]*schema.Message, 0, len(messages)+1)
	if systemPrompt != "" {
		out = append(out, schema.SystemMessage(systemPrompt))
	}

	for _, msg := range messages {
		switch msg.Role {
		case "assistant":
			out = append(out, schema.AssistantMessage(msg.Content, nil))
		case "system":
			out = append(out, schema.SystemMessage(msg.Content))
		default:
			out = append(out, schema.UserMessage(msg.Content))
		}
	}

	return out
}

func toTokenUsage(msg *schema.Message) model.TokenUsage {
	if msg == nil || msg.ResponseMeta == nil || msg.ResponseMeta.Usage == nil {
		return model.TokenUsage{}
	}
	return model.TokenUsage{
		Input:  msg.ResponseMeta.Usage.PromptTokens,
		Output: msg.ResponseMeta.Usage.CompletionTokens,
	}
}
