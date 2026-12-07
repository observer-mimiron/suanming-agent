// 本文件属于应用执行记录层，提供当前请求创建子步骤的入口。
// 记录的存储和导出由装配的追踪实现负责。
package inspection

import "context"

// SpanSource 为共享同次请求的工具及回调创建带类型的子步骤。
type SpanSource interface {
	StartChildSpan(name string, kind SpanKind) Span
}

type spanSourceKey struct{}
type spanSourceValue struct{ source SpanSource }

// WithSpanSource 把记录入口交给下游，传入 nil 可屏蔽外层追踪。
func WithSpanSource(ctx context.Context, source SpanSource) context.Context {
	return context.WithValue(ctx, spanSourceKey{}, spanSourceValue{source})
}

// SpanSourceFromContext 返回当前请求的记录入口，未启用追踪时返回 nil。
func SpanSourceFromContext(ctx context.Context) SpanSource {
	v, _ := ctx.Value(spanSourceKey{}).(spanSourceValue)
	return v.source
}

// SpanFromContext 创建当前请求的子步骤，未启用追踪时返回空操作。
func SpanFromContext(ctx context.Context, name string, kind SpanKind) Span {
	if source := SpanSourceFromContext(ctx); source != nil {
		return source.StartChildSpan(name, kind)
	}
	return NoopSpan{}
}

// NoopSpan 在追踪关闭或执行隔离时接受记录调用。
type NoopSpan struct{}

// End 结束空步骤。
func (NoopSpan) End() {}

// SetKind 忽略步骤类型。
func (NoopSpan) SetKind(SpanKind) {}

// SetStatus 忽略步骤状态。
func (NoopSpan) SetStatus(string) {}

// SetAttribute 忽略步骤属性。
func (NoopSpan) SetAttribute(string, any) {}

// RecordError 忽略步骤错误。
func (NoopSpan) RecordError(error) {}
