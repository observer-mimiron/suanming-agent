// 本文件属于追踪基础设施，提供无追踪上下文时的空操作实现。
// 它不生成、持久化或导出追踪记录。

package tracing

import (
	"context"

	"github.com/observer-mimiron/suanming-agent/internal/application/inspection"
)

type noopSpan = inspection.NoopSpan

type noopTrace struct{}

func (noopTrace) StartSpan(_ string) Span { return noopSpan{} }
func (noopTrace) SetStatus(_ string)      {}
func (noopTrace) End()                    {}

type noopTracer struct{}

func (noopTracer) StartTrace(ctx context.Context, _ string) (context.Context, Trace) {
	return ctx, noopTrace{}
}
