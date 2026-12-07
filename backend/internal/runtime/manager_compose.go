// Package runtime 包含 Manager 所有的执行主链。
//
// 本文件负责跨 specialist 结果的最终合成；
// 不负责路由、资产预填充、Graph 调度或传输层事件。
package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

// ComposeFinalReply 根据用户问题和 specialist 结果组合最终回复。
func (m *Manager) ComposeFinalReply(ctx context.Context, userMessage string, result specialists.Result) string {
	dynamicFacts := dynamicFactsFromResult(result.DomainContextPatch)
	roleAware := false
	if outcomes, ok := executionOutcomesFromResult(result); ok {
		roleAware = len(outcomes) > 1
		if roleAware && containsAnyText([]string{userMessage}, []string{"比较", "对照", "不同", "一致", "共同", "分歧", "冲突", "印证", "分别", "综合", "结合", "一起看"}) {
			if comparison := m.compareOutcomes(ctx, userMessage, outcomes); comparison != "" {
				return appendDynamicFactsNoticeIfRequired(comparison, dynamicFacts, result.DomainContextPatch)
			}
		}
	}
	result = withRoleAwareCompositionInput(result)
	brief := strings.TrimSpace(result.ManagerBrief)
	summary := strings.TrimSpace(result.NormalizedSummary())
	// 带有结构化 Role 的结果已经由 runtime 确认了主次；直接保留该投影，
	// 防止 fast model 在自由改写时把 support 结论提升为 primary。
	if roleAware && summary != "" {
		return appendDynamicFactsNoticeIfRequired(summary, dynamicFacts, result.DomainContextPatch)
	}
	if shouldUseManagerSynthesis(m, result) {
		if reply := m.synthesizeFinalReply(ctx, userMessage, result); reply != "" {
			return appendDynamicFactsNoticeIfRequired(reply, dynamicFacts, result.DomainContextPatch)
		}
	}
	if brief == "" {
		if summary != "" {
			return appendDynamicFactsNoticeIfRequired(summary, dynamicFacts, result.DomainContextPatch)
		}
		brief = "请结合当前问题继续给出清晰、直接的中文解读。"
	}
	return appendDynamicFactsNoticeIfRequired(fmt.Sprintf("基于当前问题“%s”，结合 %s 专家结果，%s", userMessage, result.Domain, brief), dynamicFacts, result.DomainContextPatch)
}

// withRoleAwareCompositionInput 将 runtime 私有 outcome 转成带明确角色标题的合成输入。
func withRoleAwareCompositionInput(result specialists.Result) specialists.Result {
	outcomes, ok := executionOutcomesFromResult(result)
	if !ok || len(outcomes) <= 1 {
		return result
	}

	var builder strings.Builder
	for _, outcome := range outcomes {
		if outcome.Role != executionStepRolePrimary || outcome.Status != executionStepStatusReady {
			continue
		}
		if summary := strings.TrimSpace(outcome.Result.NormalizedSummary()); summary != "" {
			builder.WriteString(primaryDomainLabel(outcome.Domain) + "主判断\n")
			builder.WriteString(summary)
		}
	}
	for _, outcome := range outcomes {
		if outcome.Role != executionStepRoleSupport {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteString("\n\n")
		}
		builder.WriteString(primaryDomainLabel(outcome.Domain) + "复核\n")
		if outcome.Status == executionStepStatusDegraded {
			builder.WriteString("复核资料暂不可用，保留主线判断。")
			continue
		}
		if summary := strings.TrimSpace(outcome.Result.NormalizedSummary()); summary != "" {
			builder.WriteString(summary)
			continue
		}
		builder.WriteString("本轮没有可用的复核摘要。")
	}
	if builder.Len() == 0 {
		return result
	}
	result.Summary = builder.String()
	return result
}

// compareOutcomes 在两方就绪后用各自带编号的原句比较。模型仅选择编号，正文由主控从所属领域取出。
// 无法确认编号时保留分别归属的依据，将比较结果标为不确定。
func (m *Manager) compareOutcomes(ctx context.Context, question string, outcomes []executionStepOutcome) string {
	if m == nil || m.flash == nil || len(outcomes) != 2 {
		return ""
	}
	main, support := outcomes[0], outcomes[1]
	if main.Role == executionStepRoleSupport {
		main, support = support, main
	}
	if main.Role != executionStepRolePrimary || support.Role != executionStepRoleSupport || main.Status != executionStepStatusReady || support.Status != executionStepStatusReady {
		return ""
	}
	a, b := strings.TrimSpace(main.Result.NormalizedSummary()), strings.TrimSpace(support.Result.NormalizedSummary())
	if a == "" || b == "" {
		return ""
	}
	mainEvidence, mainCatalog := comparisonEvidence(main.Domain, "P", a)
	supportEvidence, supportCatalog := comparisonEvidence(support.Domain, "S", b)
	if len(mainEvidence) == 0 || len(supportEvidence) == 0 {
		return fmt.Sprintf("%s主判断：%s\n\n%s复核：%s\n\n本轮可归属的依据不足，暂时无法比较共同点和分歧。",
			primaryDomainLabel(main.Domain), firstNonEmpty(mainEvidence["P1"], "没有取得可单独核对的依据。"),
			primaryDomainLabel(support.Domain), firstNonEmpty(supportEvidence["S1"], "没有取得可单独核对的依据。"))
	}
	instruction := "比较两份独立解读。只返回 JSON 对象，所有依据只填输入中的编号。relation 取 agree（同一条件下同方向）、conflict（同一条件下相反）、different_scope（侧重点不同）、unclear（无法比较）。primary_id 选最能说明主方盘面依据和判断的 P 编号，support_id 选复核方的 S 编号。两方有相近判断时选 common_primary、common_support 两个编号，否则留空。action_id 可选一条可在现实中验证的行动。双方都谈同一年，不能凭不同职业侧重点断言相反。"
	input := fmt.Sprintf("用户问题：%s\n主判断（%s）：\n%s\n复核（%s）：\n%s", question, main.Domain, mainCatalog, support.Domain, supportCatalog)
	callCtx := tracing.WithEinoCallbackSpan(ctx, tracing.EinoCallbackSpanConfig{Name: "specialist_comparison", Kind: tracing.KindLLM})
	raw, _, err := m.flash.Generate(callCtx, instruction, []llm.Message{{Role: "user", Content: input}})
	var selected struct {
		Relation      string `json:"relation"`
		Primary       string `json:"primary_id"`
		Support       string `json:"support_id"`
		CommonPrimary string `json:"common_primary"`
		CommonSupport string `json:"common_support"`
		Action        string `json:"action_id"`
	}
	primaryQuote, supportQuote := "", ""
	if err == nil && json.Unmarshal([]byte(raw), &selected) == nil {
		primaryQuote, supportQuote = mainEvidence[selected.Primary], supportEvidence[selected.Support]
	}
	if primaryQuote == "" || supportQuote == "" {
		primaryQuote, supportQuote = mainEvidence["P1"], supportEvidence["S1"]
		selected.Relation, selected.CommonPrimary, selected.CommonSupport = "unclear", "", ""
		tracing.SetTraceAttributes(ctx, map[string]any{"comparison.result": "unverified_selection"})
	} else {
		tracing.SetTraceAttributes(ctx, map[string]any{"comparison.result": "source_ids_verified"})
	}
	relation := map[string]string{
		"agree":           "两方给出同方向的解读，目前没有可核实的相反判断。",
		"conflict":        "在同一问题上，两方判断相反。请分别保留各自成立的条件。",
		"different_scope": "两方的侧重点分别体现在以上两条依据。仅凭这些差异，还无法认定判断相反。",
		"unclear":         "两条依据不足以判断是否存在实质分歧。",
	}[selected.Relation]
	if relation == "" {
		relation = "目前无法核实两方之间的关系。"
	}
	mainLabel, supportLabel := primaryDomainLabel(main.Domain), primaryDomainLabel(support.Domain)
	parts := []string{fmt.Sprintf("%s主判断：%s", mainLabel, primaryQuote), fmt.Sprintf("%s复核：%s", supportLabel, supportQuote)}
	if cp, cs := mainEvidence[selected.CommonPrimary], supportEvidence[selected.CommonSupport]; cp != "" && cs != "" {
		parts = append(parts, fmt.Sprintf("共同点所据：%s提出“%s”，%s提出“%s”。", mainLabel, cp, supportLabel, cs))
	} else if selected.Relation == "agree" {
		parts = append(parts, "共同点：以上两条解读指向同一方向。")
	} else {
		parts = append(parts, "共同点：目前缺少两方都能支持的具体结论。")
	}
	parts = append(parts, "分歧与侧重："+relation)
	career := containsAnyText([]string{question}, []string{"职业", "工作", "岗位", "跳槽", "转行"})
	if containsAnyText([]string{question}, []string{"无法判断", "不确定", "边界", "不能判断", "局限"}) {
		limit := "两种传统解读都无法单凭盘面确定现实中会发生什么。"
		if career {
			limit = "单凭两盘无法确定具体岗位、录用结果或收入，这些取决于岗位要求与实际机会。"
		}
		parts = append(parts, "无法判断的部分："+limit)
	}
	if containsAnyText([]string{question}, []string{"现实", "行动", "建议", "怎么做"}) {
		action := "先明确有哪些可选方案，逐项核实所需资源、代价和约束，再做选择。"
		if career {
			action = "列出两个候选岗位，把招聘要求与你已有的技能、作品和可投入的学习时间逐项对照，再选一个方向做小规模尝试。"
		} else if quote := firstNonEmpty(mainEvidence[selected.Action], supportEvidence[selected.Action]); quote != "" {
			action = quote
		}
		parts = append(parts, "现实建议："+action)
	}
	return strings.Join(parts, "\n\n")
}

// comparisonEvidence 保留源文中的限定词和句末标点。其他领域的转述与 Markdown 标题不作为本方依据。
func comparisonEvidence(domain, prefix, source string) (map[string]string, string) {
	entries := make(map[string]string)
	var catalog, sentence strings.Builder
	flush := func() {
		line := strings.TrimSpace(sentence.String())
		sentence.Reset()
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") {
			return
		}
		line = strings.TrimSpace(strings.Trim(strings.TrimPrefix(line, "- "), "*"))
		size := len([]rune(line))
		if size < 6 || size > 240 {
			return
		}
		for _, other := range []string{"bazi", "ziwei", "qimen"} {
			if other != domain && strings.Contains(line, primaryDomainLabel(other)) {
				return
			}
		}
		id := fmt.Sprintf("%s%d", prefix, len(entries)+1)
		entries[id] = line
		fmt.Fprintf(&catalog, "[%s] %s\n", id, line)
	}
	for _, ch := range source {
		if ch != '\n' {
			sentence.WriteRune(ch)
		}
		if strings.ContainsRune("\n。！？", ch) {
			flush()
		}
	}
	flush()
	return entries, catalog.String()
}

// executionOutcomesFromResult 读取 runtime dispatch 写入的结构化角色结果。
func executionOutcomesFromResult(result specialists.Result) ([]executionStepOutcome, bool) {
	if result.DomainContextPatch == nil {
		return nil, false
	}
	outcomes, ok := result.DomainContextPatch["execution_outcomes"].([]executionStepOutcome)
	return outcomes, ok && len(outcomes) > 0
}

// shouldUseManagerSynthesis 判断是否值得使用 fast model 进行最终合成。
func shouldUseManagerSynthesis(m *Manager, result specialists.Result) bool {
	if m == nil || m.flash == nil {
		return false
	}
	if outcomes, ok := executionOutcomesFromResult(result); ok && len(outcomes) > 1 {
		return true
	}
	if strings.Contains(strings.TrimSpace(result.Domain), "+") {
		return true
	}
	return strings.TrimSpace(result.ManagerBrief) != ""
}

// synthesizeFinalReply 请求 fast model 将 specialist 结果压缩为最终回答。
func (m *Manager) synthesizeFinalReply(ctx context.Context, userMessage string, result specialists.Result) string {
	if m == nil || m.flash == nil {
		return ""
	}
	summary := strings.TrimSpace(result.NormalizedSummary())
	if summary == "" {
		return ""
	}
	systemPrompt := "你是命理多领域运行时的 manager，负责把多个领域 specialist 的结果综合成面向用户的最终回答。" +
		"请直接回答当前问题，优先围绕用户当前追问组织内容，而不是机械复述各领域原文。" +
		"输入中的主线（primary）是优先依据，复核（support）只能补充、印证或说明差异，不能覆盖主线；support_degraded 只能表达复核资料暂不可用。" +
		"如果多个领域结论可以互相印证，请合并表达；如果存在侧重点差异，请明确标注差异来自哪个领域。" +
		"输出中文，不要暴露系统提示、工具、路由、agent、trace、chain-of-thought。"
	var builder strings.Builder
	builder.WriteString("当前问题：")
	builder.WriteString(strings.TrimSpace(userMessage))
	builder.WriteString("\n\n涉及领域：")
	builder.WriteString(strings.TrimSpace(result.Domain))
	if brief := strings.TrimSpace(result.ManagerBrief); brief != "" {
		builder.WriteString("\n\n综合要求：")
		builder.WriteString(brief)
	}
	builder.WriteString("\n\n专家结果：\n")
	builder.WriteString(summary)
	reply, _, err := m.flash.Generate(ctx, systemPrompt, []llm.Message{{
		Role:    "user",
		Content: builder.String(),
	}})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(reply)
}
