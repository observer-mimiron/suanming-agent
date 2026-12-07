// Package application 包含八字用例层的确定性投影。
//
// 本文件负责图阶段摘要、模型输入视图和可复算事实投影；
// 不负责 Graph 拓扑、合同判定、恢复策略或最终答复渲染。
package application

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	bazidomain "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/domain"
)

// baziSubjectContext 保留 runtime 调用名，实际年龄授权类型由 domain 所有。
type baziSubjectContext = bazidomain.SubjectContext

// mapValue 从动态载荷读取嵌套对象，类型不符时返回 nil，避免投影阶段 panic。
func mapValue(src map[string]any, key string) map[string]any {
	if src == nil {
		return nil
	}
	value, ok := src[key]
	if !ok || value == nil {
		return nil
	}
	switch typed := value.(type) {
	case map[string]any:
		return typed
	default:
		return nil
	}
}

// buildEvidenceStageSummary 将证据阶段状态压缩为可展示的阶段摘要。
func buildEvidenceStageSummary(state baziCharterState) string {
	if len(state.EvidenceBundle.Citations) == 0 {
		return "证据规划已完成，但本轮未拿到可用古籍引文。"
	}
	topics := len(state.EvidenceBundle.TopicBuckets)
	classics := make([]string, 0, len(state.EvidenceBundle.Citations))
	for _, citation := range state.EvidenceBundle.Citations {
		if citation.Classic == "" || containsString(classics, citation.Classic) {
			continue
		}
		classics = append(classics, citation.Classic)
		if len(classics) >= 3 {
			break
		}
	}
	if topics == 0 {
		if len(classics) > 0 {
			return fmt.Sprintf("证据检索已完成，已整理 %d 组古籍依据，主证来自《%s》。", len(state.EvidenceBundle.Citations), strings.Join(classics, "》《"))
		}
		return fmt.Sprintf("证据检索已完成，已整理 %d 组古籍依据。", len(state.EvidenceBundle.Citations))
	}
	if len(classics) > 0 {
		return fmt.Sprintf("证据检索已完成，已为 %d 个判题主题整理 %d 组古籍依据，主证来自《%s》。", topics, len(state.EvidenceBundle.Citations), strings.Join(classics, "》《"))
	}
	return fmt.Sprintf("证据检索已完成，已为 %d 个判题主题整理 %d 组古籍依据。", topics, len(state.EvidenceBundle.Citations))
}

// buildStaticStageSummary 将静态综合结果压缩为阶段提示文本。
func buildStaticStageSummary(state baziCharterState) string {
	if isFactsOnlyStaticSynthesis(state.StaticSynthesis) {
		return "静态综合未通过，本轮只保留可复算命盘事实。"
	}
	if len(state.StaticSynthesis.ReasoningSteps) > 1 {
		return fmt.Sprintf("静态综合已完成：%s。调候锚点为%s。先看%s，再看%s。关键限制是%s。", state.StaticSynthesis.MainAxis, state.StaticSynthesis.TiaohouAnchor, state.StaticSynthesis.ReasoningSteps[0], state.StaticSynthesis.ReasoningSteps[1], state.StaticSynthesis.CounterEvidence)
	}
	if len(state.StaticSynthesis.ReasoningSteps) > 0 {
		return fmt.Sprintf("静态综合已完成：%s。调候锚点为%s。当前已落实关键推演：%s。关键限制是%s。", state.StaticSynthesis.MainAxis, state.StaticSynthesis.TiaohouAnchor, state.StaticSynthesis.ReasoningSteps[0], state.StaticSynthesis.CounterEvidence)
	}
	return fmt.Sprintf("静态综合已完成，命局主轴收敛为：%s。调候锚点为%s。当前限制为：%s。", state.StaticSynthesis.MainAxis, state.StaticSynthesis.TiaohouAnchor, state.StaticSynthesis.CounterEvidence)
}

// buildDynamicStageSummary 将动态综合结果压缩为阶段提示文本。
func buildDynamicStageSummary(state baziCharterState) string {
	if isFactsOnlyDynamicSynthesis(state.DynamicSynthesis) {
		return "动态综合未通过，本轮只保留已计算的大运与流年事实。"
	}
	if strings.TrimSpace(state.DynamicSynthesis.CurrentTrend) == "" {
		return "动态综合已完成。"
	}
	if strings.TrimSpace(state.DynamicSynthesis.LiunianFocus) != "" {
		return fmt.Sprintf("动态综合已完成：%s。当前判定为%s，流年焦点是%s。", state.DynamicSynthesis.CurrentTrend, state.DynamicSynthesis.WindowLevel, state.DynamicSynthesis.LiunianFocus)
	}
	if len(state.DynamicSynthesis.ReasoningSteps) > 1 {
		return fmt.Sprintf("动态综合已完成：%s。当前判定为%s。先看%s，再看%s。", state.DynamicSynthesis.CurrentTrend, state.DynamicSynthesis.WindowLevel, state.DynamicSynthesis.ReasoningSteps[0], state.DynamicSynthesis.ReasoningSteps[1])
	}
	if len(state.DynamicSynthesis.ReasoningSteps) > 0 {
		return fmt.Sprintf("动态综合已完成：%s。当前判定为%s，关键触发为%s。", state.DynamicSynthesis.CurrentTrend, state.DynamicSynthesis.WindowLevel, state.DynamicSynthesis.ReasoningSteps[0])
	}
	return fmt.Sprintf("动态综合已完成：%s。当前判定为%s。", state.DynamicSynthesis.CurrentTrend, state.DynamicSynthesis.WindowLevel)
}

// BuildStaticStageSummary exposes the user-safe static progress message.
func BuildStaticStageSummary(state bazidomain.CharterState) string {
	return buildStaticStageSummary(state)
}

// BuildDynamicStageSummary exposes the user-safe dynamic progress message.
func BuildDynamicStageSummary(state bazidomain.CharterState) string {
	return buildDynamicStageSummary(state)
}

// BuildEvidenceStageSummary exposes the user-safe evidence progress message.
func BuildEvidenceStageSummary(state bazidomain.CharterState) string {
	return buildEvidenceStageSummary(state)
}

// buildEvidenceBasePayload 生成证据规划器需要的确定性输入视图。
func buildEvidenceBasePayload(question string, chartFacts baziCharterInput) map[string]any {
	return map[string]any{
		"input": map[string]any{
			"core_chart":          buildCoreChartView(chartFacts),
			"dynamic_facts_ready": hasDynamicSystemFacts(chartFacts),
		},
		"question": question,
	}
}

// BuildEvidencePlannerPayload 提供证据规划器所需的窄事实和典籍范围，不暴露 SessionView 或检索结果。
func BuildEvidencePlannerPayload(question string, input bazidomain.CharterInput, plan bazidomain.AnalysisPlan) map[string]any {
	stage := plan.RetrievalStage
	if stage == "" {
		stage = "static"
	}
	payload := buildEvidenceBasePayload(question, input)
	payload["analysis_plan"] = plan
	payload["authority_sources"] = bazidomain.StageAuthoritySources(stage)
	if stage == "dynamic" {
		payloadInput := payload["input"].(map[string]any)
		payloadInput["dynamic_facts"] = buildDynamicFactsView(input)
	}
	return payload
}

// buildStaticSynthesisPayload 生成静态综合模型的最小结构化输入。
func buildStaticSynthesisPayload(state baziCharterState) map[string]any {
	return map[string]any{
		"input": map[string]any{
			"core_chart":      buildCoreChartView(state.Input),
			"fact_capsule":    buildBaziFactCapsulePromptView(state, false),
			"subject_context": buildBaziSubjectContext(state.Input),
		},
		"analysis_plan":    state.AnalysisPlan,
		"evidence_plan":    state.EvidencePlan,
		"evidence_bundle":  BuildEvidenceBundleView(state.EvidenceBundle, true),
		"evidence_quality": state.EvidenceQuality,
		"question":         state.Input.UserQuestion,
	}
}

// buildDynamicSynthesisPayload 生成动态综合模型的最小结构化输入。
func buildDynamicSynthesisPayload(state baziCharterState) map[string]any {
	natal, evidence := BuildNatalAssessmentAndEvidence(state)
	return map[string]any{
		"input": map[string]any{
			"core_chart":      buildCoreChartView(state.Input),
			"dynamic_facts":   buildDynamicFactsView(state.Input),
			"fact_capsule":    buildBaziFactCapsulePromptView(state, true),
			"subject_context": buildBaziSubjectContext(state.Input),
		},
		"analysis_plan":    state.AnalysisPlan,
		"evidence_bundle":  evidence,
		"evidence_quality": state.EvidenceQuality,
		"static_synthesis": natal,
		"question":         state.Input.UserQuestion,
	}
}

// BuildStaticSynthesisPayload exposes the static model input projection to the runtime adapter.
func BuildStaticSynthesisPayload(state bazidomain.CharterState) map[string]any {
	return buildStaticSynthesisPayload(state)
}

// BuildDynamicSynthesisPayload exposes the dynamic model input projection to the runtime adapter.
func BuildDynamicSynthesisPayload(state bazidomain.CharterState) map[string]any {
	return buildDynamicSynthesisPayload(state)
}

// BuildDynamicFactsView projects deterministic Dayun and Liunian facts for a model input.
func BuildDynamicFactsView(input bazidomain.CharterInput) map[string]any {
	return buildDynamicFactsView(input)
}

// BuildEvidenceBundleView 保留逐句出处、可选的主题关联、非引文片段及冲突，供模型核对。
func BuildEvidenceBundleView(bundle bazidomain.EvidenceBundle, includeTopics bool) map[string]any {
	view, _ := projectEvidence(bundle, includeTopics)
	return view
}

// buildBaziSubjectContext 把 runtime 命盘字段适配给 domain 年龄范围计算器；
// 它只限制解释范围，不修改命盘事实。
func buildBaziSubjectContext(input baziCharterInput) baziSubjectContext {
	calculated := bazidomain.BuildSubjectContext(bazidomain.SubjectContextInput{
		BirthYear:  yearPrefix(stringValue(input.BaziResult["birthday"])),
		TargetYear: intValue(input.Liunian["liunian_year"]),
	})
	return baziSubjectContext{
		BirthYear:             calculated.BirthYear,
		TargetYear:            calculated.TargetYear,
		Age:                   calculated.Age,
		AgeBand:               calculated.AgeBand,
		AllowedOutcomeDomains: append([]string{}, calculated.AllowedOutcomeDomains...),
	}
}

// yearPrefix 从标准时间字符串的前四位读取年份，异常输入返回零。
func yearPrefix(value string) int {
	value = strings.TrimSpace(value)
	if len(value) < 4 {
		return 0
	}
	var year int
	if _, err := fmt.Sscanf(value[:4], "%d", &year); err != nil {
		return 0
	}
	return year
}

// sourceQuote 标识指定书、章的逐字引文，同句在不同来源中分别保留。
type sourceQuote struct {
	Classic string `json:"classic"`
	Chapter string `json:"chapter,omitempty"`
	Quote   string `json:"quote,omitempty"`
}

// citedPassage 在一段原句上标出它实际支持的主题，同一章中的不同原句可支持不同主题。
type citedPassage struct {
	sourceQuote
	Topics []string `json:"topics,omitempty"`
}

// projectEvidence 保留全局引文的顺序，并把主题中额外出现的旧材料按稳定顺序追加。
func projectEvidence(bundle baziEvidenceBundle, includeTopics bool) (map[string]any, map[sourceQuote]int) {
	passages := make([]citedPassage, 0, len(bundle.Citations))
	positions := make(map[sourceQuote]int)
	add := func(citations []baziCitation, topic string) {
		for _, citation := range citations {
			quotes := citation.Quotes
			if len(quotes) == 0 {
				quotes = []string{""} // 只有出处时保留书章，不补造原句。
			}
			for _, quote := range quotes {
				key := sourceQuote{Classic: citation.Classic, Chapter: citation.Chapter, Quote: quote}
				pos, exists := positions[key]
				if !exists {
					pos = len(passages)
					positions[key] = pos
					passages = append(passages, citedPassage{sourceQuote: key})
				}
				if topic != "" && !slices.Contains(passages[pos].Topics, topic) {
					passages[pos].Topics = append(passages[pos].Topics, topic)
				}
			}
		}
	}
	add(bundle.Citations, "")
	if includeTopics {
		for _, topic := range slices.Sorted(maps.Keys(bundle.TopicBuckets)) {
			add(bundle.TopicBuckets[topic], topic)
		}
	}
	view := map[string]any{
		"stage":     bundle.Stage,
		"citations": passages,
	}
	if len(bundle.Background) > 0 {
		view["background_snippets_not_for_quotation"] = bundle.Background
	}
	if len(bundle.Conflicts) > 0 {
		view["conflicts"] = append([]string{}, bundle.Conflicts...)
	}
	return view, positions
}

// BuildNatalAssessmentAndEvidence 为岁运模型投影本命结论和当轮引文，保留本命独有来源。
// 只从发送给模型的副本去掉已收录原句，会话资产和最终报告继续使用原始结论。
func BuildNatalAssessmentAndEvidence(state bazidomain.CharterState) (bazidomain.StaticSynthesis, map[string]any) {
	view, positions := projectEvidence(state.EvidenceBundle, true)
	natal := state.StaticSynthesis
	if len(natal.Citations) == 0 {
		return natal, view
	}
	natal.Citations = make([]baziCitation, 0, len(state.StaticSynthesis.Citations))
	for _, citation := range state.StaticSynthesis.Citations {
		remaining := citation
		remaining.Quotes = nil
		for _, quote := range citation.Quotes {
			if _, shared := positions[sourceQuote{citation.Classic, citation.Chapter, quote}]; !shared {
				remaining.Quotes = append(remaining.Quotes, quote)
			}
		}
		_, sourceListed := positions[sourceQuote{citation.Classic, citation.Chapter, ""}]
		if len(remaining.Quotes) != 0 || len(citation.Quotes) == 0 && !sourceListed {
			natal.Citations = append(natal.Citations, remaining)
		}
	}
	return natal, view
}

// buildCoreChartView 只暴露模型所需的核心命盘和规则事实。
func buildCoreChartView(input baziCharterInput) map[string]any {
	return bazidomain.BuildCoreChartView(bazidomain.ChartViewInput{
		BaziResult:          input.BaziResult,
		Yongshen:            input.Yongshen,
		SelectedRuleProfile: input.RuleProfile,
	})
}

// baziTiaohouCoverage 报告证据覆盖，不报告可选 Go 规则表是否实现。
// 静态综合已经收到检索到的权威材料，写成 runtime_profile_disabled 会让模型误判调候证据缺失。
func baziTiaohouCoverage(quality baziEvidenceQuality) string {
	return bazidomain.TiaohouCoverage(quality.CoveredTopics, quality.MissingTopics)
}

// TiaohouCoverage exposes the compact evidence coverage trace value.
func TiaohouCoverage(quality bazidomain.EvidenceQuality) string { return baziTiaohouCoverage(quality) }

// isTiaohouImplementationPlaceholder 从领域事实视图中过滤工程状态占位文本，
// 让综合节点看到命盘事实和证据，而不是未来规则表尚未实现的过期提醒。
func isTiaohouImplementationPlaceholder(value any) bool {
	return bazidomain.IsTiaohouImplementationPlaceholder(value)
}

// buildDynamicFactsView 投影已由确定性工具计算的大运与流年事实。
func buildDynamicFactsView(input baziCharterInput) map[string]any {
	return bazidomain.BuildDynamicFactsView(bazidomain.ChartViewInput{
		Dayun: input.Dayun, Liunian: input.Liunian,
	})
}

// buildDayunFactsView 保留动态模型需要的大运目录和当前运绑定字段。
func buildDayunFactsView(dayun map[string]any) map[string]any {
	return bazidomain.BuildDayunFactsView(dayun)
}

// buildLiunianFactsView 保留动态模型需要的流年字段和当前大运引用。
func buildLiunianFactsView(liunian map[string]any) map[string]any {
	return bazidomain.BuildLiunianFactsView(liunian)
}

// extractMonthPillar 从不同解码形态的四柱数组中读取月柱。
func extractMonthPillar(raw any) map[string]any {
	return bazidomain.ExtractMonthPillar(raw)
}

// copyAnyMap 复制一层 map，避免投影视图修改原始事实容器。
func copyAnyMap(src map[string]any) map[string]any {
	return bazidomain.CopyAnyMap(src)
}
