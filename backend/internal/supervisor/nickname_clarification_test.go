// 回放真实模型将单数“她”拆成两个人的路由结果。
package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"slices"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

const liveNicknameDecision = `{"answer_parts":[{"kind":"reading","question":"老大（小麦）明年的学业","source":"explicit","anchor":"老大叫小麦，老二叫豆豆。我想看看她明年的学业","subjects":["小麦"],"period_text":"明年"},{"kind":"reading","question":"老二（豆豆）明年的学业","source":"explicit","anchor":"老大叫小麦，老二叫豆豆。我想看看她明年的学业","subjects":["豆豆"],"period_text":"明年"}],"conversation_intent":"consult","primary_domain":"ziwei","secondary_domains":["bazi"],"task_intent":"collect_profile","needs_clarification":true,"clarification_question":"好的，先说明需要什么资料：要看孩子明年的学业，我需要两个女儿各自的出生信息——出生年月日、出生时辰（尽量精确到分钟）、出生城市，另外确认一下性别（都是女孩吧）。有了这些我就用紫微斗数看她们的学业宫与明年流年走势；如果您更想用八字看，也可以告诉我。先给老大的资料就行，两个都给齐更好。","confidence":0.62,"slots":{"question_text":"两个女儿（小麦、豆豆）明年的学业运势，以及需要提供什么资料","time_scope":"明年","target_subject":"小麦、豆豆","language":"zh"},"policy_hints":{"needs_knowledge":true,"qimen_mode":"none","profile_requirement":"full"}}`

func nicknameDecision(t *testing.T) schemas.SupervisorDecision {
	t.Helper()
	var d schemas.SupervisorDecision
	if err := json.Unmarshal([]byte(liveNicknameDecision), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNicknameSinglePronounLiveDecision(t *testing.T) {
	d := nicknameDecision(t)
	msg := "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	calls, fallbacks := 0, 0
	c := NewClient(&llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
		fallbacks++
		return "", llm.TokenUsage{}, errors.New("unexpected fallback")
	}}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		calls++
		return d, nil
	}}))
	r, err := c.Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || calls != 1 || fallbacks != 0 || len(r.AnswerParts) != 1 || !slices.Equal(r.AnswerParts[0].Subjects, []string{"小麦", "豆豆"}) || !r.NeedsClarification || r.AnswerParts[0].Question != "我想看看她明年的学业" {
		t.Fatalf("应保留单个问题并询问她指谁，route=%+v err=%v", r, err)
	}
}
func TestNicknameMultipleReadingsRemainDistinct(t *testing.T) {
	base := nicknameDecision(t)
	for _, tc := range []struct {
		name, msg string
		mutate    func(*schemas.SupervisorDecision)
	}{
		{"两个都看", "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她们俩明年的学业，得先给你什么资料？", func(d *schemas.SupervisorDecision) {
			for i := range d.AnswerParts {
				d.AnswerParts[i].Anchor = "老大叫小麦，老二叫豆豆。我想看看她们俩明年的学业"
			}
		}},
		{"分别提问", "家里两个女儿，老大叫小麦，老二叫豆豆。分别看看小麦明年学业，豆豆明年学业。", func(d *schemas.SupervisorDecision) {
			d.AnswerParts[0].Anchor = "小麦明年学业"
			d.AnswerParts[1].Anchor = "豆豆明年学业"
		}},
		{"不同方法", "家里两个女儿，老大叫小麦，老二叫豆豆。我想用八字和紫微分别看看她明年的学业。", func(d *schemas.SupervisorDecision) {
			for i := range d.AnswerParts {
				d.AnswerParts[i].Anchor = "老大叫小麦，老二叫豆豆。我想用八字和紫微分别看看她明年的学业"
			}
			d.AnswerParts[0].MethodText = "八字"
			d.AnswerParts[1].MethodText = "紫微"
		}},
		{"综合依赖", "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，最后综合一下。", func(d *schemas.SupervisorDecision) {
			d.AnswerParts = append(d.AnswerParts, contracts.AnswerPart{Kind: "comparison", Source: "explicit", Anchor: "综合一下", Question: "综合一下", DependsOn: []int{0, 1}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := base
			d.AnswerParts = contracts.CloneAnswerParts(base.AnswerParts)
			tc.mutate(&d)
			preserveAmbiguousCandidates(tc.msg, &d)
			if len(d.AnswerParts) != 2 && tc.name != "综合依赖" {
				t.Fatalf("丢失分题: %+v", d.AnswerParts)
			}
			if tc.name == "综合依赖" && (len(d.AnswerParts) != 3 || !slices.Equal(d.AnswerParts[2].DependsOn, []int{0, 1})) {
				t.Fatal(d.AnswerParts)
			}
		})
	}
}

func TestNicknameCandidateSelectionAndDifferentTopics(t *testing.T) {
	t.Run("明确选择", func(t *testing.T) {
		d := nicknameDecision(t)
		msg := "家里两个女儿，老大叫小麦，老二叫豆豆。先看豆豆。我想看看她明年的学业。"
		for i := range d.AnswerParts {
			d.AnswerParts[i].Anchor = "老大叫小麦，老二叫豆豆。先看豆豆。我想看看她明年的学业"
		}
		preserveAmbiguousCandidates(msg, &d)
		if len(d.AnswerParts) != 1 || !slices.Equal(d.AnswerParts[0].Subjects, []string{"豆豆"}) {
			t.Fatalf("必须尊重原文明选的人：%+v", d.AnswerParts)
		}
	})
	t.Run("两个问题", func(t *testing.T) {
		d := nicknameDecision(t)
		msg := "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业和事业。"
		for i := range d.AnswerParts {
			d.AnswerParts[i].Anchor = "老大叫小麦，老二叫豆豆。我想看看她明年的学业和事业"
		}
		d.AnswerParts[1].Question = "老二（豆豆）明年的事业"
		preserveAmbiguousCandidates(msg, &d)
		if len(d.AnswerParts) != 2 {
			t.Fatalf("不能把独立问题合并：%+v", d.AnswerParts)
		}
	})
}

func TestNicknamePluralDoesNotCollapseAtApprove(t *testing.T) {
	d := nicknameDecision(t)
	msg := "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她们俩明年的学业，得先给你什么资料？"
	for i := range d.AnswerParts {
		d.AnswerParts[i].Anchor = "老大叫小麦，老二叫豆豆。我想看看她们俩明年的学业"
	}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || len(r.AnswerParts) != 2 || !slices.Equal(r.AnswerParts[0].Subjects, []string{"小麦"}) || !slices.Equal(r.AnswerParts[1].Subjects, []string{"豆豆"}) {
		t.Fatalf("明确问两个孩子时应保留两项：%+v %v", r, err)
	}
}

const liveNicknameDecisionSecond = `{"answer_parts":[{"kind":"reading","question":"小麦明年（2027年）的学业","source":"explicit","anchor":"老大叫小麦……我想看看她明年的学业","subjects":["小麦"],"period_text":"明年（2027年）","style":"学业分析"},{"kind":"reading","question":"豆豆明年（2027年）的学业","source":"context","anchor":"老二叫豆豆","subjects":["豆豆"],"period_text":"明年（2027年）","style":"学业分析"}],"conversation_intent":"consult","primary_domain":"ziwei","secondary_domains":["bazi"],"task_intent":"collect_profile","needs_clarification":true,"clarification_question":"想看小麦还是豆豆明年（2027年）的学业？请告诉我这位孩子的出生年月日、出生时辰、性别和出生地，我就能起盘分析。","parallelizable":true,"confidence":0.72,"slots":{"question_text":"两个女儿小麦、豆豆明年的学业如何，需要提供什么资料","time_scope":"明年（2027年）","target_subject":"小麦、豆豆（两位女儿）"},"policy_hints":{"bazi_topic_only":true,"needs_knowledge":true,"qimen_mode":"none","profile_requirement":"full"}}`

func TestNicknameInvalidAnchorClarificationNoRetry(t *testing.T) {
	const msg = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	for _, textFallback := range []bool{false, true} {
		t.Run(map[bool]string{false: "结构化", true: "文本"}[textFallback], func(t *testing.T) {
			var calls, fallbacks int
			var d schemas.SupervisorDecision
			if err := json.Unmarshal([]byte(liveNicknameDecisionSecond), &d); err != nil {
				t.Fatal(err)
			}
			var fallbackObj map[string]any
			if err := json.Unmarshal([]byte(liveNicknameDecisionSecond), &fallbackObj); err != nil {
				t.Fatal(err)
			}
			slots := fallbackObj["slots"].(map[string]any)
			slots["profile"] = map[string]any{}
			slots["language"] = "zh"
			hints := fallbackObj["policy_hints"].(map[string]any)
			hints["needs_qimen"] = false
			hints["can_reuse_session_profile"] = false
			hints["can_reuse_cached_result"] = false
			rawFallback, err := json.Marshal(fallbackObj)
			if err != nil {
				t.Fatal(err)
			}
			flash := &llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
				fallbacks++
				return string(rawFallback), llm.TokenUsage{}, nil
			}}
			engine := stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
				calls++
				if textFallback {
					return schemas.SupervisorDecision{}, errors.New("tool unavailable")
				}
				return d, nil
			}}
			c := NewClient(flash, WithRouteEngine(engine))
			r, err := c.Approve(context.Background(), msg, state.NewSession(""))
			wantFallback := 0
			if textFallback {
				wantFallback = 1
			}
			if err != nil || calls != 1 || fallbacks != wantFallback || len(r.AnswerParts) != 1 || !slices.Equal(r.AnswerParts[0].Subjects, []string{"小麦", "豆豆"}) || r.AnswerParts[0].Anchor != "我想看看她明年的学业" || r.AnswerParts[0].PeriodText != "明年" || !r.NeedsClarification {
				t.Fatalf("route=%+v, engine=%d fallback=%d err=%v", r, calls, fallbacks, err)
			}
		})
	}
}
func TestNicknameRecoveryRequiresOneUnambiguousSourceQuestion(t *testing.T) {
	const msg = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	for _, tc := range []struct {
		name, msg string
		mutate    func(*schemas.SupervisorDecision)
	}{
		{"无二选一说明", msg, func(d *schemas.SupervisorDecision) { d.ClarificationQuestion = "需要出生资料" }},
		{"候选不在原文", msg, func(d *schemas.SupervisorDecision) {
			d.AnswerParts[1].Subjects = []string{"小红"}
			d.ClarificationQuestion = "小麦还是小红？"
		}},
		{"同时问两人", "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她们明年的学业。", func(d *schemas.SupervisorDecision) {}},
		{"独立问题", "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，另外帮我看事业。", func(d *schemas.SupervisorDecision) {}},
		{"问题含两个话题", "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业和事业。", func(d *schemas.SupervisorDecision) {}},
		{"不同方法", msg, func(d *schemas.SupervisorDecision) {
			d.AnswerParts[0].MethodText = "八字"
			d.AnswerParts[1].MethodText = "紫微"
		}},
		{"含比较依赖", msg, func(d *schemas.SupervisorDecision) {
			d.AnswerParts = append(d.AnswerParts, contracts.AnswerPart{Kind: "comparison", Source: "explicit", Question: "比较", Anchor: "比较", DependsOn: []int{0, 1}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d schemas.SupervisorDecision
			if err := json.Unmarshal([]byte(liveNicknameDecisionSecond), &d); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&d)
			if repairAmbiguousDecision(tc.msg, state.NewSession(""), &d) {
				t.Fatalf("不能丢弃独立要求或接受无依据候选 %+v", d)
			}
		})
	}
}

func TestNicknameLiveDecisionsTextFallback(t *testing.T) {
	const msg = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	for _, raw := range []string{liveNicknameDecision, liveNicknameDecisionSecond} {
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			t.Fatal(err)
		}
		if _, ok := obj["parallelizable"]; !ok {
			obj["parallelizable"] = false
		}
		slots := obj["slots"].(map[string]any)
		slots["profile"] = map[string]any{}
		slots["language"] = "zh"
		hints := obj["policy_hints"].(map[string]any)
		hints["needs_qimen"], hints["can_reuse_session_profile"], hints["can_reuse_cached_result"] = false, false, false
		payload, err := json.Marshal(obj)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		flash := &llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
			count++
			return string(payload), llm.TokenUsage{}, nil
		}}
		engine := stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
			return schemas.SupervisorDecision{}, errors.New("tool unavailable")
		}}
		route, err := NewClient(flash, WithRouteEngine(engine)).Approve(context.Background(), msg, state.NewSession(""))
		if err != nil || count != 1 || len(route.AnswerParts) != 1 || !slices.Equal(route.AnswerParts[0].Subjects, []string{"小麦", "豆豆"}) {
			t.Fatalf("文本回退不能丢失对象或重试：%+v calls=%d err=%v", route, count, err)
		}
	}
}

func TestNicknameRecoveryLeavesPendingAndBirthInfoIntact(t *testing.T) {
	const msg = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	var d schemas.SupervisorDecision
	if err := json.Unmarshal([]byte(liveNicknameDecisionSecond), &d); err != nil {
		t.Fatal(err)
	}
	st := state.NewSession("")
	st.Pending = &state.PendingRequest{Version: 1}
	if repairAmbiguousDecision(msg, st, &d) {
		t.Fatal("不能覆盖待答请求")
	}
	if repairAmbiguousDecision(msg+"小麦2012年11月10日出生。", state.NewSession(""), &d) {
		t.Fatal("不能忽略已有出生资料")
	}
}

func TestScalarDeclaredSubjectsPreserveIndependentRequests(t *testing.T) {
	d := schemas.SupervisorDecision{PrimaryDomain: "ziwei", ConversationIntent: "consult", TaskIntent: "collect_profile", Confidence: 0.55, NeedsClarification: true}
	const prefix = "两个孩子，大女儿叫阿梨，小女儿叫小安。"
	s := state.NewSession("")
	for _, question := range []string{
		"先看阿梨。我想看看她明年的学业。",
		"我想看看她们明年的学业。", "我想看看她的同学明年的学业。",
		"我想看看她明年的学业，另外看我的事业。", "分别看两人明年的学业。",
		"我想用八字和紫微分别看看她明年的学业。", "我想看看她明年的学业，小安2015年1月1日出生。",
	} {
		if _, ok := declaredSubjectClarification(prefix+question, s, d); ok {
			t.Fatalf("错误地合并或替换了 %q", question)
		}
	}
	good := prefix + "我想看看她明年的学业。"
	r, ok := declaredSubjectClarification(good, s, d)
	if !ok || r.Gate.Admitted || r.Confidence != d.Confidence || !slices.Equal(r.AnswerParts[0].Subjects, []string{"阿梨", "小安"}) {
		t.Fatalf("应只允许确认原话中的两人，得到 %+v", r)
	}
	s.Pending = &state.PendingRequest{Version: 1}
	if _, ok := declaredSubjectClarification(good, s, d); ok {
		t.Fatal("覆盖了已有待答项")
	}
}

// 在仅介绍两位亲属后，“他/她”可由互不相同的称谓唯一指向其中一位。
func TestNamedRelativesResolveUniquePronounWithoutFillingGender(t *testing.T) {
	d := schemas.SupervisorDecision{PrimaryDomain: "bazi", ConversationIntent: "consult", TaskIntent: "collect_profile", Confidence: .9}
	for _, tc := range []struct{ msg, want string }{
		{"姐姐叫小林，哥哥叫小海。想看看他明年的事业，我得先提供什么？", "小海"},
		{"哥哥叫小海，姐姐叫小林。我想看看她 2031 年的学业，需要什么资料？", "小林"},
	} {
		route, ok := declaredSubjectClarification(tc.msg, state.NewSession(""), d)
		if !ok || len(route.AnswerParts) != 1 || !slices.Equal(route.AnswerParts[0].Subjects, []string{tc.want}) || len(route.Slots.Profile) > 0 {
			t.Errorf("所问亲属无法唯一绑定：%+v", route)
		}
	}
}
func TestDuplicatedSingularQuestionStillRequiresOneChoice(t *testing.T) {
	const anchor = "我想看看她明年的学业，得先给你什么资料？"
	const msg = "家里两个孩子，老大叫阿梨，老二叫小安。" + anchor
	a := contracts.AnswerPart{Kind: "reading", Anchor: anchor, Subjects: []string{"阿梨"}, MethodText: "bazi", PeriodText: "明年"}
	b := a
	b.Subjects = []string{"小安"}
	d := schemas.SupervisorDecision{PrimaryDomain: "bazi", ConversationIntent: "clarify", TaskIntent: "collect_profile", AnswerParts: []contracts.AnswerPart{a, b}}
	r, ok := declaredSubjectClarification(msg, state.NewSession(""), d)
	if !ok || len(r.AnswerParts) != 1 || !slices.Equal(r.AnswerParts[0].Subjects, []string{"阿梨", "小安"}) {
		t.Fatalf("应该只问选人 %v", r)
	}
}

// 介绍人物的两段原话各有不同，不足以证明用户想分别咨询两个人。
func TestTwoIntroductionsDoNotCreateTwoQuestions(t *testing.T) {
	const msg = "哥哥叫阿川，弟弟叫阿远。想看看他明年的工作，需要哪些资料？"
	parts := []contracts.AnswerPart{{Kind: "reading", Anchor: "哥哥叫阿川", Subjects: []string{"阿川"}}, {Kind: "reading", Anchor: "弟弟叫阿远", Subjects: []string{"阿远"}}}
	d := schemas.SupervisorDecision{PrimaryDomain: "bazi", ConversationIntent: "consult", TaskIntent: "collect_profile", AnswerParts: parts}
	r, ok := declaredSubjectClarification(msg, state.NewSession(""), d)
	if !ok || len(r.AnswerParts) != 1 || len(r.AnswerParts[0].Subjects) != 2 {
		t.Fatal(r)
	}
	if _, ok := declaredSubjectClarification("哥哥叫阿川，弟弟叫阿远。想分别看两个人的工作。", state.NewSession(""), d); ok {
		t.Fatal("不应合并复数问题")
	}
}
