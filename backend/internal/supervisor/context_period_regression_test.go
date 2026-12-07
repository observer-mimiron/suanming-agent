package supervisor

import (
	"context"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// 此路由来自 trc_5bc4f8627300，最近只是用户描述经历的时间。
func TestBackgroundTimeDoesNotBecomeRequestedForecast(t *testing.T) {
	const msg = "我最近第一次带新人，工作总忍不住自己接回来。能用八字和紫微分别看看，我带人有什么容易踩的坑？最后给我一条明天就能试的建议。说人话就行。"
	const anchor = "能用八字和紫微分别看看，我带人有什么容易踩的坑"
	d := schemas.SupervisorDecision{
		ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "fortune_followup", Confidence: .9,
		Slots:       schemas.DecisionSlots{QuestionText: msg, TimeScope: "最近", TargetSubject: "自己"},
		PolicyHints: schemas.PolicyHints{BaziTopicOnly: true},
		AnswerParts: []contracts.AnswerPart{
			{Kind: "reading", Question: "用八字看，我带新人时容易踩什么坑？", Source: "explicit", Anchor: anchor, Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字", Style: "说人话"},
			{Kind: "reading", Question: "用紫微斗数看，我带新人时容易踩什么坑？", Source: "explicit", Anchor: anchor, Subjects: []string{"我"}, PeriodText: "最近", MethodText: "紫微", Style: "说人话"},
			{Kind: "synthesis", Question: "综合八字与紫微的结论，给出一条明天就能试的建议", Source: "explicit", Anchor: "最后给我一条明天就能试的建议", Subjects: []string{"我"}, Style: "说人话", DependsOn: []int{0, 1}},
		},
	}
	route, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession("one"))
	if err != nil || len(route.AnswerParts) != 3 {
		t.Fatal(route, err)
	}
	for i := 0; i < 2; i++ {
		if route.AnswerParts[i].PeriodText != "" {
			t.Fatalf("第%d项把最近背景当作预测期: %+v", i, route.AnswerParts[i])
		}
	}
}

func TestScalarBackgroundTimeDoesNotBecomeRequestedForecast(t *testing.T) {
	msg := "我最近第一次带新人，工作总忍不住自己接回来。请用八字看看我带人有什么容易踩的坑，说人话。"
	d := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "fortune_followup", Confidence: .92,
		Slots: schemas.DecisionSlots{QuestionText: msg, TimeScope: "最近", TargetSubject: "自己"}, PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}}
	s := state.NewSession("scalar-background")
	s.MergeProfile(map[string]any{"year": 1990, "month": 6, "day": 15, "hour": 10, "gender": "女", "birthplace": "北京"})
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, s)
	if err != nil || r.Slots.TimeScope != "" || r.ConsultationKind != contracts.ConsultationKindNatalChart {
		t.Fatalf("背景错误地成为预测时期: %+v err=%v", r, err)
	}
}

func TestScalarAskedRecentPeriodRemains(t *testing.T) {
	for _, msg := range []string{"我最近运势怎么样？请用八字看看。", "我最近工作很忙。请用八字看我最近事业运势。"} {
		d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, Slots: schemas.DecisionSlots{TimeScope: "最近"}}
		removeBackgroundPeriods(msg, &d)
		if d.Slots.TimeScope != "最近" {
			t.Fatalf("明确询问的近期被丢弃: %s", msg)
		}
	}
}

func TestSinglePartBackgroundTimeIsNotForecast(t *testing.T) {
	msg := "我最近第一次带新人。请用八字看看我带人有什么容易踩的坑。"
	d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Anchor: "请用八字看看我带人有什么容易踩的坑", Question: "我带人有什么容易踩的坑", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字"}}}
	removeBackgroundPeriods(msg, &d)
	if d.AnswerParts[0].PeriodText != "" {
		t.Fatalf("单题背景被当作时期: %+v", d.AnswerParts[0])
	}
}

func TestBackgroundCopiedIntoReadingQuestionDoesNotSetForecastPeriod(t *testing.T) {
	msg := "我最近刚接手项目，总忍不住替同事修改方案。请用八字和紫微分别看看，我在协作时可能遇到什么问题？最后给我一条明天开会前能试的建议。"
	anchor := "请用八字和紫微分别看看，我在协作时可能遇到什么问题？"
	d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用八字看我最近接手项目、替同事修改方案时可能遇到什么问题", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用紫微看我最近接手项目、替同事修改方案时可能遇到什么问题", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "紫微"},
		{Kind: "synthesis", Anchor: "最后给我一条明天开会前能试的建议", Question: "明天开会前的建议", DependsOn: []int{0, 1}},
	}}
	removeBackgroundPeriods(msg, &d)
	for _, p := range d.AnswerParts[:2] {
		if p.PeriodText != "" || !strings.Contains(p.Question, "接手项目") {
			t.Fatalf("背景被错误绑定为预测期或丢失: %+v", p)
		}
	}
}

func TestBackgroundInsideAnchorDoesNotSetForecastPeriod(t *testing.T) {
	msg := "我最近刚接手项目，总忍不住替同事修改方案。请用八字和紫微分别看看，我在协作时可能遇到什么问题？最后给我一条明天开会前能试的建议。"
	anchor := "我最近刚接手项目，总忍不住替同事修改方案。请用八字和紫微分别看看，我在协作时可能遇到什么问题？"
	d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用八字看我在协作时可能遇到什么问题", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用紫微看我在协作时可能遇到什么问题", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "紫微"},
	}}
	removeBackgroundPeriods(msg, &d)
	for _, p := range d.AnswerParts {
		if p.PeriodText != "" {
			t.Fatalf("背景被绑定为预测期: %+v", p)
		}
	}
}

func TestBackgroundTimePreservesAskedPeriods(t *testing.T) {
	for _, tc := range []struct {
		name, message, anchor, question, period string
		topicOnly                               bool
	}{
		{"当前运势", "我最近的运势怎么样？用八字和紫微分别看看。", "用八字和紫微分别看看", "最近运势怎么样", "最近", true},
		{"明确问最近", "我最近工作很忙。用八字和紫微分别看我最近的事业运势？", "用八字和紫微分别看我最近的事业运势", "看最近事业运势", "最近", true},
		{"叙述兼问近期运气", "我最近运气很差。能用八字和紫微分别看看吗？", "能用八字和紫微分别看看", "八字看近期运气", "最近", true},
		{"分题自身带最近", "我最近换了工作。用八字和紫微分别看我最近是否顺利？", "用八字和紫微分别看我最近是否顺利", "事业是否顺利", "最近", true},
		{"预测今年", "我最近换了工作。能用八字和紫微分别看看我今年的事业吗？", "能用八字和紫微分别看看我今年的事业", "今年事业", "今年", true},
		{"模型未判定本命专题", "我最近工作很忙。用八字和紫微分别看看事业。", "用八字和紫微分别看看事业", "事业情况", "最近", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: tc.topicOnly}, AnswerParts: []contracts.AnswerPart{
				{Kind: "reading", Source: "explicit", Anchor: tc.anchor, Question: tc.question, Subjects: []string{"我"}, PeriodText: tc.period, MethodText: "八字"},
				{Kind: "reading", Source: "explicit", Anchor: tc.anchor, Question: tc.question, Subjects: []string{"我"}, PeriodText: tc.period, MethodText: "紫微"},
			}}
			removeBackgroundPeriods(tc.message, &d)
			for _, p := range d.AnswerParts {
				if p.PeriodText != tc.period {
					t.Fatalf("用户请求的期间被删除: %+v", p)
				}
			}
		})
	}
}

func TestBackgroundTimeDoesNotChangeDifferentPeopleOrQuestions(t *testing.T) {
	msg := "我最近工作忙。八字看我事业，紫微看孩子学业。"
	d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: "八字看我事业", Question: "我的事业", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Anchor: "紫微看孩子学业", Question: "孩子的学业", Subjects: []string{"孩子"}, PeriodText: "最近", MethodText: "紫微"},
	}}
	removeBackgroundPeriods(msg, &d)
	if d.AnswerParts[0].PeriodText != "最近" || d.AnswerParts[1].PeriodText != "最近" {
		t.Fatalf("独立对象或问题不能一并改写: %+v", d.AnswerParts)
	}
}

func TestBackgroundTimePreservesDifferentQuestionsSharingAnchor(t *testing.T) {
	msg := "我最近工作很忙。请用八字和紫微分别看看事业和家庭。"
	anchor := "请用八字和紫微分别看看事业和家庭"
	d := schemas.SupervisorDecision{PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用八字看事业", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用紫微看家庭", Subjects: []string{"我"}, PeriodText: "最近", MethodText: "紫微"},
	}}
	removeBackgroundPeriods(msg, &d)
	if d.AnswerParts[0].PeriodText != "最近" || d.AnswerParts[1].PeriodText != "最近" {
		t.Fatalf("不能把同一引用中的不同问题当同一专题: %+v", d.AnswerParts)
	}
}
func TestSelfQuestionCannotReintroduceRelativeInParaphrase(t *testing.T) {
	const msg = "我表妹最近总是失眠，问的是我自己：请用八字看看我在合作中有什么问题，说人话。"
	const mixed = "用八字看看我的合作问题（表妹最近总是失眠）"
	for _, parts := range [][]contracts.AnswerPart{nil, {{Kind: "reading", Question: mixed, Subjects: []string{"自己"}, PeriodText: "最近"}}} {
		d := schemas.SupervisorDecision{Slots: schemas.DecisionSlots{QuestionText: mixed, TimeScope: "最近"}, AnswerParts: parts}
		removeBackgroundPeriods(msg, &d)
		if strings.Contains(d.Slots.QuestionText, "表妹") || !strings.Contains(d.Slots.QuestionText, "合作") || d.Slots.TimeScope != "" {
			t.Fatal(d.Slots)
		}
		if len(parts) > 0 && (d.AnswerParts[0].Question != d.Slots.QuestionText || d.AnswerParts[0].PeriodText != "") {
			t.Fatal(d.AnswerParts)
		}
	}
}

func TestActionDeadlineCannotBecomeTwoExpertForecasts(t *testing.T) {
	for _, both := range []bool{false, true} {
		anchor := "用两种方法分别解释我交接时会遇到的困难"
		if both {
			anchor = "这周" + anchor
		}
		action := "给我一条这周能用的做法"
		parts := []contracts.AnswerPart{{Kind: "reading", Anchor: anchor, Question: "这周交接会遇到什么困难", PeriodText: "这周"}, {Kind: "reading", Anchor: anchor, Question: "交接的困难", PeriodText: "这周"}, {Kind: "synthesis", Anchor: action, Question: action}}
		d := schemas.SupervisorDecision{AnswerParts: parts}
		removeBackgroundPeriods(anchor+"，并"+action+"。", &d)
		for _, p := range d.AnswerParts[:2] {
			if (p.PeriodText != "") != both || !both && strings.Contains(p.Question, "这周") {
				t.Fatalf("期限归属错误 %v", p)
			}
		}
		if d.AnswerParts[2].Question != action {
			t.Fatal("行动期限丢失")
		}
	}
}

// 背景可以在资料句之后，只有用户实际问到的预测时期才能写入时间槽。
func TestPeriodBelongsToStatementAfterProfile(t *testing.T) {
	for _, tc := range []struct{ msg, want string }{
		{"男，公历1980年5月6日9点，福州出生。我近期参加合唱；想用八字了解我排练时会碰到什么困难。", ""},
		{"男，公历1980年5月6日9点，福州出生。我近期的运势怎么样？请用八字看看。", "近期"},
	} {
		d := schemas.SupervisorDecision{Slots: schemas.DecisionSlots{TimeScope: "近期"}, PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}}
		removeBackgroundPeriods(tc.msg, &d)
		if d.Slots.TimeScope != tc.want {
			t.Fatal(tc.msg, d.Slots.TimeScope)
		}
	}
}
