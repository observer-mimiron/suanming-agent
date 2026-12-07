// 从 /api/chat 复验 SSE 与磁盘会话；路由和专家均使用确定性本地替身。
package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/orchestrator"
	"github.com/observer-mimiron/suanming-agent/internal/runtime"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/supervisor"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

type chatRouteFunc func(context.Context, string, string) (schemas.SupervisorDecision, error)

func (f chatRouteFunc) Decide(c context.Context, p, s string) (schemas.SupervisorDecision, error) {
	return f(c, p, s)
}

type chatReadingFunc func(context.Context, specialists.Request) (specialists.Result, error)

func (f chatReadingFunc) Run(c context.Context, r specialists.Request) (specialists.Result, error) {
	return f(c, r)
}

// postTurn 读取每个 SSE 事件，只从一条正式正文检查用户实际收到的答案。
func postTurn(t *testing.T, e *runtime.Executor, advisor *supervisor.Client, dir, id, msg string) string {
	text, _ := postTurnWithWire(t, e, advisor, dir, id, msg)
	return text
}

func postTurnWithWire(t *testing.T, e *runtime.Executor, advisor *supervisor.Client, dir, id, msg string) (string, string) {
	t.Helper()
	o := orchestrator.New(e, nil, state.NewPersistentStore(dir), state.NewMemoryLocker(), tracing.NewRealTracer(nil))
	o.SetSupervisor(advisor)
	router := gin.New()
	router.POST("/api/chat", NewChatHandler(o, false, "").HandleChat)
	b, _ := json.Marshal(map[string]string{"session_id": id, "message": msg})
	req := httptest.NewRequest("POST", "/api/chat", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	wire := w.Body.String()
	if w.Code != 200 || strings.Count(wire, "event: done\n") != 1 || strings.Count(wire, "event: text\n") != 1 || strings.Contains(wire, "event: error\n") {
		t.Fatalf("SSE contract status=%d text=%d done=%d", w.Code, strings.Count(wire, "event: text\n"), strings.Count(wire, "event: done\n"))
	}
	for _, block := range strings.Split(wire, "\n\n") {
		if raw, ok := strings.CutPrefix(block, "event: text\ndata: "); ok {
			var v struct{ Content string }
			if err := json.Unmarshal([]byte(raw), &v); err != nil {
				t.Fatal(err)
			}
			return v.Content, wire
		}
	}
	t.Fatal("缺少正文")
	return "", wire
}

// localReadingReview 只模拟核验回包，不访问远程模型。
func localReadingReview() *llm.NoopClient {
	return &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msg []llm.Message) (string, llm.TokenUsage, error) {
		var rows []struct {
			ID, Candidate string
			Facts         map[string]string `json:"chart_facts"`
		}
		if err := json.Unmarshal([]byte(msg[0].Content), &rows); err != nil {
			return "", llm.TokenUsage{}, err
		}
		var marks []map[string]any
		for _, row := range rows {
			marks = append(marks, map[string]any{"id": row.ID, "status": "covered", "quote": row.Candidate, "evidence": map[string]string{"盘面": row.Facts["日主"]}})
		}
		b, err := json.Marshal(marks)
		return string(b), llm.TokenUsage{}, err
	}}
}

const simulatedFullReading = "模拟完整解读：本命结构、全程大运和当前流年的判断。"

func TestAssignmentHTTPFirstReadingAndLegacyFact(t *testing.T) {
	for i, sep := range []string{" ", "　", "\t"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			reg := tools.NewRegistry()
			reg.Register(&bazi.CalcTool{})
			reg.Register(&bazi.YongShenTool{})
			reg.Register(&bazi.DayunAnalyzer{})
			reg.Register(&bazi.BaziLiuNianTool{})
			sr := specialists.NewRegistry()
			readings := 0
			sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				readings++
				if r.BaziTopicOnly || r.UserMessage != "完整分析八字" || len(r.Session.BaziResult) == 0 {
					return specialists.Result{}, fmt.Errorf("完整解读的任务范围错误: %+v", r)
				}
				return specialists.Result{Domain: "bazi", Summary: simulatedFullReading}, nil
			}))
			e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			called := 0
			advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
				called++
				return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: 1}, nil
			})))
			dir := t.TempDir()
			separate := postTurn(t, e, advisor, dir, "missing", "排八字")
			if !strings.Contains(separate, "请补充") {
				t.Fatal(separate)
			}
			// 模拟升级前落盘的待续记录，恢复后不能继续沿用简短初读。
			store := state.NewPersistentStore(dir)
			pending := store.LoadOrCreate("missing")
			pending.Pending.Parts[0].Question = "排八字，看四柱、日主和简短初读"
			if err := store.Save(pending); err != nil {
				t.Fatal(err)
			}
			supplied := postTurn(t, e, advisor, dir, "missing", "2012年11月10日23点10分 女 北京")
			if supplied != simulatedFullReading || called != 0 || readings != 1 {
				t.Fatal(supplied, called)
			}
			first := postTurn(t, e, advisor, dir, "birth", "八字"+sep+"2012年11月10日23点10分 女 北京")
			if called != 0 || readings != 2 || first != simulatedFullReading {
				t.Fatal(first, called)
			}
			day := postTurn(t, e, advisor, dir, "birth", "我的日主是什么？只回答这个问题。")
			if !strings.HasPrefix(day, "日主是") || readings != 2 {
				t.Fatal(first, day)
			}
		})
	}
}
func TestAssignmentHTTPPendingSistersAcrossRestart(t *testing.T) {
	const q = "比较姐姐和妹妹的八字，妹妹出生于 2015 年，其他记不清了"
	dir := t.TempDir()
	db := state.NewPersistentStore(dir)
	s := db.LoadOrCreate("sisters")
	s.SetActiveSubject("姐姐")
	s.MergeProfile(map[string]any{"year": 2001, "month": 5, "day": 3, "hour": 8, "gender": "女", "birthplace": "北京"})
	if err := db.Save(s); err != nil {
		t.Fatal(err)
	}
	routeCalls := 0
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		routeCalls++
		if msg != q {
			t.Fatalf("补资料重复路由：%s", msg)
		}
		return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "cross_domain_consult", PrimaryDomain: "bazi", Confidence: 1, AnswerParts: []contracts.AnswerPart{
			{Kind: "reading", Source: "explicit", Anchor: "姐姐", Subjects: []string{"姐姐"}, MethodText: "八字", Question: "看姐姐的八字"},
			{Kind: "reading", Source: "explicit", Anchor: "妹妹出生于 2015 年", Subjects: []string{"妹妹"}, MethodText: "八字", Question: "看妹妹的八字"},
			{Kind: "comparison", Source: "explicit", Question: "比较两人的八字", Anchor: "比较", DependsOn: []int{0, 1}}}}, nil
	})))
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	sr := specialists.NewRegistry()
	sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: "bazi", Summary: r.Session.Subject + "可以先建立自己的学习节奏。"}, nil
	}))
	mock := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msg []llm.Message) (string, llm.TokenUsage, error) {
		var rows []struct {
			ID, Candidate string
			Sources       map[string]string
		}
		if err := json.Unmarshal([]byte(msg[0].Content), &rows); err != nil {
			return "两人都可以从规律练习开始。", llm.TokenUsage{}, nil
		}
		var out []map[string]any
		for _, r := range rows {
			out = append(out, map[string]any{"id": r.ID, "status": "covered", "quote": r.Candidate, "evidence": r.Sources})
		}
		b, _ := json.Marshal(out)
		return string(b), llm.TokenUsage{}, nil
	}}
	e, err := runtime.NewExecutor(reg, sr, nil, mock, nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	first := postTurn(t, e, advisor, dir, "sisters", q)
	if !strings.Contains(first, "姐姐可以") || !strings.Contains(first, "请补充妹妹") {
		t.Fatal(first)
	}
	stored := state.NewPersistentStore(dir).LoadOrCreate("sisters")
	if stored.Pending == nil || stored.Subject != "姐姐" {
		t.Fatal(stored.Pending, stored.Subject)
	}
	last := postTurn(t, e, advisor, dir, "sisters", "2015 年 8 月 2 日 10 点，女，北京")
	stored = state.NewPersistentStore(dir).LoadOrCreate("sisters")
	if routeCalls != 1 || stored.Pending != nil || stored.Subject != "姐姐" || !strings.Contains(last, "两人都可以") || stored.Execution.Assignments[0].Attempt != 0 || stored.Execution.Assignments[1].Attempt != 1 {
		t.Fatal(last, stored.Execution.Assignments, routeCalls)
	}
}

// 普通语义路由及补资料恢复都必须把每个问题的范围传给领域专家。
func TestAssignmentHTTPReadingScope(t *testing.T) {
	cases := []struct {
		name, message, question, period string
		topic, pending                  bool
	}{
		{"完整同义请求", "请全面解读我的八字，2012年11月10日23点10分 女 北京", "请全面解读我的八字", "", false, false},
		{"完整命盘请求", "请完整分析我的命盘，2012年11月10日23点10分 女 北京", "请完整分析我的命盘", "", false, false},
		{"本命专题", "适合独立练习吗，2012年11月10日23点10分 女 北京", "适合独立练习吗", "", true, false},
		{"指定年份", "看2027年学业，2012年11月10日23点10分 女 北京", "看2027年学业", "2027年", true, false},
		{"专题补资料", "适合独立练习吗", "适合独立练习吗", "", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := tools.NewRegistry()
			reg.Register(&bazi.CalcTool{})
			reg.Register(&bazi.YongShenTool{})
			reg.Register(&bazi.DayunAnalyzer{})
			reg.Register(&bazi.BaziLiuNianTool{})
			sr := specialists.NewRegistry()
			calls := 0
			sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				calls++
				wantTopic := tc.topic && tc.period == ""
				wantMessage := tc.question
				if wantTopic {
					wantMessage += "。本次仅回答这个专题：用一两句日常语言说明一种可能遇到的具体情况，再说明支持它的一处已提供的命盘依据与不确定条件。不要展开其他宫位或无关预测；盘面不足以支持判断就说明具体缺口，不要猜。"
				}
				if r.BaziTopicOnly != wantTopic || r.Period != tc.period || r.UserMessage != wantMessage || len(r.Session.BaziResult) == 0 {
					return specialists.Result{}, fmt.Errorf("任务范围错误: topic=%v period=%q question=%q", r.BaziTopicOnly, r.Period, r.UserMessage)
				}
				return specialists.Result{Domain: "bazi", ActualPeriod: tc.period, Summary: "模拟专家回答：" + tc.question}, nil
			}))
			e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			routeCalls := 0
			advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
				routeCalls++
				return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: 1,
					PolicyHints: schemas.PolicyHints{BaziTopicOnly: tc.topic},
					AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: msg, Question: tc.question, PeriodText: tc.period}}}, nil
			})))
			dir := t.TempDir()
			out := postTurn(t, e, advisor, dir, "scope", tc.message)
			if tc.pending {
				if !strings.Contains(out, "请补充") || calls != 0 {
					t.Fatalf("补资料前 %q, calls=%d", out, calls)
				}
				out = postTurn(t, e, advisor, dir, "scope", "2012年11月10日23点10分 女 北京")
			}
			if out != "模拟专家回答："+tc.question || calls != 1 || routeCalls != 1 {
				t.Fatalf("out=%q calls=%d routes=%d", out, calls, routeCalls)
			}
		})
	}
}

func TestAssignmentHTTPFirstReadingWithoutExpertDoesNotClaimSuccess(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.DayunAnalyzer{})
	reg.Register(&bazi.BaziLiuNianTool{})
	e, err := runtime.NewExecutor(reg, specialists.NewRegistry(), nil, nil, nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	advisor := supervisor.NewClient(&llm.NoopClient{})
	out := postTurn(t, e, advisor, t.TempDir(), "no-expert", "八字 2012年11月10日23点10分 女 北京")
	if !strings.Contains(out, "没有取得可核实的结果") || strings.Contains(out, "初读") {
		t.Fatal(out)
	}
}

func TestAssignmentHTTPPerPersonScopeSurvivesProfileRecovery(t *testing.T) {
	const question = "姐姐的八字整体解读，妹妹只谈与同学相处"
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.DayunAnalyzer{})
	reg.Register(&bazi.BaziLiuNianTool{})
	sr := specialists.NewRegistry()
	var mu sync.Mutex
	var requests []specialists.Request
	sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		mu.Lock()
		requests = append(requests, r)
		mu.Unlock()
		return specialists.Result{Domain: "bazi", Summary: "模拟解读：" + r.Session.Subject + "，" + r.UserMessage}, nil
	}))
	e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	routeCalls := 0
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		routeCalls++
		return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: 1,
			PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}, AnswerParts: []contracts.AnswerPart{
				{Kind: "reading", Source: "explicit", Anchor: "姐姐的八字整体解读", Question: "姐姐的八字整体解读", Subjects: []string{"姐姐"}, ReadingScope: "full"},
				{Kind: "reading", Source: "explicit", Anchor: "妹妹只谈与同学相处", Question: "妹妹与同学相处", Subjects: []string{"妹妹"}, ReadingScope: "topic"},
			}}, nil
	})))
	dir := t.TempDir()
	out := postTurn(t, e, advisor, dir, "siblings-scope", question)
	if !strings.Contains(out, "请补充姐姐") || !strings.Contains(out, "请补充妹妹") {
		t.Fatal(out)
	}
	st := state.NewPersistentStore(dir).LoadOrCreate("siblings-scope")
	if st.Pending == nil || st.Pending.Parts[0].ReadingScope != "full" || st.Pending.Parts[1].ReadingScope != "topic" {
		t.Fatalf("待续范围丢失: %+v", st.Pending)
	}
	out = postTurn(t, e, advisor, dir, "siblings-scope", "姐姐 2001年5月3日8点 女 北京")
	if !strings.Contains(out, "姐姐的八字整体解读") || !strings.Contains(out, "请补充妹妹") {
		t.Fatal(out)
	}
	out = postTurn(t, e, advisor, dir, "siblings-scope", "妹妹 2012年11月10日23点10分 女 北京")
	st = state.NewPersistentStore(dir).LoadOrCreate("siblings-scope")
	if st.Pending != nil || routeCalls != 1 || len(requests) != 2 {
		t.Fatalf("out=%q routes=%d requests=%+v pending=%+v", out, routeCalls, requests, st.Pending)
	}
	if requests[0].Session.Subject != "姐姐" || requests[0].BaziTopicOnly || requests[0].BaziReadingScope != "full" || requests[1].Session.Subject != "妹妹" || !requests[1].BaziTopicOnly || requests[1].BaziReadingScope != "topic" {
		t.Fatalf("分题范围或对象错误: %+v", requests)
	}
}

func TestScalarHTTPBackgroundAndStyle(t *testing.T) {
	for _, tc := range []struct{ name, message, want, forbidden string }{
		{"本人", "我最近第一次带新人，工作总忍不住自己接回来。请用八字看看我带人有什么容易踩的坑，说人话。", "带新人", "2026年"},
		{"表妹", "我表妹最近总是失眠，问的是我自己：请用八字看看我在合作中有什么问题，说人话。", "合作", "失眠"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			store := state.NewPersistentStore(dir)
			s := store.LoadOrCreate("scalar")
			s.MergeProfile(map[string]any{"year": 1990, "month": 6, "day": 15, "hour": 10, "gender": "女", "birthplace": "北京"})
			if err := store.Save(s); err != nil {
				t.Fatal(err)
			}
			reg := tools.NewRegistry()
			reg.Register(&bazi.CalcTool{})
			reg.Register(&bazi.YongShenTool{})
			reg.Register(&bazi.DayunAnalyzer{})
			reg.Register(&bazi.BaziLiuNianTool{})
			sr := specialists.NewRegistry()
			var got specialists.Request
			sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				got = r
				return specialists.Result{Domain: "bazi", Summary: "可以先约定分工，再检查进度。"}, nil
			}))
			e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, _ string) (schemas.SupervisorDecision, error) {
				return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "fortune_followup", PrimaryDomain: "bazi", Confidence: .92, Slots: schemas.DecisionSlots{QuestionText: tc.message, TimeScope: "最近", TargetSubject: "自己"}, PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}}, nil
			})))
			out := postTurn(t, e, advisor, dir, "scalar", tc.message)
			if !strings.Contains(got.UserMessage, tc.want) || strings.Contains(got.UserMessage, tc.forbidden) || !strings.Contains(got.UserMessage, "说人话") || got.Period != "" || !strings.Contains(out, "约定分工") {
				t.Fatalf("专家输入=%q period=%q 正文=%q", got.UserMessage, got.Period, out)
			}
		})
	}
}

func TestPendingOtherSubjectCanSwitchToSelfFact(t *testing.T) {
	const first = "我有两个朋友小云和小雨，想看看她2028年的工作，先需要什么资料？"
	const second = "先不看她了，改问我自己的日主。我是女，公历 1990 年 6 月 15 日 10 点 20 分，北京出生。只回答日主。"
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.DayunAnalyzer{})
	reg.Register(&bazi.BaziLiuNianTool{})
	sr := specialists.NewRegistry()
	readings := 0
	sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		readings++
		return specialists.Result{Domain: "bazi", Summary: "模拟完整解读"}, nil
	}))
	e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		if msg == first {
			return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: .95, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: "看看她2028年的工作", Question: "看看她2028年的工作", Subjects: []string{"小云", "小雨"}, PeriodText: "2028年"}}}, nil
		}
		return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", PendingAction: "cancel", Confidence: .95, Slots: schemas.DecisionSlots{QuestionText: second, TargetSubject: "自己", Profile: map[string]any{"year": 1990, "month": 6, "day": 15, "hour": 10, "minute": 20, "gender": "女", "birthplace": "北京"}}, AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "context", Anchor: second, Question: "我的日主是什么", Subjects: []string{"自己"}, MethodText: "八字"}}}, nil
	})))
	dir := t.TempDir()
	if out := postTurn(t, e, advisor, dir, "switch", first); !strings.Contains(out, "小云") || !strings.Contains(out, "小雨") {
		t.Fatal(out)
	}
	out, wire := postTurnWithWire(t, e, advisor, dir, "switch", second)
	st := state.NewPersistentStore(dir).LoadOrCreate("switch")
	if !strings.Contains(out, "辛") || readings != 0 || st.Pending != nil || strings.Contains(wire, "bazi-chart") || !st.HasBaziResult() {
		t.Fatalf("换题查值失败: out=%q readings=%d pending=%+v", out, readings, st.Pending)
	}
}
