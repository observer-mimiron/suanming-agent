// This file belongs to the manager-owned runtime layer.
// It owns preflight behavior for this package.
// It owns execution contracts and Manager flow; specialists do not own final answers.
package runtime

import (
	"context"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/guidance"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// preflightResult 描述 preflight 检查的结果。
type preflightResult struct {
	ShortCircuit bool                  // 是否短路
	TurnType     string                // 转向类型标识
	Text         string                // 用户可见的提示文本
	GuidanceNext *state.GuidanceState  // 由 executor 应用的下一个 guidance 状态
	ForcedRoute  *policy.ApprovedRoute // guided_fallback 接受后强制路由
}

// preflight 在执行 agent 前做确定性硬判断，确保模型只能在批准边界内行动。
//
// 流程：
//  1. 已识别的八字/紫微出生资料先校验排盘工具支持范围
//  2. sniff + 已有 guidance → 计算 guidance 下一步（不写 session）
//  3. collect_profile 意图 → 根据资料完整度决定是否短路
//  4. NeedsClarification → 短路返回澄清文本
//  5. profile_requirement=full 但没有完整资料 → 短路
//  6. bazi 主域无资料且无命盘 → 短路
//  7. ziwei 主域无资料且无命盘 → 短路
func preflight(st *state.SessionState, route policy.ApprovedRoute, message string, router intent.Router) preflightResult {
	return preflightWithPlan(st, ExecutionPlan{Route: route}, message, router)
}

// preflightWithPlan 是生产主链使用的 preflight 入口。
// 这里明确消费 manager 下发的 ExecutionPlan，避免 preflight 自己再做一套 follow-up 策略判断。
func preflightWithPlan(st *state.SessionState, plan ExecutionPlan, message string, router intent.Router) preflightResult {
	return preflightWithContext(context.Background(), st, plan, message, router)
}

func preflightWithContext(ctx context.Context, st *state.SessionState, plan ExecutionPlan, message string, router intent.Router) preflightResult {
	route := plan.Route
	// preflight 必须保持纯函数，不直接写 session；但首轮 collect_profile 时，
	// route.Slots.Profile 已经承载了本轮刚提取出的资料。这里克隆一份 workingState
	// 并临时合并 slots，避免在 executor 真正持久化前把“已识别的输入”误判成空资料。
	workingState := st
	if st == nil {
		workingState = state.NewSession("")
	} else if len(route.Slots.Profile) > 0 {
		workingState = st.Clone()
		workingState.MergeProfile(route.Slots.Profile)
	}
	if route.Gate.Reason == "subject_profile_missing" {
		return preflightResult{ShortCircuit: true, TurnType: "ask_missing_profile", Text: route.ClarificationQuestion}
	}
	if route.Gate.Reason != "subject_ambiguous" && (route.PrimaryDomain == "bazi" || route.PrimaryDomain == "ziwei") {
		profile := workingState.ActiveProfile()
		hour, recorded := profile["hour"]
		if _, known := state.BirthHour(hour); intent.UnknownBirthHour(message) || recorded && !known {
			text := "出生时辰未知，无法排出完整的八字命盘。"
			if plan.ChartFact == soulStarsFact || strings.Contains(message, "命宫主星") || strings.Contains(message, "命宫的主星") {
				text = "出生时辰未知，无法确定紫微命宫主星。"
			} else if route.PrimaryDomain == "ziwei" {
				text = "出生时辰未知，无法确定紫微命盘。"
			}
			return preflightResult{ShortCircuit: true, TurnType: "clarification", Text: text}
		}
		if missing := workingState.MissingFields(); len(missing) == 1 && missing[0] == "hour" {
			return preflightResult{ShortCircuit: true, TurnType: "ask_missing_profile", Text: "还缺出生时辰，请提供出生时辰或钟表时间。"}
		}
	}
	if (plan.ChartFact != "" || route.Gate.Reason == "multiple_target_years" || route.Gate.Reason == "subject_ambiguous") && route.NeedsClarification {
		return preflightResult{ShortCircuit: true, TurnType: "clarification", Text: guidance.Render(guidance.Request{
			Boundary: guidance.BoundaryClarificationFallback, Context: guidance.Context{ClarificationQuestion: route.ClarificationQuestion},
		})}
	}
	if needsGenderClarification(workingState.ActiveProfile(), route) {
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "clarification",
			Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryCollectGenderFromBirthTime}),
		}
	}
	if needsBirthYearClarification(workingState.ActiveProfile(), route) {
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "clarification",
			Text:         "目前仅支持 1900 至 2100 年的出生年份，请确认后重新输入。",
		}
	}
	if plan.ChartFact != "" {
		if !workingState.IsProfileComplete() && !hasReusableResultForDomain(workingState, route.PrimaryDomain) {
			return preflightResult{ShortCircuit: true, TurnType: "ask_missing_profile", Text: guidance.Render(guidance.Request{Boundary: guidance.BoundaryAskFullProfile})}
		}
		// 对象、资料已核实后，字段查询只需要进入原有 prefill，不进入泛咨询引导。
		return preflightResult{}
	}

	// 用户已选定术数和问题时直接问缺少的资料，避免“事业”触发第二次选题。
	if route.Gate.Reason == "profile_incomplete" && !workingState.IsProfileComplete() && usesNatalQuestion(route) && route.Slots.QuestionText != "" &&
		(intent.MentionsBaziMethod(message) || intent.MentionsZiweiMethod(message) || route.Slots.TimeScope != "") {
		return preflightResult{ShortCircuit: true, TurnType: "ask_missing_profile", Text: guidance.Render(guidance.Request{Boundary: guidance.BoundaryAskFullProfile})}
	}

	// 1. sniff + guidance 判定（code-owned 路径）
	if shouldHandleGuidance(ctx, st, route, message, router) {
		var next *state.GuidanceState
		var currentGuidance *state.GuidanceState
		if st != nil {
			currentGuidance = st.Guidance
		}
		if currentGuidance != nil {
			// 已有 guidance → 推进
			next = policy.ReduceGuidance(policy.GuidanceReducerInput{
				Current: currentGuidance,
				Message: message,
				Profile: workingState.Profile,
			})
		} else {
			// 新入场 → 初始化
			signal := guidance.Sniff(message)
			if signal.ShouldOfferConsult() {
				next = &state.GuidanceState{DirectiveKind: "offer_consult"}
			} else if signal.ShouldChooseTopic() {
				next = &state.GuidanceState{DirectiveKind: "choose_topic"}
				if signal.Topic != "" {
					next.ChosenTopic = signal.Topic
				}
			}
		}

		// guided_fallback 被接受 → 强制路由到 qimen primary profileless 链。
		// 新路由必须保留本轮问题槽位，否则重建的奇门计划无法满足问事盘合同。
		if next == nil && currentGuidance != nil && currentGuidance.DirectiveKind == "guided_fallback" {
			forcedRoute := policy.ApprovedRoute{
				PrimaryDomain:    "qimen",
				TaskIntent:       "fortune_followup",
				ConsultationKind: contracts.ConsultationKindEventQuestion,
				PolicyHints: schemas.PolicyHints{
					QimenMode:          "primary",
					ProfileRequirement: "none",
				},
				Slots: route.Slots,
			}
			if forcedRoute.Slots.QuestionText == "" {
				forcedRoute.Slots.QuestionText = message
			}
			return preflightResult{
				ShortCircuit: false,
				TurnType:     "fortune_followup",
				Text:         "好的，我来用奇门遁甲帮您综合看一下当前局势。",
				GuidanceNext: nil,
				ForcedRoute:  &forcedRoute,
			}
		}

		if next != nil {
			return preflightResult{
				ShortCircuit: true,
				TurnType:     "clarification",
				Text: guidance.RenderGuidance(next, guidance.Context{
					ClarificationQuestion: route.ClarificationQuestion,
				}),
				GuidanceNext: next,
			}
		}
		// next == nil && not guided_fallback acceptance → guidance complete, fall through
	}

	// 2. 收集资料时只处理缺失字段；资料齐全后仍需检查用户问题和路由澄清。
	if (route.TaskIntent == "collect_profile" || route.TaskIntent == "amend_profile") &&
		(route.PrimaryDomain == "bazi" || route.PrimaryDomain == "ziwei") && !workingState.IsProfileComplete() {
		if state.NormalizeGender(workingState.ActiveProfile()["gender"]) == "" {
			_, hasHour := workingState.Profile["hour"]
			_, hasDay := workingState.Profile["day"]
			if hasHour || hasDay {
				return preflightResult{
					ShortCircuit: true,
					TurnType:     "clarification",
					Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryCollectGenderFromBirthTime}),
				}
			}
		}
		missingFields := workingState.MissingFields()
		if len(missingFields) == 1 && missingFields[0] == "birthplace" {
			return preflightResult{
				ShortCircuit: true,
				TurnType:     "clarification",
				Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryCollectBirthplaceFromProfile}),
			}
		}
		boundary := guidance.BoundaryAskFullProfile
		switch route.PrimaryDomain {
		case "bazi":
			boundary = guidance.BoundaryAskBaziProfile
		case "ziwei":
			boundary = guidance.BoundaryAskZiweiProfile
		}
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "clarification",
			Text:         guidance.Render(guidance.Request{Boundary: boundary}),
		}
	}

	// 3. supervisor 或 manager 明确要求澄清时，完整资料不能代替用户选择咨询内容。
	if route.NeedsClarification {
		boundary := guidance.BoundaryClarificationFallback
		if route.ClarificationQuestion == "" {
			switch {
			case route.TaskIntent == "collect_profile" && route.PrimaryDomain == "bazi":
				boundary = guidance.BoundaryAskBaziProfile
			case route.TaskIntent == "collect_profile" && route.PrimaryDomain == "ziwei":
				boundary = guidance.BoundaryAskZiweiProfile
			}
		}
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "clarification",
			Text: guidance.Render(guidance.Request{
				Boundary: boundary,
				Context: guidance.Context{
					ClarificationQuestion: route.ClarificationQuestion,
				},
			}),
		}
	}

	profileComplete := workingState.IsProfileComplete()

	// 4. profile_requirement=full 但没有完整资料
	if route.PolicyHints.ProfileRequirement == "full" && !profileComplete &&
		route.TaskIntent != "collect_profile" &&
		route.TaskIntent != "amend_profile" {
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "ask_missing_profile",
			Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryAskFullProfile}),
		}
	}

	// 5. 八字主域
	if route.PrimaryDomain == "bazi" {
		hasChart := st.HasBaziResult()
		if !profileComplete && !hasChart &&
			route.TaskIntent != "collect_profile" &&
			route.TaskIntent != "amend_profile" &&
			route.TaskIntent != "direct_bazi" {
			return preflightResult{
				ShortCircuit: true,
				TurnType:     "ask_missing_profile",
				Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryAskBaziProfile}),
			}
		}
	}

	// 6. 紫微主域
	if route.PrimaryDomain == "ziwei" {
		hasChart := st.HasZiWeiResult()
		if !profileComplete && !hasChart &&
			route.TaskIntent != "collect_profile" &&
			route.TaskIntent != "amend_profile" {
			return preflightResult{
				ShortCircuit: true,
				TurnType:     "ask_missing_profile",
				Text:         guidance.Render(guidance.Request{Boundary: guidance.BoundaryAskZiweiProfile}),
			}
		}
	}

	// 7. manager-owned follow-up：preflight 只消费 plan，不再自判追问策略。
	if (plan.FollowupMode == followupModeDirect || plan.FollowupMode == followupModeReuseArtifact) && plan.FollowupDirectAnswer != "" {
		return preflightResult{
			ShortCircuit: true,
			TurnType:     "fortune_followup",
			Text:         plan.FollowupDirectAnswer,
		}
	}

	// 8. 放行
	return preflightResult{}
}

// needsGenderClarification 在资料进入八字或紫微排盘前拦截无法识别的性别表达。
// 正常表达已由状态层归一；这里不猜测，直接走既有中文追问。
func needsGenderClarification(profile map[string]any, route policy.ApprovedRoute) bool {
	if route.PrimaryDomain != "bazi" && route.PrimaryDomain != "ziwei" {
		return false
	}
	if _, hasDay := profile["day"]; !hasDay {
		return false
	}
	if _, hasHour := profile["hour"]; !hasHour {
		return false
	}
	return state.NormalizeGender(profile["gender"]) == ""
}

// needsBirthYearClarification 在资料进入八字或紫微排盘前拦截工具不支持的年份。
// 与工具的年份范围保持一致，避免工具失败后才向用户展示无关的命盘缺失提示。
func needsBirthYearClarification(profile map[string]any, route policy.ApprovedRoute) bool {
	if route.PrimaryDomain != "bazi" && route.PrimaryDomain != "ziwei" {
		return false
	}
	rawYear, hasYear := profile["year"]
	if !hasYear {
		return false
	}
	year := toFloat(rawYear)
	return year < 1900 || year > 2100
}

// shouldHandleGuidance 判断本轮是否仍应由 guidance 接管。
// 当 supervisor 已稳定判成 follow-up，且当前主域已有可复用命盘结果时，
// 继续沿用旧 GuidanceState 会把正式追问误短路成 choose_topic / fallback 文案。
// 这里显式放行 execution path，避免“陈旧 guidance 劫持已明确的追问”。
func shouldHandleGuidance(ctx context.Context, st *state.SessionState, route policy.ApprovedRoute, message string, router intent.Router) bool {
	// Manager 已识别本轮正在等待或已经选定咨询内容，避免宽泛词语引导覆盖明确选择。
	if route.Gate.Reason == "consultation_goal_unclear" || route.Gate.Reason == "consultation_goal_selected" {
		return false
	}
	if st == nil {
		return shouldEnterGuidance(ctx, router, message, route, st)
	}
	if st.Guidance == nil {
		if shouldBypassNewGuidance(st, route) {
			return false
		}
		return shouldEnterGuidance(ctx, router, message, route, st)
	}
	if shouldBypassStaleGuidance(st, route, message) {
		return false
	}
	return true
}

func shouldBypassNewGuidance(st *state.SessionState, route policy.ApprovedRoute) bool {
	if st == nil {
		return false
	}
	if route.NeedsClarification {
		return false
	}
	if route.TaskIntent != "fortune_followup" {
		return false
	}
	// 已有可复用结果的正式追问，应直接进入执行链，避免被 broad-intent sniff 重新拉回 choose_topic。
	return hasReusableResultForDomain(st, route.PrimaryDomain)
}

func shouldBypassStaleGuidance(st *state.SessionState, route policy.ApprovedRoute, message string) bool {
	if st == nil || st.Guidance == nil {
		return false
	}
	if route.NeedsClarification {
		return false
	}
	if st.Guidance.DirectiveKind == "guided_fallback" && guidance.Sniff(message).GuidanceAcceptance {
		return false
	}
	if route.TaskIntent != "fortune_followup" {
		return false
	}
	return hasReusableResultForDomain(st, route.PrimaryDomain)
}

func hasReusableResultForDomain(st *state.SessionState, domain string) bool {
	switch domain {
	case "qimen":
		return st.HasQimenResult()
	case "ziwei":
		return st.HasZiWeiResult()
	default:
		return st.HasBaziResult()
	}
}
