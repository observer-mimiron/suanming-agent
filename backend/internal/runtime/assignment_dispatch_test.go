package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

type assignmentRunnerFunc func(context.Context, specialists.Request) (specialists.Result, error)

func (f assignmentRunnerFunc) Run(c context.Context, r specialists.Request) (specialists.Result, error) {
	return f(c, r)
}
func assignedTestExecutor(t *testing.T, run assignmentRunnerFunc) *Executor {
	t.Helper()
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	registry := specialists.NewRegistry()
	registry.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, run)
	e, err := NewExecutor(reg, registry, nil, nil, nil, ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func TestAssignedGraphWorstSerialRetriesAndCap(t *testing.T) {
	for range 3 {
		release, ok := assignmentWorkers.acquire(context.Background())
		if !ok {
			t.Fatal("permit")
		}
		defer release()
	}
	e := assignedTestExecutor(t, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: "bazi", Summary: "不合格的来源", OwnerID: "错误归属"}, nil
	})
	s := state.NewSession("six")
	s.MergeProfile(completeProfileForResolver(2001))
	r := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "interpret_chart", Confidence: 1}
	for range 7 {
		r.AnswerParts = append(r.AnswerParts, contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: "学业", Question: "学业"})
	}
	_, text, err := e.Execute(context.Background(), &recordingSink{}, s, r, "学业")
	if err != nil || strings.Contains(text, "不合格的来源") {
		t.Fatal(text, err)
	}
	if len(s.Execution.Assignments) != 7 {
		t.Fatal(s.Execution)
	}
	for i, x := range s.Execution.Assignments {
		if i < 6 && (x.Attempt != 2 || x.Reason != "binding") || i == 6 && (x.Attempt != 0 || x.Reason != "budget") {
			t.Fatal(i, x)
		}
	}
}

// 同一次分题执行使用整轮剩余时间，独立运行时也能取得五分钟时限。
func TestAssignedWorkerUsesTurnDeadline(t *testing.T) {
	for _, tc := range []struct {
		name          string
		parentTimeout time.Duration
	}{
		{"独立调用", 0},
		{"路由已用去部分时间", 3 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			start := time.Now()
			earliest := start.Add(5*time.Minute - 10*time.Second)
			if tc.parentTimeout > 0 {
				deadline := start.Add(tc.parentTimeout)
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, deadline)
				defer cancel()
				earliest = deadline.Add(-10 * time.Second)
			}
			var workerDeadline time.Time
			e := assignedTestExecutor(t, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
				workerDeadline, _ = ctx.Deadline()
				return specialists.Result{}, context.Canceled
			})
			s := state.NewSession("deadline")
			s.MergeProfile(completeProfileForResolver(2001))
			route := policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: "学业", Question: "学业"}}}
			_, _, err := e.Execute(ctx, &recordingSink{}, s, route, "学业")
			latest := earliest
			if tc.parentTimeout == 0 {
				latest = time.Now().Add(5*time.Minute - 10*time.Second)
			}
			if err != nil || workerDeadline.Before(earliest) || workerDeadline.After(latest) {
				t.Fatalf("worker deadline = %v, want [%v, %v], err = %v", workerDeadline, earliest, latest, err)
			}
		})
	}
}

func TestAssignedWorkerCancelsWithoutLateWrite(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	e := assignedTestExecutor(t, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
		close(started)
		<-release
		return specialists.Result{Domain: "bazi", Summary: "迟到"}, nil
	})
	s := state.NewSession("timeout")
	s.MergeProfile(completeProfileForResolver(2001))
	r := policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: "学业", Question: "学业"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	_, out, err := e.Execute(ctx, &recordingSink{}, s, r, "学业")
	if err != nil || strings.Contains(out, "迟到") || len(s.Assets) > 0 {
		t.Fatal(out, err)
	}
	select {
	case <-started:
	default:
		t.Fatal("worker not started")
	}
}

// 连续四个已过期且不退出的 worker 占满许可时，新任务立即失败，释放后可再执行。
func TestAssignmentPoolExpiredWorkerCapacity(t *testing.T) {
	p := assignmentPool{slots: make(chan struct{}, 4), active: map[*time.Time]context.Context{}}
	for i := 0; i < 4; i++ {
		start := time.Now().Add(-4 * time.Minute)
		ctx, cancel := context.WithDeadline(context.Background(), start.Add(time.Second))
		defer cancel()
		p.slots <- struct{}{}
		p.active[&start] = ctx
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, ok := p.acquire(ctx); ok || ctx.Err() != nil || !p.alerted {
		t.Fatal("未及时拒绝耗尽的容量")
	}
	for start := range p.active {
		delete(p.active, start)
		<-p.slots
		break
	}
	free, ok := p.acquire(ctx)
	if !ok {
		t.Fatal("未恢复容量")
	}
	free()
}

// 整轮专题提示不能把不同的完整解读也压缩成专题。
func TestAssignedScopeIsBoundToEachQuestion(t *testing.T) {
	s := state.NewSession("scope")
	s.MergeProfile(completeProfileForResolver(2001))
	r := policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: "完整解读", Question: "完整分析八字"},
		{Kind: "reading", Source: "explicit", Anchor: "只看学业", Question: "只看学业"},
	}}
	turn := prepareAssignedTurn(s, r, "完整解读，只看学业", time.Now())
	if len(turn.parts) != 2 || turn.parts[0].status.State != "ready" || turn.parts[1].status.State != "ready" || turn.parts[0].plan.Route.PolicyHints.BaziTopicOnly || !turn.parts[1].plan.Route.PolicyHints.BaziTopicOnly {
		t.Fatalf("各任务范围错误：%+v", turn.parts)
	}
}

func TestScalarReadingReviewEligibility(t *testing.T) {
	base := ExecutionPlan{natalQuestion: "只看学业", Domains: []string{"bazi"}, Route: policy.ApprovedRoute{
		PrimaryDomain: "bazi", ConsultationKind: contracts.ConsultationKindNatalChart,
		Gate: contracts.GateContract{Admitted: true, ExecutionMode: "execute"},
	}}
	cases := []struct {
		name   string
		change func(*ExecutionPlan)
		want   bool
	}{
		{"专题", func(*ExecutionPlan) {}, true},
		{"指定一年", func(p *ExecutionPlan) {
			p.natalQuestion = "2027年学业"
			p.Route.Slots.TimeScope = "2027年"
			p.TurnContext.TemporalGranularity = "year"
		}, true},
		{"事实查询", func(p *ExecutionPlan) { p.ChartFact = "day_master" }, false},
		{"直接答复", func(p *ExecutionPlan) { p.FollowupMode = followupModeDirect }, false},
		{"复用旧答案", func(p *ExecutionPlan) { p.FollowupMode = followupModeReuseArtifact }, false},
		{"等待澄清", func(p *ExecutionPlan) { p.Route.NeedsClarification = true }, false},
		{"未准入", func(p *ExecutionPlan) { p.Route.Gate.Admitted = false }, false},
		{"多领域", func(p *ExecutionPlan) { p.Domains = []string{"bazi", "ziwei"} }, false},
		{"健康", func(p *ExecutionPlan) { p.Route.ConsultationKind = contracts.ConsultationKindHealthRisk }, false},
		{"问事", func(p *ExecutionPlan) { p.Route.ConsultationKind = contracts.ConsultationKindEventQuestion }, false},
		{"完整解读", func(p *ExecutionPlan) { p.natalQuestion = "完整分析八字" }, false},
		{"非单年时间", func(p *ExecutionPlan) {
			p.Route.Slots.TimeScope = "2027年3月"
			p.TurnContext.TemporalGranularity = "month"
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := base
			tc.change(&p)
			_, ok := scalarReadingPart(p, p.natalQuestion)
			if ok != tc.want {
				t.Fatalf("eligible=%v plan=%+v", ok, p)
			}
		})
	}
}

func TestScalarReadingPreservesPlainLanguageStyle(t *testing.T) {
	message := "我最近第一次带新人。请用八字看看我带人有什么容易踩的坑，说人话。"
	plan := ExecutionPlan{natalQuestion: message, Domains: []string{"bazi"}, Route: policy.ApprovedRoute{
		PrimaryDomain: "bazi", ConsultationKind: contracts.ConsultationKindNatalChart,
		PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, Gate: contracts.GateContract{Admitted: true, ExecutionMode: "execute"},
	}}
	part, ok := scalarReadingPart(plan, message)
	if !ok || part.Style != "说人话" {
		t.Fatalf("单题遗漏表达要求: ok=%v part=%+v", ok, part)
	}
}

func TestScalarReadingDoesNotSendOtherPersonsBackground(t *testing.T) {
	message := "我表妹最近总是失眠，问的是我自己：请用八字看看我在合作中有什么问题。"
	plan := ExecutionPlan{natalQuestion: message, Domains: []string{"bazi"}, Route: policy.ApprovedRoute{
		PrimaryDomain: "bazi", ConsultationKind: contracts.ConsultationKindNatalChart,
		PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, Gate: contracts.GateContract{Admitted: true, ExecutionMode: "execute"},
	}}
	part, ok := scalarReadingPart(plan, message)
	if !ok || strings.Contains(part.Question, "失眠") || !strings.Contains(part.Question, "合作") {
		t.Fatalf("他人背景进入本人问题: ok=%v part=%+v", ok, part)
	}
}
