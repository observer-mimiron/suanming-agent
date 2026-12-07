// 本文件属于路由准入层，从用户明确分段填写的资料中核实人物及出生字段。
// 资料只随选中的阅读项传入主控，不在这里创建人物或命盘。
package supervisor

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// 每段必须是完整的单人公历资料。整段匹配防止把下一句事件时刻或换题内容当作出生信息。
const clockNumber = `(?:[0-9]{1,2}|[零一二两三四五六七八九十]{1,3})`

const declarationClock = `(凌晨|早上|早晨|上午|中午|下午|傍晚|晚上)?(` + clockNumber + `)(?:[点时](?:(半)|(` + clockNumber + `)分?|整|钟)?|[:：]([0-9]{2}))`

var declaredBirth = regexp.MustCompile(`^([\p{Han}]{0,12}?)(?:是|为)?([男女])(?:生|性)?[，,、]?公历([12][0-9]{3}年[0-9]{1,2}月[0-9]{1,2}日)(?:` + declarationClock + `)?(?:[，,、]在?|在)([\p{Han}]{2,8})出生$`)

// clockValue 解析六十以内的中文或数字时分，拒绝含糊或不规范的写法。
func clockValue(s string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, n >= 0 && n < 60
	}
	digit := func(v string) int {
		if v == "两" {
			return 2
		}
		if len([]rune(v)) != 1 {
			return -1
		}
		return slices.Index([]rune("零一二三四五六七八九"), []rune(v)[0])
	}
	tens, ones, compound := strings.Cut(s, "十")
	if !compound {
		n := digit(s)
		return n, n >= 0
	}
	t, n := 1, 0
	if tens != "" {
		t = digit(tens)
	}
	if ones != "" {
		n = digit(ones)
	}
	return t*10 + n, t >= 1 && t <= 5 && n >= 0
}

// birthStatement 只解析整句且归属单一的公历出生声明。时段随时分一起换算，避免把下午三点写成凌晨三点。
func birthStatement(sentence string) (string, map[string]any) {
	s := strings.Trim(strings.Join(strings.Fields(sentence), ""), "。；;")
	m := declaredBirth.FindStringSubmatch(s)
	if m == nil {
		return "", nil
	}
	if _, err := time.Parse("2006年1月2日", m[3]); err != nil {
		return "", nil
	}
	p := routedProfile(m[3])
	if m[5] != "" {
		clock := declaredClockFields(m[4], m[5], m[6], m[7]+m[8])
		if clock == nil {
			return "", nil
		}
		p["hour"], p["minute"] = clock["hour"], clock["minute"]
	}
	p["birthplace"], p["gender"] = m[9], m[2]
	return m[1], p
}

// declaredClockFields 为首次声明和之后更正使用相同的时段、时分规则；没有时辰不能写成零点。
func declaredClockFields(period, hourText, half, minuteText string) map[string]any {
	hour, ok := clockValue(hourText)
	if !ok || hour > 23 || period != "" && hour > 12 {
		return nil
	}
	switch period {
	case "下午", "晚上", "傍晚":
		if hour == 0 || hour == 12 && period != "下午" {
			return nil
		}
		if hour < 12 {
			hour += 12
		}
	case "中午":
		if hour >= 1 && hour <= 2 {
			hour += 12
		} else if hour != 11 && hour != 12 {
			return nil
		}
	case "早上", "早晨", "上午", "凌晨":
		if hour == 12 {
			return nil
		}
	}
	minute := 0
	if half != "" {
		minute = 30
	} else if digits := minuteText; digits != "" {
		minute, ok = clockValue(digits)
		if !ok {
			return nil
		}
	}
	return map[string]any{"hour": float64(hour), "minute": float64(minute)}
}

// declaredForSubject 仅从唯一明确属于该人的资料段取值，同名重复陈述交给澄清处理。
func declaredForSubject(msg, label string) map[string]any {
	var found map[string]any
	for _, s := range strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。；;！？!?\n", r) }) {
		heading, body := intent.NamedBirthDeclaration(s)
		if heading != "" {
			s = body
		}
		owner, p := birthStatement(s)
		if heading != "" && owner == "" {
			owner = heading
		}
		if p == nil {
			continue
		}
		matched := owner == label
		if sibling := intent.SiblingLabel(owner); sibling != "" {
			matched = sibling == intent.SiblingLabel(label)
		}
		if slices.Contains([]string{"我", "自己", "本人", "我自己"}, label) {
			matched = slices.Contains([]string{"我", "本人", "我自己", "自己"}, owner)
		}
		for _, prefix := range []string{"朋友", "同事", "搭档", "合伙人"} {
			matched = matched || owner == prefix+label
		}
		if matched {
			if found != nil {
				return nil
			}
			found = p
		}
	}
	return found
}

// declaredFieldRoute 在首次自查或明确停看旧对象后，按用户唯一的公历资料直接查询所问字段。
func declaredFieldRoute(msg string, st *state.SessionState) (policy.ApprovedRoute, bool) {
	if st == nil || len(explicitBirthDatePattern.FindAllStringIndex(msg, 2)) != 1 {
		return policy.ApprovedRoute{}, false
	}
	before, _, changed := strings.Cut(msg, "改问")
	replacing := changed && strings.Contains(before, "不看")
	if !replacing && (st.Pending != nil || len(st.RecentTurns) > 0 || st.Subject != "" && st.Subject != "自己" || len(st.Subjects) > 1) {
		return policy.ApprovedRoute{}, false
	}
	profile := declaredForSubject(msg, "自己")
	if profile == nil && !replacing {
		// 初次咨询常先列日期、性别、出生地。只重排独立资料句的三个字段，复用同一资料解析。
		head, _, _ := strings.Cut(msg, "。")
		if owner, p := birthStatement(head); owner == "" && p != nil {
			profile = p
		}
		fields := strings.FieldsFunc(head, func(r rune) bool { return r == '，' || r == ',' })
		if len(fields) == 3 && slices.Contains([]string{"男", "女"}, strings.TrimSpace(fields[1])) && strings.HasPrefix(strings.TrimSpace(fields[0]), "公历") {
			_, profile = birthStatement(fields[1] + "，" + fields[0] + "，" + fields[2])
		}
	}
	field, owner, birth := intent.MatchNatalFact(msg, profile)
	if profile == nil || field == "" || !birth || !routeProfileComplete(nil, profile) || (owner != "自己" && (replacing || owner != "")) {
		return policy.ApprovedRoute{}, false
	}
	route := policy.Apply(schemas.SupervisorDecision{PrimaryDomain: field.Domain(), ConversationIntent: "consult",
		TaskIntent: "collect_profile", Confidence: 1, Slots: schemas.DecisionSlots{Profile: profile, TargetSubject: "自己", QuestionText: msg}}, st)
	if replacing {
		route.PendingAction = "replace"
	}
	return route, true
}

// listedChoiceRoute 把已经列明两份资料但尚未选人的单题存成待答问题。选人前不绑定任一份资料。
func listedChoiceRoute(msg string, d schemas.SupervisorDecision) (policy.ApprovedRoute, bool) {
	if !d.NeedsClarification || (d.ConversationIntent != "consult" && d.ConversationIntent != "clarify") || len(d.AnswerParts) > 1 || (d.PrimaryDomain != "bazi" && d.PrimaryDomain != "ziwei") {
		return policy.ApprovedRoute{}, false
	}
	labels := []string{"第一位", "第二位"}
	for _, label := range labels {
		if declaredForSubject(msg, label) == nil {
			return policy.ApprovedRoute{}, false
		}
	}
	sentences := strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。；;！？!?\n", r) })
	if len(sentences) == 0 {
		return policy.ApprovedRoute{}, false
	}
	q := strings.TrimSpace(sentences[len(sentences)-1])
	years := intent.RequestedPeriod(q).Years
	methods := natalMethodsForQuestion(msg, nil, d.PrimaryDomain)
	explicitChoice := strings.Contains(q, "哪位") || strings.Contains(q, "哪一位") || strings.Contains(q, "哪一个")
	// 降级决策的默认方法不能作依据；只有原问点名一个方法、明确要求选人，才从原文恢复。
	if d.Confidence < 0.6 && (!explicitChoice || len(natalMethodNames.FindAllString(msg, -1)) != 1) {
		return policy.ApprovedRoute{}, false
	}
	modelChoice := strings.Contains(d.ClarificationQuestion, labels[0]) && strings.Contains(d.ClarificationQuestion, labels[1])
	if (!explicitChoice && !modelChoice) || len(explicitBirthDatePattern.FindAllString(msg, -1)) != 2 || len(years) != 1 || strings.Contains(q, "分别") || strings.Contains(q, "都") || strings.Contains(q, "出生") || len(methods) != 1 {
		return policy.ApprovedRoute{}, false
	}
	p := contracts.AnswerPart{Kind: "reading", Question: q, Anchor: q, PeriodText: years[0], Subjects: labels, MethodText: methods[0], Source: "context"}
	return policy.ApprovedRoute{PrimaryDomain: methods[0], TaskIntent: "collect_profile", ConversationIntent: "consult", Confidence: d.Confidence, NeedsClarification: true, AnswerParts: []contracts.AnswerPart{p}, Gate: contracts.GateContract{ExecutionMode: "clarify", Reason: "subject_ambiguous"}}, true
}
