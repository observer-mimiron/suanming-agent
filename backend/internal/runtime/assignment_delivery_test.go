// 验证多任务收口时只发布经过检查的回答和盘面；所有模型响应在本地生成。
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	qimen "github.com/observer-mimiron/suanming-agent/internal/specialists/qimen/adapter"
	ziwei "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

type reviewFixture struct {
	reviews, drafts int
	fenced          bool
	mark            func(reviewItem, int, *reviewMark)
	draft           func(reviewItem) string
}

type consultationFixture struct{ raw string }

type consultationRetryFixture struct{ calls int }

func (f *consultationRetryFixture) Generate(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
	f.calls++
	if f.calls == 1 {
		return `{"finding":"结构说明。","application":"可验证交接。","action":"先试做清单。"}`, llm.TokenUsage{}, nil
	}
	return `{"finding":"结构说明。","application":"可验证交接。","action":"先试做清单。","observation":"看同事能否照着交接。"}`, llm.TokenUsage{}, nil
}

func (f *consultationRetryFixture) Stream(context.Context, string, []llm.Message, func(string)) error {
	return errors.New("unexpected stream")
}

func (f consultationFixture) Generate(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
	return f.raw, llm.TokenUsage{}, nil
}

func (f consultationFixture) Stream(context.Context, string, []llm.Message, func(string)) error {
	return errors.New("unexpected stream")
}

func TestConsultationDraftRequiresActionAndObservationForVerification(t *testing.T) {
	item := reviewItem{Question: "我先验证自己哪方面更合适？"}
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"finding":"结构说明。","application":"可验证交接。","action":"先试做清单。","observation":"看同事能否照着交接。"}`, true},
		{`{"finding":"结构说明。","application":"可验证交接。","action":"先试做清单。"}`, false},
		{`{"finding":"结构说明。","application":"可验证交接。","observation":"看反馈。"}`, false},
	} {
		e := &Executor{flashChat: consultationFixture{raw: tc.raw}}
		if got := consultationDraft(context.Background(), e, item); (got != "") != tc.want {
			t.Errorf("draft = %q, want present = %v", got, tc.want)
		}
	}
	retry := &consultationRetryFixture{}
	if got := consultationDraft(context.Background(), &Executor{flashChat: retry}, item); got == "" || retry.calls != 2 {
		t.Fatalf("缺少观察结果后未完成有界重试: %q, calls=%d", got, retry.calls)
	}
	e := &Executor{flashChat: consultationFixture{raw: `{"finding":"结构说明。","application":"含义说明。","action":"不应输出的动作。","observation":"不应输出的观察。"}`}}
	for _, question := range []string{"这项结构怎么理解？", "只解释含义，不要验证。"} {
		got := consultationDraft(context.Background(), e, reviewItem{Question: question})
		if strings.Contains(got, "不应输出") || got == "" {
			t.Errorf("%q draft = %q", question, got)
		}
	}
}

func TestConsultationDraftGroundsRoleChangeInQuestion(t *testing.T) {
	question := "我做客服，想转岗做程序员，怎么验证自己适不适合？"
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"finding":"结构说明。","application":"先验证。","action":"试着写一个小程序。","observation":"看能否独立排查错误。","source_role":"客服","target_role":"程序员","target_duty":"编写和排查程序"}`, true},
		{`{"finding":"结构说明。","application":"先验证。","action":"试着写一个小程序。","observation":"看能否独立排查错误。","source_role":"销售","target_role":"程序员","target_duty":"编写和排查程序"}`, false},
		{`{"finding":"结构说明。","application":"先验证。","action":"试着写一个小程序。","observation":"看能否独立排查错误。","source_role":"客服","target_role":"项目经理","target_duty":"编写和排查程序"}`, false},
		{`{"finding":"结构说明。","application":"先验证。","action":"试着写一个小程序。","observation":"看能否独立排查错误。","target_role":"程序员"}`, false},
	} {
		e := &Executor{flashChat: consultationFixture{raw: tc.raw}}
		if got := consultationDraft(context.Background(), e, reviewItem{Question: question}); (got != "") != tc.want {
			t.Errorf("draft = %q, want present = %v", got, tc.want)
		}
	}
	reverse := consultationFixture{raw: `{"finding":"结构说明。","application":"先验证。","action":"试做一周客户接待。","observation":"看能否按要求处理咨询。","source_role":"主管","target_role":"客服","target_duty":"处理客户咨询"}`}
	if got := consultationDraft(context.Background(), &Executor{flashChat: reverse}, reviewItem{Question: "我现在是主管，想转岗做客服，先验证什么？"}); got == "" {
		t.Fatal("换回执行岗位时丢失验证动作")
	}
}

// arrayEvidenceFixture 回放模型将 evidence 返回为 source/text 数组的格式。
type arrayEvidenceFixture struct{ reviewFixture }

func (f *arrayEvidenceFixture) Generate(ctx context.Context, prompt string, msgs []llm.Message) (string, llm.TokenUsage, error) {
	raw, usage, err := f.reviewFixture.Generate(ctx, prompt, msgs)
	if err != nil || prompt != assessPartsPrompt {
		return raw, usage, err
	}
	var marks []reviewMark
	if err = json.Unmarshal([]byte(raw), &marks); err != nil {
		return "", usage, err
	}
	var result []map[string]any
	for _, m := range marks {
		var entries []map[string]string
		for k, v := range m.Evidence {
			entries = append(entries, map[string]string{"source": k, "text": v})
		}
		result = append(result, map[string]any{"id": m.ID, "status": m.Status, "quote": m.Quote, "evidence": entries})
	}
	b, err := json.Marshal(result)
	return string(b), usage, err
}

func (f *reviewFixture) Stream(context.Context, string, []llm.Message, func(string)) error {
	return errors.New("unexpected stream")
}
func (f *reviewFixture) Generate(_ context.Context, p string, msgs []llm.Message) (string, llm.TokenUsage, error) {
	var usage llm.TokenUsage
	if p == draftPartsPrompt || p == fullReadingDraftPrompt || p == qimenRevisionPrompt {
		f.drafts++
		var item reviewItem
		if err := json.Unmarshal([]byte(msgs[0].Content), &item); err != nil {
			return "", usage, err
		}
		if f.draft != nil {
			return f.draft(item), usage, nil
		}
		return "", usage, errors.New("unexpected draft")
	}
	if p != assessPartsPrompt {
		return "", usage, errors.New("unexpected prompt")
	}
	f.reviews++
	var items []reviewItem
	if err := json.Unmarshal([]byte(msgs[0].Content), &items); err != nil {
		return "", usage, err
	}
	var out []reviewMark
	for _, item := range items {
		m := reviewMark{ID: item.ID, Status: "covered", Quote: item.Candidate, Evidence: item.Sources}
		if item.Kind == "reading" && item.Style != "" {
			m.Evidence = map[string]string{}
			for id, source := range item.Sources {
				m.Evidence[id] = source
			}
			for _, id := range []string{"日主", "命盘"} {
				if fact := item.Facts[id]; fact != "" {
					m.Evidence["盘面"] = fact
					break
				}
			}
		}
		if item.MethodEvidence != "" && m.Evidence != nil {
			claim := false
			m.RealityClaim = &claim
			m.Evidence["方法"] = item.MethodEvidence
		}
		if f.mark != nil {
			f.mark(item, f.reviews, &m)
		}
		out = append(out, m)
	}
	b, err := json.Marshal(out)
	if f.fenced {
		return "```json\n" + string(b) + "\n```", usage, err
	}
	return string(b), usage, err
}
func deliveryExecutor(t *testing.T, m llm.Chat, runner assignmentRunnerFunc) *Executor {
	t.Helper()
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.BaziLiuNianTool{})
	reg.Register(&ziwei.ZiWeiCalcTool{})
	reg.Register(&ziwei.ZiWeiLiuNianTool{})
	reg.Register(&qimen.Tool{})
	sr := specialists.NewRegistry()
	for _, d := range []string{"bazi", "ziwei", "qimen"} {
		sr.Register(specialists.Config{Domain: d, Name: d + "_specialist"}, runner)
	}
	e, err := NewExecutor(reg, sr, nil, m, nil, ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func reading(method, q string) contracts.AnswerPart {
	return contracts.AnswerPart{Kind: "reading", MethodText: method, Anchor: q, Question: q, Source: "explicit"}
}
func derived(kind, q string) contracts.AnswerPart {
	return contracts.AnswerPart{Kind: kind, Anchor: q, Question: q, Source: "explicit", DependsOn: []int{0, 1}}
}
func assignedRoute(parts ...contracts.AnswerPart) policy.ApprovedRoute {
	return policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "interpret_chart", Confidence: 1, AnswerParts: parts}
}
func runDelivery(t *testing.T, e *Executor, route policy.ApprovedRoute) (string, *state.SessionState, []Event) {
	t.Helper()
	s := state.NewSession("fixture")
	s.MergeProfile(completeProfileForResolver(2001))
	sink := &recordingSink{}
	_, out, err := e.Execute(context.Background(), sink, s, route, "提问")
	if err != nil {
		t.Fatal(err)
	}
	return out, s, sink.events
}
func TestDeliveryCompareAgreementAndDisagreement(t *testing.T) {
	for _, z := range []string{"紫微也倾向循序渐进。", "紫微认为可以试探新机会，仍有变数。"} {
		t.Run(z, func(t *testing.T) {
			b := "八字倾向循序渐进。"
			c := "八字倾向稳步推进。" + z
			m := &reviewFixture{draft: func(i reviewItem) string {
				if i.Bindings["part-1"].Method != "bazi" || i.Bindings["part-2"].Method != "ziwei" || i.Sources["part-1"] != b || i.Sources["part-2"] != z {
					t.Fatalf("混用了来源 %#v", i)
				}
				return c
			}}
			e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				text := b
				if r.Domain == "ziwei" {
					text = z
				}
				return specialists.Result{Domain: r.Domain, Summary: text}, nil
			})
			out, s, _ := runDelivery(t, e, assignedRoute(reading("八字", "八字事业"), reading("紫微", "紫微事业"), derived("comparison", "共同点和分歧")))
			if !strings.Contains(out, c) || len(s.Execution.Assignments) != 3 || s.Execution.Assignments[2].State != "succeeded" || m.reviews != 2 || m.drafts != 1 {
				t.Fatal(out, s.Execution.Assignments, m)
			}
		})
	}
}
func TestDeliveryRetryChecksRecommendationAndBothPremises(t *testing.T) {
	for _, mode := range []string{"supported", "rejected-retry", "unsupported-advice", "exhausted"} {
		t.Run(mode, func(t *testing.T) {
			var career atomic.Int32
			family := "家人希望保留相处的时间。"
			advice := "可以先询问项目工时，再和家人商量相处时间。"
			if mode == "unsupported-advice" {
				family = "家人乐于交流。"
			}
			m := &reviewFixture{draft: func(i reviewItem) string { return advice }, mark: func(i reviewItem, n int, r *reviewMark) {
				if i.ID == "part-1" && (n == 1 || mode == "rejected-retry") {
					r.Status = "missing"
				}
				if i.Kind == "synthesis" && mode == "unsupported-advice" {
					r.Evidence["part-2"] = "家人希望保留相处的时间。"
				}
				if n == 2 && mode == "exhausted" {
					r.Status = "unknown"
				}
			}}
			e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				text := family
				if r.Domain == "bazi" {
					if career.Add(1) == 1 {
						text = "没有回答事业。"
					} else {
						text = "新项目值得了解。"
					}
				}
				return specialists.Result{Domain: r.Domain, Summary: text}, nil
			})
			out, s, _ := runDelivery(t, e, assignedRoute(reading("八字", "用八字看事业"), reading("紫微", "用紫微看家庭"), derived("synthesis", "如何兼顾事业和家庭")))
			if strings.Contains(out, advice) != (mode == "supported") || !strings.Contains(out, family) || career.Load() != 2 || m.reviews != 2 || m.drafts != 1 || s.Execution.Assignments[1].Attempt != 1 {
				t.Fatal(out, s.Execution.Assignments, m, career.Load())
			}
		})
	}
}
func TestDeliveryDirectPartialAndUnsupported(t *testing.T) {
	for _, bad := range []string{"", "bazi", "ziwei", "unsupported-first", "unsupported-last", "unknown"} {
		t.Run(bad, func(t *testing.T) {
			m := &reviewFixture{}
			if bad == "unknown" {
				m.mark = func(_ reviewItem, _ int, r *reviewMark) { r.Status = "unknown" }
			}
			var calls atomic.Int32
			e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				calls.Add(1)
				if r.Domain == bad {
					return specialists.Result{}, errors.New("unavailable")
				}
				return specialists.Result{Domain: r.Domain, Summary: r.Domain + "已核实内容"}, nil
			})
			parts := []contracts.AnswerPart{reading("八字", "八字学业")}
			if bad != "" && bad != "unknown" {
				second := reading("紫微", "紫微学业")
				if strings.HasPrefix(bad, "unsupported") {
					second = reading("塔罗", "塔罗学业")
				}
				parts = append(parts, second, derived("comparison", "两种方法对照"))
				if bad == "unsupported-first" {
					parts[0], parts[1] = parts[1], parts[0]
				}
			}
			out, s, _ := runDelivery(t, e, assignedRoute(parts...))
			if bad == "unknown" {
				if strings.Contains(out, "已核实内容") || s.Execution.Assignments[0].State != "partial" {
					t.Fatal(out, s.Execution.Assignments)
				}
				return
			}
			want := "bazi"
			if bad == "bazi" {
				want = "ziwei"
			}
			if !strings.Contains(out, want+"已核实内容") || m.drafts != 0 {
				t.Fatal(out, s.Execution.Assignments, m)
			}
			if len(parts) == 1 && out != want+"已核实内容" {
				t.Fatal(out)
			}
			if len(parts) > 1 && s.Execution.Assignments[2].State == "succeeded" {
				t.Fatal(out)
			}
			if strings.HasPrefix(bad, "unsupported") && calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
		})
	}
}
func TestDeliveryRejectsWrongYearBeforePublishing(t *testing.T) {
	for _, metadata := range []string{"2012年", "2027年", ""} {
		t.Run(metadata, func(t *testing.T) {
			e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				return specialists.Result{Domain: r.Domain, Summary: "2012年学业走势良好。", ActualPeriod: metadata}, nil
			})
			p := reading("八字", "2027年学业")
			p.PeriodText = "2027年"
			out, s, _ := runDelivery(t, e, assignedRoute(p))
			if strings.Contains(out, "2012") || s.Execution.Assignments[0].Attempt != 2 || s.Execution.Assignments[0].State != "failed" {
				t.Fatal(out, s.Execution.Assignments)
			}
		})
	}
}
func TestDeliveryWrongOwnerInvisibleDuringAttempt(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var n atomic.Int32
	e := deliveryExecutor(t, &reviewFixture{}, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
		if n.Add(1) == 1 {
			for _, kind := range []string{"component", "tool_call", "tool_result", "thinking", "text"} {
				eventSinkFromContext(ctx).Emit(ctx, Event{Type: kind, Data: "姐姐私密标记"})
			}
			r.SaveToolResult("bazi_calc", `{"birthday":"2001-10-05 11:57","private":"姐姐私密标记"}`)
			close(entered)
			<-release
			return specialists.Result{Domain: r.Domain, OwnerID: r.OwnerID, Summary: "姐姐私密标记"}, nil
		}
		return specialists.Result{Domain: r.Domain, OwnerID: r.OwnerID, Summary: "妹妹的学业建议"}, nil
	})
	s := state.NewSession("isolation")
	s.SetActiveSubject("姐姐")
	s.MergeProfile(completeProfileForResolver(2001))
	s.MergeSubjectProfile("妹妹", completeProfileForResolver(2005))
	p := reading("八字", "妹妹学业")
	p.Subjects = []string{"妹妹"}
	sink := &recordingSink{}
	done := make(chan error, 1)
	go func() {
		_, _, err := e.Execute(context.Background(), sink, s, assignedRoute(p), "妹妹学业")
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker not started")
	}
	mid, _ := json.Marshal(sink.events)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(sink.events)
	components := 0
	for _, v := range sink.events {
		if v.Type == "component" {
			components++
		}
	}
	if string(mid) != "null" || !strings.Contains(string(all), "2005-10-05") || strings.Contains(string(all), "2001-10-05") || strings.Contains(string(all), "姐姐私密标记") || components != 1 || !strings.Contains(string(all), "妹妹的学业建议") || n.Load() != 2 || s.Subject != "姐姐" {
		t.Fatal(string(mid), string(all), s.Execution)
	}
}
func TestDeliveryKeepsCompletedPartsAfterChildTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	e := deliveryExecutor(t, &reviewFixture{}, func(ctx context.Context, r specialists.Request) (specialists.Result, error) {
		if r.UserMessage == "迟到" {
			<-release
		}
		return specialists.Result{Domain: r.Domain, Summary: fmt.Sprint("完成", r.UserMessage)}, nil
	})
	s := state.NewSession("partial")
	s.MergeProfile(completeProfileForResolver(2001))
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	_, out, err := e.Execute(ctx, &recordingSink{}, s, assignedRoute(reading("八字", "学业"), reading("八字", "家庭"), reading("八字", "迟到")), "提问")
	if err != nil || !strings.Contains(out, "完成学业") || !strings.Contains(out, "完成家庭") || strings.Contains(out, "完成迟到") {
		t.Fatal(out, err, s.Execution.Assignments)
	}
}

// 首项超时仍能收口已完成的第二位专家，不能对用户声称完成了对照。
func TestDeliveryPrimaryTimeoutKeepsSecondary(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		if r.Domain == "bazi" {
			<-release
		}
		return specialists.Result{Domain: r.Domain, Summary: r.Domain + "的判断"}, nil
	})
	s := state.NewSession("timeout-comparison")
	s.MergeProfile(completeProfileForResolver(2001))
	ctx, cancel := context.WithTimeout(context.Background(), 850*time.Millisecond)
	defer cancel()
	_, out, err := e.Execute(ctx, &recordingSink{}, s, assignedRoute(reading("八字", "八字学业"), reading("紫微", "紫微学业"), derived("comparison", "比较学业判断")), "比较学业")
	if err != nil || strings.Contains(out, "bazi的判断") || !strings.Contains(out, "ziwei的判断") || s.Execution.Assignments[2].Coverage == "covered" {
		t.Fatal(out, s.Execution.Assignments, err)
	}
}

func TestDeliveryDifferentPeopleYearsAndTopics(t *testing.T) {
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		text := fmt.Sprintf("%s的%s解读（%s）。", r.Session.Subject, r.UserMessage, r.Period)
		return specialists.Result{Domain: r.Domain, Summary: text, ActualPeriod: r.Period}, nil
	})
	st := state.NewSession("pairs")
	st.SetActiveSubject("姐姐")
	st.MergeProfile(completeProfileForResolver(2001))
	st.MergeSubjectProfile("妹妹", completeProfileForResolver(2005))
	a, b := reading("八字", "2027 年学业"), reading("八字", "2028 年事业")
	a.Subjects = []string{"姐姐"}
	b.Subjects = []string{"妹妹"}
	a.PeriodText = "2027 年"
	b.PeriodText = "2028 年"
	_, out, err := e.Execute(context.Background(), &recordingSink{}, st, assignedRoute(a, b), "分别说")
	if err != nil || !strings.Contains(out, "姐姐的2027 年学业") || !strings.Contains(out, "妹妹的2028 年事业") || st.Execution.Assignments[0].OwnerID == st.Execution.Assignments[1].OwnerID {
		t.Fatal(out, err, st.Execution.Assignments)
	}
}
func TestDerivedDraftCannotIntroduceDifferentYear(t *testing.T) {
	for _, kind := range []string{"comparison", "synthesis", "rephrase"} {
		item := reviewItem{Kind: kind, Candidate: "2012年学业顺利", Sources: map[string]string{"source": "2012年出生，2027年适合打牢基础。"}}
		m := reviewMark{Status: "covered", Quote: item.Candidate, Evidence: item.Sources}
		if supported(item, m) {
			t.Fatal(kind, "错把出生年当作所问年份")
		}
		item.Candidate = "2027年适合打牢基础。"
		m.Quote = item.Candidate
		if !supported(item, m) {
			t.Fatal(kind, "拒绝了有来源的年份")
		}
	}
}

func TestDeliveryEventKeepsEmptySubjectList(t *testing.T) {
	s := state.NewSession("event-only")
	s.SetActiveSubject("姐姐")
	s.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		if len(r.Session.Profile) > 0 || r.Session.QimenResult["case_id"] != r.OwnerID {
			return specialists.Result{}, errors.New("事件归属不符")
		}
		return specialists.Result{Domain: "qimen", Summary: "可以先确认对方的行程。"}, nil
	})
	_, out, err := e.Execute(context.Background(), &recordingSink{}, s, assignedRoute(reading("奇门", "这次出行合适吗")), "用奇门看这次出行")
	if err != nil || !strings.Contains(out, "确认对方") || s.Subject != "姐姐" || len(s.Cases) != 1 || len(s.Cases[0].SubjectIDs) != 0 || len(s.Assets) != 1 || len(s.Assets[0].SubjectIDs) != 0 {
		t.Fatal(out, err, s.Execution.Assignments, s.Cases)
	}
}

// 有检索引文的专题技术稿可先编辑，再用原稿及命盘核验；核验失败时不能发草稿。
func TestVerifiedTechnicalReadingEditedBeforeCheckingDelivery(t *testing.T) {
	const quote = "合成命理原文"
	const plain = "如果这项判断适用，接手前可先观察是否给了搭档自己尝试的时间。"
	raw := strings.Repeat("日主、七杀、伤官、食神、格局和调候的判断尚待确认，官星藏支未透。", 8)
	for _, valid := range []bool{true, false} {
		model := &reviewFixture{draft: func(item reviewItem) string {
			if item.Sources["original"] != raw || item.MethodEvidence != quote || item.Facts["日主"] == "" {
				t.Fatalf("改写来源错误：%+v", item)
			}
			return plain
		}, mark: func(item reviewItem, _ int, m *reviewMark) {
			if !valid {
				m.Evidence["original"] = "不存在的原句"
			}
		}}
		ex := deliveryExecutor(t, model, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
			return specialists.Result{Domain: r.Domain, Summary: raw, EvidenceSummary: quote}, nil
		})
		p := reading("八字", "看看我合作时的习惯")
		p.ReadingScope = "topic"
		p.Style = "说人话"
		out, _, _ := runDelivery(t, ex, assignedRoute(p))
		if model.drafts != 1 || strings.Contains(out, raw) || strings.Contains(out, plain) != valid {
			t.Fatalf("核验与用户可见结果不符：%v %s", valid, out)
		}
	}
}
func TestEditedReadingCanRecoverMissingOriginalQuoteWithinTwoReviews(t *testing.T) {
	const source = "我倾向先把交接的细节揽回来。"
	raw := source + strings.Repeat("日主、七杀、伤官、食神、格局和调候尚待确认，官星藏支未透。", 8)
	const edit = "交接时，你可能会把细节揽到自己手里。"
	m := &reviewFixture{draft: func(reviewItem) string { return edit }, mark: func(i reviewItem, n int, r *reviewMark) {
		if i.Candidate != edit || i.Sources["original"] != raw {
			t.Fatal("两次核验必须使用同一候选和原稿")
		}
		if n == 1 {
			r.Evidence = map[string]string{"盘面": i.Facts["日主"]}
		} else {
			r.Evidence = map[string]string{"original": source, "盘面": i.Facts["日主"], "方法": i.MethodEvidence}
		}
	}}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: raw, EvidenceSummary: "合成测试依据"}, nil
	})
	p := reading("八字", "看看我交接时会怎样")
	p.Style, p.ReadingScope = "说人话", "topic"
	got, st, _ := runDelivery(t, e, assignedRoute(p))
	if got != edit || m.drafts != 1 || m.reviews != 2 || st.Execution.Assignments[0].Attempt != 1 {
		t.Fatalf("核验恢复错误：%q %d/%d", got, m.drafts, m.reviews)
	}
}

// 即使两次核验都称已覆盖，另一张盘的“依据”也不能发布本题解读。
func TestPlainReadingRejectsAnotherChartsQuoteAfterRetry(t *testing.T) {
	const text = "交接时可能先揽下细节。"
	m := &reviewFixture{mark: func(_ reviewItem, _ int, r *reviewMark) {
		r.Evidence = map[string]string{"盘面": "另一张合成盘上的引文"}
	}}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: text}, nil
	})
	p := reading("八字", "我交接时会忽略什么")
	p.Style = "简明"
	out, st, _ := runDelivery(t, e, assignedRoute(p))
	if m.reviews != 2 || m.drafts != 0 || st.Execution.Assignments[0].Attempt != 1 || strings.Contains(out, text) {
		t.Fatalf("不应放行外部盘面，正文 %q，核验 %d", out, m.reviews)
	}
}

func TestSecondPlainDraftKeepsExpertConditionsAndLiteralChartEvidence(t *testing.T) {
	const first = "讨论计划时可能比较急。"
	const last = "只有这个判断成立时，讨论计划才可能太急，实际仍要看当时的情况。"
	raw := "这个判断的前提是格局成立。" + first + strings.Repeat("日主、七杀、伤官、食神、格局和调候尚待确认，官星藏支未透。", 8)
	model := &reviewFixture{}
	model.draft = func(i reviewItem) string {
		if i.Sources["original"] != raw {
			t.Error("二次编辑丢失专家的限定条件")
		}
		if model.drafts == 1 {
			return first
		}
		return last
	}
	model.mark = func(i reviewItem, n int, m *reviewMark) {
		if n == 1 {
			m.Status = "style_only"
		} else if i.Facts["核准依据"] != i.Facts["日主"] {
			t.Error("二次核验没有收到编辑使用的盘面原文")
		}
		m.Evidence = map[string]string{"方法": i.MethodEvidence, "chart_facts": i.Facts["日主"], "original": "这个判断的前提是格局成立。"}
	}
	e := deliveryExecutor(t, model, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: raw, EvidenceSummary: "合成依据"}, nil
	})
	p := reading("八字", "讨论计划时可能有什么困难")
	p.Style, p.ReadingScope = "说人话", "topic"
	out, _, _ := runDelivery(t, e, assignedRoute(p))
	if out != last || model.drafts != 2 || model.reviews != 2 {
		t.Fatalf("得到 %q，编辑 %d 次、核验 %d 次", out, model.drafts, model.reviews)
	}
}

// 只有工具实收的有出处段落可用作方法材料，空结果和压缩摘要不能变成引文。
func TestCollectedReadingPassagesIgnoreSummary(t *testing.T) {
	result := `{"summary":"虚构的解读","passages":[{"source":"knowledge://sample","content":"可核对的摘录"},{"content":"没有出处"}]}`
	items := collectReadingPassages(nil, result)
	items = collectReadingPassages(items, result)
	items = collectReadingPassages(items, `{"error":"unavailable"}`)
	if len(items) != 1 || items[0].Content != "可核对的摘录" || items[0].Quote != "" {
		t.Fatal(items)
	}
}

// 即使总体勾选通过且字面引文真实，也不能用盘面解释一个人的实际动机。
func TestUnfoundedPersonalInferenceBlocksDelivery(t *testing.T) {
	m := &reviewFixture{mark: func(item reviewItem, _ int, mark *reviewMark) {
		bad := true
		mark.RealityClaim = &bad
	}}
	e := deliveryExecutor(t, m, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "你因此才会回避谈判。", EvidenceSummary: "这条材料仅说明结构关系。"}, nil
	})
	p := reading("八字", "协商时可能遇到什么困难")
	p.Style = "通俗"
	text, _, _ := runDelivery(t, e, assignedRoute(p))
	if strings.Contains(text, "你因此才会回避谈判") {
		t.Fatal(text)
	}
}

// 真实核验曾把另一专员的原文贴到本项。两个方法在一个波次各自只收到一份材料，编号仅在本项内解析。
func TestReviewUsesOnlyBoundMethodSources(t *testing.T) {
	model := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msgs []llm.Message) (string, llm.TokenUsage, error) {
		var items []reviewItem
		if err := json.Unmarshal([]byte(msgs[0].Content), &items); err != nil || len(items) != 1 {
			return "", llm.TokenUsage{}, fmt.Errorf("核验输入混入其他任务")
		}
		item := items[0]
		raw, err := json.Marshal([]map[string]any{{"id": item.ID, "status": "covered", "quote": item.Candidate, "unsupported_personal_claim": false, "evidence": map[string]string{"方法": "M1", "盘面": "取值"}}})
		return string(raw), llm.TokenUsage{}, err
	}}
	items := []reviewItem{{ID: "a", Kind: "reading", Candidate: "甲。", MethodEvidence: `{"citations":[{"quote":"这是一条甲方依据。"}]}`, Facts: map[string]string{"取值": "甲方事实"}}, {ID: "b", Kind: "reading", Candidate: "乙。", MethodEvidence: `[{"source":"knowledge://test","content":"这是一条乙方依据。"}]`, Facts: map[string]string{"取值": "乙方事实"}}}
	got := assessWave(context.Background(), &Executor{flashChat: model}, items, nil)
	if got["a"].Evidence["方法"] != "这是一条甲方依据。" || got["b"].Evidence["方法"] != "这是一条乙方依据。" || got["b"].Evidence["盘面"] != "乙方事实" {
		t.Fatal(got)
	}
}
