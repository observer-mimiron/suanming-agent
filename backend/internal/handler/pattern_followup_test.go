// 从聊天入口核验会话方法继承和用户明确的多方法请求。
package handler

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/runtime"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	ziwei "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/supervisor"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func TestBaziFollowupAndExplicitComparisonFromChat(t *testing.T) {
	for _, q := range []string{"我的命格是啥", "这张盘有什么特别之处"} {
		t.Run(q, func(t *testing.T) {
			reg := tools.NewRegistry()
			for _, tool := range []tools.Tool{&bazi.CalcTool{}, &bazi.YongShenTool{}, &bazi.DayunAnalyzer{}, &bazi.BaziLiuNianTool{}, &ziwei.ZiWeiCalcTool{}} {
				reg.Register(tool)
			}
			var mu sync.Mutex
			var calls []specialists.Request
			sr := specialists.NewRegistry()
			for _, domain := range []string{"bazi", "ziwei"} {
				d := domain
				sr.Register(specialists.Config{Domain: d, Name: d + "_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
					if r.UserMessage == "完整分析八字" {
						return specialists.Result{Domain: d, Summary: simulatedFullReading}, nil
					}
					mu.Lock()
					calls = append(calls, r)
					mu.Unlock()
					return specialists.Result{Domain: d, Summary: d + "依据盘面说明结构特点。"}, nil
				}))
			}
			mock := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msg []llm.Message) (string, llm.TokenUsage, error) {
				var rows []struct {
					ID, Candidate string
					Sources       map[string]string
				}
				if json.Unmarshal([]byte(msg[0].Content), &rows) != nil {
					return "两种方法的观察角度不同。", llm.TokenUsage{}, nil
				}
				var out []map[string]any
				for _, row := range rows {
					out = append(out, map[string]any{"id": row.ID, "status": "covered", "quote": row.Candidate, "evidence": row.Sources})
				}
				b, err := json.Marshal(out)
				return string(b), llm.TokenUsage{}, err
			}}
			e, err := runtime.NewExecutor(reg, sr, nil, mock, nil, runtime.ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			const compare = "用八字和紫微分别看这张盘的结构，再比较两者差异"
			advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
				if msg == compare {
					return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "cross_domain_consult", PrimaryDomain: "bazi", Confidence: 1, AnswerParts: []contracts.AnswerPart{
						{Kind: "reading", Source: "explicit", Anchor: compare, Question: "八字看这张盘的结构", MethodText: "八字"},
						{Kind: "reading", Source: "explicit", Anchor: compare, Question: "紫微看这张盘的结构", MethodText: "紫微"},
						{Kind: "comparison", Source: "explicit", Anchor: "比较两者差异", Question: "比较两者差异", DependsOn: []int{0, 1}},
					}}, nil
				}
				return schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "ziwei", SecondaryDomains: []string{"bazi"}, TaskIntent: "fortune_followup", Confidence: .9}, nil
			})))
			dir := t.TempDir()
			first := postTurn(t, e, advisor, dir, "followup", "八字　2012年11月10日23点10分 女 北京")
			if first != simulatedFullReading {
				t.Fatal(first)
			}
			out := postTurn(t, e, advisor, dir, "followup", q)
			mu.Lock()
			got := append([]specialists.Request(nil), calls...)
			calls = nil
			mu.Unlock()
			if len(got) != 1 || got[0].Domain != "bazi" || !got[0].BaziTopicOnly || got[0].Period != "" || got[0].Session.Subject != "自己" || len(got[0].Session.BaziResult) == 0 || !strings.Contains(got[0].UserMessage, q) || !strings.Contains(out, "bazi依据") {
				t.Fatalf("追问回答=%q 请求=%+v", out, got)
			}
			out = postTurn(t, e, advisor, dir, "followup", compare)
			mu.Lock()
			got = append([]specialists.Request(nil), calls...)
			mu.Unlock()
			domains := map[string]bool{}
			for _, r := range got {
				domains[r.Domain] = true
			}
			stored := state.NewPersistentStore(dir).LoadOrCreate("followup")
			if !domains["bazi"] || !domains["ziwei"] || !strings.Contains(out, "两种方法的观察角度不同") || len(stored.Execution.Assignments) != 3 {
				t.Fatalf("明确对照回答=%q 请求=%+v 执行=%+v", out, got, stored.Execution.Assignments)
			}
		})
	}
}

// 单问同样要核验专家是否回答了实际问题，补答仍缺失时不能交付原稿。
func TestScalarReadingReviewedFromChat(t *testing.T) {
	for _, tc := range []struct {
		name, question, candidate string
		topic, reject             bool
	}{
		{"专题答错", "听课还是自己练习更适合我？", "旧格局稿：这是正印格。", true, true},
		{"专题答对", "听课还是自己练习更适合我？", "可以先跟课建立基础，再通过独立练习巩固。", true, false},
		{"年度答错", "2027年的学业如何？", "旧格局稿：这是正印格。", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := tools.NewRegistry()
			for _, tool := range []tools.Tool{&bazi.CalcTool{}, &bazi.YongShenTool{}, &bazi.DayunAnalyzer{}, &bazi.BaziLiuNianTool{}} {
				reg.Register(tool)
			}
			sr := specialists.NewRegistry()
			calls, reviews := 0, 0
			var request specialists.Request
			sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				if r.UserMessage == "完整分析八字" {
					return specialists.Result{Domain: "bazi", Summary: simulatedFullReading}, nil
				}
				calls++
				request = r
				return specialists.Result{Domain: "bazi", ActualPeriod: r.Period, Summary: tc.candidate}, nil
			}))
			mock := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msg []llm.Message) (string, llm.TokenUsage, error) {
				var rows []struct{ ID, Candidate string }
				if err := json.Unmarshal([]byte(msg[0].Content), &rows); err != nil {
					return "", llm.TokenUsage{}, err
				}
				var marks []map[string]any
				for _, row := range rows {
					status := "covered"
					if row.Candidate == tc.candidate {
						reviews++
						if tc.reject {
							status = "missing"
						}
					}
					marks = append(marks, map[string]any{"id": row.ID, "status": status, "quote": row.Candidate})
				}
				b, err := json.Marshal(marks)
				return string(b), llm.TokenUsage{}, err
			}}
			e, err := runtime.NewExecutor(reg, sr, nil, mock, nil, runtime.ExecutorConfig{})
			if err != nil {
				t.Fatal(err)
			}
			advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
				return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: 1, Slots: schemas.DecisionSlots{QuestionText: msg}, PolicyHints: schemas.PolicyHints{BaziTopicOnly: tc.topic}}, nil
			})))
			dir := t.TempDir()
			if first := postTurn(t, e, advisor, dir, "scalar-review", "八字 2012年11月10日23点10分 女 北京"); first != simulatedFullReading {
				t.Fatal(first)
			}
			out := postTurn(t, e, advisor, dir, "scalar-review", tc.question)
			if tc.reject {
				if strings.Contains(out, tc.candidate) || calls != 2 || reviews != 2 {
					t.Fatalf("错题结果=%q calls=%d reviews=%d", out, calls, reviews)
				}
			} else if !strings.Contains(out, tc.candidate) || calls != 1 || reviews != 1 {
				t.Fatalf("正确结果=%q calls=%d reviews=%d", out, calls, reviews)
			}
			wantPeriod := ""
			if !tc.topic {
				wantPeriod = "2027年"
			}
			if request.Period != wantPeriod || request.BaziTopicOnly != tc.topic || request.Session.Subject != "自己" || request.Session.Profile["year"] != float64(2012) {
				t.Fatalf("任务归属或期间错误: %+v", request)
			}
			stored := state.NewPersistentStore(dir).LoadOrCreate("scalar-review")
			if len(stored.Assets) == 0 || len(stored.PublishedNatalCharts) == 0 || len(stored.RecentTurns) == 0 || stored.RecentTurns[len(stored.RecentTurns)-1].Content != out {
				t.Fatalf("正文或命盘未交付: %+v", stored.Execution)
			}
		})
	}
}
