// This test file belongs to the route approval layer.
// It verifies approved route contract behavior and protects the related contract from regressions.
// It approves routes; execution contracts are built later by Manager.
package supervisor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/runtime"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func TestApproveUnrelatedTopicThenReturnToChart(t *testing.T) {
	const ordinary = "换一件完全无关的事：这周我要给同事准备读书会。请只给两个轻松的破冰问题，不接着看命盘。"
	const day = "我的日主是什么？只回答这个问题。"
	ctx := context.Background()
	st := state.NewSession("unrelated-topic")
	st.MergeProfile(map[string]any{"year": 1990.0, "month": 5.0, "day": 20.0, "hour": 10.0, "gender": "男", "birthplace": "北京"})
	// 重放读书会请求实际收到的模型决策，避免模型偶然选对掩盖准入回归。
	c := NewClient(&llm.NoopClient{}, WithRouteEngine(stubRouteEngine{decideFn: func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		d := schemas.SupervisorDecision{ConversationIntent: "switch_topic", PrimaryDomain: "bazi", TaskIntent: "cross_domain_consult", Confidence: 0.9,
			Slots: schemas.DecisionSlots{TimeScope: "本周", QuestionText: "请给两个读书会破冰问题，不需要看命盘"}}
		if msg == day {
			d = schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "interpret_chart", Confidence: 0.9}
		}
		return d, nil
	}}))
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	const reply = "最近读过哪本让你笑出来的书？如果和书里一个角色吃饭，你会选谁？"
	chatCalls := 0
	ex, err := runtime.NewExecutor(reg, specialists.NewRegistry(), nil, &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, messages []llm.Message) (string, llm.TokenUsage, error) {
		chatCalls++
		if len(messages) != 1 || messages[0].Content != ordinary {
			t.Fatalf("日常对话收到了其他上下文：%v", messages)
		}
		return reply, llm.TokenUsage{}, nil
	}}, nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	run := func(msg, wantTurn, wantText string) {
		t.Helper()
		route, err := c.Approve(ctx, msg, st)
		if err != nil {
			t.Fatal(err)
		}
		if msg == ordinary && (route.ConversationIntent != "smalltalk" || route.PrimaryDomain != "" || len(route.SecondaryDomains) != 0 || route.Slots.TimeScope != "" || route.TaskIntent != "direct_reply") {
			t.Fatalf("日常任务仍带有命理路由：%+v", route)
		}
		turn, got, err := ex.Execute(ctx, nil, st, route, msg)
		if err != nil || turn != wantTurn || got != wantText {
			t.Fatalf("%s: %s, %q, %v", msg, turn, got, err)
		}
	}
	run(day, "agent_reading", "日主是乙木。")
	oldRevision, assets := st.ActiveFocus.ProfileRevisionID, len(st.Assets)
	st.RecordTurn("assistant", "此前的私密命盘解读")
	run(ordinary, "smalltalk", reply)
	run(day, "agent_reading", "日主是乙木。")
	if oldRevision != st.ActiveFocus.ProfileRevisionID || assets != len(st.Assets) || chatCalls != 1 {
		t.Fatal("重用了对话内容或替换了既有命盘")
	}
}

func TestApproveDistinguishesOrdinaryAndConsultationTopics(t *testing.T) {
	st := state.NewSession("switch-method")
	st.MergeProfile(map[string]any{"year": 1990, "month": 5, "day": 20, "hour": 10, "gender": "男"})
	c := NewClient(&llm.NoopClient{}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		return schemas.SupervisorDecision{ConversationIntent: "switch_topic", PrimaryDomain: "ziwei", TaskIntent: "interpret_chart", Confidence: 0.9}, nil
	}}))
	for _, tc := range []struct {
		msg      string
		ordinary bool
	}{
		{"换个完全无关的话题，写两句生日祝福。", true},
		{"这次不聊命理，给我三个面试练习题。", true},
		{"不看八字改看紫微", false},
		{"不看八字了", false},
		{"不接着看命盘，改用奇门问事", false},
		{"换个话题，看看今年财运", false},
		{"不看命盘，我想知道我的大运", false},
	} {
		route, err := c.Approve(context.Background(), tc.msg, st)
		if err != nil || policy.IsConversationOnly(route.ConversationIntent) != tc.ordinary || (route.TaskIntent == "direct_reply") != tc.ordinary {
			t.Errorf("%s: %+v, %v", tc.msg, route, err)
		}
	}
}

// stubRouter 用预设 MatchResult，避免依赖真 embedder
type stubRouter struct {
	result intent.MatchResult
	err    error
	called bool
}

func (s *stubRouter) Match(ctx context.Context, msg string) (intent.MatchResult, error) {
	s.called = true
	return s.result, s.err
}

func newRouteWithConfidence(primary string, conf float64) policy.ApprovedRoute {
	return policy.ApprovedRoute{
		PrimaryDomain: primary,
		Confidence:    conf,
		PolicyHints:   schemas.PolicyHints{},
	}
}

func TestNormalizeExplicitBirthClock_PreservesUserMinute(t *testing.T) {
	route := policy.ApprovedRoute{Slots: schemas.DecisionSlots{Profile: map[string]any{
		"year": float64(2025), "month": float64(11), "day": float64(10), "hour": float64(23),
	}}}

	normalizeExplicitBirthClock("2025年11月10日23点30分 男 北京", &route)

	if got := route.Slots.Profile["hour"]; got != float64(23) {
		t.Fatalf("hour = %#v, want 23", got)
	}
	if got := route.Slots.Profile["minute"]; got != float64(30) {
		t.Fatalf("minute = %#v, want 30", got)
	}
}

func TestApproveDoesNotExtractHourWhenUserSaysUnknown(t *testing.T) {
	const msg = "女，公历1998年9月8日，出生在上海。家人都不知道时辰。单凭这些资料能确定紫微命宫主星吗？请直接说明。"
	c := NewClient(&llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
		t.Fatal("明确时辰未知时不应再次抽取")
		return "", llm.TokenUsage{}, nil
	}}, WithRouteEngine(stubRouteEngine{decideFn: func(context.Context, string, string) (schemas.SupervisorDecision, error) {
		return schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "ziwei", TaskIntent: "collect_profile", Confidence: 0.9,
			Slots: schemas.DecisionSlots{Profile: map[string]any{"year": 1998, "month": 9, "day": 8, "gender": "女", "birthplace": "上海", "hour": 0.0, "minute": 0.0}}}, nil
	}}))
	route, err := c.Approve(context.Background(), msg, state.NewSession(""))
	if err != nil || route.Slots.Profile["hour"] != nil || route.Slots.Profile["minute"] != nil || route.Slots.Profile["year"] == nil {
		t.Fatalf("%+v, %v", route.Slots.Profile, err)
	}
}

func TestApplyExplicitMethodPreference_EnforcePositiveOverridesLLM(t *testing.T) {
	router := &stubRouter{result: intent.MatchResult{Decision: intent.DecisionPositive, Method: "ziwei"}}
	c := &Client{router: router, routerMode: "enforce"}

	route := newRouteWithConfidence("bazi", 0.9) // LLM 高置信说 bazi
	c.applyExplicitMethodPreference(context.Background(), "排个紫微盘", &route)

	if route.PrimaryDomain != "ziwei" {
		t.Fatalf("PrimaryDomain = %q, want ziwei (router positive overrides LLM)", route.PrimaryDomain)
	}
	if !router.called {
		t.Fatal("router.Match not called in enforce mode")
	}
}

func TestApplyExplicitMethodPreference_EnforceNegativeDoesNotFallbackToRegex(t *testing.T) {
	router := &stubRouter{result: intent.MatchResult{Decision: intent.DecisionNegative}}
	c := &Client{router: router, routerMode: "enforce"}

	route := newRouteWithConfidence("bazi", 0.5)
	c.applyExplicitMethodPreference(context.Background(), "我不看紫微", &route)

	// negative 时不覆盖，不退回 regex——PrimaryDomain 应保持原值 bazi
	if route.PrimaryDomain != "bazi" {
		t.Fatalf("PrimaryDomain = %q, want bazi (negative should not override)", route.PrimaryDomain)
	}
}

func TestApplyExplicitMethodPreference_EnforceErrorFallbackGuardedByConfidence(t *testing.T) {
	router := &stubRouter{err: errors.New("network")}
	c := &Client{router: router, routerMode: "enforce"}

	// 高置信 + err → 不走 regex，信任 LLM
	high := newRouteWithConfidence("bazi", 0.9)
	c.applyExplicitMethodPreference(context.Background(), "排个紫微盘", &high)
	if high.PrimaryDomain != "bazi" {
		t.Fatalf("high confidence + err: PrimaryDomain = %q, want bazi", high.PrimaryDomain)
	}

	// 低置信 + err → 走 regex 兜底，"紫微" 命中 → ziwei
	router.err = errors.New("network")
	router.called = false
	low := newRouteWithConfidence("bazi", 0.5)
	c.applyExplicitMethodPreference(context.Background(), "排个紫微盘看紫微", &low)
	if low.PrimaryDomain != "ziwei" {
		t.Fatalf("low confidence + err: PrimaryDomain = %q, want ziwei (regex fallback)", low.PrimaryDomain)
	}
}

func TestApplyExplicitMethodPreference_ShadowModeDoesNotOverride(t *testing.T) {
	router := &stubRouter{result: intent.MatchResult{Decision: intent.DecisionPositive, Method: "ziwei"}}
	c := &Client{router: router, routerMode: "shadow"}

	route := newRouteWithConfidence("bazi", 0.5)
	c.applyExplicitMethodPreference(context.Background(), "排个紫微盘", &route)

	// shadow 模式 router 跑了但只 log，决策走 regex（"紫微" 命中 regex → ziwei）
	if !router.called {
		t.Fatal("router.Match should be called in shadow mode for logging")
	}
	if route.PrimaryDomain != "ziwei" {
		t.Fatalf("shadow: PrimaryDomain = %q, want ziwei (regex decision)", route.PrimaryDomain)
	}
}

func TestApplyExplicitMethodPreference_OffModeSkipsRouter(t *testing.T) {
	router := &stubRouter{}
	c := &Client{router: router, routerMode: "off"}

	route := newRouteWithConfidence("bazi", 0.5)
	c.applyExplicitMethodPreference(context.Background(), "排个紫微盘看紫微", &route)

	if router.called {
		t.Fatal("router.Match should NOT be called in off mode")
	}
	// off 模式 + 低置信 → 走 regex，"紫微" 命中 → ziwei
	if route.PrimaryDomain != "ziwei" {
		t.Fatalf("off: PrimaryDomain = %q, want ziwei (regex)", route.PrimaryDomain)
	}
}

func TestApplyConsultationContract_UsesFrozenKinds(t *testing.T) {
	cases := []struct {
		name       string
		message    string
		kind       contracts.ConsultationKind
		primary    string
		secondary  []string
		qimenMode  string
		profileReq string
	}{
		{name: "period", message: "本月运势如何", kind: contracts.ConsultationKindPeriodFortune, primary: "bazi", qimenMode: "none", profileReq: "full"},
		{name: "event", message: "这次签约能否成功", kind: contracts.ConsultationKindEventQuestion, primary: "qimen", qimenMode: "primary", profileReq: "none"},
		{name: "instant event", message: "今天运气怎么样", kind: contracts.ConsultationKindEventQuestion, primary: "qimen", qimenMode: "primary", profileReq: "none"},
		{name: "health", message: "最近身体健康如何", kind: contracts.ConsultationKindHealthRisk, primary: "bazi", qimenMode: "none", profileReq: "full"},
		{name: "health method remains health", message: "用八字看看最近身体", kind: contracts.ConsultationKindHealthRisk, primary: "bazi", qimenMode: "none", profileReq: "full"},
		{name: "period both methods", message: "用八字和紫微看本月运势", kind: contracts.ConsultationKindPeriodFortune, primary: "bazi", secondary: []string{"ziwei"}, qimenMode: "none", profileReq: "full"},
		{name: "natal", message: "帮我排个八字命盘", kind: contracts.ConsultationKindNatalChart, primary: "bazi", qimenMode: "none", profileReq: "full"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			route := policy.ApprovedRoute{PrimaryDomain: "qimen", SecondaryDomains: []string{"ziwei"}}
			applyConsultationContract(tc.message, nil, &route)
			if route.ConsultationKind != tc.kind {
				t.Fatalf("ConsultationKind = %q, want %q", route.ConsultationKind, tc.kind)
			}
			if route.PrimaryDomain != tc.primary {
				t.Fatalf("PrimaryDomain = %q, want %q", route.PrimaryDomain, tc.primary)
			}
			if strings.Join(route.SecondaryDomains, ",") != strings.Join(tc.secondary, ",") {
				t.Fatalf("SecondaryDomains = %v, want %v", route.SecondaryDomains, tc.secondary)
			}
			if route.PolicyHints.QimenMode != tc.qimenMode {
				t.Fatalf("QimenMode = %q, want %q", route.PolicyHints.QimenMode, tc.qimenMode)
			}
			if route.PolicyHints.ProfileRequirement != tc.profileReq {
				t.Fatalf("ProfileRequirement = %q, want %q", route.PolicyHints.ProfileRequirement, tc.profileReq)
			}
		})
	}
}

func TestExplicitQimenEventCannotUseDirectBaziTask(t *testing.T) {
	msg := "请用奇门看明天下午提交的读书会活动方案。问题是能否顺利通过。"
	route := policy.ApprovedRoute{PrimaryDomain: "qimen", TaskIntent: "direct_bazi", PolicyHints: schemas.PolicyHints{QimenMode: "primary"}}
	applyConsultationContract(msg, nil, &route)
	if route.ConsultationKind != contracts.ConsultationKindEventQuestion || route.TaskIntent != "interpret_chart" || route.PolicyHints.ProfileRequirement != "none" {
		t.Fatalf("奇门问事未分配独立问事盘: %+v", route)
	}
}

func TestIsEventQuestionKeepsTopicOnlyCooperationOutOfQimen(t *testing.T) {
	if intent.IsEventQuestion("合作关系如何") {
		t.Fatal("topic-only cooperation should not become an event question")
	}
	if !intent.IsEventQuestion("这个合作项目能不能成") {
		t.Fatal("concrete cooperation event should become an event question")
	}
}

func TestApplyConsultationContractLeavesPreConsultationRoutesUnclassified(t *testing.T) {
	for _, task := range []string{"collect_profile", "amend_profile", "direct_bazi"} {
		route := policy.ApprovedRoute{
			TaskIntent:         task,
			PrimaryDomain:      "bazi",
			NeedsClarification: false,
		}
		applyConsultationContract("分析八字", nil, &route)
		if route.ConsultationKind != "" {
			t.Fatalf("task %q got consultation kind %q", task, route.ConsultationKind)
		}
	}

	route := policy.ApprovedRoute{
		TaskIntent:         "interpret_chart",
		PrimaryDomain:      "bazi",
		NeedsClarification: true,
	}
	applyConsultationContract("本月运势如何", nil, &route)
	if route.ConsultationKind != "" {
		t.Fatalf("clarification route got consultation kind %q", route.ConsultationKind)
	}
}

func TestApplyConsultationContractClearsKindWhenProfileRequiresClarification(t *testing.T) {
	st := state.NewSession("sess-profile-required")
	route := policy.ApprovedRoute{
		PrimaryDomain: "bazi",
		TaskIntent:    "fortune_followup",
	}

	applyConsultationContract("本月运势如何", st, &route)
	if route.ConsultationKind != "" {
		t.Fatalf("ConsultationKind = %q, want empty during clarification", route.ConsultationKind)
	}
	if !route.NeedsClarification || route.Gate.ExecutionMode != "clarify" {
		t.Fatalf("route = %+v, want profile clarification", route)
	}
}

func TestNormalizeBareNumericReplyKeepsExistingBaziDomain(t *testing.T) {
	st := state.NewSession("numeric-reply")
	seedBaziAsset(st)
	route := policy.ApprovedRoute{PrimaryDomain: "ziwei", SecondaryDomains: []string{"bazi"}, TaskIntent: "interpret_chart"}

	normalizeBareNumericReply("1", st, &route)

	if route.PrimaryDomain != "bazi" || route.TaskIntent != "fortune_followup" {
		t.Fatalf("route = %+v, want bazi fortune_followup", route)
	}
	if hasDomain(route.SecondaryDomains, "ziwei") || !route.PolicyHints.CanReuseCachedResult {
		t.Fatalf("route = %+v, numeric reply must not keep ziwei or lose cached reuse", route)
	}
}

// TestSingleDomainBaziTopicKeepsNatalRoute 确保已有语义路由的提示也能限定追问，年份与跨域仍按原合同执行。
func TestSingleDomainBaziTopicKeepsNatalRoute(t *testing.T) {
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup"}
	for _, tc := range []struct {
		q        string
		semantic bool
		want     contracts.ConsultationKind
	}{
		{"只聊选科", false, contracts.ConsultationKindNatalChart}, {"适合个人练习吗", true, contracts.ConsultationKindNatalChart},
		{"看明年的学业", true, contracts.ConsultationKindPeriodFortune},
	} {
		route.PolicyHints.BaziTopicOnly = tc.semantic
		if got := consultationKindForMessage(tc.q, route); got != tc.want {
			t.Errorf("%q: %v, want %v", tc.q, got, tc.want)
		}
	}
	st := state.NewSession("topic-time-slot")
	st.MergeProfile(map[string]any{"year": 1990, "month": 5, "day": 20, "hour": 10, "gender": "男", "birthplace": "北京"})
	stale := route
	stale.Slots.TimeScope = "2027年"
	applyConsultationContract("不看2027年，只看选科", st, &stale)
	if stale.Slots.TimeScope != "" || stale.ConsultationKind != contracts.ConsultationKindNatalChart {
		t.Errorf("excluded year survived in route: %v/%v", stale.Slots.TimeScope, stale.ConsultationKind)
	}
	// 本命专题与方法数量是不同维度：明确要求双方法时仍为本命专题，但不能丢掉紫微。
	route = policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup", PolicyHints: schemas.PolicyHints{BaziTopicOnly: true}}
	applyConsultationContract("用八字和紫微分别聊选科", st, &route)
	if route.ConsultationKind != contracts.ConsultationKindNatalChart || route.PrimaryDomain != "bazi" || strings.Join(route.SecondaryDomains, ",") != "ziwei" {
		t.Fatalf("explicit two-method topic was reduced: %+v", route)
	}
}
