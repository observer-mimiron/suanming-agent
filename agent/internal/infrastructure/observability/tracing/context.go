// 本文件属于追踪层，负责通过请求上下文取得追踪并安全记录根属性。
// 并行领域共享追踪；领域状态由调用方持有。

package tracing

import (
	"context"

	"github.com/observer-mimiron/suanming-agent/internal/application/inspection"
)

func expandTraceAttributeAliases(key string, value any) map[string]any {
	if key == "" {
		return nil
	}

	attrs := map[string]any{key: value}
	switch key {
	case "session_id":
		// Langfuse sessions are grouped from the top-level sessionId field, and the
		// native OTel integration maps this vendor-specific attribute into that field.
		attrs["langfuse.session.id"] = value
	case "user_id":
		attrs["langfuse.user.id"] = value
	case "input.value":
		attrs["langfuse.trace.input"] = value
	case "output.value":
		attrs["langfuse.trace.output"] = value
	}
	return attrs
}

// TraceFromContext 从 context 中取出 TurnTrace，不存在则返回 nil。
func TraceFromContext(ctx context.Context) *TurnTrace {
	t, _ := inspection.SpanSourceFromContext(ctx).(*TurnTrace)
	return t
}

// TraceIDFromContext 从 context 中返回追踪 ID，不存在则返回空字符串。
func TraceIDFromContext(ctx context.Context) string {
	if t := TraceFromContext(ctx); t != nil {
		return t.TraceID
	}
	return ""
}

// SetTraceAttribute writes a top-level trace attribute when a TurnTrace is present.
func SetTraceAttribute(ctx context.Context, key string, value any) {
	t := TraceFromContext(ctx)
	if t == nil || key == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Attributes == nil {
		t.Attributes = map[string]any{}
	}
	for attrKey, attrValue := range expandTraceAttributeAliases(key, value) {
		t.Attributes[attrKey] = attrValue
		if t.otelRoot != nil {
			t.otelRoot.SetAttribute(attrKey, attrValue)
		}
	}
}

// SetTraceAttributes writes multiple top-level trace attributes when a TurnTrace is present.
func SetTraceAttributes(ctx context.Context, attrs map[string]any) {
	for k, v := range attrs {
		SetTraceAttribute(ctx, k, v)
	}
}

// PrivateWorkerContext 隔离尚未核准的专家消息；请求取消和预算仍向下传递。
func PrivateWorkerContext(ctx context.Context) context.Context {
	return context.WithValue(inspection.WithSpanSource(ctx, nil), einoCallbackSpanKey_, noopSpan{})
}
