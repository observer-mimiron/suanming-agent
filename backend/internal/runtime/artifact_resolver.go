// Package runtime contains the manager-owned execution flow.
//
// This file binds natural-language subject references to deterministic session
// subjects and cases before the Manager builds artifact requirements.
package runtime

import (
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

var namedChartSubject = regexp.MustCompile(`(?:换成|改看|想看|看看|看一下|看|查|算)(?:我(?:家|的)?)?(哥哥|姐姐|弟弟|妹妹|朋友|同事|孩子|儿子|女儿|父亲|母亲|爸爸|妈妈|丈夫|妻子|老公|老婆|伴侣)的(?:八字|紫微|命宫|日主|日元|四柱|命盘)`)

// resolveArtifactFocus binds natural-language object references to deterministic
// session identities before the Manager builds an execution plan.
func resolveArtifactFocus(st *state.SessionState, route policy.ApprovedRoute, message string) policy.ApprovedRoute {
	if st == nil {
		return route
	}
	// 普通追问可能继承上轮对象。字段查询若写明“我的”或“孩子的”，
	// 先按原话绑定，以免新增出生资料与命盘被写到上一个人名下。
	declared, body := intent.NamedBirthDeclaration(message)
	if declared != "" {
		_, question, _ := strings.Cut(message, body)
		_, person, _ := matchNatalFact(question, nil)
		// 一段资料和后面的查值若明确指向不同的人，单对象路径不能把两者一起交给任一人。
		if isConsultationTopic(declared) || isAmbiguousSubjectReference(declared) || person != "" && person != declared && !isAmbiguousSubjectReference(person) && !(isSelfAlias(person) && isSelfAlias(declared)) {
			route.Slots.Profile = nil
			route.NeedsClarification = true
			route.Gate.Reason = "subject_ambiguous"
			route.ClarificationQuestion = "请说明这份出生资料属于谁，以及要查谁的命盘。"
			return route
		}
	}
	if declared != "" {
		route.Slots.TargetSubject = declared
	} else if fact, subject, birth := matchNatalFact(message, route.Slots.Profile); fact != "" {
		if !birth {
			// 纯字段问句没有提供新生日；忽略路由从历史对话抄来的资料。
			route.Slots.Profile = nil
		}
		if subject != "" {
			route.Slots.TargetSubject = subject
		}
	} else if match := namedChartSubject.FindStringSubmatch(message); match != nil {
		route.Slots.TargetSubject = match[1]
	}
	if unknown, stated := intent.BirthHourUncertainty(message); unknown && (route.PrimaryDomain == "bazi" || route.PrimaryDomain == "ziwei") {
		if stated {
			// 用户已撤回时辰。给当前对象留下未知值，使旧资料版本的盘不能再被复用。
			profile := maps.Clone(route.Slots.Profile)
			if profile == nil {
				profile = map[string]any{}
			}
			profile["hour"] = nil
			profile["minute"] = nil
			route.Slots.Profile = profile
		} else {
			route.Slots.Profile = nil
		}
	}
	target := strings.TrimSpace(route.Slots.TargetSubject)
	if sibling := intent.SiblingLabel(target); sibling != "" {
		target = resolveSiblingLabel(st, sibling)
		if target == "" {
			route.NeedsClarification = true
			route.Gate.Reason = "subject_ambiguous"
			route.ClarificationQuestion = "会话里有多份相同称呼的人物资料，请说明要看哪位的出生日期。"
			route.Slots.Profile = nil
			return route
		}
		route.Slots.TargetSubject = target
	}
	if isSelfAlias(target) {
		st.MigrateLegacyAssets()
		target = resolveSelfAlias(st, route.Slots.Profile)
		if target == "" {
			route.NeedsClarification = true
			route.Gate.Reason = "subject_ambiguous"
			route.ClarificationQuestion = "会话里有多份本人资料，请提供要使用的那份出生年月日、出生时间和出生地。"
			route.Slots.Profile = nil
			return route
		}
		route.Slots.TargetSubject = target
	}
	if isAmbiguousSubjectReference(target) {
		if len(st.Subjects) > 1 {
			route.NeedsClarification = true
			route.Gate.Reason = "subject_ambiguous"
			route.ClarificationQuestion = "你说的是哪一位？请说明是自己、孩子、父亲等。"
			route.Slots.Profile = nil
			return route
		}
		target = ""
	}

	if target != "" && (shouldSelectSubject(st, target) || declared != "" && target == declared && !isConsultationTopic(target)) {
		st.SetActiveSubject(target)
		if !isSelfAlias(target) && len(st.ActiveProfile()) == 0 && (len(route.Slots.Profile) == 0 || strings.Contains(message, "需要我提供什么")) {
			// 用户还在问如何提供新对象资料时，避免回显上一人的生日或误存模型带来的旧资料。
			route.Slots.Profile = nil
			route.NeedsClarification = true
			route.Gate.Reason = "subject_profile_missing"
			route.ClarificationQuestion = "请提供" + target + "的出生年月日、出生时间、性别和出生地。"
		}
	} else if target != "" {
		if len(route.Slots.Profile) > 0 && !isConsultationTopic(target) {
			// 有新资料但无法核实其归属时不能退回活动人物覆盖原有生辰。
			route.Slots.Profile = nil
			route.NeedsClarification = true
			route.Gate.Reason = "subject_ambiguous"
			route.ClarificationQuestion = "请确认这份出生资料属于哪一位。"
			return route
		}
		if strings.TrimSpace(route.Slots.QuestionText) == "" {
			route.Slots.QuestionText = target
		}
		route.Slots.TargetSubject = ""
		resetTopicOnlyActiveSubject(st)
	}

	return route
}

// resolveSiblingLabel 返回现有唯一称呼，首次建档时用亲属称谓；旧会话已有两张同称谓的人物卡时须澄清。
func resolveSiblingLabel(st *state.SessionState, sibling string) string {
	label := ""
	for _, person := range st.Subjects {
		if intent.SiblingLabel(person.Display) == sibling {
			if label != "" {
				return ""
			}
			label = person.Display
		}
	}
	if label == "" {
		return sibling
	}
	return label
}

// isSelfAlias 只归一说话人自己的称呼，亲属和朋友等称呼仍按独立对象处理。
func isSelfAlias(label string) bool {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "我", "我自己", "自己", "本人", "self":
		return true
	}
	return false
}

// resolveSelfAlias 优先复用唯一已有资料的本人对象。历史别名冲突时，只有明确且唯一匹配的生日可消歧。
func resolveSelfAlias(st *state.SessionState, patch map[string]any) string {
	profiles := make(map[string]map[string]any)
	for _, revision := range st.ProfileRevisions {
		profiles[revision.SubjectID] = revision.BirthData
	}
	var existing, matching []string
	for _, subject := range st.Subjects {
		profile := profiles[subject.ID]
		if !isSelfAlias(subject.Display) || len(profile) == 0 {
			continue
		}
		existing = append(existing, subject.Display)
		if patch["year"] == nil || patch["month"] == nil || patch["day"] == nil {
			continue
		}
		match := true
		for _, field := range []string{"year", "month", "day", "hour", "minute", "birthplace"} {
			if value := patch[field]; value != nil && fmt.Sprint(value) != fmt.Sprint(profile[field]) {
				match = false
				break
			}
		}
		if match {
			matching = append(matching, subject.Display)
		}
	}
	switch {
	case len(existing) == 0:
		return "自己"
	case len(existing) == 1:
		return existing[0]
	case len(matching) == 1:
		return matching[0]
	default:
		return ""
	}
}

// shouldSelectSubject allows only explicit people or existing non-topic labels to
// change ActiveFocus. This keeps topics like 婚姻 from becoming asset owners.
func shouldSelectSubject(st *state.SessionState, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || isConsultationTopic(target) {
		return false
	}
	for _, subject := range st.Subjects {
		if strings.TrimSpace(subject.Display) == target {
			return true
		}
	}
	return isExplicitSubjectLabel(target)
}

// resetTopicOnlyActiveSubject repairs the active focus when an earlier turn
// polluted the subject list with a topic label such as 婚姻.
func resetTopicOnlyActiveSubject(st *state.SessionState) {
	if st == nil {
		return
	}
	current := st.ActiveSubject()
	if !isConsultationTopic(current.Display) {
		return
	}
	for _, subject := range st.Subjects {
		if strings.TrimSpace(subject.Display) == "自己" {
			st.SetActiveSubject("自己")
			return
		}
	}
}

// isExplicitSubjectLabel recognizes labels that denote consultation objects
// rather than question topics.
func isExplicitSubjectLabel(value string) bool {
	switch strings.TrimSpace(value) {
	case "自己", "我", "本人", "命主", "孩子", "儿子", "女儿", "父亲", "母亲", "爸爸", "妈妈", "丈夫", "妻子", "老公", "老婆", "伴侣", "朋友", "同事", "哥哥", "姐姐", "弟弟", "妹妹":
		return true
	default:
		return false
	}
}

// isConsultationTopic recognizes common reading topics that must remain
// question scope, never asset ownership.
func isConsultationTopic(value string) bool {
	switch strings.TrimSpace(value) {
	case "婚姻", "感情", "姻缘", "恋爱", "事业", "工作", "财运", "财富", "健康", "学业", "考试", "子女", "父母", "本月", "今年", "流年", "大运", "运势":
		return true
	default:
		return false
	}
}

// isAmbiguousSubjectReference recognizes pronouns that require clarification when multiple subjects exist.
func isAmbiguousSubjectReference(value string) bool {
	switch strings.TrimSpace(value) {
	case "他", "她", "它", "对方", "那个人", "那个":
		return true
	default:
		return false
	}
}
