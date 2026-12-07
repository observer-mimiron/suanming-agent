// Package presentation 包含八字已验收结果的用户可见投影。
//
// 本文件负责生成完整报告的视角章节、总览和限制说明；
// 不改变上游主轴、格局、岁运或证据裁断，也不读取 runtime 状态。
package presentation

import (
	"regexp"
	"strings"
)

var classicalChapterHeadingPattern = regexp.MustCompile(`^[0-9一二三四五六七八九十百]+[、.．]\s*论`)
var classicalNatalExample = regexp.MustCompile(`([甲乙丙丁戊己庚辛壬癸])(?:日主?|[木火土金水])?\s*生[于於]?\s*([子丑寅卯辰巳午未申酉戌亥])月`)

// writeFinalOverview 在本命结论后分别展示成立依据和反证，避免有正面依据时丢掉判断条件。
func writeFinalOverview(b *strings.Builder, state FinalReplyInput) {
	writeHeading(b, "总览结论")

	writeSubheading(b, "本命总断")
	axis := buildOverviewAxisSummary(state)
	basis := state.StaticSynthesis.AxisConsistency
	counter := strings.TrimSpace(state.StaticSynthesis.CounterEvidence)
	if strings.Contains(axis, counter) || strings.Contains(basis, counter) {
		counter = ""
	}
	writeConclusion(b, axis)
	writeBullets(b, []string{
		labeledBullet("依据", basis),
		labeledBullet("判断限制", counter),
	})
}

// buildCombinedAssessmentConclusion 只并列本命、全程和当前判断，三层互不改写。
func buildCombinedAssessmentConclusion(state FinalReplyInput) string {
	if !state.AnalysisPlan.NeedLifetimeDayun {
		if state.DynamicSynthesis.FactsOnly {
			return "本命主轴已形成；当前岁运仅保留可复算事实，暂不纳入走势评价。"
		}
		trend := withoutAxisEcho(state, firstDisplayText(state.DynamicSynthesis.CurrentTrend, "当前岁运走势暂未形成稳定裁断。"), "当前岁运按已绑定事实说明承接与扰动。")
		return "本命主轴已形成；当前岁运走势：" + trend
	}
	lifetime := lifetimeTrajectorySummary(state.LifetimeSynthesis.Trajectory)
	if state.DynamicSynthesis.FactsOnly {
		return "本命主轴已形成；全程运路：" + lifetime + "；当前岁运仅保留可复算事实。"
	}
	trend := withoutAxisEcho(state, firstDisplayText(state.DynamicSynthesis.CurrentTrend, "当前岁运走势暂未形成稳定裁断。"), "当前岁运按已绑定事实说明承接与扰动。")
	return "本命主轴已形成；全程运路：" + lifetime + "；当前阶段：" + trend
}

// buildLifetimeDayunConclusion projects only the dedicated all-life DTO.

// buildLifetimeDayunConclusion projects only the dedicated all-life DTO.
func buildLifetimeDayunConclusion(state FinalReplyInput) string {
	lifetime := state.LifetimeSynthesis
	if !state.AnalysisPlan.NeedLifetimeDayun {
		return "本轮未请求全程大运综合。"
	}
	if lifetime.Status != "accepted" {
		return "全程运路暂缓判定，仅保留各步可复算事实。"
	}
	labels := map[string]string{"smooth_realization": "整体承接较顺", "volatile_realization": "起伏中有兑现", "realization_with_breaks": "可成亦有破损", "mostly_constrained": "受制阶段较多"}
	return firstDisplayText(lifetime.Summary, labels[lifetime.Trajectory], "全程运路暂未形成稳定裁断。")
}

// lifetimeTrajectorySummary is the compact full-life verdict used in the combined section.

// lifetimeTrajectorySummary is the compact full-life verdict used in the combined section.
func lifetimeTrajectorySummary(trajectory string) string {
	labels := map[string]string{"smooth_realization": "整体承接较顺", "volatile_realization": "起伏中有兑现", "realization_with_breaks": "可成亦有破损", "mostly_constrained": "受制阶段较多", "withheld": "暂缓判断"}
	return firstDisplayText(labels[trajectory], "暂缓判断")
}

// renderLifetimeDayunBullets keeps every period separate instead of letting current dynamic overwrite it.

// writeClassicalReferences 只展示可读的短引文，并过滤检索元数据与残句。
// 引文用于说明取法，不自动生成命理结论；宁缺毋滥，避免把检索卡片当古籍正文。
func writeClassicalReferences(b *strings.Builder, state FinalReplyInput) {
	lines := make([]string, 0, 2)
	seen := map[string]struct{}{}
	for _, citation := range state.EvidenceBundle.Citations {
		classic := strings.TrimSpace(citation.Classic)
		if classic == "" {
			continue
		}
		if !strings.HasPrefix(classic, "《") {
			classic = "《" + classic + "》"
		}
		if chapter := strings.TrimSpace(citation.Chapter); chapter != "" {
			classic += "〈" + chapter + "〉"
		}
		for _, quote := range filterNonEmpty(citation.Quotes) {
			quote = classicalQuoteForDisplay(state.Facts.DayMaster, state.Facts.MonthCommand, quote)
			if quote == "" {
				continue
			}
			line := "**" + classic + "**：" + quote
			if _, exists := seen[line]; exists {
				continue
			}
			seen[line] = struct{}{}
			lines = append(lines, line)
			break
		}
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return
	}
	writeSubheading(b, "古籍参照")
	writeBullets(b, lines)
}

// classicalQuoteForDisplay 过滤元数据、章节标题、残句和与命盘季节明确冲突的引文。
func classicalQuoteForDisplay(dayMaster, monthCommand, raw string) string {
	quote := strings.TrimSpace(raw)
	if quote == "" || len([]rune(quote)) < 4 || len([]rune(quote)) > 160 {
		return ""
	}
	if strings.ContainsAny(quote, "…>|") || strings.Contains(quote, "...") {
		return ""
	}
	for _, marker := range []string{"⭐", "清·", "民国·", "tags:", "tags：", "作者："} {
		if strings.Contains(quote, marker) {
			return ""
		}
	}
	if classicalChapterHeadingPattern.MatchString(quote) {
		return ""
	}
	if !seasonalQuoteMatchesChart(dayMaster, monthCommand, quote) {
		return ""
	}
	return quote
}

// seasonalQuoteMatchesChart 对照已知日主和月令过滤季节或盘例明确不符的引文。
// 这不是检索相关性判断，无法确定的通用取法仍保留展示。
func seasonalQuoteMatchesChart(dayMaster, monthCommand, quote string) bool {
	runes := []rune(strings.TrimSpace(dayMaster))
	stem := ""
	if len(runes) > 0 {
		element := map[rune]string{'甲': "木", '乙': "木", '丙': "火", '丁': "火", '戊': "土", '己': "土", '庚': "金", '辛': "金", '壬': "水", '癸': "水"}[runes[0]]
		if element != "" {
			stem = string(runes[0])
		}
		for _, candidate := range []string{"木", "火", "土", "金", "水"} {
			if element != "" && strings.Contains(quote, "冬月之"+candidate) && candidate != element {
				return false
			}
		}
	}
	if !seasonalQuoteMatchesMonthCommand(monthCommand, quote) {
		return false
	}
	// 一段引文可能同时比较两张盘；含有与已知资料相符的例子时仍保留整段原文。
	examples := classicalNatalExample.FindAllStringSubmatch(quote, -1)
	branch := strings.TrimSuffix(strings.TrimSpace(monthCommand), "月")
	knownMonth := len([]rune(branch)) == 1 && strings.Contains("子丑寅卯辰巳午未申酉戌亥", branch)
	for _, example := range examples {
		if (stem == "" || stem == example[1]) && (!knownMonth || branch == example[2]) {
			return true
		}
	}
	return len(examples) == 0
}

// seasonalQuoteMatchesMonthCommand 只校验引文明确声明的四季与月令是否冲突。
func seasonalQuoteMatchesMonthCommand(monthCommand, quote string) bool {
	monthCommand = strings.TrimSpace(monthCommand)
	if monthCommand == "" {
		return true
	}
	requiredBranches := ""
	switch {
	case strings.Contains(quote, "三春") || strings.Contains(quote, "春月") || strings.Contains(quote, "孟春") || strings.Contains(quote, "仲春") || strings.Contains(quote, "季春"):
		requiredBranches = "寅卯辰"
	case strings.Contains(quote, "三夏") || strings.Contains(quote, "夏月") || strings.Contains(quote, "孟夏") || strings.Contains(quote, "仲夏") || strings.Contains(quote, "季夏"):
		requiredBranches = "巳午未"
	case strings.Contains(quote, "三秋") || strings.Contains(quote, "秋月") || strings.Contains(quote, "孟秋") || strings.Contains(quote, "仲秋") || strings.Contains(quote, "季秋"):
		requiredBranches = "申酉戌"
	case strings.Contains(quote, "三冬") || strings.Contains(quote, "冬月") || strings.Contains(quote, "孟冬") || strings.Contains(quote, "仲冬") || strings.Contains(quote, "季冬"):
		requiredBranches = "亥子丑"
	}
	if requiredBranches == "" {
		return true
	}
	return strings.ContainsAny(monthCommand, requiredBranches)
}

// buildPresentationPatternConclusion 展示格局取用结论及其确定性依据。
func buildPresentationPatternConclusion(state FinalReplyInput) string {
	name := strings.TrimSpace(state.StaticSynthesis.PatternName)
	route := strings.TrimSpace(state.StaticSynthesis.PatternRoute)
	evaluation := strings.TrimSpace(state.StaticSynthesis.PatternEvaluation)
	if evaluation == "暂不定评" && route != "" {
		return "月令取格候选：" + name + "\n待比较的路线：" + route + "\n格局成败还不能确定。"
	}
	if name != "" && route != "" && evaluation != "" {
		return "主格：" + name + "\n成局路线：" + route + "\n子平定性：" + evaluation
	}
	pattern := strings.TrimSpace(state.StaticSynthesis.PatternOutcome)
	if pattern == "" {
		pattern = "格局取用与总览主轴一致。"
	}
	return withoutAxisEcho(state, pattern, "格局取用与总览主轴一致。")
}

// buildPresentationCandidateAxis 保留兼容入口，当前不再根据层次状态改写主轴。
func buildPresentationCandidateAxis(state FinalReplyInput) string {
	return ""
}

// buildUseGodSummary combines only strength and seasonal lenses. Pattern text
// belongs to the overview and must not create a second main-axis rendering.
func buildUseGodSummary(state FinalReplyInput) string {
	parts := []string{}
	if verdict := strings.TrimSpace(state.StaticSynthesis.Usage.Fuyi); verdict != "" {
		parts = append(parts, conciseDisplayText(verdict, 96))
	}
	if usage := strings.TrimSpace(state.StaticSynthesis.Usage.Tiaohou); usage != "" {
		parts = append(parts, conciseDisplayText(usage, 96))
	}
	if len(parts) == 0 {
		return ""
	}
	for i := range parts {
		parts[i] = strings.TrimRight(strings.TrimSpace(parts[i]), "。；")
	}
	return strings.Join(parts, "；") + "。"
}

func ruleProfileLabel(state FinalReplyInput) string {
	if label := strings.TrimSpace(state.StaticSynthesis.RuleProfile); label != "" {
		return label
	}
	if label := strings.TrimSpace(state.Facts.RuleProfileID); label != "" {
		return label
	}
	return "本轮未启用专门规则裁断；检索材料只作依据，不直接生成规则结论"
}

func buildOverviewConclusion(state FinalReplyInput) string {
	if strings.TrimSpace(state.StaticSynthesis.MainAxis) != "" {
		return "先看本命主轴与限制，再说明岁运部分的承接。"
	}
	return conciseDisplayText(state.StaticSynthesis.ReasoningSummary, 160)
}

func buildProfilePracticalAdvice(state FinalReplyInput) string {
	if state.Facts.SubjectAgeBand == "infant" || state.Facts.SubjectAgeBand == "child" {
		return "只按结构观察成长节奏，不把命理信号转成成人现实领域判断。"
	}
	return ""
}

// isAxisEcho detects only the same full sentence or a direct containment; it
// deliberately does not judge whether two different Chinese explanations agree.

// isAxisEcho detects only the same full sentence or a direct containment; it
// deliberately does not judge whether two different Chinese explanations agree.
func isAxisEcho(axis, candidate string) bool {
	axis = displayFingerprint(axis)
	candidate = displayFingerprint(candidate)
	if axis == "" || candidate == "" {
		return false
	}
	return axis == candidate || strings.Contains(axis, candidate) || strings.Contains(candidate, axis)
}

// withoutAxisEcho replaces an exact repeated axis sentence with the local
// section's narrower purpose. It never chooses a new axis or interpretation.

// withoutAxisEcho replaces an exact repeated axis sentence with the local
// section's narrower purpose. It never chooses a new axis or interpretation.
func withoutAxisEcho(state FinalReplyInput, text, fallback string) string {
	if isAxisEcho(state.StaticSynthesis.MainAxis, text) {
		return fallback
	}
	return text
}

// displayFingerprint normalizes presentation punctuation for exact-echo control.

// displayFingerprint normalizes presentation punctuation for exact-echo control.
func displayFingerprint(text string) string {
	replacer := strings.NewReplacer(" ", "", "\t", "", "\n", "", "，", "", "。", "", "；", "", "：", "", ",", "", ".", "", ";", "", ":", "")
	return replacer.Replace(strings.TrimSpace(text))
}

func buildOverviewAxisSummary(state FinalReplyInput) string {
	return firstDisplayText(conciseDisplayText(state.StaticSynthesis.MainAxis, 140), "本轮未形成主轴裁断")
}

func buildStrengthConclusion(state FinalReplyInput) string {
	switch state.Facts.Strength {
	case "偏弱":
		return "按扶抑法，先看印星能否生身，再看比劫能否助身。"
	case "偏强":
		return "按扶抑法，先看食伤能否泄身、财星能否耗身，再看官杀能否制约日主。"
	case "中和附近":
		return "按此处的扶抑规则，双方受力接近，先把食伤泄身列为候选，再看财星能否承接。"
	default:
		return "尚缺完整受力判断，扶抑取用待定。"
	}
}

// buildTiaohouConclusion 优先展示已通过合同的调候 anchor，再处理证据边界提示。

// buildTiaohouConclusion 优先展示已通过合同的调候 anchor，再处理证据边界提示。
func buildPresentationTiaohouConclusion(state FinalReplyInput) string {
	if text := strings.TrimSpace(state.StaticSynthesis.TiaohouAnchor); text != "" {
		return conciseDisplayText(text, 120)
	}
	if text := strings.TrimSpace(state.StaticSynthesis.TiaohouConstraint); text != "" {
		return conciseDisplayText(text, 120)
	}
	return ""
}

// buildPatternEvidence projects deterministic pattern prerequisites instead
// of replaying the model's free-text pattern verdict in a second section.

// buildPatternEvidence projects deterministic pattern prerequisites instead
// of replaying the model's free-text pattern verdict in a second section.
func buildPresentationPatternEvidence(state FinalReplyInput) string {
	if explanation := strings.TrimSpace(state.StaticSynthesis.PatternOutcome); explanation != "" {
		return explanation
	}
	parts := []string{}
	if state.Facts.MonthCommand != "" {
		parts = append(parts, "月令为"+state.Facts.MonthCommand+"，取格须与透干、通根、承接和反证同看")
	}
	if state.Facts.OfficialHidden && !state.Facts.OfficialVisible {
		parts = append(parts, "官星藏支未透")
	}
	if len(parts) == 0 {
		return "已按月令、透干、通根、承接和反证核对。"
	}
	return strings.Join(uniqueText(parts), "；") + "。"
}

func buildDayunConclusion(state FinalReplyInput) string {
	role := renderCurrentPeriodRealization(state.DynamicSynthesis.CurrentPeriodRealization)
	if text := strings.TrimSpace(state.DynamicSynthesis.CurrentTrend); text != "" {
		text = withoutAxisEcho(state, conciseDisplayText(text, 100), "当前大运只按已绑定事实说明对本命结构的承接。")
		if role != "" {
			return "当前大运承接：" + role + "；" + text
		}
		return text
	}
	if periods := renderedDayunPeriods(state); len(periods) > 0 {
		return periodHeadline(periods[0])
	}
	return ""
}

func buildLiunianConclusion(state FinalReplyInput) string {
	if text := strings.TrimSpace(state.DynamicSynthesis.LiunianFocus); text != "" {
		return withoutAxisEcho(state, conciseDisplayText(text, 120), "流年只按当前岁运关系说明结构触发。")
	}
	if level := strings.TrimSpace(renderWindowLevel(state.DynamicSynthesis.WindowLevel)); level != "" {
		return "这一年更像" + level + "。"
	}
	return ""
}

func buildRealizationText(state FinalReplyInput) string {
	if state.DynamicSynthesis.FactsOnly {
		return "动态裁断受授权边界限制，本轮不作岁运趋势裁断。"
	}
	role := renderCurrentPeriodRealization(state.DynamicSynthesis.CurrentPeriodRealization)
	trend := withoutAxisEcho(state, firstDisplayText(state.DynamicSynthesis.CurrentTrend, "本轮未形成岁运兑现裁断。"), "当前大运只按已绑定事实说明对本命结构的承接。")
	if role == "" {
		return trend
	}
	return "当前大运承接：" + role + "；" + trend
}

// buildFactsOnlyDayunConclusion explains a dynamic fallback as a scope boundary,
// not as an internal model failure. The facts still come from deterministic tools.

func buildTopicConstraintText(state FinalReplyInput) string {
	parts := []string{buildPresentationLimitationText(state)}
	if text := strings.TrimSpace(state.DynamicSynthesis.CurrentTrend); text != "" {
		parts = append(parts, text)
	}
	if len(state.DynamicSynthesis.ConsistencyFlags) > 0 {
		parts = append(parts, strings.Join(filterNonEmpty(state.DynamicSynthesis.ConsistencyFlags), "；"))
	}
	return strings.Join(filterNonEmpty(parts), " ")
}

func buildDynamicConstraintText(state FinalReplyInput) string {
	parts := make([]string, 0, 4)
	if len(state.DynamicSynthesis.ConsistencyFlags) > 0 {
		parts = append(parts, strings.Join(filterNonEmpty(state.DynamicSynthesis.ConsistencyFlags), "；"))
	}
	if len(state.DynamicSynthesis.Risks) > 0 {
		parts = append(parts, joinOrDefault(state.DynamicSynthesis.Risks, "风险仍需保守看待。"))
	}
	if len(parts) == 0 {
		return buildPresentationLimitationText(state)
	}
	return strings.Join(uniqueText(parts), " ")
}

func buildPresentationLimitationText(state FinalReplyInput) string {
	parts := make([]string, 0, 4)
	if text := strings.TrimSpace(state.StaticSynthesis.CounterEvidence); text != "" {
		if !isAxisEcho(state.StaticSynthesis.MainAxis, text) {
			parts = append(parts, conciseDisplayText(text, 120))
		}
	}
	if len(parts) == 0 {
		return "本轮未形成反证或限制。"
	}
	return joinOrDefault(parts, "本轮未形成反证或限制。")
}

func renderWindowLevel(level string) string {
	switch strings.TrimSpace(level) {
	case "窗口年":
		return "窗口年"
	case "扰动年":
		return "扰动年"
	case "转折年":
		return "转折年"
	case "承压年":
		return "承压年"
	default:
		return strings.TrimSpace(level)
	}
}

// renderCurrentPeriodRealization turns the dynamic enum into the separate
// current-dayun role is shown beside, never inside, the natal base result.

// renderCurrentPeriodRealization turns the dynamic enum into the separate
// current-dayun role shown beside, never inside, the natal base result.
func renderCurrentPeriodRealization(value string) string {
	return map[string]string{
		"repair":   "修复",
		"assist":   "助成",
		"maintain": "维持",
		"disturb":  "扰动",
		"suppress": "压制",
	}[strings.TrimSpace(value)]
}
