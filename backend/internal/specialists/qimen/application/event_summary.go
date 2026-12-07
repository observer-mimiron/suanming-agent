// 本文件属于奇门用例层，从问时盘组装可交给主控的问事摘要。
// 值符、值使只取工具字段；此处不计算其他时辰的盘，也不负责跨领域合成。
package application

import (
	"regexp"
	"strings"
)

var timeChoice = regexp.MustCompile(`择时|择日|吉时|几[点时]|什么时候|何时|哪[个段一].{0,4}(?:时段|时辰|时间)|哪天|何日|宜早|宜晚`)
var clockTime = regexp.MustCompile(`[子丑寅卯辰巳午未申酉戌亥]时|[0-9]{1,2}[:：][0-9]{2}|[0-9]{1,2}\s*[点时]|[一二三四五六七八九十两]+(?:时|点钟|点半|点整)`)
var chineseHour = regexp.MustCompile(`[一二三四五六七八九十两]+点`)
var namedPeriod = regexp.MustCompile(`今天|今日|明天|明日|后天|上午|中午|下午|傍晚|晚上|清晨|午后|早上|今晚|周[一二三四五六日天]`)
var timeAlternative = regexp.MustCompile(`还是|或者|或`)
var timeAssessment = regexp.MustCompile(`合适|适合|适宜|可行|妥当|是否宜|为宜|不宜|好吗|好不好|更好|最好|最佳|选哪个|选哪段|吉凶|可以吗|行吗|行不行`)
var recommendedPeriod = regexp.MustCompile(`为宜|首选|最佳|最有利|更合适|更吉|更好|更有利|优于|胜过|比.{1,8}(?:好|吉|宜)|宜在|适宜在|推荐在|建议在|优先选`)
var dutyClaim = regexp.MustCompile(`值[符使星门]|当值|轮值|执值|主值`)
var readingSentences = regexp.MustCompile(`[^\n。！？；]+[。！？；]?|[\n。！？；]`)
var excessBlankLines = regexp.MustCompile(`\n([ \t]*\n){2,}`)

// SingleChartTimingQuestion 识别用户在单张问时盘上提出的时段选择或适宜性问题。
func SingleChartTimingQuestion(question string) bool {
	if timeChoice.MatchString(question) {
		return true
	}
	if separator := timeAlternative.FindStringIndex(question); separator != nil {
		before, after := question[:separator[0]], question[separator[1]:]
		if (clockTime.MatchString(before) || chineseHour.MatchString(before) || namedPeriod.MatchString(before)) &&
			(clockTime.MatchString(after) || chineseHour.MatchString(after) || namedPeriod.MatchString(after)) {
			return true
		}
	}
	// “明天提交的方案能否通过”是在问事件结果，时间只是事件背景。
	// 只有明确询问时段是否适宜或比较时间，才走单盘择时限制。
	return (clockTime.MatchString(question) || chineseHour.MatchString(question) || namedPeriod.MatchString(question)) && timeAssessment.MatchString(question)
}

// SingleChartSummary 保留一般事件分析；择时问题或模型越过盘面范围时，从事实直接成文。
func SingleChartSummary(chart map[string]any, question, reading string) string {
	var parts []string
	parts = append(parts, "本次按提问时刻起了一张奇门问事盘。")
	star, starPalace := stringValue(chart["value_star"]), stringValue(chart["duty_star_palace"])
	door, doorPalace := stringValue(chart["value_door"]), stringValue(chart["duty_door_palace"])
	if star != "" && starPalace != "" {
		name := strings.TrimSuffix(strings.TrimPrefix(star, "天"), "星")
		if name == "禽" && stringValue(chart["pan_schema"]) == "rotating_8" {
			parts = append(parts, "值符天禽星寄于"+strings.TrimSuffix(starPalace, "宫")+"宫，与该宫所列星曜并存。")
		} else {
			parts = append(parts, "值符天"+name+"星落"+strings.TrimSuffix(starPalace, "宫")+"宫。")
		}
	}
	if door != "" && doorPalace != "" {
		parts = append(parts, "值使"+strings.TrimSuffix(door, "门")+"门落"+strings.TrimSuffix(doorPalace, "宫")+"宫。")
	}
	if open := openDoorPalace(chart["cells"]); open != "" && strings.TrimSuffix(door, "门") != "开" {
		parts = append(parts, "盘中开门位于"+strings.TrimSuffix(open, "宫")+"宫。")
	}
	facts := strings.Join(parts, "")
	// 普通问事可能兼有有效的准备建议和无依据的择时判断，逐句把专员的行动分析与工具拥有的事实分开。
	if !SingleChartTimingQuestion(question) {
		var kept strings.Builder
		removedTime := false
		for _, sentence := range readingSentences.FindAllString(reading, -1) {
			hour := chineseHour.MatchString(sentence)
			period := namedPeriod.MatchString(sentence)
			if clockTime.MatchString(sentence) || (hour && period) || ((hour || period) && recommendedPeriod.MatchString(sentence)) {
				removedTime = true
			} else if !dutyClaim.MatchString(sentence) {
				kept.WriteString(sentence)
			}
		}
		if analysis := strings.TrimSpace(kept.String()); analysis != "" {
			return facts + "\n\n" + excessBlankLines.ReplaceAllString(analysis, "\n\n")
		}
		if !removedTime {
			return facts
		}
	}
	limit := "这张盘只能反映提问时刻。各候选时段没有分别起盘，无法判断计划时段的吉凶，也无法据此选出具体钟点。"
	if strings.Contains(question, "提交") || strings.Contains(question, "递交") {
		limit += "如果材料已齐、对方届时受理，可以按原定安排提交，并确认收件。"
	}
	return limit + "\n\n" + facts
}

// openDoorPalace 兼容工具直接返回的九宫数组和历史 JSON 解码后的数组。
func openDoorPalace(raw any) string {
	var cells []map[string]any
	switch value := raw.(type) {
	case []map[string]any:
		cells = value
	case []any:
		for _, item := range value {
			if cell, ok := item.(map[string]any); ok {
				cells = append(cells, cell)
			}
		}
	}
	for _, cell := range cells {
		if strings.TrimSuffix(stringValue(cell["door"]), "门") == "开" {
			return stringValue(cell["palace"])
		}
	}
	return ""
}
