// Package adapter 包含 Manager 拥有的八字证据阶段。
//
// 本文件负责受限多查询、一次补充检索、引用质量过滤和本轮证据归并；
// 不负责图拓扑、静态/动态合同校验或最终答复渲染。
package adapter

import (
	"context"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/mcp"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	baziapplication "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/application"
	bazidomain "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/domain"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

const (
	baziEvidenceInitialQueryBudget    = 2
	baziEvidenceSupplementQueryBudget = 1
	baziEvidenceQueryBudget           = baziEvidenceInitialQueryBudget + baziEvidenceSupplementQueryBudget
	baziEvidenceCitationBudget        = 2
)

// runBaziEvidenceStage 让独立规划器改写最多两条初检查询，并在可用检索无原文时允许一次补充查询。
// 古籍是可选证据，所有外部失败都归一为空 bundle。
func (e *Executor) runBaziEvidenceStage(ctx context.Context, view *specialists.SessionView, question string, chartFacts baziCharterInput, analysisPlan baziAnalysisPlan) (baziEvidencePlan, baziEvidenceBundle, baziEvidenceQuality) {
	plan, err := e.runBaziEvidencePlanner(ctx, view, question, chartFacts, analysisPlan)
	if err != nil {
		plan = defaultBaziEvidencePlan(question, analysisPlan, chartFacts)
	} else {
		plan = normalizeBaziEvidencePlan(plan, chartFacts, analysisPlan)
	}
	bundle := e.runControlledBaziRetrieval(ctx, plan, baziEvidenceInitialQueryBudget, baziEvidenceCitationBudget)
	quality := bazidomain.EvaluateEvidenceBundleQuality(plan, bundle)
	if shouldReflectOnBaziEvidence(plan, bundle) {
		supplement := buildEvidenceSupplementPlan(plan, bundle)
		remainingCitations := baziEvidenceCitationBudget - citationCount(bundle.Citations)
		if remainingCitations > 0 {
			bundle = mergeEvidenceBundles(bundle, e.runControlledBaziRetrieval(ctx, supplement, baziEvidenceSupplementQueryBudget, remainingCitations))
			quality = bazidomain.EvaluateEvidenceBundleQuality(plan, bundle)
		}
	}
	return plan, bundle, quality
}

// runBaziEvidencePlanner 让快速模型根据当前问题和确定性命盘事实选择紧凑、按典籍限定的证据查询。
func (e *Executor) runBaziEvidencePlanner(ctx context.Context, view *specialists.SessionView, question string, chartFacts baziCharterInput, analysisPlan baziAnalysisPlan) (baziEvidencePlan, error) {
	payload := baziapplication.BuildEvidencePlannerPayload(question, chartFacts, analysisPlan)
	return runBaziInnerAgentJSON[baziEvidencePlan](ctx, e.builder, baziEvidencePlannerConfig(), view, buildBaziCharterPrompt("证据规划", question, payload))
}

// defaultBaziEvidencePlan 在规划器不可用时保留可用检索，并维持相同的两条初检预算。
func defaultBaziEvidencePlan(question string, analysisPlan baziAnalysisPlan, chartFacts ...baziCharterInput) baziEvidencePlan {
	_ = question
	stage := analysisPlan.RetrievalStage
	if strings.TrimSpace(stage) == "" {
		stage = "static"
	}
	var input baziCharterInput
	if len(chartFacts) > 0 {
		input = chartFacts[0]
	}
	sources := bazidomain.StageAuthoritySources(stage)
	plan := baziEvidencePlan{
		NeedRetrieval:     true,
		AllowReflection:   true,
		Stage:             stage,
		RecommendedSource: append([]string{}, sources.Primary...),
	}
	if stage == "dynamic" {
		plan.EvidenceGaps = []string{"大运解释参考", "流年解释参考"}
		plan.QueryPackets = []baziQueryPacket{{Topic: "dayun", Query: "三命通会 大运 行运 岁运", PreferredSources: []string{"三命通会"}, SourceTier: "A"}, {Topic: "liunian", Query: "三命通会 流年 应期 太岁", PreferredSources: []string{"三命通会"}, SourceTier: "A"}}
		return plan
	}
	if dayMasterForEvidenceQuery(input) != "" && bazidomain.MonthBranchForEvidenceQuery(input) != "" {
		plan.EvidenceGaps = []string{"子平成格条件", "调候解释参考"}
		plan.QueryPackets = []baziQueryPacket{{Topic: "geju", Query: buildGejuEvidenceQuery(input), PreferredSources: []string{"子平真诠"}, SourceTier: "A"}, {Topic: "tiaohou", Query: buildTiaohouEvidenceQuery(input), PreferredSources: []string{"穷通宝鉴"}, SourceTier: "A"}}
		return plan
	}
	plan.EvidenceGaps = []string{"子平成格条件", "扶抑解释参考"}
	plan.QueryPackets = []baziQueryPacket{{Topic: "geju", Query: buildGejuEvidenceQuery(input), PreferredSources: []string{"子平真诠"}, SourceTier: "A"}, {Topic: "fuyi", Query: "滴天髓 扶抑 病药 制化", PreferredSources: []string{"滴天髓"}, SourceTier: "A"}}
	return plan
}

// buildGejuEvidenceQuery 把当前命盘的主格候选带入子平检索，查询条件而不是结论。
func buildGejuEvidenceQuery(input baziCharterInput) string {
	terms := []string{"子平真诠"}
	if candidate := strings.TrimSpace(stringValue(input.Yongshen["geju_candidate"])); candidate != "" {
		terms = append(terms, candidate)
	}
	if combination := strings.TrimSpace(stringValue(input.Yongshen["geju_combination"])); combination != "" {
		terms = append(terms, combination)
	}
	terms = append(terms, "月令 透干 通根 制化 成格条件")
	return strings.Join(terms, " ")
}

// normalizeBaziEvidencePlan 只接受规划器的受限初检查询；调用方对不合法计划回退为确定性查询。
func normalizeBaziEvidencePlan(plan baziEvidencePlan, chartFacts baziCharterInput, analysisPlan baziAnalysisPlan) baziEvidencePlan {
	if strings.TrimSpace(plan.Stage) == "" {
		plan.Stage = firstNonEmptyTrim(analysisPlan.RetrievalStage, "static")
	}
	if !plan.NeedRetrieval {
		plan.QueryPackets = nil
		return plan
	}
	packets := make([]baziQueryPacket, 0, baziEvidenceInitialQueryBudget)
	for _, packet := range plan.QueryPackets {
		packet.Topic = canonicalBaziEvidenceTopic(packet.Topic)
		packet.Query = strings.TrimSpace(packet.Query)
		if packet.Topic == "" || packet.Query == "" || len([]rune(packet.Query)) > 120 {
			continue
		}
		packets = append(packets, packet)
		if len(packets) == baziEvidenceInitialQueryBudget {
			break
		}
	}
	if len(packets) == 0 {
		return defaultBaziEvidencePlan("", analysisPlan, chartFacts)
	}
	plan.QueryPackets = packets
	plan.NeedRetrieval = true
	return plan
}

// canonicalBaziEvidenceTopic 统一规划器可能输出的中文主题名，保证检索 trace
// 与证据合同使用同一稳定键；主题仍只用于引文审计，不能成为裁断前置条件。
func canonicalBaziEvidenceTopic(topic string) string {
	topic = strings.TrimSpace(topic)
	for _, alias := range []struct {
		keyword   string
		canonical string
	}{
		{keyword: "格局", canonical: "geju"},
		{keyword: "调候", canonical: "tiaohou"},
		{keyword: "扶抑", canonical: "fuyi"},
		{keyword: "大运", canonical: "dayun"},
		{keyword: "流年", canonical: "liunian"},
	} {
		if strings.Contains(topic, alias.keyword) {
			return alias.canonical
		}
	}
	return topic
}

// buildTiaohouEvidenceQuery derives a concrete 穷通 query from the calculated
// day master and month branch. This makes evidence coverage deterministic across
// runs instead of depending on the planner to remember the exact chart terms.
func buildTiaohouEvidenceQuery(input baziCharterInput) string {
	terms := []string{"穷通宝鉴"}
	if day := dayMasterForEvidenceQuery(input); day != "" {
		terms = append(terms, day)
	}
	if month := bazidomain.MonthBranchForEvidenceQuery(input); month != "" {
		terms = append(terms, month+"月")
		if label := baziMonthBranchLabel(month); label != "" {
			terms = append(terms, label)
			if day := dayMasterForEvidenceQuery(input); day != "" {
				terms = append(terms, label+day)
			}
		}
		if day := dayMasterForEvidenceQuery(input); day != "" {
			terms = append(terms, month+"月"+day)
		}
	}
	terms = append(terms, "调候")
	if len(terms) <= 2 {
		terms = append(terms, "月令", "寒暖燥湿")
	}
	return strings.Join(terms, " ")
}

// baziMonthBranchLabel adds the traditional month name used by classics such
// as 穷通宝鉴, where 亥月 is usually indexed as 十月.
func baziMonthBranchLabel(branch string) string {
	switch strings.TrimSpace(branch) {
	case "寅":
		return "正月"
	case "卯":
		return "二月"
	case "辰":
		return "三月"
	case "巳":
		return "四月"
	case "午":
		return "五月"
	case "未":
		return "六月"
	case "申":
		return "七月"
	case "酉":
		return "八月"
	case "戌":
		return "九月"
	case "亥":
		return "十月"
	case "子":
		return "十一月"
	case "丑":
		return "十二月"
	default:
		return ""
	}
}

// dayMasterForEvidenceQuery 将日主事实转换为古籍检索使用的五行标签。
func dayMasterForEvidenceQuery(input baziCharterInput) string {
	day := firstNonEmptyTrim(stringValue(input.BaziResult["dayGan"]), stringValue(input.Yongshen["day_master"]))
	switch day {
	case "甲", "乙":
		return day + "木"
	case "丙", "丁":
		return day + "火"
	case "戊", "己":
		return day + "土"
	case "庚", "辛":
		return day + "金"
	case "壬", "癸":
		return day + "水"
	default:
		return strings.TrimSpace(day)
	}
}

// monthBranchForEvidenceQuery 从月柱或扶抑事实中读取月令地支。
func MonthBranchForEvidenceQuery(input baziCharterInput) string {
	if pillar := bazidomain.ExtractMonthPillar(input.BaziResult["pillars"]); len(pillar) > 0 {
		if branch := stringValue(pillar["branch"]); branch != "" {
			return branch
		}
	}
	return firstNonEmptyTrim(stringValue(input.Yongshen["month_branch"]), stringValue(input.Yongshen["month_zhi"]))
}

// runControlledBaziRetrieval 至多执行 budget 条查询并限制累计注入材料。工具错误只记录，
// 不作为领域失败返回，因为最终模型可以没有古籍材料时继续回答。
func (e *Executor) runControlledBaziRetrieval(ctx context.Context, plan baziEvidencePlan, budget, citationBudget int) baziEvidenceBundle {
	bundle := baziEvidenceBundle{
		Stage:                plan.Stage,
		TopicBuckets:         map[string][]baziCitation{},
		CriticalTopicBuckets: map[string][]baziCitation{},
	}
	if !plan.NeedRetrieval || len(plan.QueryPackets) == 0 || budget <= 0 || citationBudget <= 0 {
		return bundle
	}
	if e == nil || e.builder == nil || e.reg == nil {
		tracing.SetTraceAttributes(ctx, map[string]any{"bazi.evidence.degrade_reason": "registry_unavailable"})
		return bundle
	}

	if e.toolRunner == nil {
		e.toolRunner = tools.NewToolRunner(e.reg)
	}
	hits := make([][]baziCitation, min(len(plan.QueryPackets), budget))
	for index, packet := range plan.QueryPackets {
		if index == budget {
			break
		}
		retrievalSpan := tracing.SpanFromContext(ctx, "knowledge_search", tracing.KindRetriever)
		retrievalSpan.SetAttribute("query", packet.Query)
		retrievalSpan.SetAttribute("topic", packet.Topic)
		run := e.toolRunner.Run(ctx, tools.ToolRunRequest{
			ToolName:       "knowledge_search",
			Params:         map[string]any{"domain": "bazi", "query": packet.Query, "top_k": float64(2)},
			DecisionSource: "bazi_evidence",
		})
		if run.Status != tools.ToolRunStatusOK && run.Status != tools.ToolRunStatusFallback {
			if run.Error != nil {
				retrievalSpan.RecordError(run.Error)
			}
			retrievalSpan.SetAttribute("degrade_reason", "tool_error")
			retrievalSpan.End()
			bundle.DegradedTopics = mergeStrings(bundle.DegradedTopics, packet.Topic)
			continue
		}
		result := run.Data
		citations, background := passagesFromKnowledgeResult(result, packet)
		bundle.Background = mergeStrings(bundle.Background, background...)
		bundle.Background = bundle.Background[:min(len(bundle.Background), citationBudget)]
		degradeReason := knowledgeResultDegradeReason(result)
		if len(citations) == 0 && degradeReason == "" {
			degradeReason = "no_results"
			if len(background) > 0 {
				degradeReason = "no_verbatim_quote"
			}
		}
		retrievalSpan.SetAttribute("hits", len(citations))
		retrievalSpan.SetAttribute("degraded", knowledgeResultDegraded(result))
		retrievalSpan.SetAttribute("degrade_reason", degradeReason)
		retrievalSpan.End()
		if len(citations) == 0 {
			if knowledgeResultDegraded(result) {
				bundle.DegradedTopics = mergeStrings(bundle.DegradedTopics, packet.Topic)
			}
			continue
		}
		hits[index] = citations
	}
	selectPacketCitations(&bundle, plan.QueryPackets, hits, citationBudget)
	return bundle
}

// selectPacketCitations 先保留每个查询最相关的一条，再使用剩余额度。空查询不会占用名额。
func selectPacketCitations(bundle *baziEvidenceBundle, packets []baziQueryPacket, hits [][]baziCitation, budget int) {
	for rank := 0; ; rank++ {
		found := false
		for i, list := range hits {
			if rank >= len(list) {
				continue
			}
			found = true
			citation := list[rank]
			merged := mergeCitations(bundle.Citations, citation)
			if citationCount(merged) > budget {
				continue
			}
			bundle.Citations = merged
			packet := packets[i]
			bundle.TopicBuckets[packet.Topic] = mergeCitations(bundle.TopicBuckets[packet.Topic], citation)
			if strings.EqualFold(strings.TrimSpace(packet.SourceTier), "A") {
				bundle.CriticalTopicBuckets[packet.Topic] = mergeCitations(bundle.CriticalTopicBuckets[packet.Topic], citation)
			}
		}
		if !found {
			return
		}
	}
}

// citationCount 按实际引文计预算，同一章节可以有多条不同原句。
func citationCount(items []baziCitation) int {
	var count int
	for _, item := range items {
		count += len(item.Quotes)
	}
	return count
}

// shouldReflectOnBaziEvidence 只在初检可用但没有原文或存在声明冲突时允许补充查询。
// 传输失败已有安全降级，不能消耗补充预算进行重试。
func shouldReflectOnBaziEvidence(plan baziEvidencePlan, bundle baziEvidenceBundle) bool {
	return plan.AllowReflection && len(bundle.DegradedTopics) == 0 && (len(bundle.Citations) == 0 || len(bundle.Conflicts) >= 2)
}

// buildEvidenceSupplementPlan 不重跑规划器而扩展一个已规划主题；固定的一条查询是反思阶段的硬边界。
func buildEvidenceSupplementPlan(plan baziEvidencePlan, bundle baziEvidenceBundle) baziEvidencePlan {
	if !plan.AllowReflection || len(plan.QueryPackets) == 0 || len(bundle.DegradedTopics) > 0 {
		return baziEvidencePlan{}
	}
	packet := plan.QueryPackets[0]
	query := strings.TrimSpace(strings.Join(append(append([]string{}, packet.PreferredSources...), packet.Topic, "原文"), " "))
	if query == "" {
		return baziEvidencePlan{}
	}
	packet.Query = query
	return baziEvidencePlan{NeedRetrieval: true, Stage: plan.Stage, QueryPackets: []baziQueryPacket{packet}}
}

// knowledgeResultDegraded 判断工具是否已走服务故障降级。
func knowledgeResultDegraded(result any) bool {
	rm, ok := result.(map[string]any)
	if !ok {
		return false
	}
	degraded, _ := rm["fallback"].(bool)
	return degraded
}

// knowledgeResultDegradeReason 提取工具返回的安全失败分类。
func knowledgeResultDegradeReason(result any) string {
	rm, ok := result.(map[string]any)
	if !ok {
		return ""
	}
	reason, _ := rm["degrade_reason"].(string)
	return strings.TrimSpace(reason)
}

// passagesFromKnowledgeResult 区分可逐字核对的章节引文与只能辅助理解的旧检索片段。
func passagesFromKnowledgeResult(result any, packet baziQueryPacket) ([]baziCitation, []string) {
	rm, _ := result.(map[string]any)
	var out []baziCitation
	var background []string
	collect := func(p mcp.Passage) {
		book, chapter := p.ClassicalReference()
		if book == "" || chapter == "" {
			return
		}
		if quote := strings.TrimSpace(p.Quote); quote != "" {
			if !strings.Contains(quote, "权威级别") {
				out = mergeCitations(out, baziCitation{Classic: book, Chapter: chapter, Quotes: []string{quote}})
			}
		} else if content := strings.TrimSpace(p.Content); content != "" && !strings.Contains(content, "权威级别") {
			background = mergeStrings(background, "《"+book+"》〈"+chapter+"〉 "+content)
		}
	}
	switch passages := rm["passages"].(type) {
	case []mcp.Passage:
		for _, passage := range passages {
			collect(passage)
		}
	case []any:
		for _, raw := range passages {
			pm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			source, _ := pm["source"].(string)
			content, _ := pm["content"].(string)
			quote, _ := pm["quote"].(string)
			collect(mcp.Passage{Source: source, Content: content, Quote: quote})
		}
	}

	if preferred := filterPreferredCitations(out, packet.PreferredSources); len(preferred) > 0 {
		out = preferred
	}
	return limitCitationQuotes(out, 2), background
}

// limitCitationQuotes keeps optional evidence compact so retrieved material cannot
// crowd out deterministic chart facts in the synthesis prompt.
func limitCitationQuotes(items []baziCitation, limit int) []baziCitation {
	if limit <= 0 {
		return nil
	}
	var out []baziCitation
	for _, item := range items {
		if len(out) == limit {
			break
		}
		for _, quote := range item.Quotes {
			if len(out) == limit {
				break
			}
			out = append(out, baziCitation{Classic: item.Classic, Chapter: item.Chapter, Quotes: []string{quote}})
		}
	}
	return out
}

// filterPreferredCitations 优先保留查询计划声明的权威来源。
func filterPreferredCitations(items []baziCitation, preferredSources []string) []baziCitation {
	if len(items) == 0 || len(preferredSources) == 0 {
		return nil
	}
	var filtered []baziCitation
	for _, item := range items {
		if containsString(preferredSources, item.Classic) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// mergeCitations 按书名和章名归并，同书不同章节保留各自的引文。
func mergeCitations(base []baziCitation, adds ...baziCitation) []baziCitation {
	merged := append([]baziCitation{}, base...)
	for _, add := range adds {
		if strings.TrimSpace(add.Classic) == "" {
			continue
		}
		found := false
		for i := range merged {
			if merged[i].Classic != add.Classic || merged[i].Chapter != add.Chapter {
				continue
			}
			merged[i].Quotes = mergeStrings(merged[i].Quotes, add.Quotes...)
			found = true
			break
		}
		if !found {
			merged = append(merged, add)
		}
	}
	return merged
}

// mergeEvidenceBundles 合并受限初检与补充查询材料。
func mergeEvidenceBundles(base, add baziEvidenceBundle) baziEvidenceBundle {
	merged := baziEvidenceBundle{
		Stage:                firstNonEmptyTrim(base.Stage, add.Stage),
		TopicBuckets:         map[string][]baziCitation{},
		CriticalTopicBuckets: map[string][]baziCitation{},
		Citations:            mergeCitations(base.Citations, add.Citations...),
		Background:           mergeStrings(base.Background, add.Background...),
		Conflicts:            mergeStrings(base.Conflicts, add.Conflicts...),
		DegradedTopics:       mergeStrings(base.DegradedTopics, add.DegradedTopics...),
	}
	merged.Background = merged.Background[:min(len(merged.Background), baziEvidenceCitationBudget)]
	for _, bundle := range []baziEvidenceBundle{base, add} {
		for topic, citations := range bundle.TopicBuckets {
			merged.TopicBuckets[topic] = mergeCitations(merged.TopicBuckets[topic], citations...)
		}
		for topic, citations := range bundle.CriticalTopicBuckets {
			merged.CriticalTopicBuckets[topic] = mergeCitations(merged.CriticalTopicBuckets[topic], citations...)
		}
	}
	return merged
}

// mergeStrings 对字符串切片做去空、去重和稳定追加。
func mergeStrings(base []string, adds ...string) []string {
	merged := append([]string{}, base...)
	for _, add := range adds {
		add = strings.TrimSpace(add)
		if add == "" || containsString(merged, add) {
			continue
		}
		merged = append(merged, add)
	}
	return merged
}
