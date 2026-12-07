package expert

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	einomodel "github.com/cloudwego/eino/components/model"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
	apptool "github.com/observer-mimiron/suanming-agent/internal/application/agent/tool"
	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/knowledgeclient"
)

// twoTurnKnowledgeModel 固定发起知识工具调用，并保存再次调用时收到的工具消息。
type twoTurnKnowledgeModel struct {
	mu          sync.Mutex
	attempted   string
	calls       int
	toolMessage string
}

func (m *twoTurnKnowledgeModel) WithTools([]*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	return m, nil
}

func (m *twoTurnKnowledgeModel) Stream(context.Context, []*schema.Message, ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, fmt.Errorf("unexpected streaming call")
}

func (m *twoTurnKnowledgeModel) Generate(_ context.Context, messages []*schema.Message, _ ...einomodel.Option) (*schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.calls == 1 {
		args, err := json.Marshal(map[string]any{"query": "事业", "top_k": 3, "domain": m.attempted})
		if err != nil {
			return nil, err
		}
		return schema.AssistantMessage("", []schema.ToolCall{{
			ID: "knowledge-call", Type: "function",
			Function: schema.FunctionCall{Name: "knowledge_search", Arguments: string(args)},
		}}), nil
	}
	if m.calls != 2 {
		return nil, fmt.Errorf("unexpected model invocation %d", m.calls)
	}
	for _, message := range messages {
		if message.Role == schema.Tool && message.ToolCallID == "knowledge-call" {
			m.toolMessage = message.Content
		}
	}
	if m.toolMessage == "" {
		return nil, fmt.Errorf("knowledge tool message was not returned to model")
	}
	return schema.AssistantMessage("完成", nil), nil
}

func TestADKKnowledgeToolProvidesApprovedDomainEvidence(t *testing.T) {
	t.Chdir(t.TempDir())
	var mu sync.Mutex
	var observedDomains, observedQueries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/wiki/retrieve" {
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		domain := r.URL.Query().Get("domain")
		query := r.URL.Query().Get("q")
		mu.Lock()
		observedDomains = append(observedDomains, domain)
		observedQueries = append(observedQueries, query)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch domain {
		case "bazi":
			_, _ = w.Write([]byte(`{"results":[{"slug":"bazi-source","title":"八字章节","snippet":"八字事业原文","quote":"八字引文"}]}`))
		case "ziwei":
			_, _ = w.Write([]byte(`{"results":[{"slug":"ziwei-source","title":"紫微章节","snippet":"紫微事业原文","quote":"紫微引文"}]}`))
		default:
			t.Errorf("unapproved request domain %q", domain)
			http.Error(w, "unknown domain", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	for _, tc := range []struct {
		domain, attempted string
		want              knowledge.Passage
	}{
		{domain: "bazi", attempted: "ziwei", want: knowledge.Passage{Content: "八字事业原文", Source: "knowledge://bazi-source (八字章节)", Quote: "八字引文"}},
		{domain: "ziwei", attempted: "bazi", want: knowledge.Passage{Content: "紫微事业原文", Source: "knowledge://ziwei-source (紫微章节)", Quote: "紫微引文"}},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			reg := apptool.NewRegistry()
			reg.Register(apptool.NewKnowledgeSearchTool(knowledgeclient.NewClient(server.URL)))
			tools, err := BuildKnowledgeAdapters(reg, []string{"knowledge_search"}, tc.domain, nil)
			if err != nil {
				t.Fatal(err)
			}
			model := &twoTurnKnowledgeModel{attempted: tc.attempted}
			agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
				Name: "test_expert", Description: "test", Instruction: "使用知识工具", Model: model, MaxIterations: 3,
				ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: []einotool.BaseTool(tools)}},
			})
			if err != nil {
				t.Fatal(err)
			}
			iter := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: false}).Query(ctx, "事业")
			var final string
			for {
				event, ok := iter.Next()
				if !ok {
					break
				}
				if event.Err != nil {
					t.Fatalf("ADK run: %v", event.Err)
				}
				if event.Output != nil && event.Output.MessageOutput != nil && event.Output.MessageOutput.Message != nil &&
					event.Output.MessageOutput.Message.Role == schema.Assistant && event.Output.MessageOutput.Message.Content != "" {
					final = event.Output.MessageOutput.Message.Content
				}
			}
			model.mu.Lock()
			calls, toolMessage := model.calls, model.toolMessage
			model.mu.Unlock()
			passages := CollectReadingPassages(nil, toolMessage)
			if final != "完成" || calls != 2 || !reflect.DeepEqual(passages, []knowledge.Passage{tc.want}) {
				t.Fatalf("final=%q model calls=%d tool message=%s passages=%#v", final, calls, toolMessage, passages)
			}
		})
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(observedDomains, []string{"bazi", "ziwei"}) ||
		!reflect.DeepEqual(observedQueries, []string{"事业", "事业"}) {
		t.Fatalf("domains=%v queries=%v", observedDomains, observedQueries)
	}
}
