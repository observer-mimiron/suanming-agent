package knowledgeclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

func TestDomainRequestsAndSourceDecoding(t *testing.T) {
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("domain"); got != "八字 & 紫微" {
			t.Errorf("domain = %q", got)
		}
		switch r.URL.Path {
		case "/api/wiki/retrieve":
			if got := r.URL.Query().Get("q"); got != "用神 & 格局" {
				t.Errorf("query = %q", got)
			}
			if got := r.URL.Query().Get("limit"); got != "2" {
				t.Errorf("limit = %q", got)
			}
			_, _ = w.Write([]byte(`{"results":[{"slug":"ref-bazi-ziping-s009","title":"论用神","snippet":"  月令  ","quote":"  原句  "},{"slug":"empty","title":"空","snippet":"  "}]}`))
		case "/api/wiki/graph":
			_, _ = w.Write([]byte(`{"nodes":[{"id":"chapter","label":"章节","tags":["目录"],"linkCount":2,"tenant":"bazi"}],"edges":[{"source":"index","target":"chapter"}]}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewClient(server.URL)
	passages, err := client.SearchInDomain(context.Background(), "用神 & 格局", 2, "八字 & 紫微")
	if err != nil {
		t.Fatal(err)
	}
	want := []knowledge.Passage{{Content: "月令", Source: "knowledge://ref-bazi-ziping-s009 (论用神)", Quote: "原句"}}
	if !reflect.DeepEqual(passages, want) {
		t.Fatalf("passages = %#v, want %#v", passages, want)
	}
	book, chapter := passages[0].ClassicalReference()
	if book != "子平真诠" || chapter != "论用神" {
		t.Fatalf("reference = %q / %q", book, chapter)
	}
	nodes, edges, err := client.GetGraphInDomain(context.Background(), "八字 & 紫微")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(nodes, []knowledge.GraphNode{{ID: "chapter", Label: "章节", Tags: []string{"目录"}, LinkCount: 2, Tenant: "bazi"}}) ||
		!reflect.DeepEqual(edges, []knowledge.GraphEdge{{Source: "index", Target: "chapter"}}) {
		t.Fatalf("graph = %#v / %#v", nodes, edges)
	}
}

func TestSearchFailureKindsAndEmptyResults(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name   string
		status int
		body   string
		kind   string
	}{
		{name: "http", status: http.StatusServiceUnavailable, body: "unavailable", kind: SearchFailureHTTP},
		{name: "malformed", status: http.StatusOK, body: "{", kind: SearchFailureParse},
		{name: "empty", status: http.StatusOK, body: `{"results":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			passages, err := NewClient(server.URL).SearchKnowledge("query", 3)
			if tc.kind != "" {
				if err == nil || SearchFailureKind(err) != tc.kind {
					t.Fatalf("error = %v, kind = %q, want %q", err, SearchFailureKind(err), tc.kind)
				}
				return
			}
			if err != nil || passages == nil || len(passages) != 0 {
				t.Fatalf("empty results = %#v, error = %v", passages, err)
			}
		})
	}
}

func TestRequestCancellationAndDeadline(t *testing.T) {
	t.Chdir(t.TempDir())
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := NewClient(server.URL).SearchInDomain(ctx, "query", 1, "bazi")
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("request ended before reaching the server: %v", err)
	case <-time.After(time.Second):
		t.Fatal("request did not reach the server")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || SearchFailureKind(err) != SearchFailureService {
			t.Fatalf("cancel error = %v, kind = %q", err, SearchFailureKind(err))
		}
	case <-time.After(time.Second):
		t.Fatal("search did not stop after cancellation")
	}

	deadlineCtx, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	_, err := NewClient(server.URL).SearchInDomain(deadlineCtx, "query", 1, "")
	if !errors.Is(err, context.DeadlineExceeded) || SearchFailureKind(err) != SearchFailureTimeout {
		t.Fatalf("deadline error = %v, kind = %q", err, SearchFailureKind(err))
	}
}

func TestGraphErrorsAndCancellation(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "http", status: http.StatusBadGateway, body: "unavailable"},
		{name: "malformed", status: http.StatusOK, body: "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, _, err := NewClient(server.URL).GetGraphInDomain(context.Background(), "")
			if err == nil || SearchFailureKind(err) != SearchFailureService {
				t.Fatalf("graph error = %v, kind = %q", err, SearchFailureKind(err))
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancel()
	_, _, err := NewClient("http://127.0.0.1").GetGraphInDomain(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("graph cancellation error = %v", err)
	}
}
