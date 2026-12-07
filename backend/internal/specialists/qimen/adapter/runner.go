// 本文件属于奇门接入层，将当前已绑定的问时盘交给领域用例核对。
// 普通事件解读委托既有专员，最终答复仍由主控发送。
package adapter

import (
	"context"

	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/specialists/qimen/application"
)

// Runner 给单张问时盘的择时请求直接说明证据范围，并核对普通专员返回的摘要。
type Runner struct{ Interpreter specialists.Runner }

// Run 只处理由工具按提问时刻生成的盘，其他输入沿用解释器原有处理。
func (r Runner) Run(ctx context.Context, req specialists.Request) (specialists.Result, error) {
	if req.Session == nil || req.Session.QimenResult["time_source"] != "question_time" {
		return r.Interpreter.Run(ctx, req)
	}
	chart := req.Session.QimenResult
	if application.SingleChartTimingQuestion(req.UserMessage) {
		return specialists.Result{Domain: "qimen", Summary: application.SingleChartSummary(chart, req.UserMessage, "")}, nil
	}
	result, err := r.Interpreter.Run(ctx, req)
	if err == nil {
		result.Summary = application.SingleChartSummary(chart, req.UserMessage, result.NormalizedSummary())
	}
	return result, err
}
