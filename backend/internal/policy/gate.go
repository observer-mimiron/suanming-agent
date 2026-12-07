// Package policy 实现策略校验门控，对 supervisor 的决策结果应用阶段约束和业务规则。
// 负责领域白名单过滤、并行执行开关、低置信度强制澄清、资料完整性校验、奇门降级等。
package policy

import (
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// 阶段一的常量定义。
const (
	confidenceThreshold = 0.6
)

// phase1Allowlist 是阶段一允许执行的领域集合。
var phase1Allowlist = map[string]bool{
	"bazi":  true,
	"qimen": true,
	"ziwei": true,
}

// ApprovedRoute 是经策略门控批准的执行路线，包含领域、任务意图、槽位和策略提示。
type ApprovedRoute struct {
	FirstReading  bool
	PartProfiles  map[int]map[string]any
	PendingAction string
	AnswerParts   []contracts.AnswerPart
	ResumePending bool

	ConsultationKind      contracts.ConsultationKind
	ConversationIntent    string
	PrimaryDomain         string
	SecondaryDomains      []string
	TaskIntent            string
	Confidence            float64
	NeedsClarification    bool
	ClarificationQuestion string
	ParallelAllowed       bool
	Slots                 schemas.DecisionSlots
	PolicyHints           schemas.PolicyHints
	Gate                  contracts.GateContract
}

// IsConversationOnly 表示本轮只需回应日常对话、能力咨询或通用概念，不读取个人命盘。
func IsConversationOnly(intent string) bool {
	return intent == "smalltalk" || intent == "meta_help" || intent == "explain_concept"
}

// Apply 对 supervisor 的决策进行策略校验。需要澄清的决策同时关闭执行门禁并保留具体原因。
func Apply(decision schemas.SupervisorDecision, st *state.SessionState) ApprovedRoute {
	if len(decision.AnswerParts) > 0 && decision.Confidence >= confidenceThreshold && !IsConversationOnly(decision.ConversationIntent) {
		return ApprovedRoute{AnswerParts: decision.AnswerParts, ConversationIntent: decision.ConversationIntent, PrimaryDomain: decision.PrimaryDomain, TaskIntent: decision.TaskIntent, Slots: decision.Slots, Confidence: decision.Confidence, NeedsClarification: decision.NeedsClarification, ClarificationQuestion: decision.ClarificationQuestion, PolicyHints: decision.PolicyHints, Gate: contracts.GateContract{Admitted: true, ExecutionMode: "assignments"}}
	}
	if IsConversationOnly(decision.ConversationIntent) {
		return ApprovedRoute{
			ConversationIntent: decision.ConversationIntent, TaskIntent: "direct_reply", Confidence: decision.Confidence,
			Gate: contracts.GateContract{Admitted: true, ExecutionMode: "conversation", ProfileRequirement: "none"},
		}
	}
	route := ApprovedRoute{
		ConsultationKind:      consultationKindForRoute(decision.PrimaryDomain, decision.TaskIntent, decision.PolicyHints),
		ConversationIntent:    decision.ConversationIntent,
		PrimaryDomain:         decision.PrimaryDomain,
		SecondaryDomains:      decision.SecondaryDomains,
		TaskIntent:            decision.TaskIntent,
		Confidence:            decision.Confidence,
		NeedsClarification:    decision.NeedsClarification,
		ClarificationQuestion: decision.ClarificationQuestion,
		ParallelAllowed:       false, // 阶段一强制禁用并行
		Slots:                 decision.Slots,
		PolicyHints:           decision.PolicyHints,
		Gate: contracts.GateContract{
			Admitted:            true,
			ProfileRequirement:  decision.PolicyHints.ProfileRequirement,
			ReuseSessionProfile: decision.PolicyHints.CanReuseSessionProfile,
			ReuseCachedResult:   decision.PolicyHints.CanReuseCachedResult,
			ExecutionMode:       "execute",
			GuidancePolicy:      "bypass",
			FollowupPolicy:      "allow",
		},
	}

	applyPhase1Allowlist(&route)
	applyParallelHardDisable(&route)
	applyConfidenceClarification(&route, decision.Confidence)
	applyQimenRouting(&route)
	applyProfileClarification(&route, st)
	if route.NeedsClarification {
		// 模型和确定性策略都可要求澄清，门禁必须与该标志一致。
		route.Gate.Admitted = false
		route.Gate.ExecutionMode = "clarify"
		if route.Gate.Reason == "" {
			route.Gate.Reason = "model_clarification"
		}
	}

	return route
}

// applyPhase1Allowlist 阶段一领域白名单过滤，不支持的领域降级为 bazi。
func applyPhase1Allowlist(route *ApprovedRoute) {
	if !phase1Allowlist[route.PrimaryDomain] {
		route.PrimaryDomain = "bazi"
		route.TaskIntent = "collect_profile"
		route.Gate.Reason = "phase1_allowlist"
		route.Gate.ExecutionMode = "collect"
	}
	filtered := make([]string, 0, len(route.SecondaryDomains))
	for _, d := range route.SecondaryDomains {
		if phase1Allowlist[d] {
			filtered = append(filtered, d)
		}
	}
	route.SecondaryDomains = filtered
	route.Gate.AllowedDomains = append([]string{route.PrimaryDomain}, route.SecondaryDomains...)
}

// applyParallelHardDisable 阶段一强制禁用并行执行。
func applyParallelHardDisable(route *ApprovedRoute) {
	route.ParallelAllowed = false
}

// applyConfidenceClarification 低置信度强制要求澄清。
func applyConfidenceClarification(route *ApprovedRoute, confidence float64) {
	if confidence < confidenceThreshold && !route.NeedsClarification {
		route.NeedsClarification = true
		if route.ClarificationQuestion == "" {
			route.ClarificationQuestion = "请确认一下您的需求，我再为您详细分析。"
		}
		route.Gate.Admitted = false
		route.Gate.Reason = "low_confidence"
		route.Gate.ExecutionMode = "clarify"
	}
}

// applyProfileClarification 资料不完整时强制澄清或转为收集资料。
func applyProfileClarification(route *ApprovedRoute, st *state.SessionState) {
	profileReady := st.IsProfileComplete() || st.HasBaziResult()
	if !profileReady && route.TaskIntent != "collect_profile" && route.TaskIntent != "amend_profile" && route.TaskIntent != "direct_bazi" {
		if !allowsProfilelessQimenPrimary(*route) && !route.NeedsClarification {
			route.NeedsClarification = true
			route.ClarificationQuestion = "请提供您的出生信息（年份、月份、日期、时辰、性别），我来为您排盘分析。"
			route.Gate.Admitted = false
			route.Gate.Reason = "profile_incomplete"
			route.Gate.ExecutionMode = "clarify"
		}
	}
}

// applyQimenRouting 奇门主域路由：仅在明确批准时作为主域，否则降级为 bazi。
func applyQimenRouting(route *ApprovedRoute) {
	if route.ConsultationKind == contracts.ConsultationKindEventQuestion {
		route.PrimaryDomain = "qimen"
		route.SecondaryDomains = removeDomain(route.SecondaryDomains, "qimen")
		route.PolicyHints.QimenMode = "primary"
		route.PolicyHints.NeedsQimen = true
		route.PolicyHints.ProfileRequirement = "none"
		route.Gate.AllowedDomains = []string{"qimen"}
		return
	}
	if route.PrimaryDomain == "qimen" && !wantsQimenPrimary(*route) {
		route.PrimaryDomain = "bazi"
		route.TaskIntent = "collect_profile"
		if !hasDomain(route.SecondaryDomains, "qimen") {
			route.SecondaryDomains = append(route.SecondaryDomains, "qimen")
		}
		route.Gate.Reason = "qimen_downgraded"
		route.Gate.ExecutionMode = "collect"
	}
	route.Gate.AllowedDomains = append([]string{route.PrimaryDomain}, route.SecondaryDomains...)
}

// consultationKindForRoute supplies a conservative baseline before supervisor text normalization.
func consultationKindForRoute(primary, task string, hints schemas.PolicyHints) contracts.ConsultationKind {
	if primary == "qimen" || hints.QimenMode == "primary" {
		return contracts.ConsultationKindEventQuestion
	}
	switch task {
	case "fortune_followup":
		return contracts.ConsultationKindPeriodFortune
	case "interpret_chart":
		return contracts.ConsultationKindNatalChart
	default:
		return ""
	}
}

// ValidConsultationKind reports whether a route carries one of the frozen classifications.
func ValidConsultationKind(kind contracts.ConsultationKind) bool {
	switch kind {
	case contracts.ConsultationKindPeriodFortune,
		contracts.ConsultationKindEventQuestion,
		contracts.ConsultationKindHealthRisk,
		contracts.ConsultationKindNatalChart:
		return true
	default:
		return false
	}
}

// removeDomain removes one domain while preserving the order of the remaining route.
func removeDomain(domains []string, target string) []string {
	filtered := domains[:0]
	for _, domain := range domains {
		if domain != target {
			filtered = append(filtered, domain)
		}
	}
	return filtered
}

func hasDomain(domains []string, target string) bool {
	for _, d := range domains {
		if d == target {
			return true
		}
	}
	return false
}

func wantsQimenPrimary(route ApprovedRoute) bool {
	if route.PrimaryDomain != "qimen" {
		return false
	}
	if route.PolicyHints.QimenMode == "primary" {
		return true
	}
	switch route.TaskIntent {
	case "timing_followup", "cross_domain_consult":
		return true
	}
	return false
}

func allowsProfilelessQimenPrimary(route ApprovedRoute) bool {
	if !wantsQimenPrimary(route) {
		return false
	}
	return route.PolicyHints.ProfileRequirement != "full"
}
