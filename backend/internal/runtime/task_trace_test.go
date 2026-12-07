// 用可控专家和审核回包从 Manager 入口验证用户可见结果、重派与任务隔离。
package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

func TestTaskTraceDispatchRecoveryAndExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name, outcome     string
		recover, parallel bool
	}{
		{"recover", "delivered", true, false}, {"exhaust", "undelivered", false, false}, {"independent", "partial", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			e := deliveryExecutor(t, &reviewFixture{}, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
				if tracing.TraceFromContext(ctx) != nil {
					t.Error("worker obtained parent trace")
				}
				tracing.SetTraceAttribute(ctx, "candidate", "private-draft-sentinel")
				if r.Domain == "bazi" && (calls.Add(1) == 1 || !tc.recover) {
					return specialists.Result{}, &specialists.Failure{Class: "generation", Code: "MODEL_UNAVAILABLE", Retryable: true, Message: "private-draft-sentinel"}
				}
				return specialists.Result{Domain: r.Domain, Summary: "从现有依据看可以先小步尝试。"}, nil
			})
			parts := []contracts.AnswerPart{reading("八字", "事业")}
			if tc.parallel {
				parts = append(parts, reading("紫微", "学业"))
			}
			st := state.NewSession("fixture")
			st.MergeProfile(completeProfileForResolver(2001))
			ctx, root := tracing.NewRealTracer(nil).StartTrace(context.Background(), "chat.turn")
			defer root.End()
			kind, out, err := e.Execute(ctx, &recordingSink{}, st, assignedRoute(parts...), "提问")
			if err != nil {
				t.Fatal(err)
			}
			tr := tracing.TraceFromContext(ctx)
			tr.FinishLocalDelivery(kind)
			d := tr.BuildRunInspection().Delivery
			if d == nil || d.Outcome != tc.outcome || len(d.Tasks) != len(parts) {
				t.Fatalf("delivery=%+v, answer=%s", d, out)
			}
			a := d.Tasks[0]
			if a.Attempt != 2 || a.OwnerID == "" || a.FirstFailure == nil || a.FirstFailure.Dispatch != 1 || a.FirstFailure.Code != "MODEL_UNAVAILABLE" || a.Recovered != tc.recover {
				t.Fatal(a)
			}
			if tc.recover {
				if a.FinalBlock != nil || !strings.Contains(out, "小步尝试") {
					t.Fatal(a, out)
				}
			} else if a.FinalBlock == nil || a.FinalBlock.Dispatch != 2 || !strings.Contains(out, "没有取得") {
				t.Fatal(a, out)
			}
			if tc.parallel {
				b := d.Tasks[1]
				if b.FirstFailure != nil || b.Attempt != 1 || b.Domain != "ziwei" || b.Delivery != "direct" {
					t.Fatal(b)
				}
			}
			raw, err := json.Marshal(tr)
			if err != nil || strings.Contains(string(raw), "private-draft-sentinel") {
				t.Fatal("private data escaped", err)
			}
		})
	}
}

func TestTaskTraceReviewRejectionIsSeparateFromGeneration(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "missing"; mark.Quote = "" }}
	e := deliveryExecutor(t, m, func(context.Context, specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: "bazi", Summary: "不应交付的候选。"}, nil
	})
	st := state.NewSession("fixture")
	st.MergeProfile(completeProfileForResolver(2001))
	ctx, root := tracing.NewRealTracer(nil).StartTrace(context.Background(), "chat.turn")
	defer root.End()
	kind, out, err := e.Execute(ctx, &recordingSink{}, st, assignedRoute(reading("八字", "事业")), "事业")
	if err != nil {
		t.Fatal(err)
	}
	tr := tracing.TraceFromContext(ctx)
	tr.FinishLocalDelivery(kind)
	a := tr.Delivery.Tasks[0]
	if a.FirstFailure == nil || a.FirstFailure.Stage != "review" || a.FinalBlock == nil || a.FinalBlock.Stage != "review" || strings.Contains(out, "不应交付") {
		t.Fatal(a, out)
	}
}
