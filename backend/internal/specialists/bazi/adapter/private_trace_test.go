// 回放真实 Schema、八字失败分类和业务修复节点，只替换模型文本。
package adapter

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/repair"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

type traceTextAgent string

func (a traceTextAgent) Name(context.Context) string        { return "trace_fixture" }
func (a traceTextAgent) Description(context.Context) string { return "回放固定响应" }
func (a traceTextAgent) Run(context.Context, *adk.AgentInput, ...adk.AgentRunOption) *adk.AsyncIterator[*adk.AgentEvent] {
	it, g := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	go func() {
		defer g.Close()
		g.Send(&adk.AgentEvent{Output: &adk.AgentOutput{MessageOutput: &adk.MessageVariant{Message: schema.AssistantMessage(string(a), nil)}}})
	}()
	return it
}

type traceTextBuilder struct{ answers []string }

func (b *traceTextBuilder) BuildEphemeralInnerAgent(context.Context, specialists.Config, *specialists.SessionView) (adk.Agent, error) {
	a := b.answers[0]
	b.answers = b.answers[1:]
	return traceTextAgent(a), nil
}

func TestPrivateBaziRepairDiagnostics(t *testing.T) {
	const valid = `{"status":"accepted","trajectory":"withheld","summary":"PRIVATE_DRAFT","period_claims":[{"period_ref":"dayun[0]","period_effect":"undetermined","verdict":"PRIVATE_DRAFT","fact_refs":["dayun[0].ganzhi"],"relation_refs":[],"claim_refs":[],"evidence_topics":[],"confidence":"保守判断"}]}`
	invalid := strings.Replace(valid, `"status":"accepted"`, `"status":"PRIVATE_DRAFT"`, 1)
	for _, tc := range []struct {
		name, second string
		recover      bool
	}{{"recover", valid, true}, {"exhaust", invalid, false}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, root := tracing.NewRealTracer(nil).StartTrace(context.Background(), "chat.turn")
			defer root.End()
			tr := tracing.TraceFromContext(ctx)
			status := contracts.AssignmentStatus{ID: "task-1", PartID: "part-1", Domain: "bazi", Attempt: 1}
			tracing.BindLocalTask(ctx, status, "reading", "整体吧", "本人")
			private := tracing.PrivateWorkerContext(tracing.LocalTaskContext(ctx, status.ID, 1))
			builder := &traceTextBuilder{[]string{invalid, tc.second}}
			e := &Executor{builder: builder}
			view := &specialists.SessionView{}
			private = withBaziGraphRuntime(private, &baziGraphRuntime{Executor: e, Session: view})
			in := &baziInternalGraphState{Phase: baziPhaseLifetime}
			in.ChartState.Input.Dayun = map[string]any{"dayun_analyzed": []map[string]any{{"ganzhi": "甲子"}}}
			if _, err := e.baziLifetimeDayunJudgmentNode(private, in); err != nil || in.Failure.FailureCode == "" {
				t.Fatal(in.Failure, err)
			}
			in.Phase = baziPhaseRepair
			if _, err := e.baziRepairNode(private, in); err != nil || len(builder.answers) != 0 {
				t.Fatal(in.RepairAction, err)
			}
			if tc.recover {
				if _, err := e.baziContractCheckNode(private, in); err != nil || !in.LifetimeAccepted {
					t.Fatal(in.Failure, err)
				}
				status.State, status.Coverage, status.Delivery = "succeeded", "covered", "direct"
			} else {
				builder.answers = []string{invalid}
				if _, err := e.baziRepairNode(private, in); err != nil || !repair.BudgetExhausted(in.RepairState, in.RepairFailure.Failure()) {
					t.Fatal("expected exhausted repair budget", err)
				}
				if _, err := e.baziHardErrorNode(private, in); err != nil {
					t.Fatal(err)
				}
				status.State, status.Coverage, status.Reason = "failed", "missing", "specialist"
			}
			tracing.SetLocalExecutionSnapshot(tr, contracts.ExecutionSnapshot{PrimaryDomain: "bazi", Assignments: []contracts.AssignmentStatus{status}})
			tr.FinishLocalDelivery("agent_reading")
			a := tr.Delivery.Tasks[0]
			if a.FirstFailure == nil || a.FirstFailure.Field != "status" || a.FirstFailure.Code != "schema_error" || a.Recovered != tc.recover {
				t.Fatal(a)
			}
			if !tc.recover && (a.FinalBlock == nil || a.FinalBlock.Stage != "lifetime_synthesis") {
				t.Fatal(a.FinalBlock)
			}
			raw, err := json.Marshal(tr)
			if err != nil || !strings.Contains(string(raw), "internal_repair") || strings.Contains(string(raw), "PRIVATE_DRAFT") {
				t.Fatal("unsafe or missing repair trace", err)
			}
		})
	}
}
