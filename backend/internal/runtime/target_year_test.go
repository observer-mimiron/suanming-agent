package runtime

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	ziwei "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func TestTargetYearBindsBothDomainsAndReplacesCachedPeriod(t *testing.T) {
	const now = "2026-12-04T01:22:38+08:00"
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", SecondaryDomains: []string{"ziwei"}, TaskIntent: "fortune_followup", ConsultationKind: contracts.ConsultationKindPeriodFortune, Slots: schemas.DecisionSlots{TimeScope: "今年"}}
	turn := contracts.TurnContext{QuestionTime: now, TargetAt: now}
	st := state.NewSession("target-period")
	st.MergeProfile(map[string]any{"year": 1990.0, "month": 5.0, "day": 20.0, "hour": 10.0, "birthplace": "北京", "gender": "男"})
	var calls []string
	reg := tools.NewRegistry()
	for _, tool := range []tools.Tool{&bazi.CalcTool{}, &ziwei.ZiWeiCalcTool{}, &bazi.YongShenTool{}, &bazi.DayunAnalyzer{}, &bazi.BaziLiuNianTool{}, &ziwei.ZiWeiLiuNianTool{}} {
		reg.Register(observedNatalTool{tool, &calls})
	}
	ex := &Executor{reg: reg}
	manager := NewManager(nil)
	run := func(msg string, want int, ganzhi string, annualCalls int) {
		t.Helper()
		msg = "用八字和紫微分别看，" + msg
		plan := manager.BuildExecutionPlanForTurn(st, route, msg, turn)
		gotTarget, ok := parseTurnTime(plan.TurnContext.TargetAt)
		if !ok || gotTarget.Year() != want || plan.TurnContext.QuestionTime != now {
			t.Fatalf("%q: %+v", msg, plan.TurnContext)
		}
		calls = nil
		ex.prefill(context.Background(), nil, st, plan, map[string]any{})
		var annual []string
		for _, name := range calls {
			if name == "bazi_liunian" || name == "ziwei_liunian" {
				annual = append(annual, name)
			}
		}
		if len(annual) != annualCalls {
			t.Fatalf("%q: %v", msg, calls)
		}
		results := dynamicFactsForPlan(st, plan)
		if len(results) != 2 {
			t.Fatalf("%+v", results)
		}
		for _, f := range results {
			if f.Status != "ready" || f.TargetAt != plan.TurnContext.TargetAt {
				t.Fatalf("%q wrong period or status %+v", msg, f)
			}
		}
		bz := results[0].Facts
		zw := results[1].Facts
		if intValue(bz["liunian_year"]) != want || stringValue(bz["liunian_ganzhi"]) != ganzhi || intValue(zw["year"]) != want || stringValue(zw["year_stem"])+stringValue(zw["year_branch"]) != ganzhi {
			t.Fatalf("%q stale output: bazi=%+v ziwei=%+v", msg, bz, zw)
		}
	}
	run("看看我的运势", 2026, "丙午", 2)
	run("我是1990年5月20日出生的，看看明年事业", 2027, "丁未", 2)
	run("那2027年的财运呢？", 2027, "丁未", 0)
	run("再看2028年运势", 2028, "戊申", 2)
	run("回看去年运势", 2025, "乙巳", 2)

	// 新年份工具未能计算时，旧年的事实也必须从解读输入移除。
	broken := &Executor{reg: tools.NewRegistry()}
	plan := manager.BuildExecutionPlanForTurn(st, route, "2029年运势", turn)
	broken.prefill(context.Background(), nil, st, plan, map[string]any{})
	for _, result := range dynamicFactsForPlan(st, plan) {
		if result.Status != "unavailable" {
			t.Fatalf("%+v", result)
		}
	}
	if st.ZiWeiResult["liunian"] != nil || st.BaziResult["liunian"] != nil {
		t.Fatal("残留旧年资料")
	}
}

func TestTargetYearSeparatesBirthQuestionTimeAndMonthlyScope(t *testing.T) {
	const now = "2026-12-04T08:30:12+08:00"
	turn := contracts.TurnContext{QuestionTime: now, TargetAt: now}
	m := NewManager(nil)
	st := state.NewSession("period-scope")
	st.MergeProfile(completeProfileForResolver(1990))
	period := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup", ConsultationKind: contracts.ConsultationKindPeriodFortune}
	for _, msg := range []string{"1990年5月20日巳时，北京，分析八字", "我出生于1990年，想看事业", "1990-05-20 10:00，男，北京，分析八字"} {
		plan := m.BuildExecutionPlanForTurn(st, period, msg, turn)
		if plan.TurnContext.TargetAt != now {
			t.Errorf("把生日当成目标: %q -> %+v", msg, plan.TurnContext)
		}
	}
	monthly := m.BuildExecutionPlanForTurn(st, period, "明年3月的事业如何？", turn)
	if !strings.HasPrefix(monthly.TurnContext.TargetAt, "2027-") || monthly.Route.Slots.TimeScope != "2027年3月" {
		t.Fatalf("%+v", monthly)
	}
	for _, result := range dynamicFactsForPlan(st, monthly) {
		if result.Scope != "liuyue" || result.Status != "unavailable" {
			t.Fatalf("%+v", result)
		}
	}
	multiple := m.BuildExecutionPlanForTurn(st, period, "比较2027和2028的事业运", turn)
	cf := preflightWithPlan(st, multiple, "比较2027和2028的事业运", nil)
	if !cf.ShortCircuit || !strings.Contains(cf.Text, "先选一个年份") {
		t.Fatalf("多年份未澄清: %+v", cf)
	}
	qi := m.BuildExecutionPlanForTurn(st, policy.ApprovedRoute{ConsultationKind: contracts.ConsultationKindEventQuestion, PrimaryDomain: "qimen"}, "问明年的面试", turn)
	if qi.TurnContext.TargetAt != now || qi.TurnContext.QuestionTime != now || !reflect.DeepEqual(qi.Domains, []string{"qimen"}) {
		t.Fatalf("%+v", qi)
	}
}

func TestTargetYearKeepsBirthDateOutOfPlan(t *testing.T) {
	const now = "2026-12-04T08:30:12+08:00"
	const profile = "2001年6月12日16点25分 女 上海"
	turn := contracts.TurnContext{QuestionTime: now, TargetAt: now}
	m := NewManager(nil)
	st := state.NewSession("birth-date")
	for _, scope := range []string{"", "2001年6月"} {
		route := policy.ApprovedRoute{PrimaryDomain: "bazi", ConsultationKind: contracts.ConsultationKindNatalChart, Slots: schemas.DecisionSlots{TimeScope: scope}}
		plan := m.BuildExecutionPlanForTurn(st, route, profile, turn)
		if plan.TurnContext.TargetAt != now || plan.TurnContext.TemporalGranularity != "range" || plan.Snapshot.TimeScope != "" {
			t.Errorf("输入槽位 %q: 生日变成了预测时间 %+v %q", scope, plan.TurnContext, plan.Snapshot.TimeScope)
		}
		plan = m.BuildExecutionPlanForTurn(st, route, profile+" 想看明年事业", turn)
		if !strings.HasPrefix(plan.TurnContext.TargetAt, "2027-") || plan.Snapshot.TimeScope != "2027年" || plan.Route.NeedsClarification {
			t.Errorf("生日和明年应各归其位: %+v %q", plan.TurnContext, plan.Snapshot.TimeScope)
		}
	}
}
