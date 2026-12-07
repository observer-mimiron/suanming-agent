// 本文件用固定的路由结果验证 Manager 的资料澄清、咨询范围和跨轮承接。
package runtime

import (
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestManagerSeparatesProfileFromConsultationGoal(t *testing.T) {
	const now = "2026-12-04T12:44:00+08:00"
	const data = "2001年10月5日12点00分 男 北京"
	turn := contracts.TurnContext{QuestionTime: now, TargetAt: now}
	profile := completeProfileForResolver(2001)
	for _, tc := range []struct {
		message, modelQuestion, wantQuestion, scope string
		ask                                         bool
	}{
		{"八字 \t" + data, "", "", "", true},
		{data + "，八字", "请按出生年月判断流年", "", "", true},
		{"我想完整分析八字，" + data, "完整分析八字", "完整分析八字", "", false},
		{"八字 " + data + " 想回看2001年的事业", "想回看2001年的事业", "回看2001年", "2001年", false},
	} {
		st := state.NewSession("profile-and-question")
		st.MergeProfile(profile)
		route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "collect_profile", ConversationIntent: "consult",
			Slots: schemas.DecisionSlots{Profile: profile, QuestionText: tc.modelQuestion, TimeScope: "2001年10月"}}
		plan := NewManager(nil).BuildExecutionPlanForTurn(st, route, tc.message, turn)
		cf := preflightWithPlan(st, plan, tc.message, nil)
		if plan.Route.NeedsClarification != tc.ask || cf.ShortCircuit != tc.ask || plan.Snapshot.TimeScope != tc.scope {
			t.Errorf("%q: ask=%t short=%t scope=%q", tc.message, plan.Route.NeedsClarification, cf.ShortCircuit, plan.Snapshot.TimeScope)
		}
		q := plan.Route.Slots.QuestionText
		if tc.ask && (plan.Route.Gate.Admitted || plan.Route.Gate.Reason != "consultation_goal_unclear" || q != "" || !strings.Contains(cf.Text, "整体")) {
			t.Errorf("%q 不应凭生日猜用户的问题: gate=%+v question=%q reply=%q", tc.message, plan.Route.Gate, q, cf.Text)
		}
		if !tc.ask && (!strings.Contains(q, tc.wantQuestion) || strings.Contains(q, "12点")) {
			t.Errorf("%q 未保留实际咨询问题: %q", tc.message, q)
		}
	}
}

func TestManagerResumesOnlyThePendingProfileQuestion(t *testing.T) {
	const data = "八字\t2001年10月5日12点00分 男 北京"
	const now = "2026-12-04T12:44:00+08:00"
	const question = "我想用八字看2027年的事业"
	profile := completeProfileForResolver(2001)
	for _, tc := range []struct {
		waiting, previousSubject, nextSubject string
		resume                                bool
	}{
		{"user_reply", "自己", "自己", true},
		{"", "自己", "自己", false},
		{"user_reply", "孩子", "自己", false},
	} {
		st := state.NewSession("pending-natal-goal")
		st.ManagerContext.WaitingOn = tc.waiting
		st.LastInput = contracts.LastInputState{PreferredDomain: "bazi", QuestionText: question, TargetSubject: tc.previousSubject, TimeScope: "2027年"}
		st.Execution = contracts.ExecutionSnapshot{PrimaryDomain: "bazi", NeedsClarification: true, Gate: contracts.GateContract{Reason: "profile_incomplete"}}
		st.MergeProfile(profile)
		route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "collect_profile", Slots: schemas.DecisionSlots{Profile: profile, TargetSubject: tc.nextSubject}}
		plan := NewManager(nil).BuildExecutionPlanForTurn(st, route, data, contracts.TurnContext{QuestionTime: now, TargetAt: now})
		if tc.resume {
			if plan.Route.Slots.QuestionText != question || plan.Route.NeedsClarification || plan.Snapshot.TimeScope != "2027年" || !strings.HasPrefix(plan.TurnContext.TargetAt, "2027-") {
				t.Errorf("资料补齐后丢了原问题: question=%q scope=%q gate=%+v", plan.Route.Slots.QuestionText, plan.Snapshot.TimeScope, plan.Route.Gate)
			}
		} else if !plan.Route.NeedsClarification || plan.Snapshot.TimeScope != "" {
			t.Errorf("沿用了其他对象或已结束的问题: %+v", plan.Snapshot)
		}
	}
}

func TestManagerUsesSemanticClarificationForUnfamiliarProfilePhrasing(t *testing.T) {
	st := state.NewSession("profile-phrasing")
	profile := completeProfileForResolver(2001)
	st.MergeProfile(profile)
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", ConversationIntent: "clarify", TaskIntent: "collect_profile", Slots: schemas.DecisionSlots{Profile: profile}}
	message := "老师让我把这个发给你：八字 2001年10月5日12点00分 男 北京"
	plan := NewManager(nil).BuildExecutionPlan(st, route, message)
	if !plan.Route.NeedsClarification || plan.Route.Slots.QuestionText != "" {
		t.Fatal("资料前面的说明被当成咨询问题")
	}
}

func TestManagerKeepsMethodWhenUserSelectsSuggestedTopic(t *testing.T) {
	st := state.NewSession("topic-followup")
	st.MergeProfile(completeProfileForResolver(2001))
	st.ManagerContext.WaitingOn = "user_reply"
	st.Execution = contracts.ExecutionSnapshot{PrimaryDomain: "bazi", Gate: contracts.GateContract{Reason: "consultation_goal_unclear"}}
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", SecondaryDomains: []string{"ziwei"}, ConsultationKind: contracts.ConsultationKindPeriodFortune}
	plan := NewManager(nil).BuildExecutionPlan(st, route, "先看事业")
	if plan.Route.NeedsClarification || len(plan.DomainSteps) != 1 || plan.DomainSteps[0].Domain != "bazi" {
		t.Fatalf("选题后不能单独按八字解读: %+v", plan.DomainSteps)
	}
}

func TestClearlyRequestedYearPromptsForMissingProfile(t *testing.T) {
	st := state.NewSession("await-birth-data")
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "interpret_chart", NeedsClarification: true,
		Gate:  contracts.GateContract{Reason: "profile_incomplete"},
		Slots: schemas.DecisionSlots{QuestionText: "事业", TimeScope: "2027年"}}
	message := "我想用八字看2027年的事业"
	plan := NewManager(nil).BuildExecutionPlan(st, route, message)
	reply := preflightWithPlan(st, plan, message, nil)
	if reply.TurnType != "ask_missing_profile" || !strings.Contains(reply.Text, "出生") || reply.GuidanceNext != nil {
		t.Fatalf("明确问题应直接问资料: %+v", reply)
	}
}

// 同时给完整资料和具体问题时，资料收集标签不能使咨询绕开最终核验。
func TestCollectWithTopicUsesAssignedReading(t *testing.T) {
	st := state.NewSession("topic-with-profile")
	profile := completeProfileForResolver(2001)
	st.MergeProfile(profile)
	r := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "collect_profile", ConversationIntent: "consult", Gate: contracts.GateContract{Admitted: true, ExecutionMode: "execute"}, Slots: schemas.DecisionSlots{Profile: profile, QuestionText: "只看我学习的节奏"}}
	msg := "公历2001年10月5日12点 男 北京。只看我学习的节奏。"
	plan := NewManager(nil).BuildExecutionPlan(st, r, msg)
	if _, ok := scalarReadingPart(plan, msg); !ok {
		t.Fatal(plan.Route, plan.FollowupMode)
	}
}

func TestVerifiedBaziContinuationRequiresSameRecentReading(t *testing.T) {
	for _, tc := range []struct {
		name, previous, owner, status, target string
		want                                  bool
	}{
		{"已答整盘", "整体吧", "", "succeeded", "", true},
		{"换人", "整体吧", "", "succeeded", "妹妹", false},
		{"旧盘", "整体吧", "old-revision", "succeeded", "", false},
		{"缺答", "整体吧", "", "partial", "", false},
		{"已换题", "最近工作怎样", "", "succeeded", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := state.NewSession("verified")
			st.MergeProfile(completeProfileForResolver(2001))
			owner := tc.owner
			if owner == "" {
				owner = st.ActiveFocus.ProfileRevisionID
			}
			st.Execution.Assignments = []contracts.AssignmentStatus{{Domain: "bazi", State: tc.status, Coverage: "covered", Delivery: "direct", OwnerID: owner, SubjectID: st.ActiveSubject().ID}}
			st.RecentTurns = []state.Turn{{Role: "user", Content: tc.previous}, {Role: "assistant", Content: "已回答对应问题。"}}
			r := assignedRoute(reading("八字", "整体解读命盘"))
			r.Slots.TargetSubject = tc.target
			r.Gate.Admitted = true
			if got := shouldClarifyBaziContinuation(st, r, "继续啊"); got != tc.want {
				t.Fatalf("clarify = %v, want %v", got, tc.want)
			}
			if shouldClarifyBaziContinuation(st, r, "继续讲用神") {
				t.Fatal("已点明方向的追问应承接")
			}
			if tc.want {
				e := Executor{manager: NewManager(nil)}
				kind, reply, err := e.Execute(t.Context(), &recordingSink{}, st, r, "继续啊")
				if err != nil || kind != "clarification" || !strings.Contains(reply, "哪一部分？") || st.ManagerContext.WaitingOn != "user_reply" || len(st.Execution.Assignments) != 0 {
					t.Fatalf("clarification = %q, %q, %v", kind, reply, err)
				}
			}
		})
	}
}
