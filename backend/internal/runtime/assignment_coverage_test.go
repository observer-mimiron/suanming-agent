// 复现把学业问题的年度盘面当成完整解读，并传给综合建议的失败。
package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
)

func TestTopicInstructionsDoNotConvertQuestionIntoTimeForecast(t *testing.T) {
	var question string
	m := &reviewFixture{}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		question = r.UserMessage
		return specialists.Result{Domain: r.Domain, Summary: "可先明确分工。"}, nil
	})
	p := reading("八字", "带人时有哪些困难")
	p.ReadingScope = "topic"
	_, _, _ = runDelivery(t, e, assignedRoute(p))
	if !intent.NatalTopicOnly(question, true) {
		t.Fatalf("专题被转成时间预测：%s", question)
	}
}

func TestTopicRejectsUnrequestedActualForecastPeriod(t *testing.T) {
	m := &reviewFixture{}
	count := 0
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		count++
		return specialists.Result{Domain: r.Domain, ActualPeriod: "2026年", Summary: "年度判断。"}, nil
	})
	p := reading("八字", "带人有哪些困难")
	p.ReadingScope = "topic"
	out, st, _ := runDelivery(t, e, assignedRoute(p))
	if count != 2 || st.Execution.Assignments[0].State == "succeeded" || strings.Contains(out, "年度判断") {
		t.Fatalf("调用=%d 状态=%+v 答复=%s", count, st.Execution.Assignments, out)
	}
}

func TestAnnualFactsCannotSupplyAnAnswerOrRecommendation(t *testing.T) {
	m := &reviewFixture{draft: func(reviewItem) string { return "未证实的综合建议" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		if r.Domain == "bazi" {
			return specialists.Result{Domain: r.Domain, ActualPeriod: r.Period, Summary: "2027年成绩一定提高。", MissingSlots: []string{"annual_interpretation"}}, nil
		}
		return specialists.Result{Domain: r.Domain, Summary: "家庭沟通的独立回答。"}, nil
	})
	p := reading("八字", "2027年学业怎么样")
	p.PeriodText = "2027年"
	out, st, events := runDelivery(t, e, assignedRoute(p, reading("紫微", "家庭沟通"), derived("synthesis", "两者如何兼顾")))
	a := st.Execution.Assignments
	if len(a) != 3 || a[0].State != "partial" || a[0].Reason != "annual_interpretation" || a[0].Coverage == "covered" || a[0].Attempt != 1 || a[1].State != "succeeded" || a[2].State != "blocked" || m.drafts != 0 {
		t.Fatalf("任务=%+v 正文=%s", a, out)
	}
	if !strings.Contains(out, "丁未") || !strings.Contains(out, "学业") || !strings.Contains(out, "家庭沟通的独立回答") || strings.Contains(out, "成绩一定提高") || strings.Contains(out, "未证实的综合建议") {
		t.Fatal(out)
	}
	for _, ev := range events {
		if strings.Contains(fmt.Sprint(ev.Data), "成绩一定提高") {
			t.Fatal(ev)
		}
	}
	t.Log(out)
}

func TestUnknownReviewDoesNotSubstituteUnrelatedDayMaster(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "unknown" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "只有通用盘面。"}, nil
	})
	out, st, _ := runDelivery(t, e, assignedRoute(reading("八字", "我问的是学业")))
	if st.Execution.Assignments[0].Coverage == "covered" || strings.Contains(out, "日主") || !strings.Contains(out, "学业") {
		t.Fatal(out, st.Execution.Assignments)
	}
}

func TestFailedReadingPreservesVerifiedChartAndSpecificGap(t *testing.T) {
	var facts map[string]string
	m := &reviewFixture{mark: func(item reviewItem, _ int, mark *reviewMark) {
		facts = item.Facts
		mark.Status = "unknown"
	}}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "无法核验的候选。"}, nil
	})
	out, st, _ := runDelivery(t, e, assignedRoute(reading("八字", "带人有什么困难")))
	if !st.HasBaziResult() || len(st.ActiveInterpretation("bazi")) != 0 || !strings.Contains(facts["本命结构"], "pillars") || !strings.Contains(out, "四柱") || !strings.Contains(out, "带人有什么困难") || !strings.Contains(out, "暂未核实盘面如何支持") || st.Execution.Assignments[0].State == "succeeded" {
		t.Fatalf("核验输入=%v 答复=%s 状态=%+v", facts, out, st.Execution.Assignments)
	}
}

func TestGapQuestionUsesBoundYearWithoutBackground(t *testing.T) {
	if got := gapQuestion("我刚换工作。请看2029年事业方向？"); got != "请看2029年事业方向" {
		t.Fatal(got)
	}
}

// 保留原失败回答的特点，检验同一问题的补答与用户实际收到的正文。
func TestAnnualTopicRetryReplacesStructuralAnswer(t *testing.T) {
	const original = "2027年流年丁未，学业层面只作阶段性环境变动观察，不作结果定论。"
	const revised = "单凭2027年的盘面，判断不了孩子的成绩会升还是降。若担心她换了学习环境，可以先看她遇到新题时是否需要更多适应时间。"
	m := &reviewFixture{mark: func(i reviewItem, n int, mark *reviewMark) {
		if n == 1 && i.Candidate == original {
			mark.Status = "missing"
		}
	}}
	asked := 0
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		asked++
		answer := original
		if strings.Contains(r.UserMessage, "哪一点还判断不了") && strings.Contains(r.UserMessage, "学业") {
			answer = revised
		}
		return specialists.Result{Domain: r.Domain, ActualPeriod: r.Period, Summary: answer}, nil
	})
	p := reading("八字", "2027年学业怎么样")
	p.PeriodText = "2027年"
	out, st, events := runDelivery(t, e, assignedRoute(p))
	if out != revised || asked != 2 || st.Execution.Assignments[0].Coverage != "covered" {
		t.Fatalf("答复=%s 调用=%d", out, asked)
	}
	for _, ev := range events {
		if strings.Contains(fmt.Sprint(ev.Data), original) {
			t.Fatal("原稿仍发给了用户")
		}
	}
}

func TestMissingAnswerWithoutQuoteGetsOneRetry(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, n int, mark *reviewMark) {
		if n == 1 {
			mark.Status, mark.Quote = "missing", ""
		}
	}}
	called := 0
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		called++
		answer := "这里只列盘面。"
		if called == 2 {
			answer = "带人时可能过早接手，需要先讲清责任。"
		}
		return specialists.Result{Domain: r.Domain, Summary: answer}, nil
	})
	out, st, _ := runDelivery(t, e, assignedRoute(reading("八字", "带人有什么困难")))
	if called != 2 || st.Execution.Assignments[0].State != "succeeded" || !strings.Contains(out, "先讲清责任") {
		t.Fatalf("调用=%d 状态=%+v 正文=%s", called, st.Execution.Assignments, out)
	}
}

func TestArrayEvidenceParsesWithoutBypassingSourceVerification(t *testing.T) {
	for _, valid := range []bool{true, false} {
		m := &arrayEvidenceFixture{reviewFixture: reviewFixture{mark: func(i reviewItem, _ int, mark *reviewMark) {
			if !valid {
				mark.Evidence = map[string]string{"original": "伪造来源"}
			}
		}}}
		e := &Executor{flashChat: m}
		item := reviewItem{ID: "p1", Candidate: "通俗回答", Sources: map[string]string{"original": "原判断"}}
		marks := assessParts(context.Background(), e, []reviewItem{item})
		if supported(item, marks["p1"]) != valid {
			t.Fatalf("有效=%v，判词=%+v", valid, marks)
		}
	}
}

func TestFencedAssessmentStillRequiresVerifiableQuote(t *testing.T) {
	for _, valid := range []bool{true, false} {
		m := &reviewFixture{fenced: true, mark: func(_ reviewItem, _ int, mark *reviewMark) {
			if !valid {
				mark.Quote = "不属于候选的引文"
			}
		}}
		e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
			return specialists.Result{Domain: r.Domain, Summary: "带人时可以先约定职责。"}, nil
		})
		out, st, _ := runDelivery(t, e, assignedRoute(reading("八字", "带人有什么困难")))
		if (st.Execution.Assignments[0].State == "succeeded") != valid || strings.Contains(out, "先约定职责") != valid {
			t.Fatalf("引文有效=%v 状态=%+v 答复=%s", valid, st.Execution.Assignments, out)
		}
	}
}

func TestZiweiAssessmentReceivesPalacesWithoutUnrequestedAnnualData(t *testing.T) {
	full := map[string]any{"palaces": "本命", "liunian": "流年"}
	if assignedZiweiChart(full, "")["liunian"] != nil || assignedZiweiChart(full, "2028年")["liunian"] != "流年" || full["liunian"] != "流年" {
		t.Fatal("专家和核验员读取的范围须与请求相符，不能改动原盘")
	}
	var facts map[string]string
	m := &reviewFixture{mark: func(item reviewItem, _ int, _ *reviewMark) { facts = item.Facts }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "这里给出合作方面的参考。"}, nil
	})
	_, _, _ = runDelivery(t, e, assignedRoute(reading("紫微", "合作有哪些困难")))
	if !strings.Contains(facts["命盘"], "命宫") || !strings.Contains(facts["命盘"], "交友宫") || strings.Contains(facts["命盘"], "流年数据") {
		t.Fatalf("核验盘面不完整或混入流年：%v", facts)
	}
}

func TestPlainLanguageReadingUsesOnlyVerifiedQuote(t *testing.T) {
	const source = "若格局成立，才有食神制杀的可能。"
	const original = source + "这段未经核准的延伸不应进入改写。"
	const plain = "一种可能是你会靠讲清规则来带人，目前还不能确定。"
	for _, valid := range []bool{true, false} {
		m := &reviewFixture{mark: func(i reviewItem, n int, m *reviewMark) {
			if n == 1 {
				m.Status, m.Quote = "style_only", source
				m.Evidence = map[string]string{"盘面": i.Facts["四柱"]}
			} else if !valid {
				m.Evidence = nil
			}
		}, draft: func(i reviewItem) string {
			if len(i.Sources) != 1 || i.Sources["original"] != source || strings.Contains(i.Candidate, "未经核准") {
				t.Fatalf("改写越过已核对的来源：%+v", i)
			}
			return plain
		}}
		e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
			return specialists.Result{Domain: r.Domain, Summary: original}, nil
		})
		p := reading("八字", "我带人时该留意什么")
		p.Style = "说人话"
		out, st, _ := runDelivery(t, e, assignedRoute(p))
		if m.reviews != 2 || m.drafts != 1 || st.Execution.Assignments[0].Attempt != 1 || strings.Contains(out, original) ||
			(out == plain) != valid || (st.Execution.Assignments[0].State == "succeeded") != valid || !st.HasBaziResult() || !valid && len(st.ActiveInterpretation("bazi")) != 0 {
			t.Fatalf("证据有效=%t，答复=%q，评审%d，改写%d", valid, out, m.reviews, m.drafts)
		}
	}
}

func TestReadingExcerptRejectsInventedChartEvidence(t *testing.T) {
	item := reviewItem{Candidate: "如果成立，可能有这个倾向。", Facts: map[string]string{"命盘": "官禄宫主星天梁"}}
	for _, tc := range []struct {
		quote, fact string
		valid       bool
	}{
		{"如果成立，可能有这个倾向。", "官禄宫主星天梁", true},
		{"编造的判断", "官禄宫主星天梁", false},
		{"可能有这个倾向。", "官禄宫主星天梁", false},
		{"如果成立，可能有这个倾向。", "官禄宫主星七杀", false},
		{"如果成立，可能有这个倾向。", "", false},
	} {
		m := reviewMark{Quote: tc.quote, Evidence: map[string]string{"盘面": tc.fact}}
		if got := readingExcerptSupported(item, m); got != tc.valid {
			t.Fatalf("%+v got %v", tc, got)
		}
	}
}

func TestReadingLeadInPreservesAConditionBeforeTheQuote(t *testing.T) {
	const sentence = "只有这个结构成立时：才可能遇到困难。"
	item := reviewItem{Candidate: "回到你的问题。" + sentence, Facts: map[string]string{"核准盘面": "有一处通根"}}
	q := withReadingLeadIn(item.Candidate, "才可能遇到困难。")
	if q != sentence || !readingExcerptSupported(item, reviewMark{Quote: q, Evidence: map[string]string{"盘面": "有一处通根"}}) {
		t.Fatalf("改写来源应保留完整条件，得到 %q", q)
	}
}

func TestCoveredTechnicalTemplateRequiresVerifiedRewrite(t *testing.T) {
	const original = "如果成立，可能带人时过早接手。"
	technical := original + strings.Repeat("七杀、食神、伤官、月令。", 12) + "官星藏支未透，岁运条件另由动态层说明。"
	for _, valid := range []bool{true, false} {
		m := &reviewFixture{mark: func(item reviewItem, n int, mark *reviewMark) {
			if n == 1 {
				mark.Quote = original
				mark.Evidence = map[string]string{"盘面": item.Facts["四柱"]}
				if !valid {
					mark.Evidence["盘面"] = "不存在的盘面"
				}
			}
		}, draft: func(item reviewItem) string {
			if item.Sources["original"] != original {
				t.Fatalf("改写使用了未批准内容：%v", item.Sources)
			}
			return "如果这个判断成立，带人时可能过早接手。"
		}}
		e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
			return specialists.Result{Domain: r.Domain, Summary: technical}, nil
		})
		p := reading("八字", "带人有什么困难")
		p.Style = "说人话"
		out, st, _ := runDelivery(t, e, assignedRoute(p))
		if strings.Contains(out, "官星藏支") || (st.Execution.Assignments[0].State == "succeeded") != valid || (m.drafts == 1) != valid {
			t.Fatalf("有效=%v 答复=%s 状态=%+v", valid, out, st.Execution.Assignments)
		}
	}
}

func TestPlainCandidateDoesNotTriggerTechnicalRewrite(t *testing.T) {
	item := reviewItem{Kind: "reading", Style: "说人话", Candidate: strings.Repeat("把任务交清楚，让对方试着完成。", 20)}
	if needsPlainRewrite(item) {
		t.Fatal("白话候选不应被拦截")
	}
	item.Style = "详述专业术语"
	item.Candidate = strings.Repeat("七杀、食神、伤官、月令。", 20) + "官星藏支未透，岁运条件另由动态层说明。"
	if needsPlainRewrite(item) {
		t.Fatal("要求专业术语不能触发白话改写")
	}
}

func TestPartialZiweiReadingIncludesBothAskedPalaces(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "unknown" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "解释未通过核验。"}, nil
	})
	out, st, _ := runDelivery(t, e, assignedRoute(reading("紫微", "重新看命宫和身宫")))
	if !st.HasZiWeiResult() || len(st.ActiveInterpretation("ziwei")) != 0 || !strings.Contains(out, "命宫在") || !strings.Contains(out, "身宫在") || !strings.Contains(out, "进一步的解读暂未核实") || st.Execution.Assignments[0].State == "succeeded" {
		t.Fatalf("须分别交付已核实的两处宫位和解释缺口：%s %+v", out, st.Execution.Assignments)
	}
}

func TestPartialQimenReadingPublishesBoundChartWithoutApprovingInterpretation(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "unknown" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "不能核实的事件解释。"}, nil
	})
	route := assignedRoute(reading("奇门", "活动方案能否通过"))
	route.PrimaryDomain = "qimen"
	out, st, events := runDelivery(t, e, route)
	if len(st.Execution.Assignments) != 1 || st.Execution.Assignments[0].State != "partial" {
		t.Fatalf("unexpected assignment: %+v", st.Execution.Assignments)
	}
	caseID := st.Execution.Assignments[0].OwnerID
	chart := st.QimenChartForCase(caseID)
	if len(chart) == 0 || stringValue(chart["case_id"]) != caseID || !strings.Contains(out, "值符") || !strings.Contains(out, "值使") || !strings.Contains(out, "暂未核实盘面如何支持") || strings.Contains(out, "不能核实的事件解释") {
		t.Fatalf("chart=%v output=%q", chart, out)
	}
	for _, event := range events {
		if strings.Contains(fmt.Sprint(event.Data), "qimen-chart") {
			return
		}
	}
	t.Fatalf("未公开匹配的奇门盘：%+v", events)
}

func TestQimenRevisionUsesOriginalAndRemainsSubjectToReview(t *testing.T) {
	const original = "审核一定通过。"
	const revised = "开门提示可关注审批流程，结果仍要看实际反馈。可以先确认收件要求。"
	m := &reviewFixture{
		mark: func(item reviewItem, n int, mark *reviewMark) {
			if n == 1 {
				mark.Status, mark.Issue, mark.Quote = "missing", "不能断定结果", original
			} else {
				mark.Status, mark.Quote = "covered", revised
				mark.Evidence = map[string]string{"original": original}
			}
		},
		draft: func(item reviewItem) string {
			if item.Sources["original"] != original || item.Issue == "" || item.Facts["问事盘"] == "" {
				t.Fatalf("修订输入缺少来源：%+v", item)
			}
			return revised
		},
	}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: original}, nil
	})
	route := assignedRoute(reading("奇门", "活动方案能否通过"))
	route.PrimaryDomain = "qimen"
	out, st, _ := runDelivery(t, e, route)
	if out != revised || m.reviews != 2 || m.drafts != 1 || st.Execution.Assignments[0].State != "succeeded" {
		t.Fatalf("output=%q reviews=%d drafts=%d status=%+v", out, m.reviews, m.drafts, st.Execution.Assignments)
	}
}

func TestScalarQimenEventReceivesSameReview(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "unknown" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "未经核验的判断。"}, nil
	})
	route := policy.ApprovedRoute{
		PrimaryDomain: "qimen", ConversationIntent: "consult", TaskIntent: "interpret_chart",
		ConsultationKind: contracts.ConsultationKindEventQuestion,
		Gate:             contracts.GateContract{Admitted: true, ExecutionMode: "execute"},
	}
	out, st, _ := runDelivery(t, e, route)
	if m.reviews == 0 || len(st.Execution.Assignments) != 1 || st.Execution.Assignments[0].State != "partial" || strings.Contains(out, "未经核验的判断") {
		t.Fatalf("reviews=%d assignments=%+v output=%q", m.reviews, st.Execution.Assignments, out)
	}
}

func TestFullReadingRevisesSameSourceAndChecksSecondDraft(t *testing.T) {
	const original = "## 总览结论\n日主有根，也有泄耗。"
	const first = "这盘只有扶助。"
	const corrected = "这盘同时见扶助和泄耗，无法只按一方来判断。"
	m := &reviewFixture{draft: func(i reviewItem) string {
		if i.Sources["original"] != original {
			t.Fatal("修订没有保留最初的专家稿")
		}
		if i.Issue == "" {
			return first
		}
		return corrected
	}, mark: func(i reviewItem, n int, m *reviewMark) {
		if n == 1 {
			m.Status, m.Issue = "missing", "原稿同时说明了泄耗"
			return
		}
		m.Evidence["盘面"] = i.Facts["日主"]
	}}
	n := 0
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		n++
		return specialists.Result{Domain: r.Domain, Summary: original, EvidenceSummary: "扶抑须比较扶助与泄耗。"}, nil
	})
	part := reading("八字", "整体看看命盘")
	part.ReadingScope = "full"
	out, st, _ := runDelivery(t, e, assignedRoute(part))
	if n != 1 || m.reviews != 2 || out != corrected || st.Execution.Assignments[0].State != "succeeded" {
		t.Fatalf("专家 %d、审核 %d、结果 %s", n, m.reviews, out)
	}
}

func TestFullReadingMayUseOnlyYearsFromBoundChartAndDraft(t *testing.T) {
	item := reviewItem{Kind: "reading", Method: "bazi", Sources: map[string]string{"original": "目前尚未起运。"}, Facts: map[string]string{"起运日期": "2029年3月31日", "本轮流年": "2026年"}}
	for _, tc := range []struct {
		year string
		ok   bool
	}{{"2029", true}, {"2026", true}, {"2028", false}} {
		item.Candidate = tc.year + "年的盘面可以核对。"
		m := reviewMark{Status: "covered", Quote: item.Candidate, Evidence: map[string]string{"original": "尚未起运"}}
		if got := supported(item, m); got != tc.ok {
			t.Errorf("year %s: %v", tc.year, got)
		}
	}
}

func TestRejectedFullReadingKeepsComputedStrengthWithPartialStatus(t *testing.T) {
	m := &reviewFixture{mark: func(_ reviewItem, _ int, mark *reviewMark) { mark.Status = "missing" }}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "尚无依据的完整解读。"}, nil
	})
	p := reading("八字", "整体看看")
	p.ReadingScope = "full"
	out, st, _ := runDelivery(t, e, assignedRoute(p))
	if !strings.Contains(out, "扶身合计") || !strings.Contains(out, "格局成败和岁运解释还未核实") || st.Execution.Assignments[0].State != "partial" {
		t.Fatalf("unexpected delivery: %s, %+v", out, st.Execution.Assignments)
	}
}

func TestMissingOriginalQuoteMustBeConfirmedFromSameExpertDraft(t *testing.T) {
	item := reviewItem{Kind: "reading", Method: "bazi", Candidate: "两边力量接近。", Facts: map[string]string{"日主": "日主戊土"}, MethodEvidence: "比较扶助与泄耗。", Sources: map[string]string{"original": "## 强弱判断\n此盘扶、泄接近。\n格局未定。"}}
	for _, tc := range []struct {
		raw, status string
		want        bool
	}{{`{"line":1}`, "covered", true}, {`{"line":0}`, "covered", false}, {`{"line":3}`, "covered", false}, {`{"line":1}`, "missing", false}} {
		reality := false
		m := reviewMark{Status: tc.status, RealityClaim: &reality, Quote: item.Candidate, Evidence: map[string]string{"盘面": "日主戊土", "方法": item.MethodEvidence}}
		confirmOriginalQuote(t.Context(), &Executor{flashChat: consultationFixture{raw: tc.raw}}, item, &m)
		if got := supported(item, m); got != tc.want {
			t.Fatalf("reply %s, initial %s: got %v", tc.raw, tc.status, got)
		}
		if tc.want && m.Evidence["original"] != "此盘扶、泄接近。" {
			t.Fatal(m.Evidence)
		}
	}
}
