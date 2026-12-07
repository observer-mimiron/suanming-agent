// 本文件属于 Manager 时间合同层。从当前问题绑定单一目标年份，出生资料继续归资料版本所有。
// 问事盘始终使用提问时刻；月度判断仍由流月能力合同控制。
package runtime

import (
	"fmt"
	"strconv"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
)

// bindRequestedYear 只采用原话中的目标年份，避免时间槽继承旧年份或把出生年作为流年。
// 年粒度采用八字流年工具已有的年中参照时点；它不代表用户指定了某天或支持流月。
func bindRequestedYear(route *policy.ApprovedRoute, turn *contracts.TurnContext, message string) bool {
	if route.PrimaryDomain == "qimen" || route.ConsultationKind == contracts.ConsultationKindEventQuestion {
		return false
	}
	asked, ok := parseTurnTime(turn.QuestionTime)
	if !ok {
		return false
	}
	year := 0
	requested := intent.RequestedPeriod(message)
	month := requested.Month
	for _, token := range requested.Years {
		value := asked.Year()
		switch token {
		case "今年", "本年":
		case "明年":
			value++
		case "后年":
			value += 2
		case "去年":
			value--
		case "前年":
			value -= 2
		default:
			value, _ = strconv.Atoi(token)
		}
		if year != 0 && year != value {
			route.NeedsClarification = true
			route.ClarificationQuestion = "这次提到了多个年份，请先选一个年份，我按这一年的流年盘来看。"
			route.Gate.Reason = "multiple_target_years"
			route.Gate.Admitted = false
			route.Gate.ExecutionMode = "clarify"
			return true
		}
		year = value
	}
	if year == 0 {
		// 即使模型把生日抄进了时间槽，单纯补资料也不能据此调用流月工具。
		if requested.IsUnrequestedBirthScope(route.Slots.TimeScope) {
			route.Slots.TimeScope = ""
			turn.TemporalGranularity = temporalGranularityForRoute(*route)
		}
		if month == "" || route.ConsultationKind != contracts.ConsultationKindPeriodFortune && route.ConsultationKind != contracts.ConsultationKindHealthRisk {
			return false
		}
		route.Slots.TimeScope = month
		turn.TemporalGranularity = "month"
		return true
	}
	turn.TargetAt = time.Date(year, time.June, 15, 12, 0, 0, 0, asked.Location()).Format(time.RFC3339)
	turn.TemporalGranularity = "year"
	route.Slots.TimeScope = fmt.Sprintf("%d年", year)
	if month != "" {
		turn.TemporalGranularity = "month"
		route.Slots.TimeScope += month
	}
	return true
}
