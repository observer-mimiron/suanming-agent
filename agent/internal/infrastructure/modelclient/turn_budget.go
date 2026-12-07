// 本文件属于模型适配层，以实际发出的 HTTP 请求计数。
// 同一轮的聊天、向量检索和重试共享计数，不改变调用方选择的模型。
package modelclient

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

// ErrTurnBudget 表示本轮没有剩余请求额度。
var ErrTurnBudget = errors.New("本轮模型请求额度已用完")

type budgetKey struct{}

// TurnBudget 由请求入口创建，整个请求内所有传输共享。
type TurnBudget struct {
	mu                             sync.Mutex
	limit, chat, embedding         int
	input, cached, output, reports int
}

// WithTurnBudget 复用已有额度，允许离线测试使用更小的上限。
func WithTurnBudget(ctx context.Context, limit int) (context.Context, *TurnBudget) {
	if b, ok := ctx.Value(budgetKey{}).(*TurnBudget); ok {
		b.mu.Lock()
		b.limit = min(b.limit, limit)
		b.mu.Unlock()
		return ctx, b
	}
	b := &TurnBudget{limit: limit}
	return context.WithValue(ctx, budgetKey{}, b), b
}

// Counts 返回实际已准入的聊天及向量请求数。
func (b *TurnBudget) Counts() (int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.chat, b.embedding
}

// providerTransport 在 SDK 重试和发包之间执行原子准入。
type providerTransport struct {
	base      http.RoundTripper
	embedding bool
}

// RoundTrip 取消或额度耗尽时不发送请求；启动时预计算不归入用户轮次。
func (t providerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if b, ok := r.Context().Value(budgetKey{}).(*TurnBudget); ok {
		b.mu.Lock()
		if b.chat+b.embedding >= b.limit {
			b.mu.Unlock()
			return nil, ErrTurnBudget
		}
		if t.embedding {
			b.embedding++
		} else {
			b.chat++
		}
		b.mu.Unlock()
	}
	return t.base.RoundTrip(r)
}

// providerClient 在传输层启用准入，同时保留连接池和请求截止时间。
func providerClient(embedding bool, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: providerTransport{base: http.DefaultTransport, embedding: embedding}}
}

// RecordReportedUsage 只累计供应商已返回的用量，失败的请求仍占调用次数。
func (b *TurnBudget) RecordReportedUsage(input, cached, output int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.input += input
	b.cached += cached
	b.output += output
	b.reports++
}

// ReportedUsage 在响应尚无用量报告时省略数量，避免把未知误报成零消耗。
func (b *TurnBudget) ReportedUsage() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reports == 0 {
		return nil
	}
	return map[string]any{"budget.usage_reports": b.reports, "budget.input_tokens": b.input, "budget.cached_input_tokens": b.cached, "budget.output_tokens": b.output}
}
