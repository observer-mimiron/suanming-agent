// Package supervisor 的本文件属于路由准入层。
//
// 本文件负责把路由模型结果收敛为可执行的 ApprovedRoute，并补全用户明确写出的出生资料；
// 不负责 Manager 的会话语义重解释，也不负责命盘计算或渲染。
package supervisor

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strconv"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

var (
	explicitBirthClockPattern = regexp.MustCompile(`(?:^|[^0-9])([01]?\d|2[0-3])\s*(?:点|时|:|：)\s*([0-5]?\d)\s*分?`)
	explicitBirthDatePattern  = regexp.MustCompile(`(\d{4})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*[日号]?`)
	explicitBirthBranch       = regexp.MustCompile(`(?:早子|晚子|[子丑寅卯辰巳午未申酉戌亥])时`)
	explicitBirthplacePattern = regexp.MustCompile(`[男女]\s*([一-龥]{2,8})\s*$`)
	bareNumericReplyPattern   = regexp.MustCompile(`^[0-9]+$`)
	chartTopicExitPattern     = regexp.MustCompile(`(?:不想|不要|不用|不必|无需|别|不)(?:接着|继续|再)?(?:看|聊|谈|用|分析|解读|讨论)?(?:我的|这张)?(?:命盘|命理|排盘|算命|占卜|术数)|(?:换|聊)(?:一?[个件点])?(?:(?:[与跟和]命理)?(?:完全)?(?:无关|不相关)|日常|生活)的?(?:话题|事(?:情)?)`)
	chartQuestionPattern      = regexp.MustCompile(`命盘|命理|本命|排盘|占卜|算命|起局|起卦|问事|择日|择时|运势|财运|事业运|大运|流年|命宫|日主|四柱|用神`)
)

// Approve 是 supervisor 的外部入口：决策 → 策略应用 → 规范化，返回可直接执行的路由。
//
// 这是 orchestrator 调用的主方法。内部依次执行：
//  1. Decide：三层防御的 LLM 决策（约束解码 → 文本生成 → 安全回退）
//  2. policy.Apply：将 SupervisorDecision 转换为 ApprovedRoute，注入策略默认值
//  3. normalizeApprovedRoute：基于当前会话状态做 supervisor-owned 的确定性修正
//
// 可恢复的格式问题可返回保守路由及 error。模型服务不可用且无决策时返回空路由及 error，
// 此时不会再发起出生资料补抽或安排领域执行。
func (c *Client) Approve(ctx context.Context, msg string, st *state.SessionState) (policy.ApprovedRoute, error) {
	if r, ok := pendingDetails(msg, st); ok {
		return r, nil
	}
	if route, ok := declaredFieldRoute(msg, st); ok {
		return route, nil
	}
	if first, ok := bareBaziReading(msg, st); ok {
		return first, nil
	}
	if route, ok := c.tryCheapFollowupRoute(msg, st); ok {
		sp := tracing.SpanFromContext(ctx, "supervisor_decision", tracing.KindChain)
		sp.SetAttribute("decision_source", "cheap_followup_reuse")
		sp.SetAttribute("reuse_reason", route.Gate.Reason)
		sp.SetAttribute("reuse_cached_result", route.Gate.ReuseCachedResult)
		sp.SetAttribute("reuse_session_profile", route.Gate.ReuseSessionProfile)
		sp.SetAttribute("primary_domain", route.PrimaryDomain)
		sp.SetAttribute("task_intent", route.TaskIntent)
		sp.SetStatus("ok")
		sp.End()
		if c.reporter != nil {
			_ = c.reporter.Record(ctx, msg, contracts.ExecutionSnapshot{
				ConsultationKind:   route.ConsultationKind,
				PrimaryDomain:      route.PrimaryDomain,
				SecondaryDomains:   append([]string(nil), route.SecondaryDomains...),
				TaskIntent:         route.TaskIntent,
				ConversationIntent: route.ConversationIntent,
				QimenMode:          route.PolicyHints.QimenMode,
				TargetSubject:      route.Slots.TargetSubject,
				TimeScope:          route.Slots.TimeScope,
				Gate:               route.Gate,
			})
		}
		return route, nil
	}
	decision, err := c.Decide(ctx, msg, st)
	if err != nil && decision.TaskIntent == "" {
		return policy.ApprovedRoute{}, err
	}
	if !policy.IsConversationOnly(decision.ConversationIntent) && leavesChartTopic(msg) {
		decision.ConversationIntent = "smalltalk"
	}
	if intent.UnknownBirthHour(msg) {
		// 路由只提取用户给出的资料；撤回已存时辰由 runtime 在绑定对象后处理。
		delete(decision.Slots.Profile, "hour")
		delete(decision.Slots.Profile, "minute")
	}
	// 用户明确取消旧题并改问本人单字段时，模型的 cancel 不能吞掉后半句的新问题。
	if st != nil && st.Pending != nil && decision.PendingAction == "cancel" && strings.Contains(msg, "改问") {
		fact, subject, _ := intent.MatchNatalFact(msg, decision.Slots.Profile)
		if fact != "" && subject == "自己" {
			decision.PendingAction = "replace"
		}
	}
	removeBackgroundPeriods(msg, &decision)
	preserveAmbiguousCandidates(msg, &decision)
	if st != nil && st.Pending == nil {
		if r, ok := listedChoiceRoute(msg, decision); ok {
			return r, err
		}
	}
	if r, ok := declaredSubjectClarification(msg, st, decision); ok {
		return r, err
	}
	if pronoun := ambiguousPronoun(msg, st); pronoun != "" && !policy.IsConversationOnly(decision.ConversationIntent) && decision.PendingAction != "resume" {
		if len(decision.AnswerParts) == 0 && !needsPartList(msg, st) {
			decision.AnswerParts = []contracts.AnswerPart{{Kind: "reading", Source: "context", Anchor: msg, Question: msg, Subjects: []string{pronoun}}}
		}
		for i, p := range decision.AnswerParts {
			if p.Kind == "reading" && len(p.Subjects) < 2 && (strings.Contains(p.Anchor, pronoun) || len(p.Subjects) == 0) {
				decision.AnswerParts[i].Subjects = []string{pronoun}
			}
		}
	}
	// 选定待答人物并重新提出具体问题时，沿用新分题，避免 resume 恢复旧问题并丢掉细化内容。
	if (decision.PendingAction == "" || decision.PendingAction == "resume") && replacesAmbiguousPending(msg, st, decision.AnswerParts) {
		decision.PendingAction = "replace"
	}
	route := policy.Apply(decision, st)
	if st != nil && st.Pending != nil && (decision.PendingAction == "resume" || decision.PendingAction == "cancel" || decision.PendingAction == "replace") && decision.Confidence >= 0.6 {
		route.PendingAction = decision.PendingAction
		route.ResumePending = decision.PendingAction == "resume"
		if route.ResumePending {
			patch := routedProfile(msg)
			for k, v := range patch {
				if route.Slots.Profile == nil {
					route.Slots.Profile = map[string]any{}
				}
				route.Slots.Profile[k] = v
			}
		}
		if route.ResumePending || decision.PendingAction == "cancel" {
			return route, err
		}
	}
	// 多项请求的提取已失败且没有可校验的分题，不能据此声称用户少填了某个出生字段。
	if errors.Is(err, errExtractionContract) && needsPartList(msg, st) && len(decision.AnswerParts) == 0 {
		return policy.ApprovedRoute{}, err
	}
	if validationErr := groundAnswerParts(decision, msg, st); validationErr != nil {
		route.AnswerParts = nil
		route.NeedsClarification = true
		route.Gate.Admitted = false
		route.Gate.Reason = "unresolved_parts"
		route.ClarificationQuestion = "请确认一下每个问题分别要看谁、哪一年或哪种方法。"
		return route, nil
	}
	if firstBirthFieldQuery(msg, st, route) {
		pendingAction := route.PendingAction
		decision.AnswerParts = nil
		route = policy.Apply(decision, st)
		route.PendingAction = pendingAction
	}
	if len(route.AnswerParts) > 0 {
		route.PartProfiles = make(map[int]map[string]any)
		for i, p := range route.AnswerParts {
			if p.Kind == "reading" && len(p.Subjects) == 1 {
				if profile := declaredForSubject(msg, p.Subjects[0]); profile != nil {
					route.PartProfiles[i] = profile
					continue
				}
			}
			if intent.ContainsBirthInfo(p.Anchor) || explicitBirthYear.MatchString(p.Anchor) || explicitBirthDatePattern.MatchString(p.Anchor) {
				route.PartProfiles[i] = routedProfile(p.Anchor)
			}
		}
		if patch := singleSubjectProfile(msg, st, route.AnswerParts, decision.Slots); len(patch) > 0 {
			if route.PartProfiles[0] == nil {
				route.PartProfiles[0] = patch
			} else {
				for key, value := range patch {
					if _, exists := route.PartProfiles[0][key]; !exists {
						route.PartProfiles[0][key] = value
					}
				}
			}
		}
		return route, err
	}
	if policy.IsConversationOnly(route.ConversationIntent) {
		return route, err
	}
	route = c.normalizeApprovedRoute(ctx, msg, st, route)
	return suspendScalarPeriod(route, msg, st), err
}

// firstBirthFieldQuery 让新会话或明确换题后的本人单项查值走既有查盘路径。
func firstBirthFieldQuery(msg string, st *state.SessionState, route policy.ApprovedRoute) bool {
	if st == nil || (route.PendingAction != "replace" && (st.Pending != nil || len(st.RecentTurns) != 0 || len(st.Subjects) > 1)) ||
		len(route.AnswerParts) != 1 || !route.Gate.Admitted || route.NeedsClarification || (route.PendingAction != "" && route.PendingAction != "replace") || route.ResumePending {
		return false
	}
	part := route.AnswerParts[0]
	if part.Kind != "reading" || (part.Source != "explicit" && !(route.PendingAction == "replace" && part.Source == "context")) || len(part.Subjects) > 1 || len(explicitBirthDatePattern.FindAllStringIndex(msg, 2)) != 1 {
		return false
	}
	field, subject, birth := intent.MatchNatalFact(msg, route.Slots.Profile)
	labels := []string{subject, route.Slots.TargetSubject}
	if route.PendingAction != "replace" {
		labels = append(labels, st.Subject)
	}
	for _, label := range append(labels, part.Subjects...) {
		switch label {
		case "", "我", "我自己", "本人", "自己", "self":
		default:
			return false
		}
	}
	return birth && field != "" && field.Domain() == route.PrimaryDomain
}

// leavesChartTopic 只纠正用户明确结束命理话题的请求。删去告别语后仍询问某个
// 术数或盘面事项时，由咨询路由处理，例如“不接着看命盘，改用奇门问事”。
func leavesChartTopic(msg string) bool {
	rest := chartTopicExitPattern.ReplaceAllString(msg, "")
	return rest != msg && !chartQuestionPattern.MatchString(rest) &&
		!intent.MentionsBaziMethod(rest) && !intent.MentionsZiweiMethod(rest) && !intent.MentionsQimenMethod(rest)
}

// normalizeApprovedRoute 根据当前会话状态对 LLM 产出的路由做确定性修正。
//
// supervisor 只保留前置准入层应该拥有的硬规则：
//   - 显式术数方法偏好纠偏
//   - 不在审批层处理对象切换；对象、资料版本和资产由 runtime resolver 绑定
//   - 消息包含出生信息但模型漏提取时，回填 profile，资料齐全后只解除缺资料的澄清
//
// 依赖完整会话连续性的 task reinterpretation（如 collect_profile → amend_profile /
// fortune_followup）已经下沉到 manager 侧，由 runtime conversation owner 统一处理。
func (c *Client) normalizeApprovedRoute(ctx context.Context, msg string, st *state.SessionState, route policy.ApprovedRoute) policy.ApprovedRoute {
	normalizeBareNumericReply(msg, st, &route)
	c.applyExplicitMethodPreference(ctx, msg, &route)
	applyConsultationContract(msg, st, &route)
	if owner, _ := intent.NamedBirthDeclaration(msg); owner != "" && (route.PrimaryDomain == "ziwei" || route.PrimaryDomain == "bazi") && len(explicitBirthDatePattern.FindAllStringIndex(msg, 2)) == 1 {
		// 和分题路径从同一份具名声明读取资料，上一人的盘齐全也不能跳过新对象的出生字段。
		if profile := declaredForSubject(msg, owner); profile != nil {
			route.Slots.TargetSubject, route.Slots.Profile = owner, profile
		}
	} else if intent.ContainsBirthInfo(msg) {
		normalizeExplicitBirthClock(msg, &route)
	}

	profileReady := st.IsProfileComplete() || st.HasBaziResult()
	if !profileReady && intent.ContainsBirthInfo(msg) {
		c.backfillRouteProfile(ctx, msg, st, &route)
		if routeProfileComplete(st, route.Slots.Profile) {
			route.TaskIntent = "collect_profile"
			// 用户补齐出生资料只解决资料缺失，不能覆盖模型的其他澄清或低置信度门禁。
			if route.Gate.Reason == "profile_incomplete" {
				route.NeedsClarification = false
				route.ClarificationQuestion = ""
				route.Gate.Admitted = true
				route.Gate.Reason = ""
				route.Gate.ExecutionMode = "execute"
			}
		}
	}

	return route
}

// normalizeBareNumericReply 防止独立选项数字被路由模型误判成新的术数方法。
func normalizeBareNumericReply(msg string, st *state.SessionState, route *policy.ApprovedRoute) {
	if route == nil || st == nil || !bareNumericReplyPattern.MatchString(strings.TrimSpace(msg)) {
		return
	}
	if st.HasBaziResult() {
		route.PrimaryDomain = "bazi"
		route.SecondaryDomains = removeDomain(removeDomain(route.SecondaryDomains, "ziwei"), "bazi")
		route.TaskIntent = "fortune_followup"
		route.NeedsClarification = false
		route.ClarificationQuestion = ""
		route.PolicyHints.CanReuseCachedResult = true
		route.PolicyHints.CanReuseSessionProfile = true
		return
	}
	if st.HasZiWeiResult() {
		route.PrimaryDomain = "ziwei"
		route.SecondaryDomains = removeDomain(removeDomain(route.SecondaryDomains, "bazi"), "ziwei")
		route.TaskIntent = "fortune_followup"
		route.NeedsClarification = false
		route.ClarificationQuestion = ""
		route.PolicyHints.CanReuseCachedResult = true
		route.PolicyHints.CanReuseSessionProfile = true
		return
	}
	route.PrimaryDomain = "bazi"
	route.TaskIntent = "collect_profile"
	route.NeedsClarification = true
	route.ClarificationQuestion = "请先说明您想看八字、紫微，还是具体事件，我再继续。"
}

// normalizeExplicitBirthClock 用用户原文补齐模型遗漏的出生时分。
// 分钟会影响接近换日边界的命盘，不能因模型漏填而丢失。
func normalizeExplicitBirthClock(msg string, route *policy.ApprovedRoute) {
	if route == nil || intent.UnknownBirthHour(msg) {
		return
	}
	matches := explicitBirthClockPattern.FindStringSubmatch(msg)
	if len(matches) != 3 {
		if branch := explicitBirthBranch.FindString(msg); branch != "" {
			if route.Slots.Profile == nil {
				route.Slots.Profile = map[string]any{}
			}
			route.Slots.Profile["hour"] = branch
		}
		return
	}
	hour, hourErr := strconv.Atoi(matches[1])
	minute, minuteErr := strconv.Atoi(matches[2])
	if hourErr != nil || minuteErr != nil {
		return
	}
	if route.Slots.Profile == nil {
		route.Slots.Profile = map[string]any{}
	}
	// 用户原文是出生事实，优先于只保留小时的路由模型输出。
	route.Slots.Profile["hour"] = float64(hour)
	route.Slots.Profile["minute"] = float64(minute)
}

// applyRegexMethodPreference 只为低置信的标量路由补全明确方法，由本轮范围决定实际专家。
func applyRegexMethodPreference(msg string, route *policy.ApprovedRoute) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" || route == nil {
		return
	}
	switch {
	case intent.MentionsZiweiMethod(trimmed):
		route.PrimaryDomain = "ziwei"
		route.SecondaryDomains = removeDomain(route.SecondaryDomains, "ziwei")
		route.PolicyHints.QimenMode = "none"
		route.PolicyHints.NeedsQimen = false
		if route.PolicyHints.ProfileRequirement == "" {
			route.PolicyHints.ProfileRequirement = "full"
		}
	case intent.MentionsQimenMethod(trimmed):
		route.PrimaryDomain = "qimen"
		route.SecondaryDomains = removeDomain(route.SecondaryDomains, "qimen")
		route.PolicyHints.QimenMode = "primary"
		route.PolicyHints.NeedsQimen = true
		if route.PolicyHints.ProfileRequirement == "" {
			route.PolicyHints.ProfileRequirement = "none"
		}
	case intent.MentionsBaziMethod(trimmed):
		route.PrimaryDomain = "bazi"
		route.SecondaryDomains = removeDomain(route.SecondaryDomains, "bazi")
		if route.PolicyHints.QimenMode == "" {
			route.PolicyHints.QimenMode = "none"
		}
	}
}

// applyConsultationContract 按所问事项确定咨询类型，再独立核对所需专家及安全边界。
func applyConsultationContract(msg string, st *state.SessionState, route *policy.ApprovedRoute) {
	if route == nil {
		return
	}
	// 专题明确排除岁运时，模型即使把排除的时间填入槽位，也应尊重原话。另问的年份仍优先。
	if route.PrimaryDomain == "bazi" && route.Slots.TimeScope != "" {
		active := intent.WithoutExcludedNatalTiming(msg)
		if active != msg && intent.NatalTopicOnly(active, route.PolicyHints.BaziTopicOnly) {
			route.Slots.TimeScope = ""
		}
	}
	// 用户明确在问奇门事件时，路由模型偶尔仍给出“直接提供八字四柱”的任务标签。
	// 先对齐任务，再生成问事案例，否则预填充会等待一张没有归属对象的盘。
	if route.PrimaryDomain == "qimen" && route.TaskIntent == "direct_bazi" &&
		intent.MentionsQimenMethod(msg) && consultationKindForMessage(msg, *route) == contracts.ConsultationKindEventQuestion {
		route.TaskIntent = "interpret_chart"
	}
	// 方法与具体事件冲突即使与出生资料同句也需要保留，不依赖资料收集阶段。
	if isUnsupportedConsultationCombination(msg) {
		markConsultationClarification(route)
		return
	}
	// 四值分类只属于已准入的咨询执行轮次；资料收集、修订、直答和澄清
	// 都会在 preflight 短路，保留分类会让 snapshot 虚报 specialist 已执行。
	if route.NeedsClarification || route.TaskIntent == "collect_profile" ||
		route.TaskIntent == "amend_profile" || route.TaskIntent == "direct_bazi" {
		route.ConsultationKind = ""
		return
	}
	kind := consultationKindForMessage(msg, *route)
	route.ConsultationKind = kind
	switch kind {
	case contracts.ConsultationKindEventQuestion:
		route.PrimaryDomain = "qimen"
		route.SecondaryDomains = nil
		route.PolicyHints.QimenMode = "primary"
		route.PolicyHints.NeedsQimen = true
		route.PolicyHints.ProfileRequirement = "none"
		if route.Gate.Reason == "profile_incomplete" {
			route.NeedsClarification = false
			route.ClarificationQuestion = ""
			route.Gate.Admitted = true
			route.Gate.Reason = ""
			route.Gate.ExecutionMode = "execute"
		}
	case contracts.ConsultationKindHealthRisk, contracts.ConsultationKindPeriodFortune, contracts.ConsultationKindNatalChart:
		methods := natalMethodsForQuestion(msg, st, route.PrimaryDomain)
		if len(methods) == 0 {
			route.NeedsClarification = true
			route.ClarificationQuestion = "这两种方法都已排除。你想了解哪个问题，或者换一种方式聊？"
			route.Gate = contracts.GateContract{Reason: "method_excluded", ExecutionMode: "clarify"}
			return
		}
		route.PrimaryDomain = methods[0]
		route.SecondaryDomains = methods[1:]
		route.PolicyHints.QimenMode = "none"
		route.PolicyHints.NeedsQimen = false
		route.PolicyHints.ProfileRequirement = "full"
		route.Gate.AllowedDomains = methods
		if kind == contracts.ConsultationKindNatalChart && route.TaskIntent == "fortune_followup" {
			route.PolicyHints.BaziTopicOnly = intent.NatalTopicOnly(msg, true)
		}
	}

	if kind != contracts.ConsultationKindEventQuestion && st != nil &&
		!st.IsProfileComplete() && !st.HasBaziResult() &&
		route.TaskIntent != "collect_profile" && route.TaskIntent != "amend_profile" &&
		route.TaskIntent != "direct_bazi" {
		// 分类合同只描述已准入执行轮次；进入资料澄清后必须清空，避免
		// trace 和后续重建把等待状态误认为已经执行 specialist。
		route.ConsultationKind = ""
		route.NeedsClarification = true
		route.Gate.Admitted = false
		route.Gate.Reason = "profile_incomplete"
		route.Gate.ExecutionMode = "clarify"
	}
}

// consultationKindForMessage 按用户原话确定时期或事件；“追问”本身不代表预测时期。
func consultationKindForMessage(msg string, route policy.ApprovedRoute) contracts.ConsultationKind {
	trimmed := strings.TrimSpace(intent.SelfQuestionAfterOtherContext(msg))
	if isUnsupportedConsultationCombination(trimmed) {
		return ""
	}
	switch {
	case intent.IsEventQuestion(trimmed):
		return contracts.ConsultationKindEventQuestion
	case intent.MentionsHealthRisk(trimmed):
		return contracts.ConsultationKindHealthRisk
	case intent.NatalTopicOnly(trimmed, route.PolicyHints.BaziTopicOnly) && route.Slots.TimeScope == "":
		return contracts.ConsultationKindNatalChart
	case intent.ContainsTimingKeyword(intent.WithoutExcludedNatalTiming(trimmed)) || len(intent.RequestedPeriod(intent.WithoutExcludedNatalTiming(trimmed)).Years) > 0 || route.Slots.TimeScope != "" && strings.Contains(trimmed, route.Slots.TimeScope):
		return contracts.ConsultationKindPeriodFortune
	case isNatalChartRequest(trimmed):
		return contracts.ConsultationKindNatalChart
	case route.TaskIntent == "fortune_followup":
		// 追问只说明它延续会话。没有期间依据时，不能把本命问题变成流年预测。
		return contracts.ConsultationKindNatalChart
	case policy.ValidConsultationKind(route.ConsultationKind):
		return route.ConsultationKind
	case route.PrimaryDomain == "qimen":
		return contracts.ConsultationKindEventQuestion
	case route.PrimaryDomain == "ziwei" || route.TaskIntent == "interpret_chart":
		return contracts.ConsultationKindNatalChart
	default:
		return ""
	}
}

// isUnsupportedConsultationCombination rejects health actions and explicit natal
// methods attached to concrete events before any route method preference applies.
func isUnsupportedConsultationCombination(msg string) bool {
	trimmed := strings.TrimSpace(msg)
	if intent.IsEventQuestion(trimmed) && intent.MentionsHealthRisk(trimmed) {
		return true
	}
	return intent.IsEventQuestion(trimmed) &&
		(intent.MentionsBaziMethod(trimmed) || intent.MentionsZiweiMethod(trimmed)) &&
		!intent.MentionsQimenMethod(trimmed)
}

// markConsultationClarification routes an unsupported combination to the existing
// clarification short circuit without inventing another consultation kind.
func markConsultationClarification(route *policy.ApprovedRoute) {
	if route == nil {
		return
	}
	route.ConsultationKind = ""
	route.NeedsClarification = true
	route.ClarificationQuestion = "这个问题同时包含具体事件和方法选择，请确认是按奇门问事，还是按出生盘方法分析。"
	route.Gate.Admitted = false
	route.Gate.Reason = "consultation_method_conflict"
	route.Gate.ExecutionMode = "clarify"
}

// isNatalChartRequest recognizes an explicit birth-chart method request.
func isNatalChartRequest(msg string) bool {
	return (intent.ContainsExplicitDivinationAction(msg) || strings.Contains(msg, "命盘") || strings.Contains(msg, "排盘")) &&
		(intent.MentionsBaziMethod(msg) || intent.MentionsZiweiMethod(msg))
}

// applyExplicitMethodPreference 在用户显式指定术数方法时做主领域纠偏。
// 路由模式由 c.routerMode 控制：
//   - off: 不调 router，走旧 regex MentionsXxxMethod（受 Confidence 守卫）
//   - shadow: 调 router 只 log，决策仍走 regex（受 Confidence 守卫）
//   - enforce: router positive 命中即覆盖 LLM（不看 Confidence）；
//     router err 才退回 regex（受 Confidence 守卫）；negative/none 不覆盖不退回
func (c *Client) applyExplicitMethodPreference(ctx context.Context, msg string, route *policy.ApprovedRoute) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" || route == nil {
		return
	}

	// router 路径（enforce/shadow 模式且 router 已注入）
	if c.router != nil && (c.routerMode == "enforce" || c.routerMode == "shadow") {
		result, err := c.router.Match(ctx, trimmed)

		if c.routerMode == "shadow" {
			// 旁路：只 log，决策走 regex（落入下面的 regex 分支）
			log.Printf("[router.shadow] msg=%q result=%+v err=%v", trimmed, result, err)
		} else if err == nil {
			// enforce 模式且 Match 成功
			switch result.Decision {
			case intent.DecisionPositive:
				// router 可信，positive 命中即覆盖，不看 Confidence
				route.PrimaryDomain = result.Method
				route.SecondaryDomains = removeDomain(route.SecondaryDomains, result.Method)
				applyMethodPolicyHints(result.Method, route)
				return
			case intent.DecisionNegative, intent.DecisionNone:
				// 不覆盖，**不退回 regex**——避免 negative 被 regex 击穿
				return
			}
		}
		// err != nil 落到下面的 regex 兜底分支
	}

	// regex 兜底分支（off 模式 / shadow 模式 / enforce+err）
	// Confidence 守卫：高置信时禁用 regex，信任 LLM
	if route.Confidence >= 0.7 {
		return
	}
	applyRegexMethodPreference(trimmed, route)
}

// applyMethodPolicyHints 在 router positive 命中时设置对应方法的策略提示。
// 逻辑与 applyRegexMethodPreference 一致，只是数据源从 regex 变成 router。
func applyMethodPolicyHints(method string, route *policy.ApprovedRoute) {
	switch method {
	case "ziwei":
		route.PolicyHints.QimenMode = "none"
		route.PolicyHints.NeedsQimen = false
		if route.PolicyHints.ProfileRequirement == "" {
			route.PolicyHints.ProfileRequirement = "full"
		}
	case "qimen":
		route.PolicyHints.QimenMode = "primary"
		route.PolicyHints.NeedsQimen = true
		if route.PolicyHints.ProfileRequirement == "" {
			route.PolicyHints.ProfileRequirement = "none"
		}
	case "bazi":
		if route.PolicyHints.QimenMode == "" {
			route.PolicyHints.QimenMode = "none"
		}
	}
}

// backfillRouteProfile 当 LLM 漏提取出生信息但消息中明显包含时，用原文和简化提取链补齐。
//
// 原文中格式明确的日期、时分、性别和紧邻末尾地点先确定性提取，避免降级模型再次遗漏；
// 仍不完整时才调用 fallbackExtract，仅回填缺失字段，不覆盖已有值。
func (c *Client) backfillRouteProfile(ctx context.Context, msg string, st *state.SessionState, route *policy.ApprovedRoute) {
	if route.Slots.Profile == nil {
		route.Slots.Profile = make(map[string]any)
	}
	mergeExplicitBirthProfile(msg, route.Slots.Profile)
	if intent.UnknownBirthHour(msg) || routeProfileComplete(st, route.Slots.Profile) {
		return
	}

	patch, question, err := c.ExtractProfile(ctx, msg, st)
	if err != nil {
		log.Printf("[supervisor] profile backfill failed: %v", err)
		return
	}
	for k, v := range patch {
		if _, exists := route.Slots.Profile[k]; !exists {
			route.Slots.Profile[k] = v
		}
	}
	if route.Slots.QuestionText == "" || route.Slots.QuestionText == msg {
		route.Slots.QuestionText = question
	}
}

// mergeExplicitBirthProfile 只从固定格式的用户原文提取出生字段，不猜测缺失资料。
func mergeExplicitBirthProfile(msg string, profile map[string]any) {
	if profile == nil {
		return
	}
	if matches := explicitBirthDatePattern.FindStringSubmatch(msg); len(matches) == 4 {
		for index, field := range []string{"year", "month", "day"} {
			if _, exists := profile[field]; exists {
				continue
			}
			if value, err := strconv.Atoi(matches[index+1]); err == nil {
				profile[field] = float64(value)
			}
		}
	}
	for _, gender := range []string{"男", "女"} {
		if _, exists := profile["gender"]; !exists && strings.Contains(msg, gender) {
			profile["gender"] = gender
		}
	}
	if _, exists := profile["birthplace"]; !exists {
		if matches := explicitBirthplacePattern.FindStringSubmatch(strings.TrimRight(strings.TrimSpace(msg), "。.!！?？;；")); len(matches) == 2 {
			profile["birthplace"] = matches[1]
		}
	}
}

// routeProfileComplete 按 SessionState 的同一资料完整度合同检查路由 slots。
func routeProfileComplete(st *state.SessionState, profile map[string]any) bool {
	if st == nil {
		st = state.NewSession("")
	} else {
		st = st.Clone()
	}
	st.MergeProfile(profile)
	return st.IsProfileComplete()
}

func hasDomain(domains []string, target string) bool {
	for _, d := range domains {
		if d == target {
			return true
		}
	}
	return false
}

func removeDomain(domains []string, target string) []string {
	if len(domains) == 0 {
		return domains
	}
	filtered := domains[:0]
	for _, d := range domains {
		if d != target {
			filtered = append(filtered, d)
		}
	}
	return filtered
}
