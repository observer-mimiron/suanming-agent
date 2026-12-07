package modelclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	einocallbacks "github.com/cloudwego/eino/callbacks"
	appmodel "github.com/observer-mimiron/suanming-agent/internal/application/agent/model"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/observability/tracing"
)

func TestProviderHTTPChatEmbeddingAndBudget(t *testing.T) {
	einocallbacks.InitCallbackHandlers(nil)
	einocallbacks.AppendGlobalHandlers(tracing.NewEinoTraceCallbackHandler())
	t.Cleanup(func() { einocallbacks.InitCallbackHandlers(nil) })
	var chatRequests, embeddingRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/chat/completions":
			chatRequests.Add(1)
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode chat request: %v", err)
			}
			if body.Model != "test-model" || len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "hello" {
				t.Errorf("unexpected chat request: %#v", body)
			}
			_, _ = w.Write([]byte(`{"id":"chat-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}}`))
		case "/embeddings":
			embeddingRequests.Add(1)
			var body struct {
				Model string   `json:"model"`
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode embedding request: %v", err)
			}
			if body.Model != "test-embedding" || !reflect.DeepEqual(body.Input, []string{"hello"}) {
				t.Errorf("unexpected embedding request: %#v", body)
			}
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.1,0.2]}],"model":"test-embedding","usage":{"prompt_tokens":1,"total_tokens":1}}`))
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	chat, err := NewChatClient(context.Background(), FactoryConfig{APIKey: "test", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	embedder, err := NewEmbedder(context.Background(), EmbeddingConfig{APIKey: "test", BaseURL: server.URL, Model: "test-embedding"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, budget := WithTurnBudget(context.Background(), 2)
	ctx = tracing.WithUsageReporter(ctx, budget.RecordReportedUsage)
	answer, usage, err := chat.Generate(ctx, "rules", []appmodel.Message{{Role: "user", Content: "hello"}})
	if err != nil || answer != "answer" || usage != (appmodel.TokenUsage{Input: 11, Output: 7}) {
		t.Fatalf("answer=%q usage=%+v err=%v", answer, usage, err)
	}
	vectors, err := embedder.EmbedStrings(ctx, []string{"hello"})
	if err != nil || len(vectors) != 1 || len(vectors[0]) != 2 || math.Abs(vectors[0][0]-0.1) > 1e-6 || math.Abs(vectors[0][1]-0.2) > 1e-6 {
		t.Fatalf("vectors=%v err=%v", vectors, err)
	}
	if got := budget.ReportedUsage(); !reflect.DeepEqual(got, map[string]any{
		"budget.usage_reports": 1, "budget.input_tokens": 11, "budget.cached_input_tokens": 0, "budget.output_tokens": 7,
	}) {
		t.Fatalf("reported usage = %#v", got)
	}
	_, _, err = chat.Generate(ctx, "rules", []appmodel.Message{{Role: "user", Content: "hello"}})
	if !errors.Is(err, ErrTurnBudget) {
		t.Fatalf("budget error = %v", err)
	}
	chatCount, embedCount := budget.Counts()
	if chatCount != 1 || embedCount != 1 || chatRequests.Load() != 1 || embeddingRequests.Load() != 1 {
		t.Fatalf("counts = %d/%d upstream = %d/%d", chatCount, embedCount, chatRequests.Load(), embeddingRequests.Load())
	}
}

func TestProviderHTTPRetryAndCancellationCount(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"temporary"}}`))
	}))
	defer server.Close()
	chat, err := NewChatClient(context.Background(), FactoryConfig{APIKey: "test", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, budget := WithTurnBudget(context.Background(), 2)
	for i := 0; i < 2; i++ {
		_, _, err = chat.Generate(ctx, "", []appmodel.Message{{Role: "user", Content: "hello"}})
		if err == nil || !ModelCallRetryDecision(ctx, &adk.RetryContext{Err: err}).Retry {
			t.Fatalf("attempt %d error=%v was not retryable", i, err)
		}
	}
	_, _, err = chat.Generate(ctx, "", []appmodel.Message{{Role: "user", Content: "hello"}})
	if !errors.Is(err, ErrTurnBudget) || requests.Load() != 2 {
		t.Fatalf("budget error=%v upstream requests=%d", err, requests.Load())
	}
	chatCount, embeddingCount := budget.Counts()
	if chatCount != 2 || embeddingCount != 0 {
		t.Fatalf("counts=%d/%d", chatCount, embeddingCount)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceled, canceledBudget := WithTurnBudget(canceled, 1)
	_, _, err = chat.Generate(canceled, "", []appmodel.Message{{Role: "user", Content: "hello"}})
	chatCount, _ = canceledBudget.Counts()
	if !errors.Is(err, context.Canceled) || chatCount != 0 || requests.Load() != 2 {
		t.Fatalf("canceled error=%v count=%d upstream requests=%d", err, chatCount, requests.Load())
	}
}

func TestProviderHTTPCancelInFlight(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	chat, err := NewChatClient(context.Background(), FactoryConfig{APIKey: "test", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx, budget := WithTurnBudget(ctx, 2)
	done := make(chan error, 1)
	go func() {
		_, _, err := chat.Generate(ctx, "", []appmodel.Message{{Role: "user", Content: "hello"}})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("provider request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("provider request did not stop after cancellation")
	}
	chatCount, _ := budget.Counts()
	if chatCount != 1 {
		t.Fatalf("started request count=%d", chatCount)
	}
}

func TestProviderHTTPStream(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path=%q", r.URL.Path)
		}
		var body struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream {
			t.Errorf("stream request=%+v err=%v", body, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"private\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"visible\"},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	chat, err := NewChatClient(context.Background(), FactoryConfig{APIKey: "test", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, budget := WithTurnBudget(context.Background(), 1)
	var output string
	err = chat.Stream(ctx, "", []appmodel.Message{{Role: "user", Content: "hello"}}, func(text string) { output += text })
	if err != nil || output != "visible" {
		t.Fatalf("output=%q err=%v", output, err)
	}
	count, _ := budget.Counts()
	if count != 1 || requests.Load() != 1 {
		t.Fatalf("count=%d requests=%d", count, requests.Load())
	}
}

func TestADKRetriesHTTPWithinBudget(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"temporary"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chat-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}}`))
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx, budget := WithTurnBudget(ctx, 2)
	provider, err := NewToolCallingModel(ctx, FactoryConfig{APIKey: "test", BaseURL: server.URL, Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "model_test", Description: "test", Model: provider, MaxIterations: 1,
		ModelRetryConfig: DefaultModelRetryConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: false})
	iter := runner.Query(ctx, "hello")
	var answer string
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			t.Fatalf("ADK run: %v", event.Err)
		}
		if event.Output != nil && event.Output.MessageOutput != nil && event.Output.MessageOutput.Message != nil {
			answer = event.Output.MessageOutput.Message.Content
		}
	}
	chatCount, embeddingCount := budget.Counts()
	if answer != "answer" || requests.Load() != 2 || chatCount != 2 || embeddingCount != 0 {
		t.Fatalf("answer=%q requests=%d counts=%d/%d", answer, requests.Load(), chatCount, embeddingCount)
	}
}
