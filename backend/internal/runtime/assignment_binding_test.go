package runtime

import (
	"strings"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestMethodDomainAcceptsSingleMethodPhrase(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"按八字看", "bazi"}, {"用紫微看看", "ziwei"}, {"使用奇门分析", "qimen"},
		{"八字和紫微", ""}, {"按八字看奇门", ""}, {"不用八字看", ""}, {"八字不看", ""}, {"看", ""}, {"未知", ""},
	} {
		if got := methodDomain(tc.name, "ziwei"); got != tc.want {
			t.Errorf("methodDomain(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTopicReviewRetainsVerificationInOriginalAnchor(t *testing.T) {
	a := &boundPart{proposal: contracts.AnswerPart{Kind: "reading", ReadingScope: "topic", Question: "哪方面更合适", Anchor: "我先验证自己哪方面更合适"}}
	item, _ := (&assignmentTurn{parts: []*boundPart{a}}).candidateItem(0, false)
	if !strings.Contains(item.Question, a.proposal.Anchor) {
		t.Fatalf("原问丢失: %q", item.Question)
	}
	item, _ = (&assignmentTurn{parts: []*boundPart{a, {proposal: contracts.AnswerPart{Kind: "synthesis"}}}}).candidateItem(0, false)
	if item.Question != "哪方面更合适" {
		t.Fatalf("其他分题的行动要求混入阅读: %q", item.Question)
	}
	a.proposal.Anchor = "请解释这个结构"
	item, _ = (&assignmentTurn{parts: []*boundPart{a}}).candidateItem(0, false)
	if item.Question != "哪方面更合适" {
		t.Fatalf("无行动要求时修改了问题: %q", item.Question)
	}
}

func TestAssignmentsBindSeparateOwnersAndYears(t *testing.T) {
	s := state.NewSession("two")
	s.SetActiveSubject("姐姐")
	s.MergeProfile(completeProfileForResolver(2001))
	s.MergeSubjectProfile("妹妹", completeProfileForResolver(2005))
	at := time.Date(2026, 12, 31, 22, 0, 0, 0, time.FixedZone("上海", 28800))
	var owners []string
	for i, x := range []struct{ label, period, want string }{{"姐姐", "明年", "2027"}, {"妹妹", "2028年", "2028"}} {
		a := bindPart(s, policy.ApprovedRoute{PrimaryDomain: "bazi"}, contracts.AnswerPart{Kind: "reading", Question: x.period + "学业", Subjects: []string{x.label}, PeriodText: x.period}, i, at)
		if a.status.State != "ready" || a.plan.TurnContext.TargetAt[:4] != x.want || a.view.Subject != x.label {
			t.Fatal(a)
		}
		owners = append(owners, a.status.OwnerID)
	}
	if owners[0] == owners[1] || s.Subject != "姐姐" {
		t.Fatal(owners, s.Subject)
	}
	ref := state.DomainAsset{OwnerKind: state.AssetKindProfileRevision, OwnerID: owners[1], SubjectIDs: []string{s.Subjects[len(s.Subjects)-1].ID}, Ref: state.AssetRef{Kind: state.AssetKindBaziChart}, Payload: map[string]any{"a": 1}}
	if _, ok := s.CommitAssignmentChart(ref); !ok {
		t.Fatal("owner commit")
	}
	s.MergeSubjectProfile("妹妹", map[string]any{"year": 2006})
	if _, ok := s.CommitAssignmentChart(ref); ok {
		t.Fatal("stale write")
	}
	if s.Subject != "姐姐" {
		t.Fatal(s.Subject)
	}
}

// 年度核验只收到所问时间已经匹配的流年数据，不能用当前缓存的一年解释另一年。
func TestAssessmentOnlyIncludesMatchingAnnualFacts(t *testing.T) {
	st := state.NewSession("annual-review")
	st.BaziResult = map[string]any{"liunian": map[string]any{"liunian_ganzhi": "己酉", "liunian_year": 2029, "liunian_target_at": "2029-06-15 12:00:00"}}
	a := &boundPart{proposal: contracts.AnswerPart{Kind: "reading"}, view: st}
	a.status.Domain = "bazi"
	a.plan.Requirements = []ArtifactRequirement{{Kind: artifactBaziChart, Scope: "liunian", TargetAt: "2029-06-15T12:00:00+08:00"}}
	turn := assignmentTurn{parts: []*boundPart{a}}
	item, _ := turn.candidateItem(0, false)
	if _, ok := item.Facts["所问流年"]; ok {
		t.Fatal("本命核验收到流年")
	}
	a.status.Period = "2029年"
	item, _ = turn.candidateItem(0, false)
	if item.Facts["所问流年"] == "" {
		t.Fatal("年度核验缺少已匹配数据")
	}
	a.plan.Requirements[0].TargetAt = "2030-06-15T12:00:00+08:00"
	item, _ = turn.candidateItem(0, false)
	if _, ok := item.Facts["所问流年"]; ok {
		t.Fatal("错年数据进入核验")
	}
}
