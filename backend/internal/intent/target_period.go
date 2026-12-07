// 本文件属于共享意图识别层，将出生资料和同一句里实际询问的预测年月分开。
// 只读取时间表达，不决定实际目标时刻或推算术数结果。
package intent

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const fullDatePattern = `[12][0-9]{3}\s*(?:年\s*[0-9]{1,2}\s*月\s*[0-9]{1,2}\s*[日号]?|[-/][0-9]{1,2}[-/][0-9]{1,2})`
const birthTimePattern = `[\s0-9午上下早晚凌晨中子丑寅卯辰巳未申酉戌亥点时分秒刻整半：:]*`
const calendarPattern = `(?:公历|阳历|农历|阴历)?\s*`
const genderPattern = `(?:性别\s*[:：]?\s*)?[男女](?:性|命|生)?`
const separatorPattern = `[\s，,、]*`
const explicitClockPattern = `(?:\s*(?:(?:上午|下午|晚上|早上|凌晨|中午)?\s*(?:[0-9]{1,2}\s*(?:点|时)\s*(?:[0-9]{1,2}\s*分?)?|[0-9]{1,2}\s*[:：]\s*[0-9]{1,2}(?:\s*[:：]\s*[0-9]{1,2})?|(?:早子|晚子|[子丑寅卯辰巳午未申酉戌亥])时)))?`

var standaloneBirthDate = regexp.MustCompile(`^` + calendarPattern + fullDatePattern + birthTimePattern + `$`)
var birthDateInSentence = regexp.MustCompile(`(?:出生(?:年月日|年(?:份)?|日期|时间|资料|信息)?(?:于|在|是|为|如下)?|生于|生日(?:是|在|为)?|(?:资料|信息)(?:如下|是|为))[：:\s]*` + calendarPattern + `(?:` + fullDatePattern + explicitClockPattern + `(?:` + separatorPattern + genderPattern + `(?:\s+|[,，、]|$))?|[12][0-9]{3}年?)|(?:` + fullDatePattern + `|[12][0-9]{3}年?)` + birthTimePattern + `(?:出生|生人|生的)`)
var profileDateWithGender = regexp.MustCompile(`(?:` + genderPattern + separatorPattern + calendarPattern + fullDatePattern + explicitClockPattern + `|` + calendarPattern + fullDatePattern + explicitClockPattern + `(?:\s*[\p{Han}]{2,8}\s+)?` + separatorPattern + genderPattern + `(?:\s+|[,，、]|$))`)
var birthYearMonth = regexp.MustCompile(`([12][0-9]{3})(?:\s*(?:年\s*|[-/])0?([1-9]|1[0-2])(?:\s*月|[-/]))?`)
var birthDateParts = regexp.MustCompile(`([12][0-9]{3})\s*(?:年\s*([0-9]{1,2})\s*月\s*([0-9]{1,2})\s*[日号]?|[-/]([0-9]{1,2})[-/]([0-9]{1,2}))`)
var markdownListMarker = regexp.MustCompile(`(?m)^[ \t]{0,3}(?:[-*+]|[0-9]{1,9}[.)])[ \t]+`)
var clauseDelimiter = regexp.MustCompile(`[，,。！？!?；;\n]`)
var profileOnlyText = regexp.MustCompile(`^(?:(?:这是|这里是)?(?:我的|本人)?(?:资料|信息|生日|出生信息|出生资料)(?:是|为|如下)?|我是|我|本人|八字|紫微|紫薇|紫微斗数|[\s，,、。.!！?？;；:：（）()【】\[\]《》“”‘’])*$`)
var askedYearPattern = regexp.MustCompile(`\b[12][0-9]{3}\b|今年|本年|明年|后年|去年|前年`)
var askedMonthPattern = regexp.MustCompile(`(?:[0-9一二三四五六七八九十本今上下这]+个?月|流月)`)

// QuestionPeriod 保存用户明确询问的年月，并保留识别出的生日以校验路由建议。
type QuestionPeriod struct {
	Years       []string
	Month       string
	birthScopes []string
}

// IsUnrequestedBirthScope 判断时间槽是否只复述了生日。用户另外问到同一年或月时仍采用提问的时间。
func (p QuestionPeriod) IsUnrequestedBirthScope(scope string) bool {
	return len(p.Years) == 0 && p.Month == "" && slices.Contains(p.birthScopes, strings.TrimSpace(scope))
}

// SplitNatalQuestion 从用户消息中移除明确的出生资料，返回剩余的原话和是否识别到出生日期。
// 已有结构化日期时需与原文匹配，避免把单独询问的事件日期当成出生资料。
func SplitNatalQuestion(message string, profile map[string]any) (question string, hasBirth bool) {
	question, _, hasBirth = maskBirthDates(message, profile)
	if hasBirth && markdownListMarker.MatchString(message) {
		// 列表符号只是排版，不能让补充出生资料的回合被判成新问题。
		// 只处理带空格的行首列表，保留负数和日期中的连字符。
		question, _, hasBirth = maskBirthDates(markdownListMarker.ReplaceAllString(message, ""), profile)
	}
	if !hasBirth {
		question = strings.TrimSpace(question)
		if profileOnlyText.MatchString(question) {
			return "", false
		}
		return question, false
	}
	// 地点紧随识别出的资料时才移除，避免吞掉“上海的事业如何”等真正的问题。
	if birthplace, ok := profile["birthplace"].(string); ok && strings.TrimSpace(birthplace) != "" {
		location := regexp.MustCompile(`§BIRTH§` + separatorPattern + `(?:` + genderPattern + separatorPattern + `)?` + regexp.QuoteMeta(strings.TrimSpace(birthplace)) + `(?:\s+|[,，、。.!！?？;；]|$)`)
		question = location.ReplaceAllString(question, "§BIRTH§ ")
	}
	question = strings.TrimSpace(strings.ReplaceAll(question, "§BIRTH§", " "))
	if profileOnlyText.MatchString(question) {
		return "", true
	}
	return question, true
}

// RequestedPeriod 分句识别出生资料，只遮掉匹配的片段，以保留紧接在性别、地点后的问题。
func RequestedPeriod(message string) QuestionPeriod {
	text, scopes, _ := maskBirthDates(message, nil)
	// 用户可在限定专题时明确排除某年；该年和出生年月都不能绑定成预测目标。
	text = WithoutExcludedNatalTiming(text)
	requested := QuestionPeriod{birthScopes: scopes}
	requested.Years = askedYearPattern.FindAllString(text, -1)
	for _, value := range askedMonthPattern.FindAllString(text, -1) {
		requested.Month = value
	}
	return requested
}

// maskBirthDates 只标记能从出生标签、性别和日期组合确认的资料，保留其余时间表达。
func maskBirthDates(message string, profile map[string]any) (string, []string, bool) {
	message = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) && r != '\n' {
			return ' '
		}
		return r
	}, message)
	var scopes []string
	hasBirth := false
	mask := func(span string) string {
		if !birthDateMatchesProfile(span, profile) {
			return span
		}
		if date := birthYearMonth.FindStringSubmatch(span); date != nil {
			hasBirth = true
			year := date[1] + "年"
			scopes = append(scopes, year, date[1])
			if date[2] != "" {
				month := date[2] + "月"
				scopes = append(scopes, month, year+month)
			}
			return "§BIRTH§"
		}
		return span
	}
	message = birthDateInSentence.ReplaceAllStringFunc(message, mask)
	message = profileDateWithGender.ReplaceAllStringFunc(message, mask)
	var result strings.Builder
	start := 0
	for _, delimiter := range append(clauseDelimiter.FindAllStringIndex(message, -1), []int{len(message), len(message)}) {
		clause := message[start:delimiter[0]]
		trimmed := strings.TrimSpace(clause)
		if standaloneBirthDate.MatchString(trimmed) {
			clause = mask(trimmed)
		}
		result.WriteString(clause)
		result.WriteString(message[delimiter[0]:delimiter[1]])
		start = delimiter[1]
	}
	return result.String(), scopes, hasBirth
}

// birthDateMatchesProfile 在已知完整生日时核对文本，防止把另一日期吸收到当前对象的资料中。
func birthDateMatchesProfile(span string, profile map[string]any) bool {
	date := birthDateParts.FindStringSubmatch(span)
	if len(date) == 0 || profile == nil {
		return true
	}
	year, yearErr := strconv.Atoi(date[1])
	monthText, dayText := date[2], date[3]
	if monthText == "" {
		monthText, dayText = date[4], date[5]
	}
	month, monthErr := strconv.Atoi(monthText)
	day, dayErr := strconv.Atoi(dayText)
	if yearErr != nil || monthErr != nil || dayErr != nil {
		return false
	}
	for key, want := range map[string]int{"year": year, "month": month, "day": day} {
		raw, exists := profile[key]
		if !exists {
			continue
		}
		value, err := strconv.ParseFloat(fmt.Sprint(raw), 64)
		if err == nil && value != float64(want) {
			return false
		}
	}
	return true
}
