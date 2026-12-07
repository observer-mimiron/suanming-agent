package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/mcp"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
)

func TestConversationDoesNotCollectOrReplaceProfile(t *testing.T) {
	st := state.NewSession("talk")
	st.MergeProfile(map[string]any{"year": 1990, "gender": "男"})
	st.RecordTurn("assistant", "先前的私人命盘")
	calls := 0
	e, err := NewExecutor(tools.NewRegistry(), specialists.NewRegistry(), nil, &llm.NoopClient{GenerateFn: func(_ context.Context, system string, messages []llm.Message) (string, llm.TokenUsage, error) {
		calls++
		for _, msg := range messages {
			if strings.Contains(msg.Content, "私人命盘") || strings.Contains(msg.Content, "1990") {
				t.Fatalf("non-consultation received chart history: %v", messages)
			}
		}
		return "可以，我听着。", llm.TokenUsage{}, nil
	}}, nil, ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	route := policy.Apply(schemas.SupervisorDecision{ConversationIntent: "smalltalk", PrimaryDomain: "bazi", TaskIntent: "collect_profile", Slots: schemas.DecisionSlots{Profile: map[string]any{"year": 2000}}}, st)
	turn, reply, err := e.Execute(context.Background(), nil, st, route, "先听我说说这件事。")
	if err != nil || turn != "smalltalk" || reply != "可以，我听着。" || calls != 1 || st.ActiveProfile()["year"] != 1990 || st.HasBaziResult() || st.HasZiWeiResult() {
		t.Fatalf("turn=%q reply=%q calls=%d profile=%v err=%v", turn, reply, calls, st.ActiveProfile(), err)
	}
}

func TestConceptConversationUsesNamedSources(t *testing.T) {
	passage := mcp.Passage{Content: "月令是用来判断的条件。", Quote: "用神专求月令。", Source: "knowledge://ref-bazi-ziping-s009 (论用神)"}
	for _, tc := range []struct {
		name, message         string
		found                 bool
		wantSearch, wantModel bool
	}{
		{"书中说法", "子平真诠为什么看重月令？", true, true, true},
		{"带书名的解释", "《子平真诠评注》论用神这一节怎么理解？", true, true, true},
		{"索引文", "论用神的原句是什么？", true, true, false},
		{"引文加讲解", "用白话解释一下《子平真诠》的原文。", true, true, true},
		{"未收录的书", "《未收书》为什么这样说？", false, true, true},
		{"只问概念", "月令是什么意思？", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var searchCalls, modelCalls int
			var passages []mcp.Passage
			if tc.found {
				passages = []mcp.Passage{passage}
			}
			reg := tools.NewRegistry()
			reg.Register(stubTool{name: "knowledge_search", result: map[string]any{"passages": passages}, calls: &searchCalls})
			e, err := NewExecutor(reg, specialists.NewRegistry(), nil, &llm.NoopClient{GenerateFn: func(_ context.Context, system string, messages []llm.Message) (string, llm.TokenUsage, error) {
				modelCalls++
				if messages[len(messages)-1].Content != tc.message || strings.Contains(system, passage.Content) != tc.found {
					t.Fatal("模型收到的问题或依据与本轮检索不符")
				}
				if tc.wantSearch && !strings.Contains(system, "若资料不足") {
					t.Fatal("漏检时未要求说明缺少依据")
				}
				return "模型解释", llm.TokenUsage{}, nil
			}}, nil, ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			st := state.NewSession("concept")
			route := policy.Apply(schemas.SupervisorDecision{ConversationIntent: "explain_concept"}, st)
			_, reply, err := e.Execute(context.Background(), nil, st, route, tc.message)
			if err != nil || (searchCalls == 1) != tc.wantSearch || (modelCalls == 1) != tc.wantModel || (!tc.wantModel && !strings.Contains(reply, passage.Quote)) {
				t.Fatalf("search=%d model=%d reply=%q err=%v", searchCalls, modelCalls, reply, err)
			}
		})
	}
}

func TestConceptConversationGroundsZiweiPalaceComparison(t *testing.T) {
	for _, tc := range []struct {
		message  string
		wantRule bool
	}{
		{"斗数命宫对不上，两个软件都用子时，先比较什么？", true},
		{"八字命宫怎么理解？", false},
		{"紫微斗数的四化是什么？", false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			called := false
			model := &llm.NoopClient{GenerateFn: func(_ context.Context, system string, _ []llm.Message) (string, llm.TokenUsage, error) {
				called = true
				if strings.Contains(system, "农历月序、时支") != tc.wantRule {
					t.Fatal("安命依据与所问方法不符")
				}
				return "已解释。", llm.TokenUsage{}, nil
			}}
			e, err := NewExecutor(tools.NewRegistry(), specialists.NewRegistry(), nil, model, nil, ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			st := state.NewSession("comparison")
			route := policy.Apply(schemas.SupervisorDecision{ConversationIntent: "explain_concept"}, st)
			turn, _, err := e.Execute(context.Background(), nil, st, route, tc.message)
			if err != nil || turn != "explain_concept" || !called {
				t.Fatalf("turn=%s called=%v err=%v", turn, called, err)
			}
		})
	}
}
