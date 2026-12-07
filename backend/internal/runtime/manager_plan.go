// Package runtime 包含 Manager 所有的执行主链。
//
// 本文件负责路由协调和 ExecutionPlan 构建；
// 不负责跨轮会话投影、领域规则、传输层输出或 specialist 内部推理。
package runtime

import (
	"context"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// ReconcileRoute 在 Manager 边界执行依赖会话上下文的确定性路由修正。
func (m *Manager) ReconcileRoute(st *state.SessionState, route policy.ApprovedRoute, message string) policy.ApprovedRoute {
	route = dropImplicitZiweiSupplement(route, message)
	if st == nil {
		return route
	}

	if route.TaskIntent == "collect_profile" && len(st.Profile) > 0 {
		route.TaskIntent = "amend_profile"
		route.PolicyHints.CanReuseSessionProfile = true
		if st.HasBaziResult() {
			route.PolicyHints.CanReuseCachedResult = true
		}
	}

	if route.TaskIntent == "collect_profile" && st.HasBaziResult() && !intent.ContainsBirthInfo(message) {
		route.TaskIntent = "fortune_followup"
		route.PolicyHints.CanReuseCachedResult = true
		route.PolicyHints.CanReuseSessionProfile = true
	}

	if route.TaskIntent == "interpret_chart" && st.HasBaziResult() && !intent.ContainsBirthInfo(message) {
		route.TaskIntent = "fortune_followup"
		route.PolicyHints.CanReuseCachedResult = true
		route.PolicyHints.CanReuseSessionProfile = true
	}

	return route
}

// dropImplicitZiweiSupplement 阻止普通八字建盘被模型无意扩展为跨领域综合。
func dropImplicitZiweiSupplement(route policy.ApprovedRoute, message string) policy.ApprovedRoute {
	if route.PrimaryDomain != "bazi" || intent.MentionsZiweiMethod(message) {
		return route
	}
	if !intent.ContainsBirthInfo(message) && route.TaskIntent != "collect_profile" && route.TaskIntent != "amend_profile" && route.TaskIntent != "direct_bazi" {
		return route
	}
	route.SecondaryDomains = removeExecutionDomain(route.SecondaryDomains, "ziwei")
	route.Gate.AllowedDomains = removeExecutionDomain(route.Gate.AllowedDomains, "ziwei")
	return route
}

// removeExecutionDomain removes one domain from a route list while preserving order.
func removeExecutionDomain(domains []string, target string) []string {
	out := domains[:0]
	for _, domain := range domains {
		if strings.TrimSpace(domain) == target {
			continue
		}
		out = append(out, domain)
	}
	return out
}

// BuildExecutionPlan converts an approved route into a manager-owned execution plan.
func (m *Manager) BuildExecutionPlan(st *state.SessionState, route policy.ApprovedRoute, message string) ExecutionPlan {
	return m.buildExecutionPlanWithContext(context.Background(), st, route, message, contracts.TurnContext{}, true)
}

// BuildExecutionPlanForTurn converts a route with the already-captured turn context.
func (m *Manager) BuildExecutionPlanForTurn(st *state.SessionState, route policy.ApprovedRoute, message string, turn contracts.TurnContext) ExecutionPlan {
	return m.buildExecutionPlanWithContext(context.Background(), st, route, message, turn, true)
}

// buildExecutionPlan converts an approved route into an execution plan for existing package callers.
func (m *Manager) buildExecutionPlan(st *state.SessionState, route policy.ApprovedRoute, message string, resolveFocus bool) ExecutionPlan {
	return m.buildExecutionPlanWithContext(context.Background(), st, route, message, contracts.TurnContext{}, resolveFocus)
}

// buildExecutionPlanWithContext builds one plan without allowing graph nodes to create a second Case.
func (m *Manager) buildExecutionPlanWithContext(ctx context.Context, st *state.SessionState, route policy.ApprovedRoute, message string, turn contracts.TurnContext, resolveFocus bool) ExecutionPlan {
	if resolveFocus {
		route = resolveArtifactFocus(st, route, message)
	}
	route = m.ReconcileRoute(st, route, message)
	return m.planForResolvedRoute(ctx, st, route, message, turn)
}

// planForResolvedRoute 在对象和输入资料确定后，让时间绑定、方案选择和领域执行共用同一问题。
func (m *Manager) planForResolvedRoute(ctx context.Context, st *state.SessionState, route policy.ApprovedRoute, message string, turn contracts.TurnContext) ExecutionPlan {
	previousScope := route.Slots.TimeScope
	question := resolveNatalQuestion(st, &route, message)
	fact, _, birth := matchNatalFact(message, route.Slots.Profile)
	if fact == "" && question != "" && question != message {
		fact, _, _ = matchNatalFact(question, route.Slots.Profile)
	}
	if fact != "" {
		route.PrimaryDomain = fact.domain()
		route.ConsultationKind = contracts.ConsultationKindNatalChart
		route.SecondaryDomains = nil
		route.PolicyHints.QimenMode = "none"
		route.PolicyHints.NeedsQimen = false
		route.Slots.TimeScope = ""
		route.Gate.AllowedDomains = []string{route.PrimaryDomain}
		if route.Gate.Reason == "profile_incomplete" && st != nil && st.IsProfileComplete() {
			// 准入判断可能基于上一位对象；完成焦点绑定后，应以本人的实际资料为准。
			route.NeedsClarification = false
			route.ClarificationQuestion = ""
			route.Gate.Admitted = true
			route.Gate.Reason = ""
			route.Gate.ExecutionMode = "execute"
		}
		if birth && len(route.Slots.Profile) == 0 && !route.NeedsClarification {
			route.NeedsClarification = true
			route.ClarificationQuestion = "请确认本轮用于排盘的出生年月日、出生时间、性别和出生地。"
		}
	}
	// 同时提交资料和问题的标量路由有时只标记 collect_profile。按照已经绑定的真实咨询目的进入本命解读，
	// 使这条入口与直接提问享有相同的证据核验；仅补资料或等待澄清仍按原门禁处理。
	if route.ConsultationKind == "" && route.Gate.Admitted && !route.NeedsClarification && usesNatalQuestion(route) &&
		(route.TaskIntent == "collect_profile" || route.TaskIntent == "amend_profile") && question != "" &&
		(intent.NatalTopicOnly(question, route.PolicyHints.BaziTopicOnly) || len(intent.RequestedPeriod(question).Years) > 0) {
		route.ConsultationKind = contracts.ConsultationKindNatalChart
	}
	if previousScope != route.Slots.TimeScope {
		turn.TemporalGranularity = temporalGranularityForRoute(route)
	}
	if st != nil && requiresQimenCase(route) && !route.NeedsClarification {
		item, status := previousQimenCase(st, message, st.ActiveFocus.SubjectIDs)
		switch status {
		case "ambiguous":
			route.NeedsClarification = true
			route.ClarificationQuestion = "找到多个相符的问事，请说明要接着看哪一件。"
		case "missing_chart":
			route.NeedsClarification = true
			route.ClarificationQuestion = "上次的问事盘没有保存，无法继续引用。请确认是否为这件事重新起盘。"
			turn.CaseID = item.ID
		}
		if route.NeedsClarification {
			route.Gate.Admitted = false
			route.Gate.Reason = "case_unresolved"
			route.Gate.ExecutionMode = "clarify"
		}
	}
	turn = m.ensureTurnContext(st, route, message, turn)
	hasRequestedPeriod := fact == "" && question != "" && bindRequestedYear(&route, &turn, question)
	domains := selectDomains(route)
	requirements := selectArtifactRequirementsForTurn(st, route, turn, domains)
	requiredArtifactKinds := artifactKinds(requirements)
	steps := domainStepsForRoute(route)
	var followupMode, directAnswer string
	if fact != "" {
		// 事实查盘只需要一个本命资产；不给模型安排解读，也不从旧解读文本拼接答案。
		steps = nil
		followupMode = followupModeDirect
	} else if !route.NeedsClarification {
		followupMode, directAnswer = resolveFollowupPolicy(st, route, question)
	}
	if followupMode == followupModeRerunSpecialist && !hasRequestedPeriod {
		if text, ok := maybeReuseFollowupArtifactCtx(ctx, m, st, route, domains, question); ok {
			followupMode = followupModeReuseArtifact
			directAnswer = text
		}
	}
	return ExecutionPlan{
		natalQuestion:        question,
		ConsultationKind:     route.ConsultationKind,
		SafetyProfile:        safetyProfileForRoute(route),
		DomainSteps:          steps,
		TurnContext:          turn,
		Route:                route,
		Domains:              domains,
		Requirements:         requirements,
		ChartFact:            fact,
		FollowupMode:         followupMode,
		FollowupDirectAnswer: directAnswer,
		Snapshot: contracts.ExecutionSnapshot{
			ConsultationKind:   route.ConsultationKind,
			SafetyProfile:      safetyProfileForRoute(route),
			DomainSteps:        append([]contracts.DomainStep(nil), steps...),
			TurnContext:        turn,
			PrimaryDomain:      route.PrimaryDomain,
			SecondaryDomains:   append([]string(nil), route.SecondaryDomains...),
			Domains:            append([]string(nil), domains...),
			TaskIntent:         route.TaskIntent,
			ConversationIntent: route.ConversationIntent,
			RequiredArtifacts:  append([]string(nil), requiredArtifactKinds...),
			FollowupMode:       followupMode,
			NeedsClarification: route.NeedsClarification,
			QimenMode:          route.PolicyHints.QimenMode,
			TargetSubject:      route.Slots.TargetSubject,
			TimeScope:          route.Slots.TimeScope,
			Gate:               route.Gate,
		},
	}
}

// scalarReadingPart 将已准入的单一专题、单年或紫微整体新解读交给既有分题核验；直接查盘和历史复用保持原计划。
func scalarReadingPart(plan ExecutionPlan, message string) (contracts.AnswerPart, bool) {
	r := plan.Route
	if !r.Gate.Admitted || r.NeedsClarification || r.Gate.ExecutionMode != "execute" || plan.ChartFact != "" ||
		plan.FollowupMode == followupModeDirect || plan.FollowupMode == followupModeReuseArtifact || len(plan.Domains) != 1 ||
		(plan.Domains[0] != "bazi" && plan.Domains[0] != "ziwei") ||
		(r.ConsultationKind != contracts.ConsultationKindNatalChart && r.ConsultationKind != contracts.ConsultationKindPeriodFortune) {
		return contracts.AnswerPart{}, false
	}
	q := plan.consultationQuestion(message)
	if strings.TrimSpace(q) == "" {
		return contracts.AnswerPart{}, false
	}
	// 原话先谈亲友，再明确转问本人时，亲友经历不能随标量问题送进本人的解读。
	q = intent.SelfQuestionAfterOtherContext(q)
	year := plan.TurnContext.TemporalGranularity == "year" && r.Slots.TimeScope != ""
	topic := intent.NatalTopicOnly(q, r.PolicyHints.BaziTopicOnly)
	fullZiwei := plan.Domains[0] == "ziwei" && !topic && containsAnyText([]string{q}, []string{"说说", "解读", "分析", "整体", "全面", "大致", "看看"})
	if !year && (r.Slots.TimeScope != "" || !topic && !fullZiwei) {
		return contracts.AnswerPart{}, false
	}
	part := contracts.AnswerPart{Kind: "reading", Source: "context", Anchor: message, Question: q, MethodText: plan.Domains[0]}
	// 标量回退没有分题 style，保留原文中的明确表达要求供专家和核验共同使用。
	for _, style := range []string{"说人话", "用大白话", "用白话", "通俗易懂", "通俗"} {
		if strings.Contains(message, style) {
			part.Style = style
			break
		}
	}
	if year {
		part.PeriodText = r.Slots.TimeScope
	} else if fullZiwei {
		part.ReadingScope = "full"
	} else {
		part.ReadingScope = "topic"
	}
	return part, true
}
