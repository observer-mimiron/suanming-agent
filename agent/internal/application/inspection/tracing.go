// Package inspection 定义应用使用的执行记录合同。
// 本文件定义追踪写入能力，不负责采集、导出或调试展示。
package inspection

import "context"

// SpanKind 表示一项工作的 OpenInference 类型。
type SpanKind string

const (
	KindAgent     SpanKind = "AGENT"
	KindChain     SpanKind = "CHAIN"
	KindTool      SpanKind = "TOOL"
	KindRetriever SpanKind = "RETRIEVER"
	KindLLM       SpanKind = "LLM"
)

// Span 表示追踪中的一个命名工作单元。
type Span interface {
	End()
	SetKind(kind SpanKind)
	SetStatus(status string)
	SetAttribute(key string, value any)
	RecordError(err error)
}

// Trace 表示一个被追踪操作的根节点。
type Trace interface {
	StartSpan(name string) Span
	SetStatus(status string)
	End()
}

// Tracer 创建追踪并将其上下文传给调用链。
type Tracer interface {
	StartTrace(ctx context.Context, name string) (context.Context, Trace)
}
