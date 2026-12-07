// 本文件属于追踪基础设施，定义向 OpenTelemetry 镜像追踪所需的内部接口。
// 它只传递已记录的信息，不决定业务执行。
package tracing

import "context"

type otelBridge interface {
	StartRoot(ctx context.Context, name string, kind SpanKind) (context.Context, otelSpanBridge)
	StartChild(ctx context.Context, name string, kind SpanKind) otelSpanBridge
}

type otelSpanBridge interface {
	SetAttribute(key string, value any)
	SetStatus(status string)
	RecordError(err error)
	End()
}
