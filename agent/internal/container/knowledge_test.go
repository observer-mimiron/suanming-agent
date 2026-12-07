package container_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/tool"
	"github.com/observer-mimiron/suanming-agent/internal/container"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/knowledgeclient"
)

func knowledgeRunner(t *testing.T, handler http.HandlerFunc) (*tool.ToolRunner, *atomic.Int32) {
	t.Helper()
	t.Chdir(t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	registry := tool.NewRegistry()
	container.RegisterKnowledgeTools(registry, knowledgeclient.NewClient(server.URL))
	return tool.NewToolRunner(registry), &calls
}

func TestRegisteredKnowledgeSearch(t *testing.T) {
	runner, calls := knowledgeRunner(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/wiki/retrieve" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("q") != "格局 四柱" || q.Get("limit") != "5" || q.Get("domain") != "bazi" {
			t.Errorf("query = %v", q)
		}
		fmt.Fprint(w, `{"results":[{"slug":"ref-bazi-ziping-s001","title":"方重审序","snippet":" 原文片段 ","quote":" 原文 "},{"slug":"empty","snippet":" "}]}`)
	})
	result := runner.Run(context.Background(), tool.ToolRunRequest{
		ToolName: "knowledge_search",
		Params:   map[string]any{"query": "格局 四柱", "top_k": float64(5), "domain": "bazi"},
	})
	if result.Status != tool.ToolRunStatusOK || result.Error != nil || result.Attempts != 1 || calls.Load() != 1 {
		t.Fatalf("search result = %+v, calls = %d", result, calls.Load())
	}
	data, ok := result.Data.(map[string]any)
	if !ok {
		t.Fatalf("search data type = %T", result.Data)
	}
	passages, ok := data["passages"].([]knowledge.Passage)
	if !ok || len(passages) != 1 {
		t.Fatalf("passages = %#v", data["passages"])
	}
	if passages[0].Content != "原文片段" || passages[0].Quote != "原文" ||
		passages[0].Source != "knowledge://ref-bazi-ziping-s001 (方重审序)" {
		t.Fatalf("passage = %+v", passages[0])
	}
}

func TestRegisteredKnowledgeSearchEmptyAndInvalid(t *testing.T) {
	runner, calls := knowledgeRunner(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/wiki/retrieve" || q.Get("q") != "无匹配" || q.Get("limit") != "3" || q.Has("domain") {
			t.Errorf("request = %s %v", r.URL.Path, q)
		}
		fmt.Fprint(w, `{"results":[]}`)
	})
	result := runner.Run(context.Background(), tool.ToolRunRequest{
		ToolName: "knowledge_search", Params: map[string]any{"query": "无匹配"},
	})
	data, ok := result.Data.(map[string]any)
	if result.Status != tool.ToolRunStatusOK || result.Error != nil || !ok || result.Attempts != 1 || calls.Load() != 1 {
		t.Fatalf("empty search = %+v, calls = %d", result, calls.Load())
	}
	passages, ok := data["passages"].([]knowledge.Passage)
	if !ok || passages == nil || len(passages) != 0 {
		t.Fatalf("empty passages = %#v", data["passages"])
	}
	invalid := runner.Run(context.Background(), tool.ToolRunRequest{ToolName: "knowledge_search"})
	if invalid.Status != tool.ToolRunStatusError || invalid.ErrorClass != tool.ToolErrorInvalidParams || invalid.Attempts != 0 || calls.Load() != 1 {
		t.Fatalf("invalid search = %+v, calls = %d", invalid, calls.Load())
	}
}

func TestRegisteredKnowledgeSearchRetriesServiceFailure(t *testing.T) {
	runner, calls := knowledgeRunner(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	result := runner.Run(context.Background(), tool.ToolRunRequest{
		ToolName: "knowledge_search", Params: map[string]any{"query": "格局", "domain": "bazi"},
	})
	if result.Status != tool.ToolRunStatusError || result.Error == nil || result.ErrorClass != tool.ToolErrorInternal ||
		result.Attempts != 2 || calls.Load() != 2 || knowledgeclient.SearchFailureKind(result.Error) != knowledgeclient.SearchFailureHTTP {
		t.Fatalf("failed search = %+v, calls = %d", result, calls.Load())
	}
}

func TestRegisteredKnowledgeCatalog(t *testing.T) {
	runner, calls := knowledgeRunner(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/wiki/graph" || r.URL.Query().Get("domain") != "bazi" ||
			r.URL.Query().Has("prefix") {
			t.Errorf("request = %s %s %v", r.Method, r.URL.Path, r.URL.Query())
		}
		fmt.Fprint(w, `{"nodes":[{"id":"ref-bazi-ziping","label":"子平","tags":["目录"]},{"id":"ref-bazi-ziping-s001","label":"第一章"},{"id":"ref-bazi-sanming-s045","label":"别书"}],"edges":[{"source":"ref-bazi-ziping","target":"ref-bazi-ziping-s001"},{"source":"ref-bazi-ziping","target":"ref-bazi-sanming-s045"}]}`)
	})
	result := runner.Run(context.Background(), tool.ToolRunRequest{
		ToolName: "knowledge_catalog", Params: map[string]any{"domain": "bazi", "prefix": "兼容旧参数"},
	})
	if result.Status != tool.ToolRunStatusOK || result.Error != nil || result.Attempts != 1 || calls.Load() != 1 {
		t.Fatalf("catalog result = %+v, calls = %d", result, calls.Load())
	}
	data, ok := result.Data.(map[string]any)
	if !ok || data["total_pages"] != 3 {
		t.Fatalf("catalog data = %#v", result.Data)
	}
	books, ok := data["books"].([]map[string]any)
	if !ok || len(books) != 1 || books[0]["name"] != "子平" || books[0]["chapters"] != 1 {
		t.Fatalf("catalog books = %#v", data["books"])
	}
	titles, ok := books[0]["sample_titles"].([]string)
	if !ok || len(titles) != 1 || titles[0] != "第一章" {
		t.Fatalf("sample titles = %#v", books[0]["sample_titles"])
	}
}

func TestRegisteredKnowledgeCatalogServiceFailure(t *testing.T) {
	runner, calls := knowledgeRunner(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/wiki/graph" || r.URL.RawQuery != "" {
			t.Errorf("unexpected request %s", r.URL.String())
		}
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	})
	result := runner.Run(context.Background(), tool.ToolRunRequest{ToolName: "knowledge_catalog"})
	data, ok := result.Data.(map[string]any)
	if result.Status != tool.ToolRunStatusOK || result.Error != nil || !ok || result.Attempts != 1 || calls.Load() != 1 {
		t.Fatalf("catalog failure = %+v, calls = %d", result, calls.Load())
	}
	message, _ := data["error"].(string)
	if !strings.Contains(message, "catalog unavailable") || !strings.Contains(message, "503") {
		t.Fatalf("catalog error = %q", message)
	}
}
