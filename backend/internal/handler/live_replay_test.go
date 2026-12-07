// 用三次 Flash 失败的原始路由回包复验正式聊天入口；专家和核验回包均在本地生成。
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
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

type recordedTurn struct {
	Message  string
	Decision schemas.SupervisorDecision
}

func replayRoutes(t *testing.T) (map[string]recordedTurn, *supervisor.Client) {
	t.Helper()
	raw, err := os.ReadFile("testdata/supervisor_live_regressions.json")
	if err != nil {
		t.Fatal(err)
	}
	var turns map[string]recordedTurn
	if err := json.Unmarshal(raw, &turns); err != nil {
		t.Fatal(err)
	}
	engine := chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		for _, row := range turns {
			if msg == row.Message {
				return row.Decision, nil
			}
		}
		return schemas.SupervisorDecision{}, fmt.Errorf("没有这条原话的路由回包：%s", msg)
	})
	return turns, supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(engine))
}

const trialAdvice = "明天分配一个小任务，和新人约好检查时间，到点之前先让对方自己做。"

func replayExecutor(t *testing.T, runner chatReadingFunc, rejectZiwei bool) *runtime.Executor {
	t.Helper()
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.BaziLiuNianTool{})
	reg.Register(&ziwei.ZiWeiCalcTool{})
	reg.Register(&ziwei.ZiWeiLiuNianTool{})
	sr := specialists.NewRegistry()
	for _, d := range []string{"bazi", "ziwei"} {
		sr.Register(specialists.Config{Domain: d, Name: d + "_specialist"}, runner)
	}
	type reviewRow struct {
		ID, Method, Candidate string
		Sources               map[string]string
		Facts                 map[string]string `json:"chart_facts"`
	}
	m := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, msgs []llm.Message) (string, llm.TokenUsage, error) {
		raw := []byte(msgs[0].Content)
		var rows []reviewRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			var draft reviewRow
			if err := json.Unmarshal(raw, &draft); err != nil || len(draft.Sources) != 2 {
				return "", llm.TokenUsage{}, fmt.Errorf("草稿缺少两项来源")
			}
			return trialAdvice, llm.TokenUsage{}, nil
		}
		var marks []map[string]any
		for _, row := range rows {
			status := "covered"
			if row.Method == "ziwei" && rejectZiwei {
				status = "unknown"
			}
			evidence := row.Sources
			if len(row.Facts) > 0 {
				if evidence == nil {
					evidence = map[string]string{}
				}
				if row.Method == "ziwei" {
					evidence["盘面"] = row.Facts["命盘"]
				} else {
					evidence["盘面"] = row.Facts["日主"]
				}
			}
			marks = append(marks, map[string]any{"id": row.ID, "status": status, "quote": row.Candidate, "evidence": evidence})
		}
		b, err := json.Marshal(marks)
		return string(b), llm.TokenUsage{}, err
	}}
	e, err := runtime.NewExecutor(reg, sr, nil, m, nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLiveReplaySistersThroughChat(t *testing.T) {
	turns, advisor := replayRoutes(t)
	const id = "sisters-replay"
	e := replayExecutor(t, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		if r.Session.Subject != "妹妹" || !strings.Contains(r.UserMessage, "太累") || r.Period == "" {
			return specialists.Result{}, fmt.Errorf("专家任务发生漂移：%s，%s，%s", r.Session.Subject, r.Period, r.UserMessage)
		}
		return specialists.Result{Domain: r.Domain, ActualPeriod: r.Period, Summary: "妹妹在" + r.Period + "的课业压力可以结合每天的睡眠和作业时长观察。"}, nil
	}, false)
	dir := t.TempDir()
	ask := postTurn(t, e, advisor, dir, id, turns["c03"].Message)
	st := state.NewPersistentStore(dir).LoadOrCreate(id)
	if !strings.Contains(ask, "姐姐还是妹妹") || st.Pending == nil || len(st.Assets) != 0 || len(st.ProfileRevisions) != 0 {
		t.Fatalf("首问 %s，待答 %+v", ask, st.Pending)
	}
	ask = postTurn(t, e, advisor, dir, id, turns["c08"].Message)
	if ask != "请补充妹妹的出生时间。" {
		t.Fatal(ask)
	}
	st = state.NewPersistentStore(dir).LoadOrCreate(id)
	if st.Pending == nil || len(st.Pending.Parts) != 1 || !strings.Contains(st.Pending.Parts[0].Question, "太累") || len(st.ProfileRevisions) != 1 || len(st.Assets) != 0 {
		t.Fatalf("已给资料或新问题未保存：%+v，%+v", st.Pending, st.ProfileRevisions)
	}
	younger, ok := st.FindSubject("妹妹")
	rev := st.ProfileRevisions[0]
	p := rev.BirthData
	if !ok || rev.SubjectID != younger.ID || p["year"] != float64(2016) || p["month"] != float64(9) || p["day"] != float64(8) || p["gender"] != "女" || p["birthplace"] != "北京" || p["hour"] != nil {
		t.Fatalf("资料绑定错误：%+v", rev)
	}
	out := postTurn(t, e, advisor, dir, id, "10点")
	st = state.NewPersistentStore(dir).LoadOrCreate(id)
	if st.Pending != nil || !strings.Contains(out, "妹妹") || !strings.Contains(out, "课业压力") || len(st.Execution.Assignments) != 1 || st.Execution.Assignments[0].SubjectID != younger.ID {
		t.Fatalf("补时辰后 %s，任务 %+v", out, st.Execution.Assignments)
	}
}

// 标量降级已经知道两位候选，但置信度不足以运行专家。选人须保留原问和提问时间。
func TestScalarClarificationKeepsNamedPendingThroughChat(t *testing.T) {
	const question = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？"
	const id = "scalar-names"
	dir := t.TempDir()
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "collect_profile", PrimaryDomain: "ziwei",
			Confidence: 0.55, NeedsClarification: true, ClarificationQuestion: "请提供两个孩子的出生资料，她指老大还是老二？",
			Slots: schemas.DecisionSlots{TargetSubject: "小麦、豆豆（指代待澄清）", TimeScope: "明年"}}, nil
	})))
	e := replayExecutor(t, func(context.Context, specialists.Request) (specialists.Result, error) {
		t.Fatal("确认对象和取得资料前派发了任务")
		return specialists.Result{}, nil
	}, false)
	first := postTurn(t, e, advisor, dir, id, question)
	s := state.NewPersistentStore(dir).LoadOrCreate(id)
	if first != "你指的是小麦还是豆豆？" || s.Pending == nil || s.Pending.Question != question || len(s.Assets) != 0 || len(s.ProfileRevisions) != 0 {
		t.Fatalf("首问 %q，待答 %+v", first, s.Pending)
	}
	asked := s.Pending.AskedAt
	next := postTurn(t, e, advisor, dir, id, "豆豆")
	s = state.NewPersistentStore(dir).LoadOrCreate(id)
	if !strings.Contains(next, "豆豆") || strings.Contains(next, "小麦") || s.Pending == nil || !asked.Equal(s.Pending.AskedAt) ||
		len(s.Pending.Parts) != 1 || s.Pending.Parts[0].PeriodText != "明年" || !strings.Contains(s.Pending.Parts[0].Question, "学业") || len(s.Assets) != 0 {
		t.Fatalf("选人回复 %q，待答 %+v", next, s.Pending)
	}
}

func TestLiveReplayAwaitingConfirmationOfSavedBirthTime(t *testing.T) {
	turns, advisor := replayRoutes(t)
	dir := t.TempDir()
	const id = "saved-birth-time"
	db := state.NewPersistentStore(dir)
	st := db.LoadOrCreate(id)
	st.MergeSubjectProfile("妹妹", map[string]any{"year": 2016, "month": 9, "day": 8, "gender": "女", "birthplace": "北京", "hour": 9})
	if err := db.Save(st); err != nil {
		t.Fatal(err)
	}
	e := replayExecutor(t, func(context.Context, specialists.Request) (specialists.Result, error) {
		t.Error("用户说几点还要问家人，此时不应排盘解读")
		return specialists.Result{}, fmt.Errorf("时辰尚待确认")
	}, false)
	postTurn(t, e, advisor, dir, id, turns["c03"].Message)
	out := postTurn(t, e, advisor, dir, id, turns["c08"].Message)
	st = state.NewPersistentStore(dir).LoadOrCreate(id)
	if out != "请补充妹妹的出生时间。" || st.Pending == nil || len(st.Assets) > 0 {
		t.Fatalf("待确认的出生时辰：%s，待答 %+v", out, st.Pending)
	}
	st.SetActiveSubject("妹妹")
	if st.IsProfileComplete() || st.ActiveProfile()["hour"] != nil {
		t.Fatalf("旧时辰被当成已确认：%v", st.ActiveProfile())
	}
}

func TestLiveReplayCrossExpertThroughChat(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(map[bool]string{false: "两项依据核实", true: "紫微补答仍缺依据"}[reject], func(t *testing.T) {
			turns, advisor := replayRoutes(t)
			dir := t.TempDir()
			const id = "adult-replay"
			text := map[string]string{"bazi": "带人时容易急着代劳，先把一项小任务完整交给新人。", "ziwei": "可以约定检查时间，给新人留出自己完成任务的空间。"}
			e := replayExecutor(t, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
				if r.Session.Subject != "自己" || r.Session.Profile["birthplace"] != "北京" {
					return specialists.Result{}, fmt.Errorf("专家取得了错误的资料")
				}
				if r.UserMessage == "完整分析八字" && !r.BaziTopicOnly {
					return specialists.Result{Domain: r.Domain, Summary: simulatedFullReading}, nil
				}
				return specialists.Result{Domain: r.Domain, Summary: text[r.Domain]}, nil
			}, reject)
			first := postTurn(t, e, advisor, dir, id, "八字　1990年6月15日10点20分 女 北京")
			if first != simulatedFullReading {
				t.Fatal(first)
			}
			out := postTurn(t, e, advisor, dir, id, turns["c05"].Message)
			s := state.NewPersistentStore(dir).LoadOrCreate(id)
			a := s.Execution.Assignments
			if len(a) != 3 || a[0].Domain != "bazi" || a[1].Domain != "ziwei" || a[0].Attempt < 1 || a[1].Attempt < 1 || a[0].OwnerID == "" || a[0].OwnerID != a[1].OwnerID || !strings.Contains(out, text["bazi"]) {
				t.Fatalf("%s，任务 %+v", out, a)
			}
			if reject {
				if a[2].State != "blocked" || strings.Contains(out, trialAdvice) || strings.Contains(out, text["ziwei"]) {
					t.Fatal(out, a)
				}
			} else if a[2].State != "succeeded" || !strings.Contains(out, trialAdvice) || !strings.Contains(out, text["ziwei"]) {
				t.Fatal(out, a)
			}
		})
	}
}

func TestSingleReadingContextThroughChat(t *testing.T) {
	const message = "我最近第一次带新人，工作总忍不住自己接回来。请用八字看看我带人有什么容易踩的坑，说人话。"
	const anchor = "请用八字看看我带人有什么容易踩的坑"
	e := replayExecutor(t, func(_ context.Context, request specialists.Request) (specialists.Result, error) {
		if !strings.Contains(request.UserMessage, "工作总忍不住自己接回来") || !strings.Contains(request.UserMessage, "说人话") {
			return specialists.Result{}, fmt.Errorf("专家未收到背景或表达要求：%s", request.UserMessage)
		}
		return specialists.Result{Domain: request.Domain, Summary: "试着和新人约定检查时间，让对方先独立完成任务。"}, nil
	}, false)
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		if msg != message {
			return schemas.SupervisorDecision{}, fmt.Errorf("意外的路由问题")
		}
		return schemas.SupervisorDecision{
			ConversationIntent: "consult", TaskIntent: "interpret_chart", PrimaryDomain: "bazi", Confidence: 1,
			Slots:       schemas.DecisionSlots{QuestionText: "最近第一次带新人，工作总忍不住自己接回来。用八字看带人容易踩的坑。"},
			AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: anchor, Question: "用八字看我带人容易踩的坑", Subjects: []string{"自己"}, MethodText: "八字", Style: "说人话"}},
		}, nil
	})))
	dir := t.TempDir()
	const id = "single-context"
	store := state.NewPersistentStore(dir)
	session := store.LoadOrCreate(id)
	session.MergeProfile(map[string]any{"year": 1990, "month": 6, "day": 15, "hour": 10, "minute": 20, "gender": "女", "birthplace": "北京"})
	if err := store.Save(session); err != nil {
		t.Fatal(err)
	}
	out := postTurn(t, e, advisor, dir, id, message)
	if !strings.Contains(out, "让对方先独立完成任务") {
		t.Fatalf("没有交付专家答复：%s", out)
	}
}

func TestChartFieldWithOneReadingUsesExplicitBirthDetails(t *testing.T) {
	const msg = "公历1990年6月15日10点20分，女，北京出生。请按八字只列四柱。"
	dir := t.TempDir()
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		return schemas.SupervisorDecision{ConversationIntent: "consult", TaskIntent: "collect_profile", PrimaryDomain: "bazi", Confidence: .95,
			Slots:       schemas.DecisionSlots{QuestionText: "按八字只列四柱", Profile: map[string]any{"year": 1990.0, "month": 6.0, "day": 15.0, "hour": 10.0, "gender": "女", "birthplace": "北京"}},
			AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Question: "按八字只列四柱", Anchor: "请按八字只列四柱", MethodText: "八字"}}}, nil
	})))
	e := replayExecutor(t, func(context.Context, specialists.Request) (specialists.Result, error) {
		return specialists.Result{}, fmt.Errorf("查值应直接取盘")
	}, false)
	out := postTurn(t, e, advisor, dir, "field-with-reading", msg)
	s := state.NewPersistentStore(dir).LoadOrCreate("field-with-reading")
	if !strings.Contains(out, "辛亥") || !strings.Contains(out, "庚午") || s.ActiveProfile()["minute"] != 20.0 || s.Pending != nil {
		t.Fatalf("只列四柱却得到 %q，分钟=%v", out, s.ActiveProfile()["minute"])
	}
}
