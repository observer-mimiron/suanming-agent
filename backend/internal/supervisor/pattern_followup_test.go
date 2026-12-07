package supervisor

import (
	"context"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/runtime"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// 使用偏离上下文的模拟决策，核对审批后计划继承上一轮方法。
func TestPriorBaziFollowupUsesExistingScope(t *testing.T) {
	for _, msg := range []string{"我的命格是啥", "这张盘有什么特别之处"} {
		t.Run(msg, func(t *testing.T) {
			st := state.NewSession("self-followup")
			st.MergeProfile(map[string]any{"year": 2012, "month": 11, "day": 10, "hour": 23, "gender": "女", "birthplace": "北京"})
			st.StoreChart(state.AssetKindBaziChart, map[string]any{"dayGan": "乙", "pillars": map[string]any{"year": "壬辰"}}, "test")
			st.Execution = contracts.ExecutionSnapshot{PrimaryDomain: "bazi", ConversationIntent: "consult", ConsultationKind: contracts.ConsultationKindNatalChart}
			calls := 0
			client := NewClient(&llm.NoopClient{}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
				calls++
				return schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "ziwei", SecondaryDomains: []string{"bazi"}, TaskIntent: "fortune_followup", Confidence: .9}, nil
			}}))
			route, err := client.Approve(context.Background(), msg, st)
			if err != nil || calls != 1 {
				t.Fatalf("route=%+v calls=%d err=%v", route, calls, err)
			}
			plan := runtime.NewManager(nil).BuildExecutionPlan(st, route, msg)
			if plan.Route.PrimaryDomain != "bazi" || plan.Route.ConsultationKind != contracts.ConsultationKindNatalChart || len(plan.Domains) != 1 || plan.Domains[0] != "bazi" || !plan.Route.PolicyHints.BaziTopicOnly || plan.Route.Slots.TimeScope != "" {
				t.Fatalf("错误继承范围: %+v", plan)
			}
		})
	}
}

// 明确要求两种方法和比较时，路由保留全部任务及依赖。
func TestExplicitComparisonSurvivesApproval(t *testing.T) {
	const msg = "用八字和紫微分别看这张盘的结构，再比较两者差异"
	parts := []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: msg, Question: "八字看结构", MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Anchor: msg, Question: "紫微看结构", MethodText: "紫微"},
		{Kind: "comparison", Source: "explicit", Anchor: "比较两者差异", Question: "比较两者差异", DependsOn: []int{0, 1}},
	}
	c := NewClient(&llm.NoopClient{}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		return schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "cross_domain_consult", Confidence: .9, AnswerParts: parts}, nil
	}}))
	route, err := c.Approve(context.Background(), msg, state.NewSession("explicit-comparison"))
	if err != nil || len(route.AnswerParts) != 3 || route.AnswerParts[0].MethodText != "八字" || route.AnswerParts[1].MethodText != "紫微" || len(route.AnswerParts[2].DependsOn) != 2 || route.AnswerParts[2].DependsOn[0] != 0 || route.AnswerParts[2].DependsOn[1] != 1 {
		t.Fatalf("明确对照被改写: %+v, %v", route, err)
	}
}
