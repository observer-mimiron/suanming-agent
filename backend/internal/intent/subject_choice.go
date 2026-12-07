// 本文件属于意图层，识别用户在已知候选中明确点名的对象。
// 它只核对原文，不创建会话人物，也不根据家庭关系推测指代。
package intent

import (
	"slices"
	"strings"
)

// SubjectChoice 返回原文明确选中的唯一候选；onlyChoice 表示整条回复只在确认或纠正人选。
func SubjectChoice(msg string, candidates []string) (selected string, onlyChoice bool) {
	clauses := strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("，,。.!！；;\n", r) })
	onlyChoice = true
	var excluded []string
	for _, clause := range clauses {
		text := strings.TrimSpace(clause)
		text = strings.TrimPrefix(text, "那")
		if rejected, ok := strings.CutPrefix(text, "不是"); ok && slices.Contains(candidates, strings.TrimSpace(rejected)) {
			excluded = append(excluded, strings.TrimSpace(rejected))
			continue
		}
		for _, prefix := range []string{"我说的是", "我指的是", "我想先看", "先看", "想看", "看", "是"} {
			if rest, ok := strings.CutPrefix(text, prefix); ok {
				text = strings.TrimSpace(rest)
				break
			}
		}
		if text == "" || !slices.Contains(candidates, text) {
			onlyChoice = false
			continue
		}
		if selected != "" && selected != text {
			return "", false
		}
		selected = text
	}
	if slices.Contains(excluded, selected) {
		return "", false
	}
	return selected, onlyChoice && selected != ""
}
