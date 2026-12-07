// 本文件判断八字咨询是否明确限定在本命专题，供路由和领域规划共用。
// 具体题目由用户表达，年份绑定和命理解释由各自的执行层处理。
package intent

import (
	"regexp"
	"strings"
)

// SelfQuestionAfterOtherContext 只在用户明确转问本人时剥离前面属于他人的叙述。
func SelfQuestionAfterOtherContext(question string) string {
	for _, marker := range []string{"我要问的是我自己", "问的是我自己"} {
		if before, after, ok := strings.Cut(question, marker); ok &&
			strings.ContainsAny(before, "，,。；;") && strings.ContainsAny(after, "：:，,。") &&
			(strings.ContainsAny(before, "他她") || strings.Contains(before, "表妹")) {
			return marker + after
		}
	}
	return question
}

var limitedNatalTopic = regexp.MustCompile(`(?:^|[^不非])(?:只(?:想要|想|需要)?|仅|先)(?:看看?|问问?|聊聊?|谈谈?|了解|关注|分析|解读)\s*([^，,。；;！？!?\n]+)`)
var wholeNatalSubject = regexp.MustCompile(`^(?:请|帮我|看看?|一下|我的|这个|这张|本人的|自己|的|八字|命盘|本命|命局|全盘|整体|总体|全面|完整|大致|分析|解读|情况|运势|吧|就好|就行|即可|\s)+$`)

const timingObject = `(?:大运|流年|岁运|[12][0-9]{3}年|今年|明年|后年|去年|前年)`

var excludedNatalTiming = regexp.MustCompile(`(?:不用|不要|不必|不想|无需|不|别)(?:再)?(?:看|问|聊|谈|说|分析|解读|考虑|展开|讨论)\s*` + timingObject + `(?:(?:和|或|与|及|、)` + timingObject + `)*`)
var natalTimeWindow = regexp.MustCompile(`(?:未来|过去|近|接下来|往后)\s*[几数一二三四五六七八九十百两0-9]+\s*个?(?:年|月)`)

// WithoutExcludedNatalTiming 移除用户明确不看的岁运或年份，保留另行询问的时间。
func WithoutExcludedNatalTiming(message string) string {
	return excludedNatalTiming.ReplaceAllString(message, "")
}

// NatalTopicOnly 结合本轮语义提示和明确的选题措辞识别专题。肯定询问的年份、岁运优先；
// 旧路由没有提示时仍可识别“只看选科”等未列举的主题。
func NatalTopicOnly(message string, semanticHint bool) bool {
	active := WithoutExcludedNatalTiming(message)
	period := RequestedPeriod(active)
	if len(period.Years) > 0 || period.Month != "" || natalTimeWindow.MatchString(active) ||
		strings.Contains(active, "大运") || strings.Contains(active, "流年") || strings.Contains(active, "岁运") ||
		strings.Contains(active, "何时") || strings.Contains(active, "哪年") ||
		!semanticHint && (strings.Contains(active, "近期") || strings.Contains(active, "最近")) {
		return false
	}
	if matches := limitedNatalTopic.FindAllStringSubmatch(active, -1); len(matches) > 0 {
		for _, match := range matches {
			if !wholeNatalSubject.MatchString(strings.TrimSpace(match[1])) {
				return true
			}
		}
		// 单说“先看整体”仍是完整解读，即使路由误附了专题提示。
		return false
	}
	return semanticHint && !wholeNatalSubject.MatchString(strings.Trim(active, " 。！？!?"))
}

// 只在问题原文把“我”作为动作主语时接受同义的“本人/自己”；“我朋友”等所属关系不能作为自指依据。
var firstPersonAction = regexp.MustCompile(`我(?:自己|本人|在|工作|学习|练习|选择|做|带|沟通|遇到|容易|经常|总是|习惯)`)

// HasFirstPersonAction 检查分题原句是否把“我”写为一个动作的主语。
func HasFirstPersonAction(text string) bool { return firstPersonAction.MatchString(text) }

var actionRequest = regexp.MustCompile(`^(?:最后|再|并|也|然后|请|你|能否|可以)*(?:给我|给出|提一)(?:.{0,40})(?:建议|行动|做法|办法)`)

// IsActionRequest 识别直接要求一个实践动作的原句，供规划与交付采用同一口径。
func IsActionRequest(text string) bool { return actionRequest.MatchString(strings.TrimSpace(text)) }
