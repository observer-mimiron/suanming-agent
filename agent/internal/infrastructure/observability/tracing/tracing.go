// Package tracing 提供追踪基础设施，实现应用层的追踪合同。
// 本包负责收集、持久化和导出追踪，不决定业务执行或调试展示。
package tracing

import "github.com/observer-mimiron/suanming-agent/internal/application/inspection"

// Span 是应用层追踪工作单元的别名。
type Span = inspection.Span

// Trace 是应用层根追踪合同的别名。
type Trace = inspection.Trace

// Tracer 是应用层追踪创建合同的别名。
type Tracer = inspection.Tracer

// SpanKind 是应用层工作单元类型的别名。
type SpanKind = inspection.SpanKind

const (
	KindAgent     = inspection.KindAgent
	KindChain     = inspection.KindChain
	KindTool      = inspection.KindTool
	KindRetriever = inspection.KindRetriever
	KindLLM       = inspection.KindLLM
)
