// 本文件属于路由准入层，修正模型将叙述背景误作分题时间范围的情况。
// 只校对有明确专题语义和原文依据的分题，不推算年份或修改命盘资料。
package supervisor

import (
	"slices"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
)

// couldBeSingleSelfReading 校正前核对分题允许的对象；有其他具名对象时保留原分工。
func couldBeSingleSelfReading(parts []contracts.AnswerPart) bool {
	if len(parts) == 0 {
		return true
	}
	if len(parts) != 1 || parts[0].Kind != "reading" {
		return false
	}
	subjects := parts[0].Subjects
	return len(subjects) == 0 || len(subjects) == 1 && slices.Contains([]string{"我", "本人", "我自己", "自己"}, subjects[0])
}

// periodStatement 将含有时间词的陈述与它之后的问题分开。此前的出生声明不影响这个时间词的归属。
func periodStatement(message, period string) (string, string, bool) {
	if period == "" {
		return "", "", false
	}
	at := strings.Index(message, period)
	if at < 0 {
		return "", "", false
	}
	before, tail := message[:at], message[at:]
	if j := strings.LastIndexAny(before, "。！？!?；;\n"); j >= 0 {
		before = strings.TrimLeft(before[j:], "。！？!?；;\n")
	}
	if j := strings.IndexAny(tail, "。；;\n"); j >= 0 {
		clause := before + tail[:j]
		return clause, strings.TrimLeft(tail[j:], "。；;\n"), !strings.ContainsAny(clause, "？?") && !strings.Contains(clause, "怎么样") && !strings.Contains(clause, "如何")
	}
	return "", "", false
}

// removeBackgroundPeriods 在原文中分开第三人背景、当事人问题和实际询问的时期。
func removeBackgroundPeriods(msg string, decision *schemas.SupervisorDecision) {
	// 单独要求“这周给一条行动”时，行动期限不能变成同轮每个阅读项的预测期间。
	for _, clause := range strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。！？!?；;，,\n", r) }) {
		if !intent.IsActionRequest(clause) || natalMethodNames.MatchString(clause) || strings.Contains(clause, "运势") {
			continue
		}
		for i, p := range decision.AnswerParts {
			period := p.PeriodText
			if p.Kind != "reading" || intent.IsActionRequest(p.Anchor) || !slices.Contains([]string{"这周", "本周", "下周", "明天", "今天"}, period) ||
				!strings.Contains(clause, period) || strings.Count(msg, period) != 1 {
				continue
			}
			decision.AnswerParts[i].PeriodText = ""
			decision.AnswerParts[i].Question = strings.ReplaceAll(p.Question, period, "")
			if decision.Slots.TimeScope == period {
				decision.Slots.TimeScope = ""
			}
		}
	}
	// 模型有时会把亲友的经历从原话前半句移到摘要末尾。单题转问本人时直接取原问。
	if own := intent.SelfQuestionAfterOtherContext(msg); own != msg && couldBeSingleSelfReading(decision.AnswerParts) {
		decision.Slots.QuestionText = own
		backgroundOnly := func(p string) bool { return (p == "最近" || p == "近期") && !strings.Contains(own, p) }
		if backgroundOnly(decision.Slots.TimeScope) {
			decision.Slots.TimeScope = ""
		}
		if len(decision.AnswerParts) == 1 {
			parts := contracts.CloneAnswerParts(decision.AnswerParts)
			parts[0].Question = own
			if backgroundOnly(parts[0].PeriodText) {
				parts[0].PeriodText = ""
			}
			decision.AnswerParts = parts
		}
		return
	}
	if len(decision.AnswerParts) == 0 && decision.PolicyHints.BaziTopicOnly {
		period := strings.TrimSpace(decision.Slots.TimeScope)
		before, after, separated := periodStatement(msg, period)
		// 只有时间词单独出现在陈述背景时才纠正；明确询问近期运势仍保留。
		if separated && (period == "最近" || period == "近期") && strings.Count(msg, period) == 1 &&
			strings.Contains(before, period) && !strings.ContainsAny(before, "？?") &&
			!strings.Contains(before, "运势") && !strings.Contains(before, "运气") && !strings.Contains(before, "走势") &&
			intent.NatalTopicOnly(after, true) && (intent.MentionsBaziMethod(after) || intent.MentionsZiweiMethod(after)) {
			decision.Slots.TimeScope = ""
		}
		return
	}
	if !decision.PolicyHints.BaziTopicOnly || len(decision.AnswerParts) == 0 {
		return
	}
	parts := contracts.CloneAnswerParts(decision.AnswerParts)
	first := parts[0]
	if first.Kind != "reading" || len(first.Subjects) != 1 || first.Subjects[0] != "我" && first.Subjects[0] != "自己" {
		return
	}
	period := strings.TrimSpace(first.PeriodText)
	if period != "最近" && period != "近期" || strings.Count(msg, period) != 1 {
		return
	}
	// 有的模型把背景和所问事项合在同一个 anchor，仍按原文句界辨别时期。
	background, rest, separated := periodStatement(msg, period)
	if !separated || !strings.Contains(background, period) || strings.ContainsAny(background, "？?") ||
		strings.Contains(background, "运势") || strings.Contains(background, "运气") || strings.Contains(background, "走势") {
		return
	}
	if !strings.Contains(rest, first.Anchor) && !(strings.HasPrefix(first.Anchor, background+"。") && len(first.Anchor) > len(background+"。")) {
		return
	}
	// 两种方法对应同一问题时才能共同校正，独立问题即使共用原文引用也不能合并。
	removeMethod := strings.NewReplacer("紫微斗数", "", "紫薇斗数", "", "紫微", "", "紫薇", "", "八字", "", "四柱", "")
	topic := removeMethod.Replace(first.Question)
	count := 0
	for _, part := range parts {
		if part.Kind != "reading" {
			continue
		}
		partTopic := removeMethod.Replace(part.Question)
		if part.Anchor != first.Anchor || !slices.Equal(part.Subjects, first.Subjects) || part.PeriodText != period ||
			partTopic != topic {
			return
		}
		count++
	}
	if count < 1 {
		return
	}
	// 专题提示和分题都指向本命问题，时间词只在前一句背景中，不能作为每个专家的预测区间。
	for i := range parts {
		if parts[i].Kind == "reading" {
			parts[i].PeriodText = ""
		}
	}
	decision.AnswerParts = parts
}
