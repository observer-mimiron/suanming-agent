// 本文件属于 Manager 会话层，确定本轮本命咨询实际要回答的问题。
// 出生资料、咨询目的和仍待回答的上一问各有来源。此处不计算命盘或生成解读。
package runtime

import (
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// resolveNatalQuestion 将实际问题写回已有的 question_text，供时间绑定、领域解读和下轮补资料共用。
// 新资料没有表达咨询目的时只承接同一对象尚在等待资料的问题。
func resolveNatalQuestion(st *state.SessionState, route *policy.ApprovedRoute, message string) string {
	if !usesNatalQuestion(*route) {
		return message
	}
	profile := route.Slots.Profile
	if len(profile) == 0 && st != nil {
		profile = st.Profile
	}
	question, birth := intent.SplitNatalQuestion(message, profile)
	modelQuestion := strings.TrimSpace(route.Slots.QuestionText)
	// 资料旁的称呼和说明不等于咨询目的。模型也没有抽取问题时，以澄清意图为准。
	if birth && question != "" && modelQuestion == "" &&
		(route.ConversationIntent == "clarify" || route.NeedsClarification) {
		period := intent.RequestedPeriod(question)
		fact, _, _ := matchNatalFact(question, profile)
		if len(period.Years) == 0 && period.Month == "" && fact == "" && !intent.ContainsExplicitDivinationAction(question) {
			question = ""
		}
	}
	missingGoal := question == ""
	waitingForProfile := pendingNatalProfile(st, *route)
	// 补充地点、时辰等单个字段时可能没有完整日期。模型只抽到了资料时也能续答原问题。
	profileReply := waitingForProfile && !birth && len(route.Slots.Profile) > 0 && route.Slots.QuestionText == "" &&
		(route.TaskIntent == "collect_profile" || route.TaskIntent == "amend_profile")
	if birth && (missingGoal || intent.RequestedPeriod(message).IsUnrequestedBirthScope(route.Slots.TimeScope)) {
		route.Slots.TimeScope = ""
	}
	resumed := waitingForProfile && (missingGoal || profileReply)
	if resumed {
		question = st.LastInput.QuestionText
		route.Slots.TimeScope = st.LastInput.TimeScope
		if st.IsProfileComplete() && !route.NeedsClarification && route.Gate.Reason == "" {
			route.Gate.Reason = "consultation_goal_selected"
		}
	}
	// 已提取的专题槽位供会话投影使用，执行时仍传入包含限定条件的用户原话。
	if birth || resumed || question == "" || modelQuestion == "" || !strings.Contains(question, modelQuestion) ||
		route.Gate.Reason == "profile_incomplete" || route.Gate.Reason == "subject_profile_missing" {
		route.Slots.QuestionText = question
	}
	// 资料或对象冲突等已知阻塞仍由原门禁处理。模型问方向时，完整资料不足以授权默认解读。
	if route.NeedsClarification && route.Gate.Reason != "" && route.Gate.Reason != "model_clarification" {
		return question
	}
	if question == "" {
		route.Slots.TimeScope = ""
		if st != nil && st.IsProfileComplete() && (birth || strings.TrimSpace(message) != "") {
			method := "八字"
			if route.PrimaryDomain == "ziwei" {
				method = "紫微斗数"
			}
			route.ConversationIntent = "clarify"
			route.NeedsClarification = true
			route.ClarificationQuestion = "出生资料已收到。你想用" + method + "看什么？可以说“先看整体”“只看学业或事业”，也可以指定想看的年份。"
			route.Gate.Admitted = false
			route.Gate.Reason = "consultation_goal_unclear"
			route.Gate.ExecutionMode = "clarify"
		}
		return ""
	}
	if st != nil && st.ManagerContext.WaitingOn == "user_reply" && st.Execution.Gate.Reason == "consultation_goal_unclear" &&
		!route.NeedsClarification && sameNatalSubject(st, *route) {
		route.Gate.Reason = "consultation_goal_selected"
		// 回答上轮“用八字看什么”时，选择主题沿用上轮方法。另选方法或合参时交给原路由。
		if route.ConsultationKind == contracts.ConsultationKindPeriodFortune && len(st.Execution.SecondaryDomains) == 0 &&
			!intent.MentionsBaziMethod(question) && !intent.MentionsZiweiMethod(question) && !strings.Contains(question, "合参") &&
			(st.Execution.PrimaryDomain == "bazi" || st.Execution.PrimaryDomain == "ziwei") {
			route.ConsultationKind = contracts.ConsultationKindNatalChart
			route.PrimaryDomain = st.Execution.PrimaryDomain
			route.SecondaryDomains = nil
			route.Gate.AllowedDomains = []string{route.PrimaryDomain}
		}
	}
	return question
}

// pendingNatalProfile 仅在确实等同一对象补资料时沿用上一问，普通历史对话或选题引导不构成待答问题。
func pendingNatalProfile(st *state.SessionState, route policy.ApprovedRoute) bool {
	if st == nil || st.ManagerContext.WaitingOn != "user_reply" || strings.TrimSpace(st.LastInput.QuestionText) == "" ||
		st.LastInput.PreferredDomain != route.PrimaryDomain || !sameNatalSubject(st, route) {
		return false
	}
	switch st.Execution.Gate.Reason {
	case "profile_incomplete", "subject_profile_missing":
		return true
	case "", "model_clarification":
		return st.LastInput.ConsultMode == "collect_profile" || st.LastInput.ConsultMode == "amend_profile"
	default:
		return false
	}
}

// sameNatalSubject 只在上一问与当前资料属于同一人时承接，未指定对象的首问默认属于本人。
func sameNatalSubject(st *state.SessionState, route policy.ApprovedRoute) bool {
	previous := firstNonEmpty(st.LastInput.TargetSubject, st.Subject, "自己")
	current := firstNonEmpty(route.Slots.TargetSubject, st.ActiveSubject().Display, "自己")
	return previous == current || isSelfAlias(previous) && isSelfAlias(current)
}

// usesNatalQuestion 识别用出生资料解盘的调用方。问事盘始终使用用户的事件原话。
func usesNatalQuestion(route policy.ApprovedRoute) bool {
	return (route.PrimaryDomain == "bazi" || route.PrimaryDomain == "ziwei") && route.ConsultationKind != contracts.ConsultationKindEventQuestion
}

// consultationQuestion 提供已绑定的咨询原话；既有手工计划和事件问事沿用调用方消息。
func (p ExecutionPlan) consultationQuestion(message string) string {
	if usesNatalQuestion(p.Route) && p.natalQuestion != "" {
		return p.natalQuestion
	}
	return message
}

// isContinuationRequest 标识没有指定新问题的接续原话，供路由及本地追踪共用。
func isContinuationRequest(message string) bool {
	switch strings.Trim(strings.TrimSpace(message), "。！!，,？?") {
	case "继续", "继续啊", "接着说", "继续说", "接着讲":
		return true
	default:
		return false
	}
}

// shouldClarifyBaziContinuation 判断用户是否在已交付的整盘解读后只说了“继续”。
func shouldClarifyBaziContinuation(st *state.SessionState, route policy.ApprovedRoute, message string) bool {
	if !isContinuationRequest(message) {
		return false
	}
	if st == nil || st.Pending != nil || route.PendingAction == "cancel" ||
		route.PrimaryDomain != "bazi" || len(route.SecondaryDomains) > 0 || len(route.AnswerParts) > 1 || len(st.Execution.Assignments) != 1 ||
		!route.Gate.Admitted && route.Gate.Reason != "model_clarification" {
		return false
	}
	// 只承接刚刚回答的整盘原问，不能拿一次更早的成功状态解释后来换过的话题。
	lastTurn := len(st.RecentTurns) - 1
	if lastTurn >= 0 && st.RecentTurns[lastTurn].Role == "user" && st.RecentTurns[lastTurn].Content == message {
		lastTurn--
	}
	if lastTurn < 1 || st.RecentTurns[lastTurn].Role != "assistant" || st.RecentTurns[lastTurn-1].Role != "user" {
		return false
	}
	overall := st.RecentTurns[lastTurn-1].Content
	if !strings.Contains(overall, "整体") && !strings.Contains(overall, "完整") && !strings.Contains(overall, "全盘") && !strings.Contains(overall, "全面") {
		return false
	}
	if len(route.Slots.Profile) > 0 && st.Clone().MergeProfile(route.Slots.Profile) {
		return false
	}
	last := st.Execution.Assignments[0]
	if last.Domain != "bazi" || last.State != "succeeded" || last.Delivery != "direct" || last.Coverage != "covered" ||
		last.OwnerID == "" || st.ActiveFocus.ProfileRevisionID != last.OwnerID || len(st.ActiveFocus.SubjectIDs) != 1 || st.ActiveFocus.SubjectIDs[0] != last.SubjectID {
		return false
	}
	if target := route.Slots.TargetSubject; target != "" {
		label, ok := boundLabel(st, contracts.AnswerPart{Subjects: []string{target}})
		if !ok || label != st.ActiveSubject().Display {
			return false
		}
	}
	if len(route.AnswerParts) == 1 {
		p := route.AnswerParts[0]
		label, ok := boundLabel(st, p)
		if !ok || label != st.ActiveSubject().Display || p.Kind != "reading" || p.PeriodText != "" {
			return false
		}
	}
	return true
}
