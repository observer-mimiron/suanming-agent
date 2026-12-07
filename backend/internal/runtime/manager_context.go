// Package runtime 包含 Manager 所有的执行主链。
//
// 本文件负责 Manager 对跨轮 SessionState 的最小上下文投影和本轮时间合同；
// 不负责路由建议、Graph 节点、最终文本合成或传输层事件。
package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	qimenapplication "github.com/observer-mimiron/suanming-agent/internal/specialists/qimen/application"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

var priorQimenCaseReference = regexp.MustCompile(`这张盘|此盘|刚才(?:的|那张)?盘|上(?:一|次)(?:的|那张)?盘|原(?:来)?(?:的)?盘|同一件事|刚才那件事`)
var priorQimenEventReference = regexp.MustCompile(`(?:这|那)(?:个|件|份|场|次)([一-龥]{2,8}?)(?:我|你|他|她|明天|今天|后天|提交前|之前|需要|准备|能否|能不能|怎么样|如何|要|该|还|会|是否|[，。！？?,! ]|$)`)
var newQimenCaseRequest = regexp.MustCompile(`另(?:一|外一)(?:件|份|个|场)|换(?:一件|件事|个话题|个事件|一张盘|(?:一个|一份|个|份)(?:方案|计划|合同|客户|项目|对象|问题|事件|事情))|新(?:的)?(?:一件|事件|问题)|重新(?:起盘|排盘|起局)`)
var rejectQimenCaseReference = regexp.MustCompile(`(?:不要|不用|不再用|别用|不想用).{0,10}(?:盘|上一|上次|刚才)`)

// refersToQimenCase 只识别明确指向原盘或原事件名称的追问。
func refersToQimenCase(message, question string) bool {
	if newQimenCaseRequest.MatchString(message) || rejectQimenCaseReference.MatchString(message) {
		return false
	}
	if priorQimenCaseReference.MatchString(message) {
		return true
	}
	match := priorQimenEventReference.FindStringSubmatch(message)
	if len(match) < 2 {
		return false
	}
	return strings.Contains(question, match[1])
}

// previousQimenCase 只在当前焦点或上一轮任务中选择唯一匹配的事件盘，并报告无法复用的原因。
func previousQimenCase(st *state.SessionState, message string, subjectIDs []string) (state.Case, string) {
	if st == nil {
		return state.Case{}, ""
	}
	var candidate state.Case
	for _, item := range st.Cases {
		eligible := item.ID == st.ActiveFocus.CaseID
		if st.ActiveFocus.CaseID == "" {
			if st.Execution.Gate.Reason == "case_unresolved" && st.Execution.TurnContext.CaseID == item.ID {
				eligible = true
			}
			for _, task := range st.Execution.Assignments {
				if task.Domain == "qimen" && task.OwnerID == item.ID && (task.State == "succeeded" || task.State == "partial" || task.State == "failed" || task.State == "blocked" && task.Reason == "case") {
					eligible = true
				}
			}
		}
		if !eligible || item.Domain != "qimen" || item.EventTime == nil || !refersToQimenCase(message, item.Question) ||
			len(subjectIDs) > 0 && len(item.SubjectIDs) > 0 && !slices.Equal(subjectIDs, item.SubjectIDs) {
			continue
		}
		if candidate.ID != "" {
			return state.Case{}, "ambiguous"
		}
		candidate = item
	}
	if candidate.ID == "" {
		return state.Case{}, ""
	}
	original := contracts.TurnContext{CaseID: candidate.ID, QuestionTime: candidate.EventTime.Format(time.RFC3339)}
	if !qimenapplication.MatchesStoredCaseChart(st.QimenChartForCase(candidate.ID), original) {
		return candidate, "missing_chart"
	}
	return candidate, "matched"
}

// ensureTurnContext 填充时间合同；明确追问同一奇门盘时沿用该事件的起盘时刻。
func (m *Manager) ensureTurnContext(st *state.SessionState, route policy.ApprovedRoute, message string, turn contracts.TurnContext) contracts.TurnContext {
	if strings.TrimSpace(turn.QuestionTime) == "" {
		now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60))
		turn.QuestionTime = now.Format(time.RFC3339)
		if strings.TrimSpace(turn.TargetAt) == "" {
			turn.TargetAt = turn.QuestionTime
		}
		if strings.TrimSpace(turn.Source) == "" {
			turn.Source = "server_clock"
		}
		if strings.TrimSpace(turn.TurnID) == "" {
			turn.TurnID = fmt.Sprintf("turn-%d", now.UnixNano())
		}
	}
	if strings.TrimSpace(turn.TargetAt) == "" {
		turn.TargetAt = turn.QuestionTime
	}
	if strings.TrimSpace(turn.Source) == "" {
		turn.Source = "server_clock"
	}
	if strings.TrimSpace(turn.TurnID) == "" {
		turn.TurnID = fmt.Sprintf("turn-%s", strings.TrimSpace(turn.QuestionTime))
	}
	if strings.TrimSpace(turn.TemporalGranularity) == "" {
		turn.TemporalGranularity = temporalGranularityForRoute(route)
	}
	if requiresQimenCase(route) && strings.TrimSpace(turn.CaseID) == "" && st != nil && !route.NeedsClarification {
		if item, status := previousQimenCase(st, message, st.ActiveFocus.SubjectIDs); status == "matched" {
			turn.CaseID, turn.QuestionTime, turn.Source = item.ID, item.EventTime.Format(time.RFC3339), "prior_case"
			return turn
		}
		if questionTime, ok := parseTurnTime(turn.QuestionTime); ok {
			item := st.StartCaseAt("qimen", firstNonEmpty(strings.TrimSpace(route.Slots.QuestionText), strings.TrimSpace(message)), &questionTime, true)
			turn.CaseID = item.ID
		}
	}
	return turn
}

// requiresQimenCase identifies event-question routes whose primary artifact belongs to a Case.
func requiresQimenCase(route policy.ApprovedRoute) bool {
	return route.ConsultationKind == contracts.ConsultationKindEventQuestion
}

// temporalGranularityForRoute keeps the time contract explicit for downstream prefill.
func temporalGranularityForRoute(route policy.ApprovedRoute) string {
	scope := strings.ToLower(strings.TrimSpace(route.Slots.TimeScope))
	switch {
	case strings.Contains(scope, "月"), strings.Contains(scope, "month"):
		return "month"
	case strings.Contains(scope, "年"), strings.Contains(scope, "year"):
		return "year"
	case route.ConsultationKind == contracts.ConsultationKindEventQuestion:
		return "instant"
	default:
		return "range"
	}
}

// BeginTurn 在 runtime 进入本轮执行前更新 Manager 的最小会话上下文。
func (m *Manager) BeginTurn(st *state.SessionState, route policy.ApprovedRoute) {
	m.updateManagerTurnContext(st, route)
}

// beginTurnForPlan 更新 Manager 上下文并保留计划拥有的 CaseID。
func (m *Manager) beginTurnForPlan(st *state.SessionState, route policy.ApprovedRoute, turn contracts.TurnContext) {
	turn = m.ensureTurnContext(st, route, firstNonEmpty(route.Slots.QuestionText, route.TaskIntent), turn)
	_ = turn
	m.updateManagerTurnContext(st, route)
}

// updateManagerTurnContext 只写入会话里的 Manager 对话投影。
func (m *Manager) updateManagerTurnContext(st *state.SessionState, route policy.ApprovedRoute) {
	if st == nil {
		return
	}
	st.ManagerContext.ActiveDomain = route.PrimaryDomain
	st.ManagerContext.CurrentTopic = firstNonEmpty(
		strings.TrimSpace(route.Slots.QuestionText),
		strings.TrimSpace(route.Slots.TargetSubject),
		strings.TrimSpace(route.TaskIntent),
	)
}

// FinishTurn 在本轮成功结束后同步 Manager 状态。
func (m *Manager) FinishTurn(st *state.SessionState, route policy.ApprovedRoute, turnType string) {
	if st == nil {
		return
	}
	m.updateManagerTurnContext(st, route)
	st.ManagerContext.LastReplyOwner = "manager"
	st.ManagerContext.WaitingOn = waitingOnForTurnType(turnType)
}

// waitingOnForTurnType maps terminal turn types to the Manager 的下一步用户动作。
func waitingOnForTurnType(turnType string) string {
	switch turnType {
	case "clarification", "ask_missing_profile":
		return "user_reply"
	default:
		return ""
	}
}
