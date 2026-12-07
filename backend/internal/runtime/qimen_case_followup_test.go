package runtime

import (
	"strings"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestQimenFollowupUsesOnlyExplicitlyReferencedCase(t *testing.T) {
	const initialTime = "2026-12-07T17:00:00+08:00"
	const followupTime = "2026-12-07T18:00:00+08:00"
	for _, tc := range []struct {
		question string
		reuse    bool
	}{
		{"根据刚才那张盘，这件事还要注意什么？", true},
		{"同一件事，准备时要注意什么？", true},
		{"这个方案我明天提交前可以做什么准备？", true},
		{"照刚才的盘，换个角度说", true},
		{"这份采购合同我明天能否签下？", false},
		{"不要用刚才的盘，重新看这件事", false},
		{"再看一次明天提交的另一份方案能否通过？", false},
		{"换一件事，用刚才的盘看客户谈判？", false},
		{"换一个方案，还是用刚才的盘看一下", false},
		{"这件事重新起盘看看？", false},
	} {
		t.Run(tc.question, func(t *testing.T) {
			st := state.NewSession("event-followup")
			at, err := time.Parse(time.RFC3339, initialTime)
			if err != nil {
				t.Fatal(err)
			}
			original := st.StartCaseAt("qimen", "采购方案能否通过", &at, true)
			st.StoreChartForOwner(state.AssetKindQimenCaseChart, state.AssetRef{Kind: "case", ID: original.ID}, map[string]any{
				"case_id": original.ID, "owner_ref": map[string]any{"kind": "case", "id": original.ID},
				"purpose": "event_question", "time_source": "question_time", "question_time": initialTime,
				"pan_schema": "rotating_8", "symbol_system": "eight_gate_eight_god",
			}, "test")
			route := policy.ApprovedRoute{PrimaryDomain: "qimen", ConsultationKind: contracts.ConsultationKindEventQuestion}
			turn := (&Manager{}).ensureTurnContext(st, route, tc.question, contracts.TurnContext{QuestionTime: followupTime, TargetAt: followupTime})
			if tc.reuse {
				if turn.CaseID != original.ID || turn.QuestionTime != initialTime || turn.TargetAt != followupTime || turn.Source != "prior_case" || len(st.Cases) != 1 {
					t.Fatalf("follow-up context = %+v, cases = %+v", turn, st.Cases)
				}
			} else if turn.CaseID == original.ID || turn.QuestionTime != followupTime || len(st.Cases) != 2 {
				t.Fatalf("new event context = %+v, cases = %+v", turn, st.Cases)
			}
		})
	}
}

func TestQimenAssignedFollowupKeepsCaseAndCurrentQuestionTime(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	st := state.NewSession("assigned-followup")
	st.EnsureSubject("自己")
	old := st.NewAssignmentCase("采购方案能否通过", nil, at)
	st.StoreChartForOwner(state.AssetKindQimenCaseChart, state.AssetRef{Kind: "case", ID: old.ID}, map[string]any{
		"case_id": old.ID, "owner_ref": map[string]any{"kind": "case", "id": old.ID},
		"purpose": "event_question", "time_source": "question_time", "question_time": at.Format(time.RFC3339),
		"pan_schema": "rotating_8", "symbol_system": "eight_gate_eight_god",
	}, "test")
	st.ActiveFocus.CaseID = ""
	st.Execution.Assignments = []contracts.AssignmentStatus{{Domain: "qimen", OwnerID: old.ID, State: "succeeded"}}
	now := at.Add(2 * time.Hour)
	question := "这个方案我明天提交前可以做什么准备？"
	part := contracts.AnswerPart{Kind: "reading", Question: question, Anchor: question, MethodText: "奇门", Subjects: []string{"我"}}
	route := policy.ApprovedRoute{PrimaryDomain: "qimen", PolicyHints: schemas.PolicyHints{QimenMode: "primary"}}
	a := bindWithPreviousCase(st, route, part, 0, now, "", question)
	if a.status.OwnerID != old.ID || a.plan.TurnContext.QuestionTime != at.Format(time.RFC3339) || a.plan.TurnContext.TargetAt != now.Format(time.RFC3339) || a.plan.TurnContext.Source != "prior_case" {
		t.Fatalf("assignment = %+v, context = %+v", a.status, a.plan.TurnContext)
	}
	if len(st.Cases) != 1 {
		t.Fatalf("cases = %+v, want one event", st.Cases)
	}
	if err := validatePlanArtifacts(a.view, a.plan); err != nil {
		t.Fatalf("未关联人物的事件盘应能按原归属复用：%v", err)
	}
	a.status.State = "checking"
	a.candidate = specialists.Result{Domain: "qimen", Summary: "此事需核对材料。"}
	item, ok := (&assignmentTurn{parts: []*boundPart{a}}).candidateItem(0, false)
	if !ok || !strings.Contains(item.Facts["问事盘"], old.ID) || !strings.Contains(item.Facts["问事盘"], at.Format(time.RFC3339)) {
		t.Fatalf("核验盘面 = %+v, ok = %v", item.Facts, ok)
	}
}

func TestQimenPreviousCaseRejectsAmbiguousAndWrongSubject(t *testing.T) {
	at := time.Date(2026, 12, 7, 17, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	st := state.NewSession("ambiguous-event")
	for _, subject := range []string{"subject-1", "subject-2"} {
		item := st.NewAssignmentCase("采购方案能否通过", []string{subject}, at)
		st.StoreChartForOwner(state.AssetKindQimenCaseChart, state.AssetRef{Kind: "case", ID: item.ID}, map[string]any{
			"case_id": item.ID, "owner_ref": map[string]any{"kind": "case", "id": item.ID},
			"purpose": "event_question", "time_source": "question_time", "question_time": at.Format(time.RFC3339),
			"pan_schema": "rotating_8", "symbol_system": "eight_gate_eight_god",
		}, "test")
		st.Execution.Assignments = append(st.Execution.Assignments, contracts.AssignmentStatus{Domain: "qimen", OwnerID: item.ID, State: "succeeded"})
	}
	st.ActiveFocus.CaseID = ""
	st.ActiveFocus.SubjectIDs = nil
	if _, status := previousQimenCase(st, "这个方案要注意什么？", nil); status != "ambiguous" {
		t.Fatal("两件同名事件不可自动选择")
	}
	if _, status := previousQimenCase(st, "这个方案要注意什么？", []string{"subject-3"}); status != "" {
		t.Fatal("不可使用另一人的事件")
	}
	route := policy.ApprovedRoute{PrimaryDomain: "qimen", ConsultationKind: contracts.ConsultationKindEventQuestion, Gate: contracts.GateContract{Admitted: true}}
	plan := (&Manager{}).planForResolvedRoute(nil, st, route, "这个方案要注意什么？", contracts.TurnContext{QuestionTime: at.Format(time.RFC3339)})
	if !plan.Route.NeedsClarification || plan.Route.Gate.Reason != "case_unresolved" || len(st.Cases) != 2 {
		t.Fatalf("ambiguous plan = %+v, cases = %+v", plan.Route, st.Cases)
	}
}

func TestQimenFollowupRequiresSavedChart(t *testing.T) {
	at := time.Date(2026, 12, 7, 17, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	st := state.NewSession("missing-event-chart")
	old := st.NewAssignmentCase("采购方案能否通过", nil, at)
	st.Execution.Assignments = []contracts.AssignmentStatus{{Domain: "qimen", OwnerID: old.ID, State: "partial"}}
	question := "这个方案我明天提交前可以做什么准备？"
	part := contracts.AnswerPart{Kind: "reading", Question: question, Anchor: question, MethodText: "奇门"}
	a := bindWithPreviousCase(st, policy.ApprovedRoute{PrimaryDomain: "qimen"}, part, 0, at.Add(time.Hour), "", question)
	if a.status.State != "blocked" || a.status.OwnerID != old.ID || !strings.Contains(a.gap, "问事盘没有保存") || len(st.Cases) != 1 {
		t.Fatalf("assignment = %+v, gap = %q, cases = %+v", a.status, a.gap, st.Cases)
	}
	st.Execution.Assignments = []contracts.AssignmentStatus{a.status}
	if item, status := previousQimenCase(st, "照刚才的盘换个角度说", nil); item.ID != old.ID || status != "missing_chart" {
		t.Fatalf("second follow-up = %+v, %q", item, status)
	}
}
