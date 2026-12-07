// 本文件属于意图层，识别用户在已知候选中明确点名的对象。
// 它只核对原文，不创建会话人物，也不根据家庭关系推测指代。
package intent

import (
	"regexp"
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

// SiblingLabel 识别带或不带第一人称前缀的同一亲属称谓。带姓名、排行的称呼保留其区别。
func SiblingLabel(label string) string {
	for _, prefix := range []string{"我的", "我家", "我", ""} {
		if rest, ok := strings.CutPrefix(label, prefix); ok && slices.Contains([]string{"哥哥", "姐姐", "弟弟", "妹妹"}, rest) {
			return rest
		}
	}
	return ""
}

// NamedBirthDeclaration 从明确换人、随即给出一份生辰的原话中读取人物和资料段。多处换人不能当作单人声明。
func NamedBirthDeclaration(message string) (subject, declaration string) {
	matches := namedBirthTarget.FindAllStringSubmatchIndex(message, 2)
	if len(matches) != 1 {
		return "", ""
	}
	m := matches[0]
	tail := message[m[4]:]
	if end := strings.IndexAny(tail, "。；;！？!?\n"); end >= 0 {
		tail = tail[:end]
	}
	return message[m[2]:m[3]], tail
}

var namedBirthTarget = regexp.MustCompile(`(?:^|[。；;！？!?，,\n])\s*(?:现在看|改看|换成|换看|先看|再看)(?:我[的家]?)?([\p{Han}]{1,8})\s*[:：]\s*([男女][，,、]|公历[0-9])`)
