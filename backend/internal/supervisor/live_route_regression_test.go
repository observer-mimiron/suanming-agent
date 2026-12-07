package supervisor

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func liveDecisionClient(d schemas.SupervisorDecision) *Client {
	return NewClient(&llm.NoopClient{}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) { return d, nil }}))
}

func TestLiveAmbiguousTwoDaughtersKeepsQuestion(t *testing.T) {
	msg := "我有两个女儿，姐姐上初中，妹妹上小学。我想看看她明年的学业，得先给你什么资料？"
	d := schemas.SupervisorDecision{ConversationIntent: "meta_help", PrimaryDomain: "bazi", TaskIntent: "collect_profile", Confidence: 0.75, NeedsClarification: true, PendingAction: "resume", AnswerParts: []contracts.AnswerPart{{Kind: "reading", Question: "姐姐（初中生）明年的学业运势", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐"}, PeriodText: "明年"}}}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || len(r.AnswerParts) != 1 || !slices.Equal(r.AnswerParts[0].Subjects, []string{"姐姐", "妹妹"}) || r.AnswerParts[0].Question != "看看她明年的学业" || r.Gate.ExecutionMode != "assignments" {
		t.Fatalf("route=%+v err=%v", r, err)
	}
}

func TestLiveSingleCandidateReplyResumes(t *testing.T) {
	st := state.NewSession("")
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Parts: []contracts.AnswerPart{{Kind: "reading", Question: "看看她明年的学业", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐", "妹妹"}, PeriodText: "明年"}}, Waiting: []int{0}}
	r, ok := pendingDetails("妹妹", st)
	if !ok || !r.ResumePending || r.Slots.TargetSubject != "妹妹" {
		t.Fatalf("route=%+v ok=%v", r, ok)
	}
	if _, ok := pendingDetails("姐姐和妹妹", st); ok {
		t.Fatal("两个候选不能收窄为一个")
	}
}

func TestLiveRefinedQuestionKeepsSingleSubjectProfile(t *testing.T) {
	msg := "那先看妹妹。我想问她明年读书会不会太累。她是2016年9月8日生的，女，北京，具体几点我得问问她爸。还差什么？"
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年读书会不会太累", Source: "explicit", Anchor: "我想问她明年读书会不会太累", Subjects: []string{"妹妹"}, PeriodText: "明年"}
	d := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "ziwei", TaskIntent: "collect_profile", Confidence: .8, NeedsClarification: true, Slots: schemas.DecisionSlots{TargetSubject: "妹妹", Profile: map[string]any{"year": float64(2016), "month": float64(9), "day": float64(8), "gender": "女", "birthplace": "北京"}}, AnswerParts: []contracts.AnswerPart{part}}
	st := state.NewSession("")
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Parts: []contracts.AnswerPart{{Kind: "reading", Question: "看看她明年的学业", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐", "妹妹"}, PeriodText: "明年"}}, Waiting: []int{0}}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, st)
	if err != nil || r.PendingAction != "replace" || len(r.AnswerParts) != 1 || !strings.Contains(r.AnswerParts[0].Question, "会不会太累") {
		t.Fatalf("route=%+v err=%v", r, err)
	}
	p := r.PartProfiles[0]
	for k, want := range map[string]any{"year": float64(2016), "month": float64(9), "day": float64(8), "gender": "女", "birthplace": "北京"} {
		if p[k] != want {
			t.Errorf("%s=%v want %v profile=%v", k, p[k], want, p)
		}
	}
	if p["hour"] != nil {
		t.Fatalf("未知时辰不应补全: %v", p)
	}
}

func TestSingleSubjectProfileDoesNotMixPeople(t *testing.T) {
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年学业", Anchor: "妹妹明年学业", Source: "explicit", Subjects: []string{"妹妹"}, PeriodText: "明年"}
	slots := schemas.DecisionSlots{TargetSubject: "妹妹", Profile: map[string]any{"birthplace": "北京"}}
	for _, msg := range []string{
		"姐姐2013年1月2日生，妹妹2016年9月8日生，女，北京。妹妹明年学业",
		"姐姐住北京，妹妹2016年9月8日生。妹妹明年学业",
		"妹妹明年学业。妈妈是2016年9月8日生的，女，北京。",
	} {
		if got := singleSubjectProfile(msg, state.NewSession(""), []contracts.AnswerPart{part}, slots); len(got) > 0 {
			t.Errorf("多个对象资料被混入: %v", got)
		}
	}
	msg := "先看妹妹，她2016年9月8日生的，北京。妹妹明年学业"
	p := singleSubjectProfile(msg, state.NewSession(""), []contracts.AnswerPart{part}, slots)
	if p["gender"] != nil {
		t.Fatalf("没有填写性别却被推断: %v", p)
	}
	msg = "先看妹妹，她2016年9月8日生的，女，北京。明天10点我要开会，妹妹明年学业"
	p = singleSubjectProfile(msg, state.NewSession(""), []contracts.AnswerPart{part}, slots)
	if p["hour"] != nil {
		t.Fatalf("事件时间不能当出生时辰: %v", p)
	}
}

func TestRefinedQuestionDoesNotDiscardOtherPendingParts(t *testing.T) {
	st := state.NewSession("")
	old := contracts.AnswerPart{Kind: "reading", Question: "看看她明年的学业", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐", "妹妹"}, PeriodText: "明年"}
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年学业", Anchor: "妹妹明年学业", Source: "explicit", Subjects: []string{"妹妹"}, PeriodText: "明年"}
	st.Pending = &state.PendingRequest{Parts: []contracts.AnswerPart{old, old}, Waiting: []int{0, 1}}
	if replacesAmbiguousPending("先看妹妹，妹妹明年学业", st, []contracts.AnswerPart{part}) {
		t.Fatal("不能丢掉其他待答问题")
	}
	st.Pending.Parts = st.Pending.Parts[:1]
	st.Pending.Waiting = st.Pending.Waiting[:1]
	if replacesAmbiguousPending("再问妹妹明年学业", st, []contracts.AnswerPart{part}) {
		t.Fatal("没有明确选择旧候选不能覆盖旧问题")
	}
	part.PeriodText = "后年"
	if replacesAmbiguousPending("先看妹妹，后年学业", st, []contracts.AnswerPart{part}) {
		t.Fatal("不同时间范围不能覆盖旧问题")
	}
}

func TestAmbiguousCandidatesRespectsExplicitChoiceAndPlural(t *testing.T) {
	for _, tc := range []struct{ msg, anchor string }{
		{"姐姐上初中，妹妹上小学。我想看看她爸明年的事业", "看看她爸明年的事业"},
		{"姐姐上初中，妹妹上小学。我想看看她们俩明年的学业", "看看她们俩明年的学业"},
		{"举例说明姐姐和妹妹，如何看看她明年的学业", "看看她明年的学业"},
	} {
		d := schemas.SupervisorDecision{ConversationIntent: "meta_help", AnswerParts: []contracts.AnswerPart{{Kind: "reading", Question: tc.anchor, Anchor: tc.anchor, Source: "explicit", Subjects: []string{"妹妹"}}}}
		preserveAmbiguousCandidates(tc.msg, &d)
		if d.ConversationIntent != "meta_help" || !slices.Equal(d.AnswerParts[0].Subjects, []string{"妹妹"}) {
			t.Errorf("%s: %+v", tc.msg, d)
		}
	}
}

func TestAmbiguousCandidatesObeyExplicitChoice(t *testing.T) {
	msg := "姐姐上初中，妹妹上小学。先看妹妹，我想看看她明年的学业"
	d := schemas.SupervisorDecision{ConversationIntent: "consult", AnswerParts: []contracts.AnswerPart{{Kind: "reading", Question: "姐姐明年的学业", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐"}}}}
	preserveAmbiguousCandidates(msg, &d)
	if !slices.Equal(d.AnswerParts[0].Subjects, []string{"妹妹"}) || d.AnswerParts[0].Question != "看看她明年的学业" {
		t.Fatalf("选择妹妹后不能采用模型猜测的姐姐: %+v", d)
	}
}

func TestSingleSubjectProfileDoesNotConfuseBirthplaceWithResidence(t *testing.T) {
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年学业", Anchor: "妹妹明年学业", Source: "explicit", Subjects: []string{"妹妹"}, PeriodText: "明年"}
	msg := "先看妹妹，她2016年9月8日生的，女，北京，现在住上海。妹妹明年学业"
	slots := schemas.DecisionSlots{TargetSubject: "妹妹", Profile: map[string]any{"birthplace": "上海"}}
	p := singleSubjectProfile(msg, state.NewSession(""), []contracts.AnswerPart{part}, slots)
	if p["birthplace"] != nil {
		t.Fatalf("现居地不能当出生地: %v", p)
	}
	slots.Profile["birthplace"] = "北京"
	p = singleSubjectProfile(msg, state.NewSession(""), []contracts.AnswerPart{part}, slots)
	if p["birthplace"] != "北京" {
		t.Fatalf("生日后紧随的性别地点应保留: %v", p)
	}
}

func TestRefinedQuestionSupportsExplicitCandidateStatement(t *testing.T) {
	st := state.NewSession("")
	old := contracts.AnswerPart{Kind: "reading", Question: "看看她明年的学业", Anchor: "看看她明年的学业", Source: "explicit", Subjects: []string{"姐姐", "妹妹"}, PeriodText: "明年"}
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年学业", Anchor: "妹妹明年学业", Source: "explicit", Subjects: []string{"妹妹"}, PeriodText: "明年"}
	st.Pending = &state.PendingRequest{Parts: []contracts.AnswerPart{old}, Waiting: []int{0}}
	if !replacesAmbiguousPending("是妹妹，我想问她明年读书会不会太累", st, []contracts.AnswerPart{part}) {
		t.Fatal("明确回答候选后应保留细化问题")
	}
}

func TestSingleSubjectProfileKeepsAnchorFields(t *testing.T) {
	msg := "妹妹2016年9月8日生，女，北京。她现在住上海，明年学业怎么样？"
	part := contracts.AnswerPart{Kind: "reading", Question: "妹妹明年学业", Anchor: "妹妹2016年9月8日生，女，北京", Source: "explicit", Subjects: []string{"妹妹"}}
	d := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "collect_profile", Confidence: .8, NeedsClarification: true, Slots: schemas.DecisionSlots{TargetSubject: "妹妹", Profile: map[string]any{"birthplace": "上海"}}, AnswerParts: []contracts.AnswerPart{part}}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || r.PartProfiles[0]["birthplace"] != "北京" {
		t.Fatalf("精确原文片段资料被覆盖: %+v %v", r, err)
	}
}

func TestModelNamedCandidatesNeedNoKinshipDictionary(t *testing.T) {
	msg := "小安在读高中，小宁刚上初中，阿梨上小学。我想看看她明年的学业，怎么给资料？"
	part := contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: "看看她明年的学业", Question: "看看她明年的学业", Subjects: []string{"小安", "小宁", "阿梨"}, PeriodText: "明年"}
	d := schemas.SupervisorDecision{ConversationIntent: "meta_help", PrimaryDomain: "bazi", TaskIntent: "collect_profile", Confidence: .8, NeedsClarification: true, AnswerParts: []contracts.AnswerPart{part}}
	route, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || route.Gate.ExecutionMode != "assignments" || len(route.AnswerParts) != 1 || !slices.Equal(route.AnswerParts[0].Subjects, part.Subjects) {
		t.Fatalf("应先澄清原文列出的三个人物：%+v，%v", route, err)
	}
}

func TestAwaitingBirthClockStopsAtOtherPlans(t *testing.T) {
	profile := map[string]any{"gender": "女", "birthplace": "北京"}
	for _, tc := range []struct {
		tail string
		want bool
	}{
		{"生的，女，北京，具体几点我得问问她爸。", true},
		{"生的，女，北京。具体几点我得问问她爸。", false},
		{"生的，女，北京，周末要开会，具体几点我得问同事。", false},
	} {
		if got := awaitingBirthClock(tc.tail, profile); got != tc.want {
			t.Errorf("时辰待确认 %q：%t", tc.tail, got)
		}
	}
}

func TestFirstBirthFieldQueryPreservesAssignmentBoundaries(t *testing.T) {
	const profile = "公历1990年6月15日10点20分，女，北京出生。"
	r := policy.ApprovedRoute{PrimaryDomain: "bazi", Gate: contracts.GateContract{Admitted: true}, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit"}}}
	for _, msg := range []string{profile + "请列出女儿的四柱。", profile + "请按八字只列四柱，再解释事业。", profile + "公历1992年2月6日出生。请按八字只列四柱。"} {
		if firstBirthFieldQuery(msg, state.NewSession(""), r) {
			t.Fatalf("不应将 %q 缩为本人查值", msg)
		}
	}
	s := state.NewSession("")
	s.Pending = &state.PendingRequest{}
	if firstBirthFieldQuery(profile+"请按八字只列四柱。", s, r) {
		t.Fatal("不能覆盖待续任务")
	}
}

func TestExplicitOwnFieldAfterEarlierScalarConsult(t *testing.T) {
	msg := "先不看他了，改问我自己的日主。我是女，公历1992年6月7日8点，成都出生。只回答日主。"
	st := state.NewSession("past-scalar")
	st.SetActiveSubject("弟弟")
	d := schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "collect_profile", PrimaryDomain: "bazi", PendingAction: "replace", Confidence: .93, Slots: schemas.DecisionSlots{Profile: declaredForSubject(msg, "自己"), TargetSubject: "我"}, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Question: "我的日主是什么", Source: "explicit", Anchor: "改问我自己的日主", Subjects: []string{"我"}, MethodText: "bazi", ReadingScope: "topic"}}}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, st)
	if err != nil || len(r.AnswerParts) != 0 || r.Slots.Profile["year"] != float64(1992) || r.PendingAction != "replace" {
		t.Fatalf("未转入本人单字段查值 %+v %v", r, err)
	}
}

func TestAssignedBirthFactsAgreeWithUserStatement(t *testing.T) {
	const msg = "女，公历1996年11月3日14点整在香港出生。想用八字看看。排盘上哪两个字是我的日柱？日主跟它有什么关系？"
	d := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "collect_profile", Confidence: .95,
		Slots:       schemas.DecisionSlots{TargetSubject: "我", Profile: map[string]any{"hour": 14.0, "birthplace": "香港"}},
		AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Subjects: []string{"我"}, Anchor: msg, Question: "我的日柱与日主是什么关系？", MethodText: "八字"}}}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || len(r.AnswerParts) != 0 || r.Slots.Profile["hour"] != 14.0 || r.Slots.Profile["birthplace"] != "香港" {
		t.Fatalf("查值路径丢失了原问的时间地点: %v, %v", r.Slots.Profile, err)
	}
	// 多出一个非查值问题后会走分题路径，这份资料仍须完整且属于本人。
	r, err = liveDecisionClient(d).Approve(context.Background(), msg+"请再说说事业。", state.NewSession(""))
	if err != nil || len(r.AnswerParts) != 1 || r.PartProfiles[0]["hour"] != 14.0 || r.PartProfiles[0]["birthplace"] != "香港" {
		t.Fatalf("分题路径丢失了原问的时间地点: %v, %v", r.PartProfiles, err)
	}
}

func TestAssignedBirthHourCorrectionUsesStatedClockOnly(t *testing.T) {
	st := state.NewSession("")
	st.MergeProfile(map[string]any{"year": 1988.0, "month": 3.0, "day": 6.0, "hour": 14.0, "minute": 30.0, "birthplace": "香港", "gender": "女"})
	for _, tc := range []struct {
		msg  string
		want bool
	}{
		{"我之前把几点出生说错了，家人确认是10点。命宫身宫重新看一下。", true},
		{"我妈妈的出生时间更正为10点。请重新看命宫。", false},
		{"我忘了几点出生，家人说明天10点去核实。请重新看命宫。", false},
	} {
		d := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "ziwei", TaskIntent: "amend_profile", Confidence: .95,
			Slots:       schemas.DecisionSlots{TargetSubject: "自己", Profile: map[string]any{"hour": 10.0}},
			AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Subjects: []string{"我"}, Anchor: tc.msg, Question: tc.msg}}}
		r, err := liveDecisionClient(d).Approve(context.Background(), tc.msg, st)
		if err != nil || (r.PartProfiles[0]["hour"] == 10.0) != tc.want || tc.want && r.PartProfiles[0]["minute"] != 0.0 {
			t.Fatalf("%s: %v, %v", tc.msg, r.PartProfiles, err)
		}
	}
}

func TestNamedBirthStatementFillsScalarWithPreviousChart(t *testing.T) {
	st := state.NewSession("")
	st.MergeProfile(map[string]any{"year": 1988.0, "month": 5.0, "day": 21.0, "hour": 12.0, "gender": "女", "birthplace": "香港"})
	msg := "刚才那张是我的。现在看我妹妹：女，公历1990年9月9日6点整在香港出生。她的命宫里有什么主星？"
	r := policy.ApprovedRoute{PrimaryDomain: "ziwei", TaskIntent: "collect_profile", Slots: schemas.DecisionSlots{TargetSubject: "我", Profile: map[string]any{"hour": 12.0}}}
	r = (&Client{}).normalizeApprovedRoute(context.Background(), msg, st, r)
	if r.Slots.TargetSubject != "妹妹" || r.Slots.Profile["hour"] != 6.0 || r.Slots.Profile["year"] != 1990.0 || r.Slots.Profile["birthplace"] != "香港" {
		t.Fatal(r.Slots)
	}
}
