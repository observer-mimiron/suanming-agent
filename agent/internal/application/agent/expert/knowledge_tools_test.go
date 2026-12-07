package expert

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
	apptool "github.com/observer-mimiron/suanming-agent/internal/application/agent/tool"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/knowledgeclient"
)

func TestKnowledgeAdaptersBindDomainAndRespectWhitelist(t *testing.T) {
	t.Chdir(t.TempDir())
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("domain") != "ziwei" {
			t.Errorf("request domain=%q", r.URL.Query().Get("domain"))
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/wiki/retrieve":
			_, _ = w.Write([]byte(`{"results":[{"slug":"ref-bazi-ziping-s009","title":"论用神","snippet":"片段","quote":"原句"}]}`))
		case "/api/wiki/graph":
			_, _ = w.Write([]byte(`{"nodes":[{"id":"book","label":"书","tags":["目录"]},{"id":"book-s1","label":"章节"}],"edges":[{"source":"book","target":"book-s1"}]}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()
	reg := apptool.NewRegistry()
	client := knowledgeclient.NewClient(server.URL)
	reg.Register(apptool.NewKnowledgeSearchTool(client))
	reg.Register(apptool.NewKnowledgeCatalogTool(client))

	adapters, err := BuildKnowledgeAdapters(reg, []string{"knowledge_search", "unknown", "knowledge_catalog"}, "ziwei", nil)
	if err != nil || len(adapters) != 2 {
		t.Fatalf("adapters=%d err=%v", len(adapters), err)
	}
	search := adapters[0].(einotool.InvokableTool)
	info, err := search.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	schemaJSON, err := json.Marshal(info)
	if err != nil || strings.Contains(string(schemaJSON), `"domain"`) {
		t.Fatalf("search schema=%s err=%v", schemaJSON, err)
	}
	raw, err := search.InvokableRun(context.Background(), `{"query":"事业","top_k":3,"domain":"qimen"}`)
	if err != nil {
		t.Fatal(err)
	}
	passages := CollectReadingPassages(nil, raw)
	want := []knowledge.Passage{{Content: "片段", Source: "knowledge://ref-bazi-ziping-s009 (论用神)", Quote: "原句"}}
	if !reflect.DeepEqual(passages, want) {
		t.Fatalf("passages=%#v raw=%s", passages, raw)
	}
	raw, err = adapters[1].(einotool.InvokableTool).InvokableRun(context.Background(), `{"domain":"bazi"}`)
	if err != nil || !strings.Contains(raw, `"total_pages":2`) || !strings.Contains(raw, `"第一章"`) && !strings.Contains(raw, `"章节"`) {
		t.Fatalf("catalog=%s err=%v", raw, err)
	}
	mu.Lock()
	gotPaths := append([]string(nil), paths...)
	mu.Unlock()
	if !reflect.DeepEqual(gotPaths, []string{"/api/wiki/retrieve", "/api/wiki/graph"}) {
		t.Fatalf("paths=%v", gotPaths)
	}
	onlyCatalog, err := BuildKnowledgeAdapters(reg, []string{"knowledge_catalog"}, "qimen", nil)
	if err != nil || len(onlyCatalog) != 1 {
		t.Fatalf("catalog whitelist len=%d err=%v", len(onlyCatalog), err)
	}
	if info, _ := onlyCatalog[0].Info(context.Background()); info.Name != "knowledge_catalog" {
		t.Fatalf("unexpected tool %q", info.Name)
	}
	unregistered := apptool.NewRegistry()
	adapters, err = BuildKnowledgeAdapters(unregistered, []string{"knowledge_search"}, "bazi", nil)
	if err != nil || len(adapters) != 0 {
		t.Fatalf("unregistered tools=%d err=%v", len(adapters), err)
	}
	if _, err = BuildKnowledgeAdapters(reg, []string{"knowledge_search"}, "", nil); err == nil {
		t.Fatal("missing approved domain accepted")
	}
}

type failingKnowledge struct {
	searchCalls int
}

func (f *failingKnowledge) SearchInDomain(context.Context, string, int, string) ([]knowledge.Passage, error) {
	f.searchCalls++
	return nil, errors.New("private upstream failure")
}

func (f *failingKnowledge) GetGraphInDomain(context.Context, string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
	return nil, nil, errors.New("private upstream failure")
}

func TestKnowledgeAdaptersPreserveFailureAndBudgets(t *testing.T) {
	client := &failingKnowledge{}
	reg := apptool.NewRegistry()
	reg.Register(apptool.NewKnowledgeSearchTool(client))
	reg.Register(apptool.NewKnowledgeCatalogTool(client))
	adapters, err := BuildKnowledgeAdapters(reg, []string{"knowledge_search", "knowledge_catalog"}, "bazi", nil)
	if err != nil {
		t.Fatal(err)
	}
	search := adapters[0].(einotool.InvokableTool)
	if _, err := search.InvokableRun(context.Background(), `{"query":""}`); err == nil || !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("invalid query err=%v", err)
	}
	for i := 0; i < 2; i++ {
		raw, err := search.InvokableRun(context.Background(), `{"query":"格局"}`)
		if err != nil || raw != `{"passages":[],"fallback":true,"degrade_reason":"knowledge_unavailable"}` {
			t.Fatalf("fallback=%s err=%v", raw, err)
		}
	}
	if client.searchCalls != 4 {
		t.Fatalf("failed search calls=%d, want 4 with retry", client.searchCalls)
	}
	raw, err := search.InvokableRun(context.Background(), `{"query":"格局"}`)
	if err != nil || !strings.Contains(raw, `"budget_exceeded":true`) || client.searchCalls != 4 {
		t.Fatalf("budget response=%s err=%v calls=%d", raw, err, client.searchCalls)
	}
	catalog := adapters[1].(einotool.InvokableTool)
	raw, err = catalog.InvokableRun(context.Background(), "{}")
	if err != nil || !strings.Contains(raw, "catalog unavailable: private upstream failure") {
		t.Fatalf("catalog error=%s err=%v", raw, err)
	}
	raw, err = catalog.InvokableRun(context.Background(), "{}")
	if err != nil || !strings.Contains(raw, "目录已在上一条") {
		t.Fatalf("catalog budget=%s err=%v", raw, err)
	}
}

func TestCollectReadingPassagesIgnoresInvalidAndDuplicates(t *testing.T) {
	first := knowledge.Passage{Source: "book", Content: "text", Quote: "quote"}
	got := CollectReadingPassages([]knowledge.Passage{first}, `{"summary":"not evidence","passages":[{"source":"book","content":"text","quote":"quote"},{"source":"other","content":"second"},{"source":"","content":"no source"},{"source":"book","content":" "}]}`)
	want := []knowledge.Passage{first, {Source: "other", Content: "second"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("passages=%#v", got)
	}
	if got = CollectReadingPassages(got, "{"); !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid payload changed passages=%#v", got)
	}
}
