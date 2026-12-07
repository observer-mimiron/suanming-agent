// Package consultation 定义咨询入口和事件合同。
// 本文件只描述调用方与事件接收方的交互，不决定对话执行。
package consultation

import "context"

// Event 是咨询过程中发给接入层的单条事件。
type Event struct {
	Type string
	Data any
}

// EventSink 接收咨询事件，并返回写入失败或取消错误。
type EventSink interface {
	Emit(ctx context.Context, event Event) error
}

// Runner 处理会话中的一条消息，通过 EventSink 交付本轮事件。
type Runner interface {
	Run(ctx context.Context, sink EventSink, sessionID string, message string) error
}
