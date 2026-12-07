// Package presentation 包含八字已验收结果的用户可见投影。
//
// 本文件负责按上游模板组织八字 Markdown 报告；
// 不重新裁断命理语义、不校验合同或调度图执行。
package presentation

import "strings"

func renderPresentationFactsOnlyDegradedTemplate(state FinalReplyInput) string {
	var b strings.Builder
	writeHeading(&b, "总览结论")
	writeConclusion(&b, "本轮只列可复算命盘事实；暂不作主轴、大运吉凶或具体应事。")
	writeBullets(&b, []string{
		"**输出范围**：排盘、强弱证据摘要、大运日期边界、十神与已计算关系。",
		"**静态状态**：本轮暂不输出主轴裁断。",
		"**动态状态**：动态裁断受限时，仅展示大运与流年事实。",
	})

	writeHeading(&b, "命盘事实")
	writeConclusion(&b, "以下为工具返回事实，不是模型综合裁断。")
	writeBullets(&b, buildStaticFactBullets(state))

	writeHeading(&b, "强弱事实")
	writeConclusion(&b, "以下仅展示工具计算的扶抑证据，不作喜忌或格局裁断。")
	writeBullets(&b, factsOnlyStrengthBullets(state))

	writeHeading(&b, "大运事实")
	writeConclusion(&b, "大运干支、年龄与日期边界由工具计算；本节不判趋势。")
	factsDynamic := state.FactsOnlyDynamicSynthesis
	writeDayunAnalysis(&b, attachDayunPeriodLabels(factsDynamic.DayunPath, state.Facts.DayunPeriods))

	writeHeading(&b, "流年事实")
	writeConclusion(&b, "流年仅展示工具事实，不展开应期。")
	writeBullets(&b, buildLiunianFactBullets(state))

	writeHeading(&b, "说明")
	writeConclusion(&b, "这不是完整八字解读；需要静态与动态综合稳定后，才输出主轴、用神和岁运判断。")
	return strings.TrimSpace(b.String())
}

// factsOnlyStrengthBullets 只展示确定性扶抑证据，保证降级答复不伪装为强弱裁断。

// renderPresentationFullTemplate 分别展示本命、全程和当前已验收的判断。
// 流年的一致性条件与当年的触发依据一起展示。
func renderPresentationFullTemplate(state FinalReplyInput) string {
	var b strings.Builder
	writeFinalOverview(&b, state)

	writeHeading(&b, "强弱视角")
	writeConclusion(&b, buildStrengthConclusion(state))
	writeBullets(&b, []string{labeledBullet("扶抑依据", state.Facts.StrengthEvidence)})
	if usage := strings.TrimSpace(state.Facts.UsageSummary); usage != "" {
		writeConclusion(&b, "下列喜用忌仅是按日主强弱计算的扶抑候选，调候和格局取用需分别判断。")
		writeBullets(&b, usageBullets(usage))
	}

	writeHeading(&b, "调候视角")
	writeConclusion(&b, buildPresentationTiaohouConclusion(state))
	writeBullets(&b, []string{
		labeledBullet("依据", state.StaticSynthesis.TiaohouConstraint),
	})

	writeHeading(&b, "格局视角")
	writeConclusion(&b, buildPresentationPatternConclusion(state))
	writeBullets(&b, []string{labeledBullet("依据", firstDisplayText(
		buildPresentationPatternEvidence(state),
	))})
	writeClassicalReferences(&b, state)

	if state.AnalysisPlan.NeedLifetimeDayun {
		writeHeading(&b, "全程运路")
		writeConclusion(&b, withoutAxisEcho(state, buildLifetimeDayunConclusion(state), "全程运路只说明各运对本命结构的承接与变化。"))
		writeBullets(&b, renderLifetimeDayunBullets(state))
	}

	writeHeading(&b, "当前应期")
	writeSubheading(&b, "当前大运")
	if isMinorBaziSubject(state) {
		writeConclusion(&b, buildMinorDayunConclusion(state))
		writeBullets(&b, buildMinorDayunBullets(state))
	} else if state.DynamicSynthesis.FactsOnly {
		writeConclusion(&b, buildDayunConclusion(state))
		writeBullets(&b, factsOnlyCurrentDayunBullets(state))
	} else {
		writeConclusion(&b, buildDayunConclusion(state))
		// 当前阶段只消费 runtime 已绑定的单一步大运；全量 DayunPath 属于全程运路，
		// 不能借旧兼容字段再次渲染，否则会让两个章节的所有权重新混在一起。
		writeBullets(&b, factsOnlyCurrentDayunBullets(state))
	}

	writeSubheading(&b, "流年应期")
	if state.DynamicSynthesis.FactsOnly {
		writeConclusion(&b, buildLiunianConclusion(state))
		writeBullets(&b, []string{labeledBullet("依据", joinOrDefault(buildLiunianFactBullets(state), "本轮未形成流年依据。"))})
	} else {
		writeConclusion(&b, buildLiunianConclusion(state))
		writeBullets(&b, []string{
			labeledBullet("依据", joinOrDefault(state.DynamicSynthesis.TriggerSignals, "本轮未形成流年依据。")),
			labeledBullet("判断条件", strings.Join(uniqueText(state.DynamicSynthesis.ConsistencyFlags), "、")),
		})
	}

	return strings.TrimSpace(b.String())
}

// renderPresentationTopicTemplate 按用户所问的单一主题或三种取法展示已计算的依据与取舍条件。
func renderPresentationTopicTemplate(state FinalReplyInput) string {
	var b strings.Builder
	if state.AnalysisPlan.TopicMode == "method_comparison" {
		writeHeading(&b, "直接回答")
		writeBullets(&b, []string{
			labeledBullet("格局取用", firstDisplayText(buildPresentationPatternConclusion(state), "本盘尚不能定格局路线。")),
			labeledBullet("扶抑取用", firstDisplayText(state.Facts.UsageSummary, state.StaticSynthesis.Usage.Fuyi, "本盘尚不能给出扶抑候选。")),
			labeledBullet("调候取用", firstDisplayText(state.StaticSynthesis.TiaohouAnchor, state.StaticSynthesis.Usage.Tiaohou, "本盘尚不能定具体调候用神。")),
		})
		writeHeading(&b, "命盘依据")
		writeBullets(&b, []string{
			labeledBullet("格局依据", firstDisplayText(buildPresentationPatternEvidence(state), state.Facts.MonthCommand)),
			labeledBullet("扶抑依据", firstDisplayText(state.Facts.StrengthEvidence, "工具未返回可展示的扶抑证据。")),
			labeledBullet("调候依据与边界", state.StaticSynthesis.TiaohouConstraint),
		})
		writeClassicalReferences(&b, state)
		writeHeading(&b, "建议")
		writeConclusion(&b, "解释格局成败时用月令和成局条件；解释强弱时用生扶与耗泄；解释寒暖燥湿时用调候资料。同一种五行可以在三项中承担不同作用；调候资料不足时保留待定。")
		return strings.TrimSpace(b.String())
	}
	topicMode := normalizedTopicMode(state.AnalysisPlan.TopicMode)
	direct := buildPresentationTopicDirectConclusion(state)
	pattern := topicPatternVerdict(state.StaticSynthesis)
	if pattern == direct {
		pattern = "" // 同一判断只在直接回答出现一次，依据部分展示独立材料。
	}
	writeHeading(&b, "直接回答")
	writeConclusion(&b, direct)
	if focus := buildPresentationTopicFocusAnswer(state); focus != "" {
		writeBullets(&b, []string{
			"**这次追问的关键**：" + focus,
		})
	} else {
		writeParagraphs(&b, []string{
			buildPresentationTopicDirectParagraph(state),
		})
	}

	writeHeading(&b, "命盘依据")
	switch topicMode {
	case "explain_term":
		writeConclusion(&b, "本节仅展示上游对该术语或句子的结构化说明。")
		writeBullets(&b, []string{
			"**结构落点**：" + buildPresentationTopicExplainPosition(state),
			"**命盘依据**：" + firstDisplayText(state.StaticSynthesis.AxisConsistency, state.StaticSynthesis.PatternOutcome, "本轮未形成命盘依据。"),
			"**边界**：" + buildPresentationTopicExplainBoundary(state),
		})
	case "timing_reason":
		writeConclusion(&b, "本节仅展示上游提供的动态裁断。")
		writeBullets(&b, []string{
			"**原局裁断**：" + firstDisplayText(state.StaticSynthesis.MainAxis, "本轮未形成原局裁断。"),
			"**岁运机制**：" + buildRealizationText(state),
			"**限制**：" + buildDynamicConstraintText(state),
		})
	case "conservative_reason":
		writeConclusion(&b, "本节仅展示上游提供的裁断与反证。")
		writeBullets(&b, []string{
			labeledBullet("裁断", pattern),
			"**限制面**：" + buildPresentationLimitationText(state),
			"**依据**：" + firstDisplayText(buildPresentationPatternEvidence(state), "本轮未形成命盘依据。"),
		})
	default:
		writeBullets(&b, []string{
			"**主轴**：" + firstDisplayText(state.StaticSynthesis.MainAxis, "本轮未形成主轴裁断。"),
			labeledBullet("裁断", pattern),
			"**限制**：" + buildTopicConstraintText(state),
		})
		writeClassicalReferences(&b, state)
	}

	writeHeading(&b, "建议")
	switch topicMode {
	case "explain_term":
		writeConclusion(&b, "这类术语解释只回答结构含义，不额外生成行动建议。")
	case "timing_reason":
		writeConclusion(&b, "本轮只解释岁运机制，现实行动仍需结合当下条件判断。")
	case "conservative_reason":
		writeConclusion(&b, "本轮以保守解释为主，不把命理结构转成具体行动指令。")
	default:
		writeConclusion(&b, buildPresentationTopicAdviceConclusion(state))
	}
	return strings.TrimSpace(b.String())
}

// renderPresentationYearTemplate 展示单年已验收结论和可复算依据，缺少结果时保留限制。
func renderPresentationYearTemplate(state FinalReplyInput) string {
	var b strings.Builder
	writeHeading(&b, "年度判断")
	factsOnly := state.DynamicSynthesis.FactsOnly || state.StaticSynthesis.FactsOnly
	if factsOnly {
		writeConclusion(&b, "目前只有这一年的盘面信息，不能回答你问的具体问题。")
	} else {
		writeConclusion(&b, conclusionOrDefault("目前没有形成这一年的具体判断。", buildLiunianConclusion(state)))
	}

	// 年度裁断和静态专题分别有自己的依据，本命结论不能当作该年的回答。
	trend := strings.TrimSpace(state.DynamicSynthesis.CurrentTrend)
	if factsOnly || trend == strings.TrimSpace(state.DynamicSynthesis.LiunianFocus) {
		trend = ""
	}
	hasFacts := strings.TrimSpace(state.Facts.LiunianGanZhi) != "" ||
		strings.TrimSpace(state.Facts.LiunianTenGod) != "" ||
		strings.TrimSpace(state.Facts.CurrentDayunGanZhi) != "" ||
		len(filterNonEmpty(state.Facts.LiunianRelations)) > 0
	if trend != "" || hasFacts {
		writeHeading(&b, "依据")
		writeParagraphs(&b, []string{trend})
		if hasFacts {
			writeBullets(&b, buildLiunianFactBullets(state))
		}
	}

	if factsOnly {
		return strings.TrimSpace(b.String())
	}

	limits := append([]string{}, state.DynamicSynthesis.ConsistencyFlags...)
	limits = append(limits, state.DynamicSynthesis.Risks...)
	limits = append(limits, state.StaticSynthesis.CounterEvidence)
	for _, limit := range uniqueText(limits) {
		if limit != "" && limit != "本轮不输出风险判断。" && limit != "只作结构说明" {
			writeBullets(&b, []string{"**限制**：" + limit})
		}
	}
	return strings.TrimSpace(b.String())
}
