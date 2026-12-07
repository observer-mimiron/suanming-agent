// 本文件属于 Manager 的回合入口，将路由建议编成单个执行图并交付最终结果。
// 会话写入和流式消息只从主控提交，领域工作线程只返回候选。
package runtime

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/compose"
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

// TurnTimeout 是一次聊天从路由到交付共用的最长执行时间。
const TurnTimeout = 5 * time.Minute

// restoreDelivered 拒绝已裁剪、重复、错人或过期资料版本的历史引用。
func restoreDelivered(s *state.SessionState, a *boundPart, ref state.DeliveredPart) bool {
	if _, ok := a.boundAsset(); !ok {
		return false
	}
	if a.status.OwnerID == "" || a.status.OwnerID != ref.OwnerID {
		return false
	}
	matches := 0
	var text string
	for _, turn := range s.RecentTurns {
		if turn.Role == "assistant" && (ref.Timestamp == "" || ref.Timestamp == turn.Timestamp) && state.ReplyDigest(turn.Content) == ref.Digest {
			matches++
			text = turn.Content
		}
	}
	r := []rune(text)
	if matches != 1 || ref.Start < 0 || ref.End > len(r) || ref.Start >= ref.End {
		return false
	}
	a.text = string(r[ref.Start:ref.End])
	a.status.State = "succeeded"
	a.acceptedEvidence = a.text
	return true
}

// pendingSubjectSelected 只允许用户明说的人物消除待答项的指代歧义；模型猜中的候选不能直接绑定资料。
func pendingSubjectSelected(candidates []string, named, msg string) bool {
	if named == "" || isAmbiguousSubjectReference(named) || !strings.Contains(msg, named) {
		return false
	}
	if len(candidates) <= 1 {
		return len(candidates) == 0 || isAmbiguousSubjectReference(candidates[0])
	}
	selected, _ := intent.SubjectChoice(msg, candidates)
	return selected == named
}

// 只补入能识别为本人动作或感受的近邻原话。未知句式留在原问里，避免把“我表妹……”当作本人经历。
var firsthandAction = regexp.MustCompile(`^我(?:自己|本人)?(?:最近|近期|以前|现在|刚刚|刚|经常|已经|正在|第一次|总是)*(?:负责|接手|带领|带新|带团|在做|做研发|琢磨|担任|入职|离职|加班|失眠|睡不着|觉得自己|感到|忍不住)`)

// 无主语续句只接纳自指的动作或主观感受，具名第三人的后续经历不能随首句归入。
var firsthandContinuation = regexp.MustCompile(`^(?:(?:工作|做事|遇事|平时)?(?:总是?|常常|经常|有时)?(?:忍不住自己|习惯自己)|(?:脑子里?|心里|心情|情绪)(?:总是?|很|有些|有点)?(?:乱|紧张|焦虑|烦躁))`)

// sharedReadingContext 保留归属已确认的本人背景，并为同题多方法传递全局表达要求。
func sharedReadingContext(parts []contracts.AnswerPart, message, questionText string) (string, string) {
	if len(parts) == 0 || parts[0].Kind != "reading" ||
		len(parts[0].Subjects) != 1 || !isSelfAlias(parts[0].Subjects[0]) {
		return "", ""
	}
	if len(parts) > 1 && (parts[len(parts)-1].Kind != "synthesis" ||
		len(parts[len(parts)-1].DependsOn) != len(parts)-1) {
		return "", ""
	}
	index := strings.Index(message, parts[0].Anchor)
	const boundaries = "。！？!?；;\n"
	sentenceStart, sentence := 0, ""
	if index >= 0 && parts[0].Anchor != "" {
		// 锚点可以同时引用“本人处境。问题”。将后一问定位为问题，前一句仍须通过下方的归属核对。
		anchor := strings.TrimRight(parts[0].Anchor, boundaries+" ")
		if at := strings.LastIndexAny(anchor, boundaries); at >= 0 {
			_, size := utf8.DecodeRuneInString(anchor[at:])
			index += at + size
		}
		if at := strings.LastIndexAny(message[:index], boundaries); at >= 0 {
			_, size := utf8.DecodeRuneInString(message[at:])
			sentenceStart = at + size
		}
		sentence = message[sentenceStart:]
		if end := strings.IndexAny(sentence, boundaries); end >= 0 {
			rest := sentence[end:]
			sentence = sentence[:end]
			// 路由有时把整句本人自述当作提问锚点。紧接着确有本人问题时，
			// 按后一句定位，前一句仍须经过下方完整的归属与逐字校验。
			if anchor == strings.TrimSpace(sentence) && firsthandAction.MatchString(anchor) && strings.HasPrefix(rest, "。") {
				next := rest[len("。"):]
				if at := strings.IndexAny(next, boundaries); at >= 0 {
					next = next[:at]
				}
				if intent.HasFirstPersonAction(next) {
					index = sentenceStart + end + len("。")
					sentenceStart, sentence = index, next
				}
			}
		}
	}
	for i, part := range parts[:len(parts)-1] {
		if part.Kind != "reading" || !slices.Contains(parts[len(parts)-1].DependsOn, i) || !slices.Equal(part.Subjects, parts[0].Subjects) {
			return "", ""
		}
		if part.Anchor != parts[0].Anchor {
			// 一项连同上句背景一起引用、另一项只引用问题时，两段原文必须结束于同一问句。
			anchor := strings.TrimRight(part.Anchor, boundaries+" ")
			start := strings.Index(message, anchor)
			end := start + len(anchor)
			if anchor == "" || start < 0 || end <= sentenceStart || end > sentenceStart+len(sentence) {
				return "", ""
			}
		}
	}
	style := ""
	if len(parts) > 1 {
		style = strings.TrimSpace(parts[len(parts)-1].Style)
	}
	if style != "" {
		global := false
		for _, clause := range strings.FieldsFunc(message, func(r rune) bool { return strings.ContainsRune("。！？!?；;\n", r) }) {
			clause = strings.TrimSpace(clause)
			if rest, ok := strings.CutPrefix(clause, style); ok && slices.Contains([]string{"", "就行", "就好", "即可", "吧"}, strings.TrimSpace(rest)) {
				global = true
			}
		}
		if !global {
			style = ""
		}
	}
	if len(parts) > 1 && style == "" {
		for _, clause := range strings.FieldsFunc(message, func(r rune) bool { return strings.ContainsRune(boundaries, r) }) {
			switch strings.TrimSpace(clause) {
			case "说人话", "说人话就行", "说人话就好":
				style = "说人话"
			case "不要只写术语":
				style = "不要只写术语"
			}
		}
	}
	if index <= 0 {
		return "", style
	}
	prefix := strings.TrimSpace(message[:sentenceStart])
	if strings.HasSuffix(prefix, "？") || strings.HasSuffix(prefix, "?") {
		return "", style
	}
	prefix = strings.TrimRight(prefix, "。！!；;\n ")
	clauses := strings.FieldsFunc(prefix, func(r rune) bool { return strings.ContainsRune("。！？!?；;\n", r) })
	if len(clauses) == 0 {
		return "", style
	}
	prefix = strings.TrimSpace(clauses[len(clauses)-1])
	// 共同活动可以按双方的原话引用。第三人的个人习惯不补入本人的问题。
	joint := strings.FieldsFunc(prefix, func(r rune) bool { return r == '，' || r == ',' })
	if len(joint) > 0 && questionText != "" && strings.Contains(sentence, "我") && sharedActivity.MatchString(joint[0]) {
		if len(joint) == 2 && jointChoiceContext.MatchString(joint[1]) {
			return prefix, style
		}
		return joint[0], style
	}
	// 无法确认叙述者归属的背景不发送，避免把其他人的经历归到咨询者名下。
	if !firsthandAction.MatchString(prefix) || strings.ContainsAny(prefix, "？?他她") || intent.ContainsBirthInfo(prefix) || len([]rune(prefix)) > 300 {
		return "", style
	}
	// 逗号后可能换主语。只附上明确续说本人动作或感受的分句，其他续句不参与补充。
	for _, continuation := range strings.FieldsFunc(prefix, func(r rune) bool { return r == '，' || r == ',' })[1:] {
		c := strings.TrimSpace(continuation)
		if !firsthandAction.MatchString(c) && !firsthandContinuation.MatchString(c) {
			return "", style
		}
	}
	// 与原话逐字对应的语义摘要共同支持这一背景；待续回合不能拿补充资料充当原问题。
	background := strings.TrimSpace(strings.TrimPrefix(prefix, "我"))
	normalizedBackground := strings.Join(strings.Fields(background), "")
	normalizedQuestion := strings.Join(strings.Fields(questionText), "")
	if normalizedBackground == "" || normalizedQuestion == "" || (!strings.Contains(normalizedQuestion, normalizedBackground) && !intent.HasFirstPersonAction(sentence)) {
		return "", style
	}
	for _, other := range []string{"妹妹", "姐姐", "哥哥", "弟弟", "女儿", "儿子", "孩子", "父母", "妈妈", "爸爸", "丈夫", "妻子", "家人", "朋友", "同事", "下属", "领导", "同学", "老师", "老板", "男友", "女友"} {
		if strings.Contains(prefix, other) {
			return "", style
		}
	}
	return prefix, style
}

// pairedHabitContext 从同句并列、各自有显式主语的习惯陈述中提取各人的原话。
func pairedHabitContext(parts []contracts.AnswerPart, msg string) map[string]string {
	if len(parts) != 2 || !strings.Contains(msg, "分别") {
		return nil
	}
	owners := make([]string, 0, 2)
	for _, p := range parts {
		if p.Kind != "reading" || len(p.Subjects) != 1 || p.Subjects[0] == "" || isAmbiguousSubjectReference(p.Subjects[0]) {
			return nil
		}
		owner := p.Subjects[0]
		if isSelfAlias(owner) {
			owner = "我"
		}
		if slices.Contains(owners, owner) {
			return nil
		}
		owners = append(owners, owner)
	}
	var found map[string]string
	for _, s := range strings.FieldsFunc(msg, func(r rune) bool { return strings.ContainsRune("。；;！？!?\n", r) }) {
		clauses := strings.FieldsFunc(s, func(r rune) bool { return r == '，' || r == ',' })
		if len(clauses) != 2 {
			continue
		}
		pair := make(map[string]string, 2)
		for _, clause := range clauses {
			c := strings.TrimSpace(clause)
			for _, owner := range owners {
				predicate, ok := strings.CutPrefix(c, owner)
				if ok && habitualActivity.MatchString(predicate) {
					pair[owner] = c
				}
			}
		}
		if len(pair) == 2 {
			if found != nil {
				return nil
			}
			found = pair
		}
	}
	return found
}

// 主语之后须直接描述动作；“我表妹开会总是……”不能被识别为本人的习惯。
var habitualActivity = regexp.MustCompile(`^(?:写|做|开会|沟通|工作|学习|练习|准备|整理|安排|处理|遇到|出门|上班|总是|经常|常常|习惯).{0,28}(?:总|经常|常常|习惯|容易|反复|忍不住|拖到|忘记).{1,30}$`)

// prepareAssignedTurn 在启动 worker 前把资料绑定到人物；不共享切换后的活动对象。
func prepareAssignedTurn(st *state.SessionState, r policy.ApprovedRoute, msg string, now time.Time) *assignmentTurn {
	parts := contracts.CloneAnswerParts(r.AnswerParts)
	pending := st.Pending
	t := &assignmentTurn{question: msg, askedAt: now, resumed: r.ResumePending && pending != nil}
	if t.resumed {
		parts = contracts.CloneAnswerParts(pending.Parts)
		// 旧首问保留了“简短初读”的合成问题，恢复时按原始请求完成完整解读。
		if pending.FirstReading && len(parts) == 1 {
			parts[0].Question = "完整分析八字"
		}
		t.question = pending.Question
		t.askedAt = pending.AskedAt
		named := strings.TrimSpace(r.Slots.TargetSubject)
		var targets []string
		for _, idx := range pending.Waiting {
			if idx < 0 || idx >= len(parts) {
				continue
			}
			p := &parts[idx]
			if pendingSubjectSelected(p.Subjects, named, msg) {
				p.Subjects = []string{named}
			}
			label, ok := boundLabel(st, *p)
			if ok && !slices.Contains(targets, label) {
				targets = append(targets, label)
			}
		}
		if sibling := intent.SiblingLabel(named); sibling != "" {
			named = resolveSiblingLabel(st, sibling)
			if named == "" {
				targets = nil
			}
		}
		if len(r.Slots.Profile) > 0 {
			if len(targets) == 1 && (named == "" || named == targets[0] || isAmbiguousSubjectReference(named)) {
				st.MergeSubjectProfile(targets[0], r.Slots.Profile)
			} else if slices.Contains(targets, named) && strings.Contains(msg, named) {
				st.MergeSubjectProfile(named, r.Slots.Profile)
			}
		}
	} else {
		for i, p := range parts {
			if p.Kind != "reading" {
				continue
			}
			if patch := r.PartProfiles[i]; len(patch) > 0 {
				label, ok := boundLabel(st, p)
				if ok {
					st.MergeSubjectProfile(label, patch)
				}
			}
		}
	}
	questionText := r.Slots.QuestionText
	if t.resumed {
		questionText = ""
	}
	background, style := sharedReadingContext(parts, t.question, questionText)
	personBackground := pairedHabitContext(parts, t.question)
	// 路由提示描述整轮；多项不同问题不能将其中一项专题范围强加给其他项。
	readingQuestion := ""
	for _, p := range parts {
		if p.Kind != "reading" {
			continue
		}
		if readingQuestion != "" && readingQuestion != p.Question {
			r.PolicyHints.BaziTopicOnly = false
			break
		}
		readingQuestion = p.Question
	}
	n := 0
	for i, p := range parts {
		// 旧单题决策只有整轮提示；补资料后不重跑路由，须随该题保存语义范围。
		if p.Kind == "reading" && p.ReadingScope == "" && methodDomain(p.MethodText, r.PrimaryDomain) == "bazi" && intent.NatalTopicOnly(p.Question, r.PolicyHints.BaziTopicOnly) {
			p.ReadingScope = "topic"
			parts[i].ReadingScope = p.ReadingScope
		}
		if i < len(parts)-1 && p.Kind == "reading" && p.Style == "" {
			p.Style = style
			parts[i].Style = style
		}
		var owner string
		if t.resumed {
			for _, ref := range pending.Delivered {
				if ref.Index == i {
					owner = ref.OwnerID
					break
				}
			}
		}
		a := bindWithPreviousCase(st, r, p, i, t.askedAt, owner, t.question)
		if p.Kind == "reading" {
			a.background = background
			if len(p.Subjects) == 1 && personBackground != nil {
				owner := p.Subjects[0]
				if isSelfAlias(owner) {
					owner = "我"
				}
				if quote := personBackground[owner]; quote != "" && !strings.Contains(p.Question, quote) {
					a.background = quote
				}
			}
		}
		a.firstReading = r.FirstReading || (t.resumed && pending.FirstReading)
		if t.resumed {
			for _, ref := range pending.Delivered {
				if ref.Index == i && restoreDelivered(st, a, ref) {
					break
				}
			}
		}
		if a.status.State == "ready" {
			n++
			if n > 6 {
				a.stop("blocked", "budget", "本轮最多处理六项，这一项尚未执行。")
			}
		}
		if p.Kind == "rephrase" {
			a.status.State = "checking"
			for k := len(st.RecentTurns) - 1; k >= 0; k-- {
				if st.RecentTurns[k].Role == "assistant" {
					a.candidate.Summary = st.RecentTurns[k].Content
					break
				}
			}
			if a.candidate.Summary == "" {
				a.stop("blocked", "history", "请把希望简化的那段回答发给我。")
			}
		}
		t.parts = append(t.parts, a)
	}
	return t
}

// runAssignments 复用同一个 Eino 图调度和收口，使用入口已经捕获的本轮时间。
func (e *Executor) runAssignments(ctx context.Context, sink EventSink, st *state.SessionState, r policy.ApprovedRoute, msg string, turn contracts.TurnContext) (string, string, error) {
	if r.PendingAction == "cancel" {
		st.Pending = nil
		return emitAssignedReply(ctx, sink, "conversation", "已取消上次待补充的问题。")
	}
	if r.PendingAction == "replace" {
		st.Pending = nil
	}
	if r.ResumePending && (st.Pending == nil || st.Pending.Version != 1 || st.Pending.AskedAt.IsZero() || contracts.ValidateAnswerParts(st.Pending.Parts) != nil) {
		return emitAssignedReply(ctx, sink, "clarification", "请重新说明想继续的问题和对象。")
	}
	if !r.ResumePending {
		if err := contracts.ValidateAnswerParts(r.AnswerParts); err != nil {
			return "", "", err
		}
	}
	at, _ := parseTurnTime(turn.QuestionTime)
	staged := st.Clone()
	t := prepareAssignedTurn(staged, r, msg, at)
	for _, a := range t.parts {
		tracing.BindLocalTask(ctx, a.status, a.proposal.Kind, a.proposal.Question, a.label)
	}
	if r.NeedsClarification && !t.resumed {
		hasMissing := false
		for _, a := range t.parts {
			if a.status.State == "blocked" {
				hasMissing = true
				break
			}
		}
		if !hasMissing {
			q := r.ClarificationQuestion
			if strings.TrimSpace(q) == "" {
				q = "请说明这次希望解答的具体问题。"
			}
			return emitAssignedReply(ctx, sink, "clarification", q)
		}
	}
	if st.Pending != nil && !t.resumed && r.PendingAction != "replace" {
		for _, a := range t.parts {
			if a.status.Reason == "profile" || a.status.Reason == "subject" {
				return emitAssignedReply(ctx, sink, "clarification", "上一个问题还在等补充资料。请说明要继续上一个问题，还是换成这次的问题。")
			}
		}
	}
	*st = *staged
	// 聊天入口已开始计时，排队和专家执行共用剩余时间。独立调用也须有截止时间。
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > TurnTimeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, TurnTimeout)
		defer cancel()
		deadline, _ = ctx.Deadline()
	}
	reserve := min(time.Until(deadline)/5, 10*time.Second)
	workerCtx, stop := context.WithDeadline(ctx, deadline.Add(-reserve))
	defer stop()
	t.workerCtx = workerCtx
	init := &orchestrationInit{assignments: t, Session: st, Route: r, Plan: ExecutionPlan{Route: r, TurnContext: turn}, UserMessage: msg}
	ctx = withOrchestrationInit(ctx, init)
	ctx = withOrchestrationRuntime(ctx, &orchestrationRuntime{Executor: e})
	ctx, _ = withOrchestrationResult(ctx)
	if _, err := e.orchestrationGraph.Invoke(ctx, msg, compose.WithRuntimeMaxSteps(48)); err != nil {
		return "agent_error", "", err
	}
	if err := ctx.Err(); err != nil {
		return "agent_error", "", err
	}
	return t.deliver(ctx, e, sink, st, r, turn)
}

// emitAssignedReply 只在文本成功交给调用方后允许其记录待续问题。
func emitAssignedReply(ctx context.Context, sink EventSink, kind, text string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return kind, "", err
	}
	err := emitEventWithTrace(ctx, sink, Event{Type: "text", Data: map[string]any{"content": text}}, nil)
	return kind, text, err
}

// deliver 按用户顺序交付通过核验的部分；缺口正文实际引用的本命盘可独立保存，未核实的解读不会入库。
func (t *assignmentTurn) deliver(ctx context.Context, e *Executor, sink EventSink, st *state.SessionState, r policy.ApprovedRoute, turn contracts.TurnContext) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "agent_error", "", err
	}
	var sections []string
	var locators []state.DeliveredPart
	var waiting []int
	offset := 0
	kind := "agent_reading"
	var charts []struct {
		domain string
		asset  state.DomainAsset
		part   *boundPart
	}
	snap := contracts.ExecutionSnapshot{ConsultationKind: r.ConsultationKind, ConversationIntent: r.ConversationIntent, TurnContext: turn, PrimaryDomain: r.PrimaryDomain, Gate: r.Gate, TaskIntent: r.TaskIntent}
	next := st.Clone()
	// 先核验最终文本。缺口正文如果已经交付真实盘面字段，持久化其依据，使下轮能按同一资料版本读回。
	t.finalizeDeliveryParts(ctx, e)
	for _, a := range t.parts {
		quotedOnly := a.quotedChart && a.status.State == "partial"
		if !quotedOnly && (!a.readyToCommit || a.status.State != "succeeded") {
			continue
		}
		asset, ok := a.boundAsset()
		if ok {
			_, ok = next.CommitAssignmentChart(asset)
		}
		if !ok {
			a.stop("failed", "owner", "资料已更新，这一项无法核实。")
			a.text = ""
			continue
		}
		if quotedOnly {
			if a.status.Domain == "qimen" {
				charts = append(charts, struct {
					domain string
					asset  state.DomainAsset
					part   *boundPart
				}{a.status.Domain, asset, a})
			}
			continue
		}
		charts = append(charts, struct {
			domain string
			asset  state.DomainAsset
			part   *boundPart
		}{a.status.Domain, asset, a})
	}
	for i, a := range t.parts {
		for _, j := range a.proposal.DependsOn {
			if !a.ordinaryAdvice && a.status.State == "succeeded" && t.parts[j].status.State != "succeeded" {
				a.stop("blocked", "dependency", "综合所需的依据未通过核验。")
				a.text = ""
			}
		}
		body := a.text
		verified := a.status.State == "succeeded" && body != ""
		if !verified {
			body = a.gap
			if body == "" {
				body = "此项缺少足够依据，暂时无法回答。"
			}
		}
		if a.status.Reason == "subject" || a.status.Reason == "profile" {
			waiting = append(waiting, i)
		}
		heading := ""
		if len(t.parts) > 1 {
			heading = a.proposal.Question
			if a.ordinaryAdvice {
				heading = a.proposal.Anchor
			}
			if a.proposal.Kind == "reading" {
				var scope []string
				for _, v := range []string{a.label, a.status.Period, a.proposal.MethodText} {
					if v != "" && !strings.Contains(heading, v) {
						scope = append(scope, v)
					}
				}
				if len(scope) > 0 {
					heading = strings.Join(scope, " · ") + " · " + heading
				}
			}
			heading += "\n"
		}
		if len(sections) > 0 {
			offset += 2
		}
		start := offset + len([]rune(heading))
		offset = start + len([]rune(body))
		sections = append(sections, heading+body)
		if verified && a.proposal.Kind == "reading" {
			locators = append(locators, state.DeliveredPart{Index: i, Start: start, End: offset, OwnerID: a.status.OwnerID})
		}
		a.status.Coverage = "unknown"
		a.status.Delivery = "gap"
		if verified {
			a.status.Coverage = "covered"
			a.status.Delivery = a.proposal.Kind
			if a.proposal.Kind == "reading" {
				a.status.Delivery = "direct"
			}
		} else if a.quotedChart && a.status.State == "partial" {
			tracing.RecordTaskStep(tracing.LocalTaskContext(ctx, a.status.ID, a.status.Attempt), tracing.TaskStep{Stage: "delivery", Result: "facts"}, time.Time{})
		} else if a.status.State == "blocked" || a.status.State == "failed" {
			a.status.Coverage = "missing"
		}
		snap.Assignments = append(snap.Assignments, a.status)
	}
	text := strings.Join(sections, "\n\n")
	if ok, _ := outputBoundaryGuard(text); !ok {
		return emitAssignedReply(ctx, sink, "guardrail_blocked", "这次解读未通过最终核验，请重新提问。")
	}
	if len(waiting) > 0 && len(locators) == 0 {
		kind = "clarification"
	}
	for _, c := range charts {
		if kind == "clarification" || c.part.status.State != "succeeded" && !(c.domain == "qimen" && c.part.status.State == "partial" && c.part.quotedChart) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return "agent_error", "", err
		}
		payload, _ := json.Marshal(c.asset.Payload)
		tool := map[string]string{"bazi": "bazi_calc", "ziwei": "ziwei_calc", "qimen": "qimen_dunjia"}[c.domain]
		if sink != nil {
			emitChartFromToolResult(withChartOwner(ctx, c.asset), sink, tool, string(payload))
		}
	}
	kind, text, err := emitAssignedReply(ctx, sink, kind, text)
	if err != nil {
		return kind, "", err
	}
	*st = *next
	if len(waiting) > 0 {
		for i := range locators {
			locators[i].Digest = state.ReplyDigest(text)
		}
		p := &state.PendingRequest{FirstReading: len(t.parts) == 1 && t.parts[0].firstReading, Version: 1, Question: t.question, AskedAt: t.askedAt, Waiting: waiting, Delivered: locators}
		for _, a := range t.parts {
			part := a.proposal
			if part.Kind == "reading" && part.MethodText == "" {
				part.MethodText = a.status.Domain
			}
			if a.label != "" && (a.status.Domain != "qimen" || len(part.Subjects) > 0) {
				part.Subjects = []string{a.label}
			}
			p.Parts = append(p.Parts, part)
		}
		st.Pending = p
	} else if t.resumed {
		st.Pending = nil
	}
	st.Execution = snap
	tracing.SetLocalExecutionSnapshot(tracing.TraceFromContext(ctx), snap)
	focus := st.Subject
	if len(t.parts) > 0 {
		if len(t.parts) == 1 {
			r.Slots.QuestionText = t.parts[0].proposal.Question
		} else {
			r.Slots.QuestionText = t.question
		}
		st.LastUserQuestion = r.Slots.QuestionText
	}
	updateRoutingSnapshot(st, r)
	st.Subject = focus
	return kind, text, nil
}
