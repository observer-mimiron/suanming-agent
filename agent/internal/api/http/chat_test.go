package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/observer-mimiron/suanming-agent/internal/application/consultation"
)

type runnerFunc func(context.Context, consultation.EventSink, string, string) error

func (f runnerFunc) Run(ctx context.Context, sink consultation.EventSink, sessionID, message string) error {
	return f(ctx, sink, sessionID, message)
}

type testSender struct{ err error }

func (s testSender) Send(string, any) error { return s.err }

func TestHandleChatValidatesRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	called := false
	handler := NewChatHandler(runnerFunc(func(context.Context, consultation.EventSink, string, string) error {
		called = true
		return nil
	}), false, "", nil)
	router := gin.New()
	router.POST("/api/chat", handler.HandleChat)
	for _, body := range []string{
		`{`,
		`{"message":" "}`,
		`{"message":"hello","session_id":"../escape"}`,
		`{"message":"hello","session_id":"bad id"}`,
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body)))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, recorder.Code)
		}
	}
	if called {
		t.Fatal("invalid request reached consultation")
	}
}

func TestHandleChatStreamsEventsAndDebugLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	type traceKey struct{}
	handler := NewChatHandler(runnerFunc(func(ctx context.Context, sink consultation.EventSink, sessionID, message string) error {
		if sessionID != "default" || message != "我的问题" {
			t.Fatalf("received session=%q message=%q", sessionID, message)
		}
		ctx = context.WithValue(ctx, traceKey{}, "trc-1")
		if err := sink.Emit(ctx, consultation.Event{Type: "text", Data: map[string]any{"content": "第一行\n第二行"}}); err != nil {
			return err
		}
		return sink.Emit(ctx, consultation.Event{Type: "done", Data: map[string]any{}})
	}), true, dir, func(ctx context.Context) string {
		id, _ := ctx.Value(traceKey{}).(string)
		return id
	})
	router := gin.New()
	router.POST("/api/chat", handler.HandleChat)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"我的问题"}`)))
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status=%d headers=%v", recorder.Code, recorder.Header())
	}
	want := "event: text\ndata: {\"content\":\"第一行\\n第二行\"}\n\nevent: done\ndata: {}\n\n"
	if recorder.Body.String() != want {
		t.Fatalf("wire = %q, want %q", recorder.Body.String(), want)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("debug files=%v err=%v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("debug entries=%q", raw)
	}
	for i, eventType := range []string{"text", "done"} {
		var entry debugEntry
		if err := json.Unmarshal([]byte(lines[i]), &entry); err != nil {
			t.Fatal(err)
		}
		if entry.SessionID != "default" || entry.TraceID != "trc-1" || entry.EventType != eventType {
			t.Fatalf("entry=%+v", entry)
		}
	}
}

func TestSSEEventSinkCancelsExecutionAfterWriteFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	want := errors.New("client disconnected")
	sink := &sseEventSink{sw: testSender{err: want}, cancel: cancel}
	err := sink.Emit(ctx, consultation.Event{Type: "thinking", Data: map[string]any{"text": "处理中"}})
	if !errors.Is(err, want) || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("send error=%v context error=%v", err, ctx.Err())
	}
}

func TestHandleChatPropagatesRequestCancellation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entered := make(chan struct{})
	finished := make(chan struct{})
	handler := NewChatHandler(runnerFunc(func(ctx context.Context, _ consultation.EventSink, _, _ string) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}), false, "", nil)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"test"}`)).WithContext(ctx)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = req
	go func() {
		handler.HandleChat(c)
		close(finished)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("consultation did not start")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("canceled request did not return")
	}
}

func TestHandleChatContinuesWhenDebugDirectoryUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := NewChatHandler(runnerFunc(func(ctx context.Context, sink consultation.EventSink, _, _ string) error {
		return sink.Emit(ctx, consultation.Event{Type: "done", Data: map[string]any{}})
	}), true, file, nil)
	router := gin.New()
	router.POST("/api/chat", handler.HandleChat)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(`{"message":"test"}`)))
	if !strings.Contains(recorder.Body.String(), "event: done") {
		t.Fatalf("response=%q", recorder.Body.String())
	}
}
