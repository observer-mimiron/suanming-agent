// 本文件属于路由层，校验问题清单与用户原话之间的来源。
// 候选人名不在此转换为会话编号，也不在路由中写入人物资料。
package supervisor

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// bareBaziReading 将资料完整且明确点名八字的请求直接交给本命排盘；待补充的旧问题优先。
func bareBaziReading(msg string, st *state.SessionState) (policy.ApprovedRoute, bool) {
	if !intent.MentionsBaziMethod(msg) || st == nil || st.Pending != nil || st.ManagerContext.WaitingOn == "user_reply" {
		return policy.ApprovedRoute{}, false
	}
	normalized := strings.Join(strings.Fields(msg), " ")
	profile := routedProfile(normalized)
	q, birth := intent.SplitNatalQuestion(normalized, profile)
	onlyMethod := slices.Contains([]string{"八字", "排八字", "看八字", "想看八字", "算八字", "帮我排八字"}, strings.Trim(normalized, " 。，！!？?"))
	if !onlyMethod && (!birth || q != "") {
		return policy.ApprovedRoute{}, false
	}
	p := contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: msg, Question: "完整分析八字", MethodText: "八字", ReadingScope: "full"}
	if onlyMethod {
		profile = nil
	}
	return policy.ApprovedRoute{FirstReading: true, ConsultationKind: contracts.ConsultationKindNatalChart, Confidence: 1, PrimaryDomain: "bazi", ConversationIntent: "consult", TaskIntent: "interpret_chart", AnswerParts: []contracts.AnswerPart{p}, PartProfiles: map[int]map[string]any{0: profile}, Gate: contracts.GateContract{Admitted: true, ExecutionMode: "assignments"}}, true
}

// normalizeActionPart 在同一人的两种本命解读后，将明确独立请求的行动交给主控。
// 执行建议的时间仍在原文中，不据此另派专家预测该周或该日的运势。
func normalizeActionPart(d *schemas.SupervisorDecision, msg string) {
	// 两种方法的阅读摘要可能都顺带提到行动，却没有独立的交付项。
	// 只把原问中单独且唯一的行动分句补回；人物和方法必须已经明确。
	if len(d.AnswerParts) == 2 {
		first, second := d.AnswerParts[0], d.AnswerParts[1]
		m1, m2 := natalMethodID(first.MethodText), natalMethodID(second.MethodText)
		if first.Kind != "reading" || second.Kind != "reading" || m1 == "" || m2 == "" || m1 == m2 ||
			len(first.Subjects) != 1 || !slices.Equal(first.Subjects, second.Subjects) {
			return
		}
		anchor := ""
		for _, clause := range strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。！？!?；;，,\n", r) }) {
			clause = strings.TrimSpace(clause)
			if intent.IsActionRequest(clause) {
				if anchor != "" || natalMethodNames.MatchString(clause) || intent.MentionsQimenMethod(clause) {
					return
				}
				anchor = clause
			}
		}
		if anchor != "" {
			parts := contracts.CloneAnswerParts(d.AnswerParts)
			d.AnswerParts = append(parts, contracts.AnswerPart{Kind: "synthesis", Source: "explicit", Question: anchor,
				Anchor: anchor, Subjects: slices.Clone(first.Subjects), DependsOn: []int{0, 1}})
		}
		return
	}
	if len(d.AnswerParts) != 3 {
		return
	}
	first, second, action := d.AnswerParts[0], d.AnswerParts[1], d.AnswerParts[2]
	m1, m2 := natalMethodID(first.MethodText), natalMethodID(second.MethodText)
	if first.Kind != "reading" || second.Kind != "reading" || first.Anchor != second.Anchor ||
		m1 == "" || m2 == "" || m1 == m2 || !slices.Equal(first.Subjects, second.Subjects) || len(first.Subjects) != 1 {
		return
	}
	if action.Kind != "reading" || action.Source != "explicit" || action.MethodText != "" ||
		(len(action.Subjects) > 0 && !slices.Equal(first.Subjects, action.Subjects)) ||
		!strings.Contains(msg, action.Anchor) || !intent.IsActionRequest(action.Anchor) ||
		natalMethodNames.MatchString(action.Anchor) || intent.MentionsQimenMethod(action.Anchor) {
		return
	}
	d.AnswerParts = contracts.CloneAnswerParts(d.AnswerParts)
	p := &d.AnswerParts[2]
	p.Kind, p.ReadingScope = "synthesis", ""
	p.DependsOn = []int{0, 1}
}

// needsPartList 识别标量路由一定会丢失的年份、人物或明确的逐项要求。
func needsPartList(msg string, st *state.SessionState) bool {
	years := intent.RequestedPeriod(msg).Years
	distinct := map[string]bool{}
	for _, y := range years {
		distinct[y] = true
	}
	if len(distinct) > 1 {
		return true
	}
	count := 0
	if st != nil {
		for _, p := range st.Subjects {
			if strings.Contains(msg, p.Display) {
				count++
			}
		}
	}
	if count > 1 {
		return true
	}
	if len(natalMethodsForQuestion(msg, st, "")) > 1 {
		return true
	}
	return strings.Contains(msg, "分别") || strings.Contains(msg, "兼顾") || (strings.Contains(msg, "姐姐") && strings.Contains(msg, "妹妹"))
}

// routeAnchorChoices 给多项请求提供可选的原句编号。准入前将编号还原为原话，后续人物和期间检查照常执行。
func routeAnchorChoices(msg string, st *state.SessionState) map[string]string {
	if !needsPartList(msg, st) {
		return nil
	}
	clauses := strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。；;？！?!\n", r) })
	if len(clauses) < 2 {
		return nil
	}
	choices := make(map[string]string, len(clauses))
	for _, clause := range clauses {
		if text := strings.TrimSpace(clause); text != "" {
			choices[fmt.Sprintf("@%d", len(choices)+1)] = text
		}
	}
	return choices
}

// resolveRouteAnchors 只解析本次请求中实际提供的编号；其他值仍须通过逐字核对。
func resolveRouteAnchors(parts []contracts.AnswerPart, choices map[string]string) {
	for i, part := range parts {
		if original, ok := choices[part.Anchor]; ok {
			parts[i].Anchor = original
		}
	}
}

// groundAnswerParts 先核对用户表达，再让 Manager 解析可能有歧义的指代。
func groundAnswerParts(d schemas.SupervisorDecision, msg string, st *state.SessionState) error {
	if err := contracts.ValidateAnswerParts(d.AnswerParts); err != nil {
		return err
	}
	if len(d.AnswerParts) == 0 {
		if needsPartList(msg, st) && !d.NeedsClarification {
			return fmt.Errorf("多个请求须分别列出 answer_parts")
		}
		return nil
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), "") }
	raw := norm(msg)
	methods := natalMethodsForQuestion(msg, st, d.PrimaryDomain, d.AnswerParts...)
	for _, p := range d.AnswerParts {
		if m := natalMethodID(p.MethodText); p.Kind == "reading" && m != "" && !slices.Contains(methods, m) {
			return fmt.Errorf("分题中出现本轮没有请求的方法 %q，请保留用户要回答的问题并重核方法", p.MethodText)
		}
	}
	if len(d.AnswerParts) == 1 && needsPartList(msg, st) && d.AnswerParts[0].Kind == "reading" && !d.NeedsClarification {
		return fmt.Errorf("须保留独立的问题和对象")
	}
	var names []string
	for _, p := range d.AnswerParts {
		for _, name := range p.Subjects {
			if name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	for _, p := range d.AnswerParts {
		if p.Kind == "reading" && p.Source == "explicit" {
			// 分题恰好点名一个方法时，另一句中的方法不能挪来执行这项任务。
			if m := natalMethodID(p.MethodText); m != "" && natalMethodNames.MatchString(p.Anchor) && !slices.Contains(natalMethodsForQuestion(p.Anchor, nil, m), m) {
				return fmt.Errorf("所选方法与该分题原文不符")
			}
			if len(p.Subjects) == 1 && !strings.Contains(p.Anchor, p.Subjects[0]) {
				for _, name := range names {
					if name != p.Subjects[0] && strings.Contains(p.Anchor, name) {
						return fmt.Errorf("所选人物与该分题原文不符")
					}
				}
			}
			years := intent.RequestedPeriod(p.Anchor).Years
			claimed := intent.RequestedPeriod(p.PeriodText).Years
			if len(years) == 1 && len(claimed) == 1 && years[0] != claimed[0] {
				_, sourceYearErr := strconv.Atoi(years[0])
				_, proposedYearErr := strconv.Atoi(claimed[0])
				if (sourceYearErr == nil) == (proposedYearErr == nil) {
					return fmt.Errorf("所选年份与该分题原文不符")
				}
			}
		}
		if p.Kind == "reading" && len(names) > 1 && (intent.ContainsBirthInfo(p.Anchor) || explicitBirthYear.MatchString(p.Anchor)) {
			if len(p.Subjects) != 1 || !strings.Contains(p.Anchor, p.Subjects[0]) {
				return fmt.Errorf("出生资料缺少明确归属")
			}
			for _, name := range names {
				if name != p.Subjects[0] && strings.Contains(p.Anchor, name) {
					return fmt.Errorf("资料片段涉及多位对象")
				}
			}
		}
		if !strings.Contains(raw, norm(p.Anchor)) {
			return fmt.Errorf("问题引用不在用户原话中")
		}
		if p.PeriodText != "" && intent.RequestedPeriod(msg).IsUnrequestedBirthScope(norm(p.PeriodText)) {
			return fmt.Errorf("出生年月不能替代所问期间")
		}
		if p.Source == "explicit" {
			constraints := []string{p.PeriodText, p.MethodText}
			for _, subject := range p.Subjects {
				if slices.Contains([]string{"本人", "自己", "我自己"}, subject) && intent.HasFirstPersonAction(p.Anchor) {
					continue
				}
				constraints = append(constraints, subject)
			}
			for _, v := range constraints {
				if v != "" && !strings.Contains(raw, norm(v)) {
					return fmt.Errorf("显式约束 %q 没有原文依据", v)
				}
			}
		}
	}
	return nil
}

// routedProfile 只从与此问题绑定的出生资料片段提取资料，避免多人的日期相互覆盖。
func routedProfile(anchor string) map[string]any {
	fields := map[string]any{}
	anchor = strings.NewReplacer("，", " ", ",", " ", "、", " ").Replace(anchor)
	mergeExplicitBirthProfile(anchor, fields)
	if _, ok := fields["year"]; !ok {
		if m := explicitBirthYear.FindStringSubmatch(anchor); len(m) > 0 {
			v := m[1]
			if v == "" {
				v = m[2]
			}
			y, _ := strconv.Atoi(v)
			fields["year"] = float64(y)
		}
	}
	r := policy.ApprovedRoute{Slots: schemas.DecisionSlots{Profile: fields}}
	normalizeExplicitBirthClock(anchor, &r)
	if _, ok := fields["hour"]; !ok {
		if m := explicitWholeHour.FindStringSubmatch(anchor); len(m) > 0 {
			hour, _ := strconv.Atoi(m[1])
			fields["hour"] = float64(hour)
			fields["minute"] = float64(0)
		}
	}
	if intent.UnknownBirthHour(anchor) {
		fields["hour"] = nil
		fields["minute"] = nil
	}
	return fields
}

var explicitBirthYear = regexp.MustCompile(`(?:出生于?|生于)\s*([12]\d{3})\s*年|([12]\d{3})\s*年\s*出生`)
var explicitWholeHour = regexp.MustCompile(`(?:^|[^\d])([01]?\d|2[0-3])\s*[点时](?:整|钟)?(?:$|[，,、\s])`)
var explicitGenderField = regexp.MustCompile(`(?:^|[，,、\s])(?:性别\s*[:：]?\s*)?([男女])(?:$|[，,、。\s])`)

// subjectLabels 是用户常用的亲属称谓，只用于检测同一句中的对象歧义。
var subjectLabels = []string{"姐姐", "妹妹", "哥哥", "弟弟", "儿子", "女儿", "丈夫", "妻子"}

// mergePronounSplit 将模型按两个候选错误复制的同一单数问题还原为一项，交给主控询问对象。
func mergePronounSplit(msg string, d *schemas.SupervisorDecision) {
	if len(d.AnswerParts) != 2 {
		return
	}
	first, second := d.AnswerParts[0], d.AnswerParts[1]
	if first.Kind != "reading" || second.Kind != "reading" || first.Anchor != second.Anchor ||
		first.Source != second.Source || first.MethodText != second.MethodText ||
		first.PeriodText != second.PeriodText || first.Style != second.Style ||
		len(first.Subjects) != 1 || len(second.Subjects) != 1 || first.Subjects[0] == second.Subjects[0] {
		return
	}
	anchor := first.Anchor
	at := strings.Index(msg, anchor)
	if at < 0 {
		return
	}
	// 只有两个改写除人物称谓外完全相同，才有证据认为模型复制了同一个问题。
	normalizeQuestion := func(q, name string) string {
		return strings.NewReplacer(name, "", "老大", "", "老二", "", "姐姐", "", "妹妹", "", "（", "", "）", "", "(", "", ")", "", " ", "").Replace(q)
	}
	if normalizeQuestion(first.Question, first.Subjects[0]) != normalizeQuestion(second.Question, second.Subjects[0]) {
		return
	}
	clauses := strings.FieldsFunc(anchor, func(r rune) bool { return strings.ContainsRune("，,。！？!?；;\n", r) })
	if len(clauses) == 0 {
		return
	}
	question := strings.TrimSpace(clauses[len(clauses)-1])
	if (!strings.Contains(question, "她") && !strings.Contains(question, "他")) ||
		strings.Contains(question, "她们") || strings.Contains(question, "他们") ||
		strings.Contains(question, "她爸") || strings.Contains(question, "她妈") ||
		strings.Contains(question, "他爸") || strings.Contains(question, "他妈") ||
		strings.Contains(question, "分别") || strings.Contains(question, "都") || strings.Contains(question, "两人") ||
		strings.Contains(question, first.Subjects[0]) || strings.Contains(question, second.Subjects[0]) {
		return
	}
	questionAt := strings.LastIndex(anchor, question)
	prefix := msg[:at] + anchor[:questionAt]
	if !strings.Contains(prefix, first.Subjects[0]) || !strings.Contains(prefix, second.Subjects[0]) {
		return
	}
	candidates := []string{first.Subjects[0], second.Subjects[0]}
	first.Question = question
	first.Subjects = candidates
	d.Slots.TargetSubject = ""
	if selected, _ := intent.SubjectChoice(prefix, candidates); selected != "" {
		first.Subjects = []string{selected}
		d.Slots.TargetSubject = selected
	} else {
		d.NeedsClarification = true
	}
	d.AnswerParts = []contracts.AnswerPart{first}
}

// preserveAmbiguousCandidates 保留当前消息先列举两人、后用代词提问时的候选，交由执行层澄清。
func preserveAmbiguousCandidates(msg string, d *schemas.SupervisorDecision) {
	mergePronounSplit(msg, d)
	for i, p := range d.AnswerParts {
		if p.Kind != "reading" || (!strings.Contains(p.Anchor, "她") && !strings.Contains(p.Anchor, "他")) ||
			strings.Contains(p.Anchor, "她们") || strings.Contains(p.Anchor, "他们") ||
			strings.Contains(p.Anchor, "她爸") || strings.Contains(p.Anchor, "她妈") ||
			strings.Contains(p.Anchor, "他爸") || strings.Contains(p.Anchor, "他妈") {
			continue
		}
		index := strings.Index(msg, p.Anchor)
		if index < 0 {
			continue
		}
		prefix := msg[:index]
		var candidates []string
		// 优先使用模型从上下文识别的候选（包括姓名、昵称），每一个都必须出现在原文中。
		labels := p.Subjects
		if len(labels) < 2 {
			labels = subjectLabels
		}
		for _, label := range labels {
			if label != "" && strings.Contains(prefix, label) && !strings.Contains(p.Anchor, label) && !slices.Contains(candidates, label) {
				candidates = append(candidates, label)
			}
		}
		// 上位称谓可能包括多个孩子，不能作为单个候选，例如“两个女儿”。
		if slices.Contains(candidates, "姐姐") && slices.Contains(candidates, "妹妹") {
			candidates = slices.DeleteFunc(candidates, func(s string) bool { return s == "女儿" })
		}
		if slices.Contains(candidates, "哥哥") && slices.Contains(candidates, "弟弟") {
			candidates = slices.DeleteFunc(candidates, func(s string) bool { return s == "儿子" })
		}
		if len(candidates) < 2 {
			continue
		}
		if policy.IsConversationOnly(d.ConversationIntent) &&
			(d.ConversationIntent != "meta_help" || d.TaskIntent != "collect_profile" || !d.NeedsClarification) {
			continue
		}
		if label, _ := intent.SubjectChoice(prefix, candidates); label != "" {
			d.AnswerParts[i].Subjects = []string{label}
			d.AnswerParts[i].Question = p.Anchor
			d.Slots.TargetSubject = label
			if policy.IsConversationOnly(d.ConversationIntent) {
				d.ConversationIntent = "consult"
			}
			continue
		}
		d.AnswerParts[i].Subjects = candidates
		d.AnswerParts[i].Question = p.Anchor
		d.Slots.TargetSubject = ""
		d.NeedsClarification = true
		// 模型把具体咨询误当成资料帮助时，保留问题和候选，让执行层提出对象澄清。
		if policy.IsConversationOnly(d.ConversationIntent) {
			d.ConversationIntent = "consult"
		}
	}
}

// awaitingBirthClock 判断用户是否说这份生日的钟点还得问家人；遇到新话题就停止关联。
func awaitingBirthClock(afterDate string, profile map[string]any) bool {
	sentence, _, _ := strings.Cut(afterDate, "。")
	fields := strings.FieldsFunc(sentence, func(r rune) bool { return strings.ContainsRune("，,、 ", r) })
	for _, field := range fields {
		if field == "生" || field == "生的" || field == "出生" || field == "出生的" || field == profile["gender"] || field == profile["birthplace"] {
			continue
		}
		return birthClockToConfirm.MatchString(field)
	}
	return false
}

var birthClockToConfirm = regexp.MustCompile(`^(?:具体几点|出生时间|出生时辰)(?:我|还|要|得|再|去|需要|先)*(?:问|查|确认|核实)`)

// 更正出生钟点可只提供时刻。只认与出生时间直接相连的更正语和单一钟点，避免采入会面时间。
var correctedBirthClock = regexp.MustCompile(`(?:出生(?:时间|时辰)(?:更正为|改为|改成)|(?:几点出生|出生时间|出生时辰)(?:说错了?|记错了?|写错了?)[，,、]?(?:家人)?(?:确认|核实|正确时间|实际)(?:是|为)?)` + declarationClock + `(?:[。；;，,！？!?\s]|$)`)

// singleSubjectProfile 在单一明确对象和单份生日下，从整条消息回收有原文依据的资料。
func singleSubjectProfile(msg string, st *state.SessionState, parts []contracts.AnswerPart, slots schemas.DecisionSlots) map[string]any {
	if len(parts) != 1 || parts[0].Kind != "reading" || len(parts[0].Subjects) != 1 ||
		slots.TargetSubject == "" {
		return nil
	}
	label := parts[0].Subjects[0]
	self := func(s string) bool { return slices.Contains([]string{"我", "自己", "我自己", "本人"}, s) }
	sameSelf := self(label) && self(slots.TargetSubject)
	if label != slots.TargetSubject && !sameSelf || !strings.Contains(msg, label) && !(sameSelf && strings.Contains(msg, "我")) {
		return nil
	}
	labels := slices.Clone(subjectLabels)
	if st != nil {
		for _, subject := range st.Subjects {
			if subject.Display != "" && !slices.Contains(labels, subject.Display) {
				labels = append(labels, subject.Display)
			}
		}
	}
	for _, label := range labels {
		if label != slots.TargetSubject && !(sameSelf && self(label)) && strings.Contains(msg, label) {
			return nil
		}
	}
	// 只接收所选人物（或紧接着的代词、无主语资料）给出的生日，另一位尚未建档的人也不能串入。
	dates := explicitBirthDatePattern.FindAllStringIndex(msg, 2)
	if len(dates) == 0 && !intent.UnknownBirthHour(msg) {
		if matches := correctedBirthClock.FindAllStringIndex(msg, 2); len(matches) == 1 {
			// 确认被更正的时刻紧跟所选人物。“我妈妈的出生时间”不能仅凭前缀“我”更正本人。
			before := msg[:matches[0][0]]
			if at := strings.LastIndexAny(before, "。；;，,！？!?\n"); at >= 0 {
				_, size := utf8.DecodeRuneInString(before[at:])
				before = before[at+size:]
			}
			owner := strings.TrimSpace(before)
			owner = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(owner, "把"), "之前"), "的")
			if !(owner == label || sameSelf && self(owner) || owner == "" && st != nil && (st.Subject == label || sameSelf && self(st.Subject))) {
				return nil
			}
			clock := correctedBirthClock.FindStringSubmatch(msg[matches[0][0]:matches[0][1]])
			return declaredClockFields(clock[1], clock[2], clock[3], clock[4]+clock[5])
		}
	}
	if len(dates) != 1 {
		return nil
	}
	// 未署名的完整资料句只在同一条明确的单人本人咨询里采用，不给其他人的分题认领。
	if sameSelf {
		head, _, _ := strings.Cut(msg, "。")
		if owner, profile := birthStatement(head); owner == "" && profile != nil {
			return profile
		}
	}
	lead := msg[:dates[0][0]]
	if fields := strings.FieldsFunc(lead, func(r rune) bool { return strings.ContainsRune("，,。！？!?；;：:\n", r) }); len(fields) > 0 {
		lead = fields[len(fields)-1]
	}
	lead = strings.TrimSpace(lead)
	for _, owner := range []string{slots.TargetSubject, "她", "他"} {
		if rest, ok := strings.CutPrefix(lead, owner); ok {
			lead = strings.TrimSpace(rest)
			break
		}
	}
	if selected, _ := intent.SubjectChoice(lead, []string{slots.TargetSubject}); selected == "" && !slices.Contains([]string{"", "是", "生于", "出生于", "出生在", "的生日是", "生日", "出生日期"}, lead) {
		return nil
	}
	profile := routedProfile(msg)
	if _, birth := intent.SplitNatalQuestion(msg, profile); !birth {
		return nil
	}
	// 消息其他句子中的时刻可能是约会或事件，只有紧跟生日的时刻才当出生时辰。
	delete(profile, "hour")
	delete(profile, "minute")
	if _, stated := intent.BirthHourUncertainty(msg); stated {
		profile["hour"] = nil
		profile["minute"] = nil
	} else {
		tail := msg[dates[0][0]:]
		if end := strings.IndexAny(tail, "，,。！？!?；;\n"); end >= 0 {
			tail = tail[:end]
		}
		for key, value := range routedProfile(tail) {
			if key == "hour" || key == "minute" {
				profile[key] = value
			}
		}
	}
	// “女儿”等称谓不能作为性别字段，只有独立填写的性别才写入资料。
	delete(profile, "gender")
	if match := explicitGenderField.FindStringSubmatch(msg); len(match) == 2 {
		profile["gender"] = match[1]
	}
	// 地点可能在日期后的另一句。只接纳出现在原文的模型提取结果。
	delete(profile, "birthplace")
	if birthplace, ok := slots.Profile["birthplace"].(string); ok && birthplace != "" {
		place := regexp.QuoteMeta(birthplace)
		pattern := regexp.MustCompile(`(?:出生(?:地|在|于|是)?\s*[:：]?\s*` + place + `|` + place + `\s*出生|[男女]\s*[,，、\s]+` + place + `(?:$|[,，、。\s]))`)
		if pattern.MatchString(msg) {
			profile["birthplace"] = birthplace
		}
	}
	if slots.Profile["hour"] == nil && awaitingBirthClock(msg[dates[0][1]:], profile) {
		profile["hour"], profile["minute"] = nil, nil
	}
	return profile
}

// replacesAmbiguousPending 仅替换尚未交付的单个歧义问题，保留用户选人后的新问题。
func replacesAmbiguousPending(msg string, st *state.SessionState, parts []contracts.AnswerPart) bool {
	if st == nil || st.Pending == nil || len(st.Pending.Parts) != 1 || len(st.Pending.Waiting) != 1 ||
		st.Pending.Waiting[0] != 0 || len(st.Pending.Delivered) != 0 || len(parts) != 1 ||
		len(st.Pending.Parts[0].Subjects) < 2 || len(parts[0].Subjects) != 1 {
		return false
	}
	label := parts[0].Subjects[0]
	selected, _ := intent.SubjectChoice(msg, st.Pending.Parts[0].Subjects)
	if selected == "" || selected != label {
		return false
	}
	return st.Pending.Parts[0].PeriodText == parts[0].PeriodText
}

// pendingDetails 只在补充资料或明确指定待答对象时恢复原问题。
func pendingDetails(msg string, st *state.SessionState) (policy.ApprovedRoute, bool) {
	if st == nil || st.Pending == nil || len(st.Pending.Waiting) == 0 {
		return policy.ApprovedRoute{}, false
	}
	var candidates []string
	for _, idx := range st.Pending.Waiting {
		if idx >= 0 && idx < len(st.Pending.Parts) {
			for _, candidate := range st.Pending.Parts[idx].Subjects {
				if !slices.Contains(candidates, candidate) {
					candidates = append(candidates, candidate)
				}
			}
		}
	}
	if selected, onlyChoice := intent.SubjectChoice(msg, candidates); onlyChoice {
		return policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, ResumePending: true, PendingAction: "resume", Slots: schemas.DecisionSlots{TargetSubject: selected, Profile: declaredForSubject(st.Pending.Question, selected)}}, true
	}
	text := strings.TrimSpace(msg)
	if owner, profile := birthStatement(text); profile != nil && owner == "" && len(candidates) <= 1 {
		return policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, ResumePending: true, PendingAction: "resume", Slots: schemas.DecisionSlots{Profile: profile}}, true
	}
	label := ""
	for _, s := range st.Subjects {
		if s.Display != "" && strings.Contains(text, s.Display) {
			if label != "" {
				return policy.ApprovedRoute{}, false
			}
			label = s.Display
		}
	}
	// 新一轮列出的候选可能还没有创建人物资料，仍可接收单个候选回复。
	for _, candidate := range candidates {
		if candidate != "" && candidate != label && strings.Contains(text, candidate) {
			if label != "" {
				return policy.ApprovedRoute{}, false
			}
			label = candidate
		}
	}
	clean := text
	if label != "" {
		clean = strings.TrimSpace(strings.TrimPrefix(clean, label))
		clean = strings.TrimLeft(clean, "的，,：: ")
	}
	patch := routedProfile(clean)
	q, birth := intent.SplitNatalQuestion(clean, patch)
	pureHour := explicitWholeHour.FindString(clean) == clean || explicitBirthClockPattern.FindString(clean) == clean
	if !(birth && q == "" || len(patch) > 0 && pureHour || label != "" && clean == "") {
		return policy.ApprovedRoute{}, false
	}
	return policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, ResumePending: true, PendingAction: "resume", Slots: schemas.DecisionSlots{TargetSubject: label, Profile: patch}}, true
}

// ambiguousPronoun 在已有两位可能对象时保留用户原指代，防止路由模型私自选人。
func ambiguousPronoun(msg string, st *state.SessionState) string {
	if st == nil {
		return ""
	}
	people := 0
	for _, s := range st.Subjects {
		if s.Display == "自己" || s.Display == "我" || s.Display == "本人" {
			continue
		}
		if strings.Contains(msg, s.Display) {
			return ""
		}
		people++
	}
	if people < 2 {
		return ""
	}
	for _, word := range []string{"她", "他"} {
		if strings.Contains(msg, word) {
			return word
		}
	}
	return ""
}

// suspendScalarPeriod 使需要补资料的旧式年份问题保留原提问时间和具体对象。
func suspendScalarPeriod(r policy.ApprovedRoute, msg string, st *state.SessionState) policy.ApprovedRoute {
	if st == nil || (r.PrimaryDomain != "bazi" && r.PrimaryDomain != "ziwei") || r.Confidence < 0.6 || isUnsupportedConsultationCombination(msg) {
		return r
	}
	periods := intent.RequestedPeriod(msg).Years
	if len(periods) != 1 || st.ManagerContext.WaitingOn == "user_reply" || st.Pending != nil {
		return r
	}
	target := strings.TrimSpace(r.Slots.TargetSubject)
	view := st.Clone()
	p := contracts.AnswerPart{Kind: "reading", Anchor: msg, Source: "explicit", Question: msg, PeriodText: periods[0], MethodText: r.PrimaryDomain}
	if target != "" && strings.Contains(msg, target) {
		p.Subjects = []string{target}
		view.SetActiveSubject(target)
	}
	if routeProfileComplete(view, r.Slots.Profile) {
		return r
	}
	r.AnswerParts = []contracts.AnswerPart{p}
	r.PartProfiles = map[int]map[string]any{0: r.Slots.Profile}
	r.Gate.Admitted = true
	r.Gate.ExecutionMode = "assignments"
	return r
}

// repairAmbiguousDecision 只将可从原话重建的单个人物歧义改为待澄清问题。
func repairAmbiguousDecision(msg string, st *state.SessionState, d *schemas.SupervisorDecision) bool {
	if (st != nil && st.Pending != nil) || intent.ContainsBirthInfo(msg) || !d.NeedsClarification || len(d.AnswerParts) != 2 || contracts.ValidateAnswerParts(d.AnswerParts) != nil {
		return false
	}
	first, second := d.AnswerParts[0], d.AnswerParts[1]
	if first.Kind != "reading" || second.Kind != "reading" || len(first.Subjects) != 1 ||
		len(second.Subjects) != 1 || first.Subjects[0] == second.Subjects[0] ||
		first.MethodText != second.MethodText {
		return false
	}
	names := []string{first.Subjects[0], second.Subjects[0]}
	if names[0] == "" || names[1] == "" ||
		(!strings.Contains(d.ClarificationQuestion, names[0]+"还是"+names[1]) &&
			!strings.Contains(d.ClarificationQuestion, names[1]+"还是"+names[0])) {
		return false
	}
	parts := groundedPronounQuestion(msg, names, first.MethodText)
	if len(parts) == 0 {
		return false
	}
	d.AnswerParts = parts
	d.Slots.Profile = nil
	d.Slots.TargetSubject = ""
	d.PendingAction = ""
	return true
}

// 这类尾句只问如何提供资料，不是另一个待解读的主题。
var asksWhatToProvide = regexp.MustCompile(`^(?:我)?(?:需要|得|要)(?:先)?(?:告诉你|提供|补充)(?:什么|哪些)(?:呢|吗)?$`)

// groundedPronounQuestion 只在原文能还原一个单数问题时保留候选和相对年份。
func groundedPronounQuestion(msg string, names []string, method string) []contracts.AnswerPart {
	clauses := strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("，,。！？!?；;\n", r) })
	question := ""
	questionIndex := -1
	for i, clause := range clauses {
		if strings.ContainsAny(clause, "她他") {
			if question != "" || strings.Contains(clause, "她们") || strings.Contains(clause, "他们") ||
				strings.Contains(clause, "她爸") || strings.Contains(clause, "她妈") ||
				strings.Contains(clause, "他爸") || strings.Contains(clause, "他妈") {
				return nil
			}
			question, questionIndex = strings.TrimSpace(clause), i
		}
	}
	if question == "" || strings.ContainsAny(question, "和、") || strings.Contains(question, names[0]) || strings.Contains(question, names[1]) {
		return nil
	}
	for _, marker := range []string{"分别", "以及", "另外", "还想", "都", "两人"} {
		if strings.Contains(question, marker) {
			return nil
		}
	}
	pos := strings.Index(msg, question)
	if pos < 0 || strings.Contains(msg[pos+len(question):], question) {
		return nil
	}
	prefix := msg[:pos]
	if !strings.Contains(prefix, names[0]) || !strings.Contains(prefix, names[1]) ||
		strings.ContainsAny(prefix, "看问算查") {
		return nil
	}
	for _, tail := range clauses[questionIndex+1:] {
		if !strings.Contains(tail, "资料") && !strings.Contains(tail, "信息") && !asksWhatToProvide.MatchString(strings.TrimSpace(tail)) {
			return nil
		}
		if strings.ContainsAny(tail, "看算查") || strings.Contains(tail, "另外") {
			return nil
		}
	}
	if selected, _ := intent.SubjectChoice(prefix, names); selected != "" {
		return nil
	}
	if method != "" && !strings.Contains(question, method) {
		return nil
	}
	years := intent.RequestedPeriod(question).Years
	if len(years) > 1 {
		return nil
	}
	period := ""
	if len(years) == 1 {
		period = years[0]
	}
	return []contracts.AnswerPart{{
		Kind: "reading", Source: "explicit", Anchor: question, Question: question,
		Subjects: names, MethodText: method, PeriodText: period,
	}}
}

// namedFamilyMember 只取独立介绍句里的称谓和名字，不从模型的自由文本切割人名。
var namedFamilyMember = regexp.MustCompile(`^(?:我的|我家|我)?(老大|老二|老三|大女儿|小女儿|大儿子|小儿子|姐姐|妹妹|哥哥|弟弟)(?:名叫|叫)([\p{Han}A-Za-z·]{1,12})$`)

// 标量回退只重建代词直接修饰所问年份的本命问题；“她的同学明年……”的对象另有其人。
var pronounYear = regexp.MustCompile(`[她他](?:在|到|到了)?(?:今年|本年|明年|后年|去年|前年|[12][0-9]{3}年)`)

// declaredSubjectClarification 让已给出姓名的单数咨询先走已有的等选人流程。
// 即使模型输出标量或低置信度也只允许澄清，原有资料、复合问题和既有待答不在此重建。
func declaredSubjectClarification(msg string, st *state.SessionState, d schemas.SupervisorDecision) (policy.ApprovedRoute, bool) {
	if (st != nil && st.Pending != nil) || intent.ContainsBirthInfo(msg) || explicitBirthYear.MatchString(msg) ||
		(d.PrimaryDomain != "bazi" && d.PrimaryDomain != "ziwei") ||
		(d.ConversationIntent != "consult" && d.ConversationIntent != "clarify" && d.ConversationIntent != "meta_help") ||
		d.TaskIntent != "collect_profile" || len(d.AnswerParts) > 2 {
		return policy.ApprovedRoute{}, false
	}
	if len(d.AnswerParts) == 1 && d.AnswerParts[0].Kind != "reading" {
		return policy.ApprovedRoute{}, false
	}
	var roles, names []string
	for _, clause := range strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("，,。！？!?；;\n", r) }) {
		if m := namedFamilyMember.FindStringSubmatch(strings.TrimSpace(clause)); m != nil {
			if slices.Contains(roles, m[1]) || slices.Contains(names, m[2]) {
				return policy.ApprovedRoute{}, false
			}
			roles, names = append(roles, m[1]), append(names, m[2])
		}
	}
	if len(names) != 2 {
		return policy.ApprovedRoute{}, false
	}
	if len(d.AnswerParts) == 2 {
		// 模型即使把同一句“她明年……”重复分给两人，也必须先确认指代。
		a, b := d.AnswerParts[0], d.AnswerParts[1]
		if a.Kind != "reading" || b.Kind != "reading" || a.Anchor == "" || b.Anchor == "" ||
			a.PeriodText != b.PeriodText || a.MethodText != b.MethodText || len(a.Subjects) != 1 || len(b.Subjects) != 1 ||
			a.Subjects[0] == b.Subjects[0] || !slices.Contains(names, a.Subjects[0]) || !slices.Contains(names, b.Subjects[0]) {
			return policy.ApprovedRoute{}, false
		}
	}
	parts := groundedPronounQuestion(msg, names, "")
	if len(parts) == 0 {
		return policy.ApprovedRoute{}, false
	}
	part := &parts[0]
	if !pronounYear.MatchString(strings.Join(strings.Fields(part.Question), "")) || strings.Contains(part.Question, roles[0]) || strings.Contains(part.Question, roles[1]) ||
		intent.MentionsQimenMethod(msg) || len(natalMethodsForQuestion(msg, st, d.PrimaryDomain)) > 1 {
		return policy.ApprovedRoute{}, false
	}
	if len(d.AnswerParts) == 1 {
		part.Style = d.AnswerParts[0].Style
	}
	if m := natalMethodNames.FindString(msg); m != "" {
		methods := natalMethodsForQuestion(msg, st, d.PrimaryDomain)
		if !strings.Contains(part.Anchor, m) || !slices.Contains(methods, natalMethodID(m)) {
			return policy.ApprovedRoute{}, false
		}
		part.MethodText = m
	}
	// 只有明确介绍了两位称谓相反的亲属、且没有第三人时，代词本身才足以选人。
	// 这里仅解析指代；排盘所需性别仍由用户填写。
	reason := "subject_ambiguous"
	prefix, _, _ := strings.Cut(msg, part.Anchor)
	clauses := strings.FieldsFunc(prefix, func(r rune) bool { return strings.ContainsRune("，,。！？!?；;\n", r) })
	pronounFor := func(role string) string {
		switch role {
		case "姐姐", "妹妹", "大女儿", "小女儿":
			return "她"
		case "哥哥", "弟弟", "大儿子", "小儿子":
			return "他"
		}
		return ""
	}
	first, second := pronounFor(roles[0]), pronounFor(roles[1])
	if len(clauses) == 2 && first != "" && second != "" && first != second {
		for i, pronoun := range []string{first, second} {
			if strings.Contains(part.Question, pronoun) && !strings.Contains(part.Question, pronounFor(roles[1-i])) {
				part.Subjects = []string{names[i]}
				reason = "missing_profile"
			}
		}
	}
	return policy.ApprovedRoute{
		PrimaryDomain: d.PrimaryDomain, ConversationIntent: "consult", TaskIntent: "collect_profile", Confidence: d.Confidence,
		NeedsClarification: true, AnswerParts: parts, Gate: contracts.GateContract{Reason: reason, ExecutionMode: "clarify"},
	}, true
}
