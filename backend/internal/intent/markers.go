// Package intent 提供面向用户消息的共享 lexical detector。
//
// 本包是 birth-info / explicit method / explicit action / timing 检测的唯一 truth source，
// 供 supervisor 和 runtime 共同使用，消除重复实现导致的 split-brain。
package intent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// birthTimeRe 匹配中文消息中可能包含出生时间的模式。
// 覆盖：中文年月格式(2020年3月)、数字日期格式(2020-03)、农历/阴历关键词、农历月份别名。
var birthTimeRe = regexp.MustCompile(`\d{4}\s*年.*\d{1,2}\s*月|\d{4}[-/]\d{1,2}|农历|阴历|正月|腊月`)

// method regex — 使用 approved_route.go 的更完备版本。
// ziweiMethodRe 额外覆盖 紫薇 (别字) 和 星盘，比 guidance_gate.go 当前的关键词匹配更全面。
var ziweiMethodRe = regexp.MustCompile(`紫微|紫薇|斗数|星盘`)
var qimenMethodRe = regexp.MustCompile(`奇门|遁甲`)
var baziMethodRe = regexp.MustCompile(`八字`)

const birthHourWords = `(?:出生(?:的)?(?:具体)?(?:时辰|时间|时刻|几点)|几点(?:钟)?出生|出生于几点|生时|时辰)`
const unknownHourWords = `(?:不知道|不清楚|不确定|不记得|记不清|说不准|不详|不明|未知|没有记录|没记录|查不到)`
const conditionalHour = `(?:如果|假如|假设|假定|倘若|要是|例如|比如|举例|若)`

const unknownBirthHourPhrase = `(?:` + birthHourWords + `(?:是|还|也|都|完全|暂时)?` + unknownHourWords + `|` + unknownHourWords + `(?:她的|他的|我的|自己的|具体|准确|确切|的|是)*` + birthHourWords + `)`

var unknownBirthHourRe = regexp.MustCompile(unknownBirthHourPhrase)
var unknownHourStatement = regexp.MustCompile(`^(?:` + conditionalHour + `)?(?:我|本人|他|她|家人|家里人|父母|都|也|具体|准确|的)*` + unknownBirthHourPhrase + `了?$`)
var conditionalHourPrefix = regexp.MustCompile(conditionalHour)
var confirmedBirthTime = regexp.MustCompile(`(?:出生证(?:明)?(?:上)?(?:记载|显示|写(?:的|着)?)(?:是|为)?|(?:实际|确切|更正后的)?出生(?:时间|时辰)(?:是|为)|已确认(?:出生时间|生时|时辰)(?:是|为)?)[\s:：]*(?:[0-9]{1,2}\s*[:：点时]|(?:早子|晚子|[子丑寅卯辰巳午未申酉戌亥])时)`)

// BirthHourUncertainty 区分“我的时辰未知”和“如果时辰未知”。两者都影响当前答案，
// 只有前者可撤回当前对象的时辰。后文明确给出证件记载的钟点时以更正为准。
func BirthHourUncertainty(msg string) (unknown, stated bool) {
	at := unknownBirthHourRe.FindStringIndex(msg)
	if at == nil || confirmedBirthTime.MatchString(msg[at[1]:]) {
		return false, false
	}
	before := msg[:at[0]]
	if i := strings.LastIndexAny(before, "。！？!?；;\n"); i >= 0 {
		before = before[i:]
	}
	return true, !conditionalHourPrefix.MatchString(before)
}

// UnknownBirthHour 检查用户是否明确表示出生时辰无法确认；日程和问事时间不在此合同内。
func UnknownBirthHour(msg string) bool {
	unknown, _ := BirthHourUncertainty(msg)
	return unknown
}

// IsUnknownHourStatement 仅接受整段时辰陈述，不吞掉同一句里的其他问题。
func IsUnknownHourStatement(clause string) bool { return unknownHourStatement.MatchString(clause) }

// explicitActionPatterns 是 guidance_gate.go 中 containsExplicitAction 的移植。
var explicitActionPatterns = []string{"帮我算", "帮我看", "排盘", "帮我看看", "算一下", "看一下"}

var newReadingAction = regexp.MustCompile(`(不用|不必|无需|不要|不需要|不想|别|为什么要|是否需要)?\s*(?:重新|从头)\s*(?:再|完整|全面|详细)*\s*(?:分析|解读|排盘|推算|看盘|看看|算)`)

// RequestsNewReading 识别明确要求重做解读的动作，以便普通追问仍能使用旧答案。
func RequestsNewReading(message string) bool {
	for _, match := range newReadingAction.FindAllStringSubmatch(message, -1) {
		if match[1] == "" {
			return true
		}
	}
	return false
}

// timingKeywords 是 approved_route.go 中 mentionsTimingKeyword 的移植。
var timingKeywords = []string{"运势", "时机", "择日", "今天", "最近", "本月", "今年", "当下", "近期"}

// timingScopes 是 guidance.Sniff() 中 TimingFocus 的 scope 部分。
var timingScopes = []string{"今天", "今日", "最近", "本月", "这个月", "此刻", "现在", "当前"}

// timingIntents 是 guidance.Sniff() 中 TimingFocus 的 intent 部分。
var timingIntents = []string{"运气", "运势", "时机", "宜忌", "适不适合", "要不要", "能不能", "行动", "推进"}

// ContainsBirthInfo 快速检测用户消息是否可能包含出生时间信息。
func ContainsBirthInfo(msg string) bool {
	return birthTimeRe.MatchString(msg)
}

// MentionsBaziMethod 检查消息是否显式提及八字。
func MentionsBaziMethod(msg string) bool {
	return baziMethodRe.MatchString(msg)
}

// MentionsZiweiMethod 检查消息是否显式提及紫微斗数（含 紫薇 别字和 星盘）。
func MentionsZiweiMethod(msg string) bool {
	return ziweiMethodRe.MatchString(msg)
}

// MentionsQimenMethod 检查消息是否显式提及奇门遁甲。
func MentionsQimenMethod(msg string) bool {
	return qimenMethodRe.MatchString(msg)
}

// ContainsExplicitDivinationAction 检查消息是否包含显式算命请求。
func ContainsExplicitDivinationAction(msg string) bool {
	for _, a := range explicitActionPatterns {
		if strings.Contains(msg, a) {
			return true
		}
	}
	return false
}

// HasTimingFocus 用 scope + intent 双条件判断消息是否聚焦当前时机。
//
// 实现移植自 guidance.Sniff() 的 TimingFocus 字段：
// 必须同时命中时间范围词 AND 时机意图词。
// 单命中 scope（如 "今天天气"）或单命中 intent（如 "运势如何"）不算。
func HasTimingFocus(msg string) bool {
	hasScope := false
	for _, s := range timingScopes {
		if strings.Contains(msg, s) {
			hasScope = true
			break
		}
	}
	if !hasScope {
		return false
	}
	for _, i := range timingIntents {
		if strings.Contains(msg, i) {
			return true
		}
	}
	return false
}

// ContainsTimingKeyword 用关键词宽松匹配判断消息是否涉及时间/运势话题。
//
// 实现移植自 approved_route.go 的 mentionsTimingKeyword：
// 命中任意 timing 关键词即返回 true，用于触发 qimen supplement mode。
func ContainsTimingKeyword(msg string) bool {
	for _, kw := range timingKeywords {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

var eventQuestionMarkers = []string{"面试", "签约", "谈合作", "出行", "择时", "择日", "起局", "问事", "这件事", "能否成", "要不要"}

// “择时”独立成词才表示问事；“选择时”“抉择时”中的“时”描述行为发生的时候。
var eventTimingWord = regexp.MustCompile(`(?:^|[^选抉取])择时`)

// hasEventMarker 在路由和分题原文核对时使用同一事件词边界。
func hasEventMarker(msg, marker string) bool {
	if marker == "择时" {
		return eventTimingWord.MatchString(msg)
	}
	return strings.Contains(msg, marker)
}

// IsEventQuestion recognizes a concrete event or qimen question.
func IsEventQuestion(msg string) bool {
	for _, marker := range eventQuestionMarkers {
		if hasEventMarker(msg, marker) {
			return true
		}
	}
	if strings.Contains(msg, "合作") {
		for _, marker := range []string{"这次", "此次", "项目", "谈", "能否", "能不能", "是否", "成不成"} {
			if strings.Contains(msg, marker) {
				return true
			}
		}
	}
	if MentionsQimenMethod(msg) && !ContainsTimingKeyword(msg) {
		return true
	}
	// 没有出生资料时，“今天/此刻运气如何”是本时刻问事，不应先走
	// 需要完整命盘的阶段运势路径；本月/今年/最近仍由 period_fortune 处理。
	if !HasTimingFocus(msg) {
		return false
	}
	for _, marker := range []string{"今天", "今日", "此刻", "现在", "当前"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// IsGroundedEventQuestion 判断拆题是否有同一句原文支持的事件语义。
func IsGroundedEventQuestion(question, anchor, original string) bool {
	return matchesEventQuestion(question, anchor, questionSourceSentence(anchor, original))
}

// HasEventFromOtherSentence 检查改述引用的事件是否仅存在于其他句子，需要用户确认。
func HasEventFromOtherSentence(question, anchor, original string) bool {
	return !IsGroundedEventQuestion(question, anchor, original) && matchesEventQuestion(question, "", original)
}

// questionSourceSentence 限制原文依据，防止把另一分题的事件归给当前问题。
func questionSourceSentence(anchor, original string) string {
	raw := strings.Join(strings.Fields(strings.ReplaceAll(original, "\n", "。")), "")
	reference := strings.Join(strings.Fields(anchor), "")
	if reference == "" {
		return raw
	}
	at := strings.Index(raw, reference)
	if at < 0 || strings.Contains(raw[at+len(reference):], reference) {
		return reference
	}
	const boundaries = "。！？!?；;"
	start := strings.LastIndexAny(raw[:at], boundaries)
	if start >= 0 {
		_, size := utf8.DecodeRuneInString(raw[start:])
		start += size
	} else {
		start = 0
	}
	end := at + len(reference)
	if strings.TrimRight(reference, boundaries) == reference {
		if next := strings.IndexAny(raw[end:], boundaries); next >= 0 {
			end += next
		} else {
			end = len(raw)
		}
	}
	return raw[start:end]
}

// matchesEventQuestion 只接受原文和模型改述共同支持的事件线索。
func matchesEventQuestion(question, anchor, original string) bool {
	// 同一分题可同时点名奇门和八字，方法名称本身不表示八字那项在问事件。
	// “这件事”同样可以泛指任意主题，只有同时涉及健康时继续从严判断。
	eventAnchor := strings.ReplaceAll(qimenMethodRe.ReplaceAllString(anchor, ""), "这件事", "")
	if IsEventQuestion(eventAnchor) || strings.Contains(anchor, "这件事") && MentionsHealthRisk(anchor) {
		return true
	}
	for _, marker := range eventQuestionMarkers {
		// “这件事”可指任何话题，其他分题的这类代词不能证明本题是事件。
		if marker != "这件事" && hasEventMarker(question, marker) && hasEventMarker(original, marker) {
			return true
		}
	}
	if strings.Contains(question, "合作") && strings.Contains(original, "合作") {
		for _, marker := range []string{"这次", "此次", "项目", "谈", "能否", "能不能", "是否", "成不成"} {
			if strings.Contains(question, marker) && strings.Contains(original, marker) {
				return true
			}
		}
	}
	if HasTimingFocus(question) && HasTimingFocus(original) {
		for _, marker := range []string{"今天", "今日", "此刻", "现在", "当前"} {
			if strings.Contains(question, marker) && strings.Contains(original, marker) {
				return true
			}
		}
	}
	return false
}

// MentionsHealthRisk recognizes the broad health-risk category for the safety profile.
func MentionsHealthRisk(msg string) bool {
	for _, marker := range []string{"健康", "身体", "生病", "疾病", "就医", "检查"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
