// 本文件属于追踪层，定义单轮跟踪数据和记录步骤的共享容器。
// 并行专家共享一个追踪，记录与读取同一轮数据时由容器同步，不参与业务判断。

package tracing

import (
	"context"
	"sync"
	"time"
)

// SpanKind 遵循 OpenInference 语义约定的 Span 类型。
type SpanKind string

const (
	KindAgent     SpanKind = "AGENT"
	KindChain     SpanKind = "CHAIN"
	KindTool      SpanKind = "TOOL"
	KindRetriever SpanKind = "RETRIEVER"
	KindLLM       SpanKind = "LLM"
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
	pendingDelivery DeliveryDiagnosis
	Delivery        *DeliveryDiagnosis `json:"delivery,omitempty"`
	mu              sync.RWMutex
	TraceID         string         `json:"trace_id"`
	SessionID       string         `json:"session_id"`
	TurnType        string         `json:"turn_type"`
	UserMessage     string         `json:"user_message"`
	StartedAt       time.Time      `json:"started_at"`
	EndedAt         time.Time      `json:"ended_at"`
	Status          string         `json:"status"`
	Attributes      map[string]any `json:"attributes,omitempty"`
	Spans           []TraceSpan    `json:"spans"`
	otelCtx         context.Context
	otelRoot        otelSpanBridge
	otelBridge      otelBridge
}

// AddSpan 向追踪追加一个已结束的步骤，保留并行专家各自的记录。
func (t *TurnTrace) AddSpan(s TraceSpan) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Spans = append(t.Spans, s)
}

// stepLabel 根据 span 名称返回用户可读的中文标签。
func stepLabel(name string) string {
	m := map[string]string{
		"output":                        "结构化输出",
		"adk_supervisor_agent":          "主控调度",
		"bazi_specialist":               "八字专家",
		"qimen_specialist":              "奇门专家",
		"ziwei_specialist":              "紫微专家",
		"ziwei_liunian":                 "紫微流年",
		"knowledge_catalog":             "知识目录",
		"classify_and_extract":          "意图识别",
		"ask_missing_profile":           "信息确认",
		"bazi_calc":                     "八字排盘",
		"yongshen":                      "用神分析",
		"dayun_analyzer":                "大运分析",
		"knowledge_search":              "知识检索",
		"qimen_dunjia":                  "奇门遁甲",
		"llm_generate":                  "命理解读",
		"reuse_bazi_result":             "复用命盘",
		"parse_direct_bazi":             "解析八字",
		"supervisor_decision":           "路由决策",
		"supervisor_model":              "路由模型",
		"bazi_evidence_planner":         "八字证据规划",
		"bazi_static_synthesis":         "八字静态综合",
		"bazi_lifetime_dayun_synthesis": "八字全程大运",
		"bazi_dynamic_synthesis":        "八字动态综合",
		"policy_gate":                   "策略校验",
		"preflight":                     "执行前校验",
		"prefill":                       "预填充复用",
		"domain_dispatch":               "领域调度",
		"specialist_bazi":               "八字分析",
		"specialist_qimen":              "奇门分析",
		"contract_gate":                 "结果验收",
		"sse_emit":                      "SSE 输出",
	}
	if label, ok := m[name]; ok {
		return label
	}
	return name
}
