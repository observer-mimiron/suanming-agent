package tracing

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	collecttrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestOTelExportFlushesOnShutdown(t *testing.T) {
	requests := make(chan *collecttrace.ExportTraceServiceRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" {
			t.Errorf("path = %q, want /v1/traces", r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var request collecttrace.ExportTraceServiceRequest
		if err := proto.Unmarshal(body, &request); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- &request
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	bridge, shutdown, err := NewOTelBridge(context.Background(), OTelConfig{Endpoint: server.URL + "/v1/traces", ServiceName: "tracing-test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, root := NewRealTracerWithOTel(nil, bridge).StartTrace(context.Background(), "chat.turn")
	SetTraceAttribute(ctx, "session_id", "sess-1")
	child := SpanFromContext(ctx, "knowledge_search", KindRetriever)
	child.SetStatus("degraded")
	child.SetAttribute("hits", 0)
	child.End()
	root.End()
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	select {
	case request := <-requests:
		spans := map[string]*tracepb.Span{}
		for _, resource := range request.ResourceSpans {
			for _, scope := range resource.ScopeSpans {
				for _, span := range scope.Spans {
					spans[span.Name] = span
				}
			}
		}
		rootSpan, childSpan := spans["chat.turn"], spans["knowledge_search"]
		if len(spans) != 2 || rootSpan == nil || childSpan == nil {
			t.Fatalf("exported spans = %+v", spans)
		}
		if string(childSpan.ParentSpanId) != string(rootSpan.SpanId) || string(childSpan.TraceId) != string(rootSpan.TraceId) {
			t.Fatal("child span is not attached to exported root")
		}
		if rootSpan.EndTimeUnixNano == 0 || childSpan.EndTimeUnixNano == 0 {
			t.Fatal("exported spans must be ended")
		}
	default:
		t.Fatal("shutdown did not export ended spans")
	}
}
