// This test file belongs to the trace projection layer.
// It verifies turn trace behavior and protects the related contract from regressions.
// It projects runtime evidence; it must not change execution decisions.
package tracing

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/application/inspection"
)

func TestParallelSpecialistSpansShareOneTrace(t *testing.T) {
	ctx, root := NewRealTracer(nil).StartTrace(context.Background(), "consult")
	var wg sync.WaitGroup
	for _, domain := range []string{"bazi", "ziwei"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				SetTraceAttribute(ctx, name, i)
				SpanFromContext(ctx, name, KindLLM).End()
			}
		}(domain)
	}
	wg.Wait()
	root.End()
	recorded := TraceFromContext(ctx)
	if len(recorded.Spans) != 41 {
		t.Fatalf("expected root and 40 specialist spans, got %d", len(recorded.Spans))
	}
}

func TestFileCollector_Save(t *testing.T) {
	dir := t.TempDir()
	fc := NewFileCollector(dir)

	now := time.Now()
	tr := &TurnTrace{
		TraceID:   "trc_test_save",
		SessionID: "sess_1",
		TurnType:  "full_reading",
		StartedAt: now,
		EndedAt:   now.Add(time.Second),
		Status:    "ok",
		Spans: []TraceSpan{
			{SpanID: "root", Name: "chat.turn", Kind: KindAgent, Status: "ok", StartedAt: now, EndedAt: now.Add(time.Second), DurationMs: 1000},
		},
	}

	if err := fc.Save(tr); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	dateDir := now.Format("2006-01-02")
	path := filepath.Join(dir, dateDir, "trc_test_save.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var loaded TurnTrace
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if loaded.TraceID != "trc_test_save" {
		t.Errorf("TraceID = %s", loaded.TraceID)
	}
	if loaded.SessionID != "sess_1" {
		t.Errorf("SessionID = %s", loaded.SessionID)
	}
}

func TestFileCollector_SaveNil(t *testing.T) {
	fc := NewFileCollector(t.TempDir())
	if err := fc.Save(nil); err == nil {
		t.Error("expected error for nil trace")
	}
}

func TestRealTracer_CreatesTrace(t *testing.T) {
	rt := NewRealTracer(nil)
	ctx, trace := rt.StartTrace(context.Background(), "chat.turn")

	tr := TraceFromContext(ctx)
	if tr == nil {
		t.Fatal("TraceFromContext returned nil")
	}
	if !strings.HasPrefix(tr.TraceID, "trc_") {
		t.Errorf("TraceID = %s, want trc_ prefix", tr.TraceID)
	}

	sp := trace.StartSpan("classify")
	sp.SetKind(KindChain)
	sp.SetAttribute("action", "new_profile")
	sp.End()

	trace.End()

	if len(tr.Spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(tr.Spans))
	}
	if tr.Status != "ok" {
		t.Errorf("Status = %s, want ok", tr.Status)
	}
}

func TestRealTracer_ErrorTurnStatus(t *testing.T) {
	rt := NewRealTracer(nil)
	ctx, trace := rt.StartTrace(context.Background(), "chat.turn")

	trace.SetStatus("error")
	trace.End()

	tr := TraceFromContext(ctx)
	if tr.Status != "error" {
		t.Errorf("TurnTrace.Status = %s, want error after trace.SetStatus(\"error\")", tr.Status)
	}

	// Digest should also show error
}

func TestRealTracer_SetStatusOnSpan(t *testing.T) {
	rt := NewRealTracer(nil)
	ctx, trace := rt.StartTrace(context.Background(), "chat.turn")

	// Use SpanFromContext to create a child span and set degraded status
	sp := SpanFromContext(ctx, "knowledge_search", KindRetriever)
	sp.SetStatus("degraded")
	sp.SetAttribute("hits", 0)
	sp.End()

	sp2 := SpanFromContext(ctx, "qimen_dunjia", KindTool)
	sp2.SetStatus("fallback")
	sp2.RecordError(os.ErrNotExist)
	sp2.End()

	// End the real trace after both child spans complete.
	trace.End()
	tr := TraceFromContext(ctx)
	// Verify raw trace has correct status on spans
	var ksSpan, qmSpan *TraceSpan
	for i := range tr.Spans {
		switch tr.Spans[i].Name {
		case "knowledge_search":
			ksSpan = &tr.Spans[i]
		case "qimen_dunjia":
			qmSpan = &tr.Spans[i]
		}
	}
	if ksSpan == nil || ksSpan.Status != "degraded" {
		t.Errorf("knowledge_search span status = %s, want degraded (from SetStatus, not attribute)", ksSpan.Status)
	}
	if qmSpan == nil || qmSpan.Status != "fallback" {
		t.Errorf("qimen span status = %s, want fallback", qmSpan.Status)
	}

}

func TestRealTracer_NoCollectorStillProvidesTrace(t *testing.T) {
	// Simulates default config (DEBUG_TRACE=0): real tracer with nil collector
	rt := NewRealTracer(nil)
	ctx, trace := rt.StartTrace(context.Background(), "chat.turn")

	tr := TraceFromContext(ctx)
	if tr == nil {
		t.Fatal("RealTracer(nil) must still create trace for UI digest — trace is nil")
	}

	// SpanFromContext must work even without collector
	sp := SpanFromContext(ctx, "classify", KindChain)
	sp.SetStatus("ok")
	sp.End()

	trace.End()

	if len(tr.Spans) < 2 {
		t.Errorf("spans = %d, want at least 2 (root + child)", len(tr.Spans))
	}

}

// 测试根追踪结束时晚到的回调仍可能更新属性并完成子 span。
func TestFileCollector_ConcurrentEndAndCallbacks(t *testing.T) {
	for attempt := 0; attempt < 10; attempt++ {
		collector := NewFileCollector(t.TempDir())
		ctx, root := NewRealTracer(collector).StartTrace(context.Background(), "chat.turn")
		ready := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			for i := 0; i < 200; i++ {
				SetTraceAttribute(ctx, "late", i)
				SpanFromContext(ctx, "callback", KindLLM).End()
			}
		}()
		close(ready)
		root.End()
		wg.Wait()

		recorded := TraceFromContext(ctx)
		path := filepath.Join(collector.dir, recorded.StartedAt.Format("2006-01-02"), recorded.TraceID+".json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved TurnTrace
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatalf("invalid saved trace: %v", err)
		}
		if saved.TraceID != recorded.TraceID || len(saved.Spans) == 0 || saved.Spans[0].EndedAt.IsZero() {
			t.Fatalf("saved trace is missing ended root: %s", raw)
		}
	}
}

func TestPrivateWorkerCannotWriteApplicationToolSpans(t *testing.T) {
	ctx, root := NewRealTracer(nil).StartTrace(context.Background(), "chat.turn")
	inspection.SpanFromContext(PrivateWorkerContext(ctx), "private", KindTool).End()
	inspection.SpanFromContext(ctx, "approved", KindTool).End()
	root.End()
	spans := TraceFromContext(ctx).Spans
	if len(spans) != 2 || spans[1].Name != "approved" || spans[1].Kind != KindTool || spans[1].ParentSpanID != spans[0].SpanID {
		t.Fatalf("unexpected public trace: %+v", spans)
	}
}
