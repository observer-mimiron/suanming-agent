package tool

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

type knowledgeStub struct {
	search func(context.Context, string, int, string) ([]knowledge.Passage, error)
	graph  func(context.Context, string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error)
}

func (s knowledgeStub) SearchInDomain(ctx context.Context, query string, topK int, domain string) ([]knowledge.Passage, error) {
	return s.search(ctx, query, topK, domain)
}

func (s knowledgeStub) GetGraphInDomain(ctx context.Context, domain string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
	return s.graph(ctx, domain)
}

func TestKnowledgeSearchToolForwardsQueryAndResults(t *testing.T) {
	passages := []knowledge.Passage{{Content: "片段", Source: "knowledge://chapter (章节)", Quote: "原句"}}
	for _, tc := range []struct {
		name   string
		params map[string]any
		limit  int
		domain string
	}{
		{name: "default", params: map[string]any{"query": "格局"}, limit: 3},
		{name: "scoped", params: map[string]any{"query": "格局", "top_k": float64(5), "domain": "bazi"}, limit: 5, domain: "bazi"},
		{name: "non-json-limit-keeps-default", params: map[string]any{"query": "格局", "top_k": 5}, limit: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), struct{}{}, "marker")
			client := knowledgeStub{search: func(gotCtx context.Context, query string, limit int, domain string) ([]knowledge.Passage, error) {
				if gotCtx != ctx || query != "格局" || limit != tc.limit || domain != tc.domain {
					t.Fatalf("ctx=%v query=%q limit=%d domain=%q", gotCtx, query, limit, domain)
				}
				return passages, nil
			}}
			result, err := NewKnowledgeSearchTool(client).Execute(ctx, tc.params)
			want := map[string]any{"passages": passages}
			if err != nil || !reflect.DeepEqual(result, want) {
				t.Fatalf("result=%#v error=%v", result, err)
			}
		})
	}
}

func TestKnowledgeSearchToolValidationAndFailure(t *testing.T) {
	wantErr := errors.New("unavailable")
	calls := 0
	client := knowledgeStub{search: func(context.Context, string, int, string) ([]knowledge.Passage, error) {
		calls++
		return nil, wantErr
	}}
	search := NewKnowledgeSearchTool(client)
	for _, params := range []map[string]any{{}, {"query": ""}, {"query": 123}} {
		result, err := search.Execute(context.Background(), params)
		if result != nil || err == nil || err.Error() != "query is required" {
			t.Fatalf("params=%#v result=%#v error=%v", params, result, err)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid input called search %d times", calls)
	}
	result, err := search.Execute(context.Background(), map[string]any{"query": "格局"})
	if result != nil || !errors.Is(err, wantErr) || err.Error() != "knowledge search: unavailable" || calls != 1 {
		t.Fatalf("result=%#v error=%v calls=%d", result, err, calls)
	}
}

func TestKnowledgeCatalogToolForwardsDomainAndErrors(t *testing.T) {
	nodes := []knowledge.GraphNode{
		{ID: "book", Label: "书", Tags: []string{"目录"}},
		{ID: "book-s1", Label: "第一章"},
	}
	edges := []knowledge.GraphEdge{{Source: "book", Target: "book-s1"}}
	ctx := context.WithValue(context.Background(), struct{}{}, "marker")
	reader := knowledgeStub{graph: func(gotCtx context.Context, domain string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
		if gotCtx != ctx || domain != "bazi" {
			t.Fatalf("ctx=%v domain=%q", gotCtx, domain)
		}
		return nodes, edges, nil
	}}
	result, err := NewKnowledgeCatalogTool(reader).Execute(ctx, map[string]any{"domain": "bazi"})
	want := map[string]any{"total_pages": 2, "books": []map[string]any{{
		"name": "书", "slug": "book", "chapters": 1, "sample_titles": []string{"第一章"}, "tags": []string{"目录"},
	}}}
	if err != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("result=%#v error=%v", result, err)
	}

	failed := knowledgeStub{graph: func(context.Context, string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
		return nil, nil, context.Canceled
	}}
	result, err = NewKnowledgeCatalogTool(failed).Execute(context.Background(), nil)
	want = map[string]any{"error": "catalog unavailable: context canceled"}
	if err != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("result=%#v error=%v", result, err)
	}
}
