// 复验待答问题在切换话题、跨年和资料更新时的行为。
package runtime

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestPendingComparisonResumesOriginalYearAndSource(t *testing.T) {
	ctx := context.Background()
	s := state.NewSession("resume")
	s.SetActiveSubject("姐姐")
	s.MergeProfile(completeProfileForResolver(2001))
	old := reading("八字", "姐姐明年学业")
	old.Subjects = []string{"姐姐"}
	old.PeriodText = "明年"
	young := reading("八字", "妹妹明年学业")
	young.Subjects = []string{"妹妹"}
	young.PeriodText = "明年"
	route := assignedRoute(old, young, derived("comparison", "比较两人的学业"))
	var n atomic.Int32
	m := &reviewFixture{draft: func(i reviewItem) string { return "两人各有可用的学习方式。" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		n.Add(1)
		return specialists.Result{Domain: r.Domain, Summary: r.Session.Subject + "在" + r.Period + "可以调整学习节奏。"}, nil
	})
	_, txt, err := e.Execute(ctx, &recordingSink{}, s, route, "请比较姐姐和妹妹明年的学业")
	if err != nil || s.Pending == nil || n.Load() != 1 || !strings.Contains(txt, "妹妹") {
		t.Fatal(txt, s.Pending, n.Load(), err)
	}
	s.RecordTurn("assistant", txt)
	s.ConfirmPendingDelivery()
	original := s.Pending.AskedAt
	year := original.Year() + 1
	// 模拟问在年末、补在次年，保留同一个问题的原始年份和已交付区间。
	s.Pending.AskedAt = time.Date(year-1, 12, 31, 22, 0, 0, 0, original.Location())
	independent := reading("八字", "姐姐的家庭")
	independent.Subjects = []string{"姐姐"}
	_, _, err = e.Execute(ctx, &recordingSink{}, s, assignedRoute(independent), "姐姐的家庭")
	if err != nil || s.Pending == nil {
		t.Fatal(err)
	}
	resume := policy.ApprovedRoute{ResumePending: true, PrimaryDomain: "bazi", Slots: schemas.DecisionSlots{Profile: completeProfileForResolver(2005)}}
	resumedAt := time.Date(year, 1, 1, 10, 0, 0, 0, original.Location())
	future := prepareAssignedTurn(s.Clone(), resume, "妹妹的资料", resumedAt)
	if !future.askedAt.Equal(s.Pending.AskedAt) || future.parts[1].plan.TurnContext.QuestionTime != s.Pending.AskedAt.Format(time.RFC3339) || !strings.Contains(future.parts[1].plan.natalQuestion, strconv.Itoa(year)) {
		t.Fatal(future.parts[1].plan)
	}
	_, out, err := e.Execute(ctx, &recordingSink{}, s, resume, "妹妹的资料")
	if err != nil || s.Pending != nil || s.Subject != "姐姐" || n.Load() != 3 || !strings.Contains(out, "两人各有") || len(s.Execution.Assignments) != 3 || s.Execution.Assignments[0].Attempt != 0 || !strings.HasPrefix(s.Execution.Assignments[1].PeriodStart, strconv.Itoa(year)) {
		t.Fatal(out, err, n.Load(), s.Execution.Assignments)
	}
}
func TestDeliveryRephrasePreservesPreviousPartialAnswer(t *testing.T) {
	for _, withHistory := range []bool{false, true} {
		s := state.NewSession("rewrite")
		old := "仅八字提示可能适合稳步调整，紫微结果缺失。"
		if withHistory {
			s.RecordTurn("assistant", old)
		}
		m := &reviewFixture{draft: func(i reviewItem) string {
			if i.Sources["previous"] != old {
				t.Fatal(i.Sources)
			}
			return "可以考虑慢慢调，紫微这次没算出来。"
		}}
		e := deliveryExecutor(t, m, func(context.Context, specialists.Request) (specialists.Result, error) {
			t.Error("改写触发了专家")
			return specialists.Result{}, nil
		})
		p := contracts.AnswerPart{Kind: "rephrase", Source: "context", Question: "说简单点", Anchor: "说简单点"}
		_, out, err := e.Execute(context.Background(), &recordingSink{}, s, assignedRoute(p), "说简单点")
		if err != nil || len(s.Assets) > 0 || strings.Contains(out, "慢慢调") != withHistory || strings.Contains(out, "发给我") == withHistory {
			t.Fatal(out, err)
		}
	}
}

func TestPendingChoiceOnlyBindsOneExplicitCandidate(t *testing.T) {
	for _, tc := range []struct{ msg, named, want string }{
		{"妹妹", "妹妹", "妹妹"},
		{"看姐姐", "姐姐", "姐姐"},
		{"不是妹妹", "妹妹", ""},
		{"不是姐姐，是妹妹", "妹妹", "妹妹"},
		{"姐姐和妹妹", "妹妹", ""},
		{"妈妈", "妈妈", ""},
		{"她", "她", ""},
		{"2016年", "妹妹", ""},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			st := state.NewSession("choice")
			p := reading("八字", "她明年的学业")
			p.Subjects = []string{"姐姐", "妹妹"}
			at := time.Now()
			st.Pending = &state.PendingRequest{Version: 1, AskedAt: at, Parts: []contracts.AnswerPart{p}, Waiting: []int{0}}
			route := policy.ApprovedRoute{ResumePending: true, Slots: schemas.DecisionSlots{TargetSubject: tc.named, Profile: map[string]any{"year": 2016}}}
			turn := prepareAssignedTurn(st, route, tc.msg, at)
			part := turn.parts[0]
			if part.label != tc.want {
				t.Fatalf("绑定对象 %q，期望 %q", part.label, tc.want)
			}
			if tc.want == "" && (part.status.Reason != "subject" || len(st.ProfileRevisions) != 0) {
				t.Fatalf("指代未消除时应继续询问且不写入资料：%+v，资料 %v", part.status, st.ProfileRevisions)
			}
			if tc.want != "" && (len(st.ProfileRevisions) != 1 || st.ProfileRevisions[0].SubjectID != part.status.SubjectID) {
				t.Fatalf("资料未归属所选人物：%+v，资料 %v", part.status, st.ProfileRevisions)
			}
		})
	}
}
