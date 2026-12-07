// 本文件属于追踪层，定义单轮跟踪数据和记录步骤的共享容器。
// 并行专家共享一个追踪，记录与读取同一轮数据时由容器同步，不参与业务判断。

package tracing

import (
	"context"
	"sync"
	"time"
)

// TraceSpan 表示一次追踪中的一个工作单元。
type TraceSpan struct {
	SpanID        string         `json:"span_id"`
	ParentSpanID  string         `json:"parent_span_id,omitempty"`
	Name          string         `json:"name"`
	Kind          SpanKind       `json:"kind"`
	Status        string         `json:"status"` // "ok" | "degraded" | "fallback" | "error"
	StartedAt     time.Time      `json:"started_at"`
	EndedAt       time.Time      `json:"ended_at"`
	DurationMs    int64          `json:"duration_ms"`
	InputPreview  any            `json:"input_preview,omitempty"`
	OutputPreview any            `json:"output_preview,omitempty"`
	Error         string         `json:"error,omitempty"`
	Attributes    map[string]any `json:"attributes,omitempty"`
}

// TurnTrace 是一次对话轮次的顶层追踪记录。
type TurnTrace struct {
	mu          sync.RWMutex
	TraceID     string         `json:"trace_id"`
	SessionID   string         `json:"session_id"`
	TurnType    string         `json:"turn_type"`
	UserMessage string         `json:"user_message"`
	StartedAt   time.Time      `json:"started_at"`
	EndedAt     time.Time      `json:"ended_at"`
	Status      string         `json:"status"`
	Attributes  map[string]any `json:"attributes,omitempty"`
	Spans       []TraceSpan    `json:"spans"`
	otelCtx     context.Context
	otelRoot    otelSpanBridge
	otelBridge  otelBridge
}

// AddSpan 向追踪追加一个已结束的步骤，保留并行专家各自的记录。
func (t *TurnTrace) AddSpan(s TraceSpan) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Spans = append(t.Spans, s)
}
