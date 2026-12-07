package runtime

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	ziwei "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

type observedNatalTool struct {
	tools.Tool
	calls *[]string
}

func (tool observedNatalTool) Execute(ctx context.Context, params map[string]any) (any, error) {
	*tool.calls = append(*tool.calls, tool.Name())
	return tool.Tool.Execute(ctx, params)
}

func TestExecuteNatalFactsFromExactChartAcrossTurns(t *testing.T) {
	graph, err := buildOrchestrationGraph()
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	reg := tools.NewRegistry()
	for _, tool := range []tools.Tool{
		&ziwei.ZiWeiCalcTool{}, &bazi.CalcTool{}, stubTool{name: "ziwei_liunian"}, stubTool{name: "yongshen"}, stubTool{name: "bazi_liunian"}, stubTool{name: "dayun_analyzer"},
	} {
		reg.Register(observedNatalTool{tool, &calls})
	}
	// 不注册任何解读 runner；只要计划派发了解读，生产 Execute 便会失败。
	exec := &Executor{orchestrationGraph: graph, manager: NewManager(nil), reg: reg, specialistRegistry: specialists.NewRegistry()}
	st := state.NewSession("chart-fact")
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", SecondaryDomains: []string{"ziwei"}, ConsultationKind: contracts.ConsultationKindPeriodFortune, TaskIntent: "fortune_followup"}
	run := func(msg, turnType string, profile map[string]any, inheritedSubject string, expectedCalls ...string) string {
		t.Helper()
		route.Slots = schemas.DecisionSlots{TargetSubject: inheritedSubject, Profile: profile}
		sink := &recordingSink{}
		calls = nil
		typ, text, err := exec.Execute(context.Background(), sink, st, route, msg)
		if err != nil || typ != turnType {
			t.Fatalf("%q got (%q, %q, %v)", msg, typ, text, err)
		}
		if !reflect.DeepEqual(calls, expectedCalls) {
			t.Fatalf("%q tools = %v, want %v", msg, calls, expectedCalls)
		}
		textEvents := 0
		for _, e := range sink.events {
			if e.Type == "text" {
				textEvents++
				if data, ok := e.Data.(map[string]any); !ok || data["content"] != text {
					t.Fatalf("SSE answer differs from result")
				}
			}
		}
		if textEvents != 1 {
			t.Fatalf("%q emitted %d text events", msg, textEvents)
		}
		return text
	}
	profile := map[string]any{"gender": "男", "year": 1990.0, "month": 5.0, "day": 20.0, "hour": 10.0, "birthplace": "北京"}
	const first = "男，公历1990年5月20日上午10点，北京出生。请用紫微斗数告诉我命宫的宫位和主星。"
	if got := run(first, "agent_reading", profile, "", "ziwei_calc"); got != "命宫在子宫，主星是七杀。" {
		t.Fatalf("紫微首轮 = %q", got)
	}
	if len(st.Execution.Domains) != 1 || st.Execution.Domains[0] != "ziwei" || len(st.Execution.DomainSteps) > 0 || len(st.Execution.RequiredArtifacts) != 1 || st.Execution.RequiredArtifacts[0] != state.AssetKindZiweiChart {
		t.Fatalf("紫微事实执行计划: %+v", st.Execution)
	}
	if _, ok := st.StoreInterpretation("ziwei", map[string]any{"domain": "ziwei", "summary": "旧解读提到天同"}); !ok {
		t.Fatal("store interpretation")
	}
	saved, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	st = &state.SessionState{}
	if err := json.Unmarshal(saved, st); err != nil {
		t.Fatal(err)
	}
	if got := run("我的命宫主星是什么？", "agent_reading", nil, "自己"); got != "命宫主星是七杀。" {
		t.Fatalf("恢复后复核 = %q", got)
	}
	if got := run("我的五行局是什么？", "agent_reading", nil, "自己"); got != "五行局是火六局。" {
		t.Fatal(got)
	}
	if got := st.ActiveInterpretation("ziwei")["summary"]; got != "旧解读提到天同" {
		t.Fatalf("事实追问覆盖原报告: %v", got)
	}
	const dayQuestion = "我的日主是什么？只回答这个问题。"
	if got := run(dayQuestion, "agent_reading", nil, "自己", "bazi_calc"); got != "日主是乙木。" {
		t.Fatal(got)
	}
	if got := run(dayQuestion, "agent_reading", nil, "自己"); got != "日主是乙木。" {
		t.Fatal(got)
	}
	four := run("请列出我的四柱干支。", "agent_reading", nil, "自己")
	for _, pillar := range []string{"年柱：庚午", "月柱：辛巳", "日柱：乙酉", "时柱：辛巳"} {
		if !strings.Contains(four, pillar) {
			t.Fatalf("四柱 = %q", four)
		}
	}

	// 模拟廉价路由仍带着上一轮的对象。新对象没有资料时只能追问。
	if got := run("我女儿的日主是什么？", "ask_missing_profile", profile, "自己"); strings.Contains(got, "乙木") || st.ActiveSubject().Display != "女儿" {
		t.Fatalf("切换对象 %q %+v", got, st.ActiveFocus)
	}
	child := map[string]any{"year": 2020.0, "month": 2.0, "day": 3.0, "hour": 10.0, "gender": "女", "birthplace": "上海"}
	childAnswer := run("女，2020年2月3日上午10点，上海出生。我女儿的日主是什么？", "agent_reading", child, "自己", "bazi_calc")
	if childAnswer == "日主是乙木。" || !strings.Contains(childAnswer, stringValue(st.ActiveChart(state.AssetKindBaziChart)["dayGan"])) {
		t.Fatal(childAnswer)
	}
	// 回到自己并更正日期，旧版本和女儿的盘都不能回答这个新问题。
	if got := run("我的出生日期更正为1990年5月21日。我的日主是什么？", "agent_reading", map[string]any{"day": 21.0}, "女儿", "bazi_calc"); got != "日主是丙火。" {
		t.Fatal(got)
	}
	if got := run("我女儿的日主是什么？", "agent_reading", nil, "自己"); got != childAnswer {
		t.Fatal(got)
	}
	revision := st.ActiveFocus.ProfileRevisionID
	clarification := run("她的日主是什么？", "clarification", map[string]any{"day": 12.0}, "女儿")
	if !strings.Contains(clarification, "哪一位") || st.ActiveFocus.ProfileRevisionID != revision || st.Subject != "女儿" {
		t.Fatalf("指代不清时修改了资料: %q", clarification)
	}
}

func TestNatalFactQuestionsExcludeInterpretationAndMixedRequests(t *testing.T) {
	for _, msg := range []string{"日主是什么意思？", "我的日主强弱怎么看？", "我的日主是什么？也看看事业。", "我的命宫主星对婚姻有什么影响？", "我的日主和孩子的日主分别是什么？", "今年的命宫主星是什么？", "请用紫微斗数告诉我我的日主是什么？", "日主是什么？再用奇门起局。"} {
		if fact, _, _ := matchNatalFact(msg, nil); fact != "" {
			t.Errorf("%q 被识别为 %q", msg, fact)
		}
	}
	for _, tt := range []struct {
		msg  string
		fact natalFact
	}{
		{"请问我的命宫在哪个宫位？", soulBranchFact}, {"命宫主星有哪些？", soulStarsFact},
		{"公历1990年6月15日10点20分，女，北京出生。请按八字只列四柱。", fourPillarsFact},
		{"我的四柱分别是什么？", fourPillarsFact}, {"我的日干是什么？", dayMasterFact},
		{"女，公历1990年9月4日6点整在香港出生。我家只记得整点，想先对一下八字的时柱。", natalFact("hour_pillar")},
		{"女，公历1995年12月24日16点整在香港出生。想用紫微看看。想看看财帛宫里都有哪些主星。", natalFact("palace_stars:财帛宫")},
		{"女，公历1984年11月15日18点整在香港出生。想用紫微看看。能帮我看下我盘上父母宫坐哪些主星吗？", natalFact("palace_stars:父母宫")},
		{"能帮我看看紫微盘，我的命宫在哪？", soulBranchFact},
	} {
		if got, _, _ := matchNatalFact(tt.msg, map[string]any{"birthplace": "香港"}); got != tt.fact {
			t.Errorf("%q = %q, want %q", tt.msg, got, tt.fact)
		}
	}
	for _, fact := range []natalFact{dayMasterFact, fourPillarsFact, soulStarsFact, soulPalaceFact, fiveClassFact} {
		if got := fact.answer(map[string]any{"pillars": []any{map[string]any{"stem": "甲"}}, "soul_palace_branch": "子"}); !strings.Contains(got, "缺少") {
			t.Errorf("稀疏盘 %q 错答 %q", fact, got)
		}
	}
}

func TestNatalFactReadsHourPillarAndNamedPalaceFromChart(t *testing.T) {
	for _, pillars := range []any{
		[]any{map[string]any{"name": "时柱", "stem": "癸", "branch": "卯"}},
		[]map[string]any{{"name": "时柱", "stem": "癸", "branch": "卯"}},
	} {
		if got := natalFact("hour_pillar").answer(map[string]any{"pillars": pillars}); got != "时柱是癸卯。" {
			t.Fatal(got)
		}
	}
	for _, palaces := range []any{
		[]any{map[string]any{"name": "财帛", "earthly_branch": "子", "major_stars": []any{map[string]any{"name": "天机"}}}},
		[]map[string]any{{"name": "财帛宫", "earthly_branch": "子", "major_stars": []map[string]any{{"name": "天机"}}}},
	} {
		if got := natalFact("palace_stars:财帛宫").answer(map[string]any{"palaces": palaces}); got != "财帛宫主星是天机。" {
			t.Fatal(got)
		}
	}
	ziwei := map[string]any{"palaces": []any{map[string]any{"name": "财帛", "major_stars": []any{map[string]any{"name": "天机"}}}, map[string]any{"name": "兄弟", "major_stars": []any{}}}}
	if got := natalFact("palace_stars:兄弟宫").answer(ziwei); got != "兄弟宫无主星。" {
		t.Fatal(got)
	}
	if got := natalFact("palace_stars:夫妻宫").answer(ziwei); !strings.Contains(got, "缺少") {
		t.Fatal(got)
	}
}

func TestUnknownBirthHourCannotProduceOrReuseNatalChart(t *testing.T) {
	const question = "女，公历1998年9月8日，出生在上海。家人都不知道时辰。单凭这些资料能确定紫微命宫主星吗？请直接说明。"
	ctx := context.Background()
	var calls []string
	reg := tools.NewRegistry()
	for _, tool := range []tools.Tool{&ziwei.ZiWeiCalcTool{}, &bazi.CalcTool{}, &ziwei.ZiWeiLiuNianTool{}} {
		reg.Register(observedNatalTool{tool, &calls})
	}
	ex, err := NewExecutor(reg, specialists.NewRegistry(), nil, nil, nil, ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		guess    any
		previous bool
	}{
		{"模型省略时辰", nil, false},
		{"模型臆填零点", 0.0, false},
		{"模型臆填其他整点", 15.0, false},
		{"撤回已排盘时辰", 0.0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := state.NewSession("unknown-hour")
			profile := map[string]any{"year": 1998.0, "month": 9.0, "day": 8.0, "gender": "女", "birthplace": "上海"}
			route := policy.ApprovedRoute{PrimaryDomain: "ziwei", SecondaryDomains: []string{"bazi"}, ConversationIntent: "consult", TaskIntent: "collect_profile", Slots: schemas.DecisionSlots{TargetSubject: "本人", Profile: profile}}
			if tc.previous {
				profile["hour"] = 0.0
				turn, reply, err := ex.Execute(ctx, nil, st, route, "女，公历1998年9月8日00:00，上海出生。我的命宫主星是什么？")
				if turn != "agent_reading" || err != nil || !strings.Contains(reply, "主星") || !st.HasZiWeiResult() {
					t.Fatalf("已知零点未排盘: %s %s %v", turn, reply, err)
				}
				revision := st.ActiveFocus.ProfileRevisionID
				turn, reply, err = ex.Execute(ctx, nil, st, route, "如果时辰未知，能确定紫微命宫主星吗？")
				if err != nil || turn != "clarification" || reply != "出生时辰未知，无法确定紫微命宫主星。" || st.ActiveFocus.ProfileRevisionID != revision || !st.HasZiWeiResult() {
					t.Fatalf("假定条件改动了原资料: %s %s %v", turn, reply, err)
				}
			}
			if tc.guess != nil {
				profile["hour"] = tc.guess
				profile["minute"] = 20.0
			}
			calls = nil
			sink := &recordingSink{}
			turn, answer, err := ex.Execute(ctx, sink, st, route, question)
			if err != nil || turn != "clarification" || answer != "出生时辰未知，无法确定紫微命宫主星。" || len(calls) != 0 || st.HasZiWeiResult() || st.HasBaziResult() || st.IsProfileComplete() {
				t.Fatalf("turn=%s answer=%q tools=%v profile=%+v err=%v", turn, answer, calls, st.ActiveProfile(), err)
			}
			for _, event := range sink.events {
				if event.Type == "component" {
					t.Fatalf("未知时辰不应展示命盘: %+v", event)
				}
			}
			// 用户之后补充了时辰，旧的资料版本仍能正常修订。
			profile["hour"] = "子时"
			turn, answer, err = ex.Execute(ctx, nil, st, route, "女，公历1998年9月8日子时，上海出生。我的命宫主星是什么？")
			if err != nil || turn != "agent_reading" || !strings.Contains(answer, "主星") || !st.HasZiWeiResult() {
				t.Fatalf("已知子时: %s %s %v", turn, answer, err)
			}
		})
	}
	st := state.NewSession("event-without-birth-time")
	if got := preflight(st, routeWithHints("qimen", "timing_followup", "primary", "none"), "我的时辰未知，请用奇门看这次签约", nil); got.ShortCircuit {
		t.Fatalf("奇门问事无需生辰: %+v", got)
	}
}

func TestNatalToolParamsRejectInvalidHourButAcceptMidnight(t *testing.T) {
	profile := map[string]any{"year": 1998, "month": 9, "day": 8, "gender": "女", "birthplace": "上海"}
	if p := buildToolParams(profile); p != nil {
		t.Fatal("缺少时辰不可使用零点")
	}
	for _, value := range []any{nil, "", "未知", "不详", 24, -1, 2.5, true} {
		profile["hour"] = value
		st := state.NewSession("unknown")
		st.MergeProfile(profile)
		if st.IsProfileComplete() || buildToolParams(profile) != nil {
			t.Errorf("invalid hour %#v passed validation", value)
		}
	}
	for _, tc := range []struct {
		input any
		want  float64
	}{{0, 0}, {"0", 0}, {json.Number("0"), 0}, {"子时", 0}, {"晚子时", 23}, {23.0, 23}} {
		profile["hour"] = tc.input
		st := state.NewSession("known")
		st.MergeProfile(profile)
		if p := buildToolParams(profile); !st.IsProfileComplete() || p == nil || p["hour"] != tc.want {
			t.Errorf("valid hour %#v rejected: %+v", tc.input, p)
		}
	}
}

func TestLegacySelfAliasesSelectOneProfileAndClarifyConflicts(t *testing.T) {
	graph, err := buildOrchestrationGraph()
	if err != nil {
		t.Fatal(err)
	}
	exec := &Executor{orchestrationGraph: graph, manager: NewManager(nil), reg: tools.NewRegistry(), specialistRegistry: specialists.NewRegistry()}
	st := state.NewSession("legacy-self-label")
	st.SetActiveSubject("本人")
	p := map[string]any{"gender": "男", "year": 1990.0, "month": 5.0, "day": 20.0, "hour": 10.0, "birthplace": "北京"}
	st.MergeProfile(p)
	ref := st.ActiveFocus.ProfileRevisionID
	raw, err := (&bazi.CalcTool{}).Execute(context.Background(), buildToolParams(p))
	if err != nil {
		t.Fatal(err)
	}
	st.StoreChart(state.AssetKindBaziChart, raw.(map[string]any), "lunar-go")
	st.SetActiveSubject("自己") // 旧版本曾把“我的”选到一个空的自己对象
	run := func(msg string, route policy.ApprovedRoute) (string, string) {
		t.Helper()
		typ, text, err := exec.Execute(context.Background(), &recordingSink{}, st, route, msg)
		if err != nil {
			t.Fatalf("%q: %v", msg, err)
		}
		return typ, text
	}
	for _, label := range []string{"self", "本人", "自己", "我"} {
		route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup", Slots: schemas.DecisionSlots{TargetSubject: label}}
		typ, text := run("只说我的四柱是什么。", route)
		if typ != "agent_reading" || !strings.Contains(text, "日柱：乙酉") || st.ActiveFocus.ProfileRevisionID != ref || st.ActiveSubject().Display != "本人" {
			t.Fatalf("%s: (%s, %s) %+v", label, typ, text, st.ActiveFocus)
		}
	}
	typ, text := run("我的日主是什么？只回答这个问题。", policy.ApprovedRoute{ConversationIntent: "explain_concept", TaskIntent: "direct_reply"})
	if typ != "agent_reading" || text != "日主是乙木。" {
		t.Fatalf("%s %s", typ, text)
	}
	typ, text = run("现在想看朋友的命宫主星，还需要我提供什么？", policy.ApprovedRoute{
		PrimaryDomain: "ziwei", TaskIntent: "amend_profile", NeedsClarification: true, ClarificationQuestion: "目前您只有1990年北京出生的资料。",
		Slots: schemas.DecisionSlots{TargetSubject: "本人", Profile: p},
	})
	if typ != "ask_missing_profile" || !strings.Contains(text, "朋友") || strings.Contains(text, "1990") || len(st.Profile) != 0 || st.HasBaziResult() || st.HasZiWeiResult() {
		t.Fatalf("%s %s %+v", typ, text, st.Profile)
	}
	// 历史上确有两个不同版本的本人对象时，不能将其中一份出生盘任意当作自己。
	st.SetActiveSubject("自己")
	alternate := map[string]any{"year": 1988.0, "month": 3.0, "day": 9.0, "hour": 8.0, "gender": "男", "birthplace": "上海"}
	st.MergeProfile(alternate)
	oldRevisions := len(st.ProfileRevisions)
	typ, text = run("我的日主是什么？", policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup", Slots: schemas.DecisionSlots{TargetSubject: "self"}})
	if typ != "clarification" || !strings.Contains(text, "多份本人资料") || len(st.ProfileRevisions) != oldRevisions {
		t.Fatalf("%s %s", typ, text)
	}
	typ, text = run("公历1990年5月20日。我的日主是什么？", policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "amend_profile", Slots: schemas.DecisionSlots{Profile: p}})
	if typ != "agent_reading" || text != "日主是乙木。" || st.ActiveFocus.ProfileRevisionID != ref {
		t.Fatalf("%s %s %+v", typ, text, st.ActiveFocus)
	}
}

func TestNewSelfAliasesCreateSingleOwner(t *testing.T) {
	st := state.NewSession("new-self-label")
	for _, label := range []string{"本人", "自己", "self", "我"} {
		route := resolveArtifactFocus(st, policy.ApprovedRoute{Slots: schemas.DecisionSlots{TargetSubject: label}}, "请分析八字")
		if route.Slots.TargetSubject != "自己" || st.ActiveSubject().Display != "自己" || len(st.Subjects) != 1 {
			t.Fatalf("%s %+v %+v", label, route, st.Subjects)
		}
	}
}

func TestDayPillarAndDayMasterRelationUseOneBoundFact(t *testing.T) {
	const msg = "女，公历1996年11月3日14点整在香港出生。想用八字看看。排盘上哪两个字是我的日柱？日主跟它有什么关系？"
	fact, subject, birth := matchNatalFact(msg, map[string]any{"birthplace": "香港"})
	if fact != dayPillarFact || subject != "自己" || !birth {
		t.Fatalf("字段、对象或资料归属错误：%q %q %v", fact, subject, birth)
	}
	answer := fact.answer(map[string]any{"pillars": []map[string]any{{"name": "日柱", "stem": "甲", "branch": "辰"}}})
	if !strings.Contains(answer, "甲辰") || !strings.Contains(answer, "日柱的天干") {
		t.Fatal(answer)
	}
	if extra, _, _ := matchNatalFact(msg+"我的工作适合换吗？", map[string]any{"birthplace": "香港"}); extra != "" {
		t.Fatal("不能吞掉额外的工作咨询")
	}
}
