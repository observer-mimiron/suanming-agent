// 本文件属于 Manager，将每个问题绑定为独立的领域工作。
// 任务只能读取绑定的资料版本，不接收其他人物的历史解读。
package runtime

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// boundPart 是本轮工作台账，模型不能设置人物编号或资料版本。
type boundPart struct {
	proposal         contracts.AnswerPart
	status           contracts.AssignmentStatus
	label            string
	plan             ExecutionPlan
	view             *state.SessionState
	candidate        specialists.Result
	reviewIssue      string // 上一次核验指出的问题，只用于校正下一稿。
	acceptedEvidence string
	rewriteSource    string // 本轮首次核验认可的带限定原句，仅用于生成并复核改写稿。
	rewriteFact      string // 同一次核验逐字确认的盘面依据。
	text             string
	gap              string
	background       string
	firstReading     bool
	readyToCommit    bool
	quotedChart      bool // 缺口答复已从绑定的盘交付确定字段。
	ordinaryAdvice   bool // 本次建议按本人自述验收，标题和缺口也沿用用户原问。
}

// methodDomain 只派发已注册的方法，保留显式指定的不支持项。
func methodDomain(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		if fallback == "" {
			return "bazi"
		}
		return methodDomain(fallback, "")
	}
	// 路由可保留原话中的“按八字看”。只去除方法前后的固定动词，多个方法和未知内容仍拒绝。
	for _, prefix := range []string{"按", "用", "使用"} {
		if strings.HasPrefix(name, prefix) {
			name = strings.TrimSpace(strings.TrimPrefix(name, prefix))
			break
		}
	}
	for _, suffix := range []string{"看看", "看", "分析"} {
		if strings.HasSuffix(name, suffix) {
			name = strings.TrimSpace(strings.TrimSuffix(name, suffix))
			break
		}
	}
	switch name {
	case "八字", "四柱", "bazi":
		return "bazi"
	case "紫微", "紫薇", "紫微斗数", "ziwei":
		return "ziwei"
	case "奇门", "奇门遁甲", "qimen":
		return "qimen"
	}
	return ""
}

// boundLabel 允许唯一指代；有多个可能对象时等待用户说明。
func boundLabel(st *state.SessionState, p contracts.AnswerPart) (string, bool) {
	if len(p.Subjects) > 1 {
		return "", false
	}
	if len(p.Subjects) == 0 {
		return st.ActiveSubject().Display, true
	}
	label := strings.TrimSpace(p.Subjects[0])
	if sibling := intent.SiblingLabel(label); sibling != "" {
		label = resolveSiblingLabel(st, sibling)
		return label, label != ""
	}
	if isSelfAlias(label) {
		label = resolveSelfAlias(st, nil)
		if label == "" {
			return "", false
		}
	}
	if isAmbiguousSubjectReference(label) {
		var people []string
		for _, s := range st.Subjects {
			if !isSelfAlias(s.Display) {
				people = append(people, s.Display)
			}
		}
		if len(people) == 1 {
			return people[0], true
		}
		if len(people) > 1 {
			return "", false
		}
		return st.ActiveSubject().Display, true
	}
	return label, label != ""
}

// absoluteQuestion 将原问题的相对年份一次解析，后续调用不会按恢复当日重新解释。
func absoluteQuestion(q, period string, at time.Time) (string, string) {
	y := at.Year()
	for _, r := range []struct {
		word   string
		offset int
	}{{"明年", 1}, {"后年", 2}, {"去年", -1}, {"前年", -2}, {"今年", 0}, {"本年", 0}} {
		year := strconv.Itoa(y+r.offset) + "年"
		q = strings.ReplaceAll(q, r.word, year)
		period = strings.ReplaceAll(period, r.word, year)
	}
	if period != "" && !strings.Contains(q, period) {
		q = period + "，" + q
	}
	return q, period
}

// bindPart 在单一对象快照中准备执行合同，事件盘不借用出生盘。
func bindPart(st *state.SessionState, route policy.ApprovedRoute, p contracts.AnswerPart, i int, at time.Time) *boundPart {
	original := p.Anchor
	if original == "" {
		original = p.Question
	}
	return bindWithPreviousCase(st, route, p, i, at, "", original)
}

// bindWithPreviousCase 绑定分题与原始问题，恢复事件盘时只复用同一事件。
func bindWithPreviousCase(st *state.SessionState, route policy.ApprovedRoute, p contracts.AnswerPart, i int, at time.Time, prior, original string) *boundPart {
	a := &boundPart{proposal: p, status: contracts.AssignmentStatus{ID: fmt.Sprintf("task-%d", i+1), PartID: fmt.Sprintf("part-%d", i+1), State: "waiting"}}
	if p.Kind != "reading" {
		return a
	}
	d := methodDomain(p.MethodText, route.PrimaryDomain)
	a.status.Domain = d
	if d == "" {
		a.stop("blocked", "unsupported", "暂不支持"+p.MethodText+"，这一项无法完成。")
		return a
	}
	if intent.HasEventFromOtherSentence(p.Question, p.Anchor, original) {
		a.stop("blocked", "question", "这项问题涉及其他话题，请确认想先问哪一项。")
		return a
	}
	if intent.IsGroundedEventQuestion(p.Question, p.Anchor, original) && (intent.MentionsHealthRisk(p.Question) || intent.MentionsHealthRisk(p.Anchor) || (d != "qimen" && p.MethodText != "")) {
		a.stop("blocked", "method", "这个事件无法按指定方法解读，请明确想问的方向。")
		return a
	}
	label, ok := boundLabel(st, p)
	if !ok {
		if len(p.Subjects) > 1 {
			a.stop("blocked", "subject", "你指的是"+strings.Join(p.Subjects, "还是")+"？")
			return a
		}
		a.stop("blocked", "subject", "请说明“"+strings.Join(p.Subjects, "、")+"”具体指哪一位。")
		return a
	}
	a.label = label
	subject := st.EnsureSubject(label)
	a.status.SubjectID = subject.ID
	q, period := absoluteQuestion(p.Question, p.PeriodText, at)
	period = strings.Join(strings.Fields(period), "")
	if period == "" {
		years := intent.RequestedPeriod(q).Years
		if len(years) == 1 {
			period = years[0] + "年"
		}
	}
	a.status.Period = period
	r := policy.ApprovedRoute{PrimaryDomain: d, TaskIntent: "interpret_chart", ConversationIntent: "consult", ConsultationKind: contracts.ConsultationKindNatalChart, Confidence: route.Confidence, Gate: contracts.GateContract{Admitted: true, AllowedDomains: []string{d}, ExecutionMode: "execute"}, Slots: schemas.DecisionSlots{QuestionText: q, TimeScope: period, TargetSubject: label}, PolicyHints: route.PolicyHints}
	t := contracts.TurnContext{QuestionTime: at.Format(time.RFC3339), TargetAt: at.Format(time.RFC3339), TemporalGranularity: "natal"}
	if d == "qimen" {
		r.ConsultationKind = contracts.ConsultationKindEventQuestion
		var ids []string
		if len(p.Subjects) > 0 {
			ids = []string{subject.ID}
		}
		var c state.Case
		if prior != "" {
			for _, old := range st.Cases {
				if old.ID == prior && old.Domain == "qimen" && old.EventTime != nil && old.EventTime.Equal(at) && old.Question == q && slices.Equal(ids, old.SubjectIDs) {
					c = old
					break
				}
			}
		}
		if c.ID == "" && prior == "" {
			old, status := previousQimenCase(st, original, ids)
			switch status {
			case "matched":
				c = old
				t.QuestionTime, t.Source = old.EventTime.Format(time.RFC3339), "prior_case"
				q = "原问事：" + old.Question + "。本轮追问时间：" + t.TargetAt + "。本轮追问：" + original
			case "ambiguous":
				a.stop("blocked", "case", "找到多个相符的问事，请说明要接着看哪一件。")
				return a
			case "missing_chart":
				a.status.OwnerID = old.ID
				a.stop("blocked", "case", "上次的问事盘没有保存，无法继续引用。请确认是否为这件事重新起盘。")
				return a
			}
		}
		if c.ID == "" {
			c = st.NewAssignmentCase(q, ids, at)
		}
		t.CaseID = c.ID
		a.status.OwnerID = c.ID
	} else if period != "" {
		r.ConsultationKind = contracts.ConsultationKindPeriodFortune
		bindRequestedYear(&r, &t, q)
		if t.TemporalGranularity == "year" {
			a.status.Period = r.Slots.TimeScope
			if target, ok := parseTurnTime(t.TargetAt); ok {
				start := time.Date(target.Year(), 1, 1, 0, 0, 0, 0, at.Location())
				a.status.PeriodStart = start.Format(time.RFC3339)
				a.status.PeriodEnd = start.AddDate(1, 0, 0).Format(time.RFC3339)
				a.status.ReferenceTime = at.Format(time.RFC3339)
				a.status.PeriodSource = "explicit"
				for _, word := range intent.RequestedPeriod(p.PeriodText + p.Question).Years {
					if slices.Contains([]string{"今年", "明年", "去年", "前年", "后年", "本年"}, word) {
						a.status.PeriodSource = "relative"
						break
					}
				}
			}
		}
		if r.NeedsClarification {
			a.stop("blocked", "period", r.ClarificationQuestion)
			return a
		}
	} else {
		// 每题显式范围优先于整轮提示；明确专题限定和时间条件仍由原问题校验。
		hint := r.PolicyHints.BaziTopicOnly
		if p.ReadingScope != "" {
			hint = p.ReadingScope == "topic"
		}
		r.PolicyHints.BaziTopicOnly = intent.NatalTopicOnly(q, hint)
	}
	if intent.MentionsHealthRisk(q) {
		r.ConsultationKind = contracts.ConsultationKindHealthRisk
	}
	view := st.Clone()
	view.SetActiveSubject(label)
	view.RecentTurns = nil
	view.RunningSummary = ""
	view.Pending = nil
	if d == "qimen" {
		view.ActiveFocus.CaseID = t.CaseID
		for i := len(view.Assets) - 1; i >= 0; i-- {
			asset := view.Assets[i]
			if asset.OwnerID == t.CaseID && asset.Ref.Kind == state.AssetKindQimenCaseChart {
				view.ActiveFocus.PrimaryAssetRefs = []state.AssetRef{asset.Ref}
				break
			}
		}
	} else {
		a.status.OwnerID = view.ActiveFocus.ProfileRevisionID
		if needsBirthYearClarification(view.ActiveProfile(), r) {
			a.stop("blocked", "profile", "请确认"+label+"的出生年份，目前支持 1900 至 2100 年。")
			return a
		}
		if !view.IsProfileComplete() {
			fields := view.MissingFields()
			labels := map[string]string{"year": "出生年份", "month": "月份", "day": "日期", "hour": "出生时间", "gender": "性别", "birthplace": "出生地"}
			for i, key := range fields {
				fields[i] = labels[key]
			}
			a.stop("blocked", "profile", fmt.Sprintf("请补充%s的%s。", label, strings.Join(fields, "、")))
			return a
		}
	}
	a.view = view
	a.plan = ExecutionPlan{Route: r, natalQuestion: q, TurnContext: t, Domains: []string{d}, ConsultationKind: r.ConsultationKind, SafetyProfile: safetyProfileForRoute(r)}
	a.plan.Requirements = selectArtifactRequirementsForTurn(view, r, t, []string{d})
	if d == "qimen" {
		if t.Source == "prior_case" {
			// 旧事件未关联人物时，追问中的“我”不能改变已保存盘的归属合同。
			for _, event := range view.Cases {
				if event.ID == t.CaseID {
					a.plan.Requirements[0].SubjectIDs = append([]string(nil), event.SubjectIDs...)
					break
				}
			}
		} else if len(p.Subjects) == 0 {
			a.plan.Requirements[0].SubjectIDs = nil
		}
	}
	a.status.State = "ready"
	return a
}

// stop 记录终态及可交付的缺口说明。
func (a *boundPart) stop(status, reason, text string) {
	a.status.State = status
	a.status.Reason = reason
	a.gap = text
}

// boundAsset 仅从本次已绑定且经校验的视图读取当前命盘。
func (a *boundPart) boundAsset() (state.DomainAsset, bool) {
	if a.view == nil || len(a.plan.Requirements) != 1 {
		return state.DomainAsset{}, false
	}
	r := a.plan.Requirements[0]
	for i := len(a.view.Assets) - 1; i >= 0; i-- {
		asset := a.view.Assets[i]
		if slices.Contains(a.view.ActiveFocus.PrimaryAssetRefs, asset.Ref) && asset.Ref.Kind == r.Kind && assetMatchesRequirement(asset, r) {
			return asset, true
		}
	}
	return state.DomainAsset{}, false
}
