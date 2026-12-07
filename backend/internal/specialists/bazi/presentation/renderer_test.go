package presentation

import (
	"strings"
	"testing"

	bazitool "github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func TestPresentationTiaohouConclusionPrefersAnchor(t *testing.T) {
	input := FinalReplyInput{StaticSynthesis: StaticSynthesis{
		TiaohouAnchor:     "甲木生亥月，寒湿重，调候火有但弱。",
		TiaohouConstraint: "调候为环境约束，不直接决定格局成败。",
	}}
	if got := buildPresentationTiaohouConclusion(input); got != input.StaticSynthesis.TiaohouAnchor {
		t.Fatalf("tiaohou conclusion = %q", got)
	}
}

func TestPresentationLimitationDeduplicatesExactFallback(t *testing.T) {
	input := FinalReplyInput{StaticSynthesis: StaticSynthesis{
		CounterEvidence: "关系触发会增加过程反复，具体应事不作展开。",
	}}
	if got := buildPresentationLimitationText(input); strings.Count(got, input.StaticSynthesis.CounterEvidence) != 1 {
		t.Fatalf("expected exact duplicate limitation once, got %q", got)
	}
}

func TestFullReportPreservesIndependentJudgmentLimits(t *testing.T) {
	plan := baziAnalysisPlan{WriterTemplate: "full"}
	var state baziCharterState
	state.StaticSynthesis.MainAxis = "按月令取格。"
	state.StaticSynthesis.AxisConsistency = "月令与透干相合。"
	state.StaticSynthesis.CounterEvidence = "同类力量在另一柱亦有根，取用须合看。"
	state.DynamicSynthesis.ConsistencyFlags = []string{"机会伴随强变动", "吉中有阻"}
	output := RenderFinalReplyForState(plan, state, "")
	overview := sectionContent(output, "## 总览结论", "## 强弱视角")
	for _, want := range []string{state.StaticSynthesis.AxisConsistency, state.StaticSynthesis.CounterEvidence} {
		if !strings.Contains(overview, want) {
			t.Errorf("总览漏掉已核对的判断依据或反证: %s", want)
		}
	}
	current := sectionContent(output, "## 当前应期", "")
	for _, flag := range state.DynamicSynthesis.ConsistencyFlags {
		if !strings.Contains(current, flag) {
			t.Errorf("当前应期漏掉 %s", flag)
		}
	}
	if err := ValidateFinalReplyForState(plan, state, output); err != nil {
		t.Fatal(err)
	}
}

func TestPresentationPatternEvidenceDoesNotRepeatAxis(t *testing.T) {
	input := FinalReplyInput{
		Facts: ChartFacts{MonthCommand: "酉"},
		StaticSynthesis: StaticSynthesis{
			MainAxis:       "伤官佩印为主轴",
			PatternOutcome: "格局取用仍需结合清浊与破格风险。",
		},
	}
	if got := buildPresentationPatternEvidence(input); strings.Contains(got, input.StaticSynthesis.MainAxis) {
		t.Fatalf("pattern evidence must not repeat overview main axis: %q", got)
	}
}

func TestPresentationUsesGejuConclusionAndEvidence(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		StaticSynthesis: StaticSynthesis{
			PatternName:       "伤官格",
			PatternRoute:      "伤官佩印",
			PatternEvaluation: "成格受限",
		},
	})
	for _, want := range []string{"## 格局视角", "**主格：伤官格", "成局路线：伤官佩印\n子平定性：成格受限"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output missing %q: %s", want, output)
		}
	}
	for _, unwanted := range []string{"候选主轴", "规则口径", "判读口径", "断语所限", "命格层次", "第6级", "保守定位"} {
		if strings.Contains(output, unwanted) {
			t.Fatalf("output leaked %q: %s", unwanted, output)
		}
	}
}

func TestUnresolvedPatternShowsCandidateAndReason(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{StaticSynthesis: StaticSynthesis{PatternName: "偏财格", PatternRoute: "杀印相生", PatternEvaluation: "暂不定评", PatternOutcome: "七杀藏支、印透干，仍须核对两者能否承接。"}})
	for _, text := range []string{"待比较的路线：杀印相生", "格局成败还不能确定", "七杀藏支、印透干"} {
		if !strings.Contains(output, text) {
			t.Fatal(output)
		}
	}
	if strings.Contains(output, "成局路线：杀印相生") {
		t.Fatal(output)
	}
}

func TestPresentationShowsUsageSummaryBelowStrength(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		Facts: ChartFacts{UsageSummary: "喜神：木；用神：火；忌神：金、水"},
	})
	strength := strings.Index(output, "## 强弱视角")
	tiaohou := strings.Index(output, "## 调候视角")
	usage := strings.Index(output, "- **喜神**：木")
	if strength < 0 || usage < strength || tiaohou < usage {
		t.Fatalf("usage summary must appear below strength: %s", output)
	}
	for _, want := range []string{"- **喜神**：木", "- **用神**：火", "- **忌神**：金、水"} {
		if !strings.Contains(output, want) {
			t.Fatalf("usage output missing %q: %s", want, output)
		}
	}
}

func TestStrengthSectionsUseCalculatedRootAndResourcePositions(t *testing.T) {
	params := map[string]any{"year": float64(1994), "month": float64(2), "day": float64(14), "hour": float64(10), "minute": float64(20), "gender": "女"}
	chart, err := (&bazitool.CalcTool{}).Execute(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	usage, err := (&bazitool.YongShenTool{}).Execute(t.Context(), params)
	if err != nil {
		t.Fatal(err)
	}
	var state baziCharterState
	state.Input.BaziResult = chart.(map[string]any)
	state.Input.Yongshen = usage.(map[string]any)
	state.StaticSynthesis.StrengthBalance = "辛金生春月，通根戌未。"
	state.StaticSynthesis.Strength.Reasoning = state.StaticSynthesis.StrengthBalance
	state.StaticSynthesis.Strength.Conclusion = "偏强"
	for _, plan := range []baziAnalysisPlan{
		{WriterTemplate: "topic", TopicMode: "method_comparison"},
		{WriterTemplate: "full"},
	} {
		t.Run(plan.WriterTemplate, func(t *testing.T) {
			output := RenderFinalReply(buildBaziFinalPresentationInput(plan, state, ""))
			if plan.WriterTemplate == "full" {
				output = sectionContent(output, "## 强弱视角", "## 调候视角")
				if !strings.Contains(output, "先看印星能否生身") {
					t.Errorf("missing explanation for weak balance: %s", output)
				}
			}
			for _, want := range []string{"日主偏弱", "通根在年支戌中气辛、时支巳余气庚", "印星在年支戌本气戊、月支寅余气戊、日支未本气己、时支巳中气戊", "扶身合计 10", "合计 14"} {
				if !strings.Contains(output, want) {
					t.Errorf("missing calculated evidence %q in %s", want, output)
				}
			}
			if strings.Contains(output, "通根戌未") || strings.Contains(output, "日主偏强") {
				t.Errorf("model text replaced calculated facts: %s", output)
			}
		})
	}
}

func TestPresentationShowsReadableClassicalReferences(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		EvidenceBundle: EvidenceBundle{Citations: []Citation{{
			Classic: "子平真诠",
			Chapter: "四十一、论伤官",
			Quotes:  []string{"伤官用财，宜见财星。"},
		}}},
	})
	for _, want := range []string{"### 古籍参照", "《子平真诠》〈四十一、论伤官〉", "伤官用财，宜见财星。"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output missing %q: %s", want, output)
		}
	}
}

func TestPresentationFiltersClassicalReferencesConflictingWithChart(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		Facts: ChartFacts{DayMaster: "丙", MonthCommand: "亥"},
		EvidenceBundle: EvidenceBundle{Citations: []Citation{
			{Classic: "穷通宝鉴", Quotes: []string{"冬月之金，形寒性冷。"}},
			{Classic: "穷通宝鉴", Quotes: []string{"论丙火：三春丙火，秉象至威。"}},
			{Classic: "子平真诠", Quotes: []string{"用神既定，则须观其成败救应。"}},
		}},
	})
	for _, unwanted := range []string{"冬月之金", "三春丙火"} {
		if strings.Contains(output, unwanted) {
			t.Fatalf("output kept conflicting seasonal quote %q: %s", unwanted, output)
		}
	}
	if !strings.Contains(output, "用神既定，则须观其成败救应。") {
		t.Fatalf("output removed generic reference: %s", output)
	}
}

func TestConciseDisplayTextKeepsCompleteClauseOverCap(t *testing.T) {
	input := "流年子午冲时柱子水，增加变动与不稳定因素。"
	if got := conciseDisplayText(input, 8); got != input {
		t.Fatalf("conciseDisplayText() = %q, want complete clause %q", got, input)
	}
}

func TestPresentationFullReportPlacesOverviewFirstWithoutRepeat(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{})
	if !strings.HasPrefix(output, "## 总览结论") {
		t.Fatalf("full report must start with overview: %s", output)
	}
	if count := strings.Count(output, "## 总览结论"); count != 1 {
		t.Fatalf("overview count = %d, want 1: %s", count, output)
	}
}

func TestValidateFinalWriterOutputRequiresCompactOverview(t *testing.T) {
	plan := baziAnalysisPlan{WriterTemplate: "full"}
	output := RenderFinalReply(FinalReplyInput{AnalysisPlan: AnalysisPlan{WriterTemplate: "full"}})
	for _, tc := range []struct {
		name    string
		output  string
		wantErr bool
	}{
		{name: "accepts compact overview", output: output},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFinalWriterOutput(plan, baziCharterState{}, tc.output)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateFinalWriterOutput() error = %v, wantErr %t", err, tc.wantErr)
			}
		})
	}
}

func TestPresentationFullReportUsesCompactLifetimeEntries(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		AnalysisPlan: AnalysisPlan{NeedLifetimeDayun: true},
		Facts: ChartFacts{DayunPeriods: []DayunPeriod{{
			Ref: "dayun[0]", Label: "庚子运（4-13岁）", GanZhi: "庚子", TenGod: "正官",
		}}},
		LifetimeSynthesis: LifetimeDayunSynthesis{
			Status: "accepted",
			PeriodClaims: []LifetimeDayunClaim{{
				PeriodRef: "dayun[0]", PeriodEffect: "support_use",
			}},
		},
	})

	want := "- **庚子运（4-13岁）｜扶助用神**：庚为正官；此运有助于发挥本命用神。"
	if !strings.Contains(output, want) {
		t.Fatalf("full report missing compact lifetime entry %q: %s", want, output)
	}
}

func TestBaziPresentationDayunPeriodsOmitsTimestampRange(t *testing.T) {
	periods := baziPresentationDayunPeriods(map[string]any{
		"dayun_analyzed": map[string]any{"dayun_analyzed": []any{map[string]any{
			"ganZhi": "甲午", "startAge": 64, "endAge": 73,
			"startAt": "2058-01-21 12:08:00", "endAtExclusive": "2068-01-21 12:08:00",
		}}},
	})
	if len(periods) != 1 || periods[0].Label != "甲午运（64-73岁）" {
		t.Fatalf("period labels = %#v", periods)
	}
}

func TestPresentationKeepsAcceptedLifetimeLabels(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		AnalysisPlan:      AnalysisPlan{NeedLifetimeDayun: true},
		Facts:             ChartFacts{DayunPeriods: []DayunPeriod{{Ref: "dayun[0]", Label: "庚寅运（24-33岁）", GanZhi: "庚寅", TenGod: "偏财"}}},
		StaticSynthesis:   StaticSynthesis{},
		LifetimeSynthesis: LifetimeDayunSynthesis{Status: "accepted", PeriodClaims: []LifetimeDayunClaim{{PeriodRef: "dayun[0]", PeriodEffect: "support_use"}}},
	})
	for _, want := range []string{"扶助用神", "此运有助于发挥本命用神"} {
		if !strings.Contains(output, want) {
			t.Fatalf("provisional report missing lifetime label %q: %s", want, output)
		}
	}
}

func TestPresentationLimitationTextAvoidsTerminalPunctuationBeforeJoin(t *testing.T) {
	output := buildPresentationLimitationText(FinalReplyInput{StaticSynthesis: StaticSynthesis{
		CounterEvidence: "调候有效性尚待核验。",
	}})
	if strings.Contains(output, "。；") {
		t.Fatalf("limitation contains bad punctuation: %q", output)
	}
}

func TestPresentationFactsOnlyDynamicSuppressesTrendFields(t *testing.T) {
	output := RenderFinalReply(FinalReplyInput{
		Facts: ChartFacts{LiunianGanZhi: "丙午", LiunianTenGod: "伤官"},
		DynamicSynthesis: DynamicSynthesis{
			FactsOnly:      true,
			WindowLevel:    "扰动年",
			TriggerSignals: []string{"流年子午冲月柱子"},
		},
	})
	currentSection := sectionContent(output, "## 当前应期", "")
	for _, forbidden := range []string{"**年性**", "**限制**"} {
		if strings.Contains(currentSection, forbidden) {
			t.Fatalf("facts-only dynamic output leaked %q: %s", forbidden, currentSection)
		}
	}
	if !strings.Contains(currentSection, "**流年干支**：丙午") {
		t.Fatalf("facts-only dynamic output missing calculated fact: %s", currentSection)
	}
}

// TestTopicRespectsPatternEvaluation 用一次真实的学业答复验证待定格局、已定格局和独立专题答案的展示边界。
func TestTopicRespectsPatternEvaluation(t *testing.T) {
	const verdict = "学业看印星成局：印重可主记诵吸纳，但印旺水寒需丙火疏发，学而不化之虞仍存。"
	const source = "八字用神，专求月令。"
	for _, tc := range []struct {
		name, evaluation, direct string
		conditional              bool
	}{
		{"候选格局", "暂不定评", "", true}, {"已定格局", "成格受限", "", false}, {"旧记录缺少定性", "", "", false},
		{"独立回答另有格局依据", "暂不定评", "先观察记忆和理解各自的表现。", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := FinalReplyInput{AnalysisPlan: AnalysisPlan{WriterTemplate: "topic", TopicMode: "analysis"},
				StaticSynthesis: StaticSynthesis{MainAxis: "先取正印格为框架，成局路线待比较。", PatternOutcome: verdict, PatternEvaluation: tc.evaluation, TopicDirectAnswer: tc.direct},
				EvidenceBundle:  EvidenceBundle{Citations: []Citation{{Classic: "子平真诠", Chapter: "八、论用神", Quotes: []string{source}}}}}
			got := RenderFinalReply(in)
			if strings.Count(got, strings.TrimSuffix(verdict, "。")) != 1 {
				t.Errorf("专题分析应完整出现一次：%s", got)
			}
			if strings.Contains(got, "如果这个格局成立") != tc.conditional {
				t.Errorf("专题措辞与格局定性不符：%s", got)
			}
			if tc.conditional && strings.Contains(got, "**"+verdict+"**") {
				t.Errorf("待定意见被当作确定结论：%s", got)
			}
			direct, _, _ := strings.Cut(got, "## 命盘依据")
			if tc.direct != "" && (!strings.Contains(direct, tc.direct) || strings.Contains(direct, "如果这个格局成立")) {
				t.Errorf("独立答案被改写：%s", direct)
			}
			if !strings.Contains(got, "《子平真诠》〈八、论用神〉") || !strings.Contains(got, source) {
				t.Errorf("缺失可核验出处：%s", got)
			}
			in.EvidenceBundle = EvidenceBundle{}
			if strings.Contains(RenderFinalReply(in), "古籍参照") {
				t.Fatal("没有引文时生成了空章节")
			}
		})
	}
}

// TestClassicalExampleMatchesKnownDayAndMonth 只凭已知日主和月令筛除明确不符的盘例，保留通用取法和相关对照。
func TestClassicalExampleMatchesKnownDayAndMonth(t *testing.T) {
	for _, tc := range []struct {
		day, month, quote string
		keep              bool
	}{
		{"乙", "亥月", "又有甲生辰月，透壬为印。", false}, {"甲", "亥", "甲生辰月，透壬为印。", false},
		{"乙", "辰", "甲日生于辰月，透壬为印。", false}, {"甲", "辰月", "甲木生于辰月，透壬为印。", true},
		{"乙", "亥", "甲生辰月与乙日生於亥月各有取法。", true}, {"乙", "亥", "用神专寻月令，以四柱配之。", true},
		{"", "亥", "甲生辰月，透壬为印。", false}, {"未知", "未知", "甲生辰月，透壬为印。", true},
	} {
		if got := seasonalQuoteMatchesChart(tc.day, tc.month, tc.quote); got != tc.keep {
			t.Errorf("%s/%s %q: got %v, want %v", tc.day, tc.month, tc.quote, got, tc.keep)
		}
	}
}

func TestYearReplyDoesNotRepeatJudgmentOrExposeGenericSteps(t *testing.T) {
	const judgment = "2027年流年丁未，天干偏财，与当前大运乙未地支相同、天干丁火偏财透出，形成财星层面的触发；原局未见该流年已声明冲合关系，学业层面只作阶段性环境变动观察，不作结果定论。"
	input := FinalReplyInput{
		AnalysisPlan: AnalysisPlan{WriterTemplate: "year"},
		Facts:        ChartFacts{LiunianGanZhi: "丁未", LiunianTenGod: "偏财", CurrentDayunGanZhi: "乙未"},
		DynamicSynthesis: DynamicSynthesis{
			LiunianFocus: judgment,
			WindowLevel:  "扰动年",
			CurrentTrend: "当前大运承接有限。",
			ReasoningSteps: []string{
				"先核对月令、通根、透干、印比与泄耗克身的已计算事实。",
				"再在事实与已覆盖规则材料范围内裁断主轴、强弱、调候和格局。",
				"最后收束格局取用；当前大运只解释承接，不改写本命结构。",
			},
			TriggerSignals: []string{"本轮仅按已计算大运、流年和关系事实观察。"},
			Risks:          []string{"本轮不输出风险判断。"},
		},
	}
	out := RenderFinalReply(input)
	t.Logf("原始裁断的年度展示：\n%s", out)
	if strings.Count(out, judgment) != 1 {
		t.Errorf("年度判断重复展示: %s", out)
	}
	for _, phrase := range []string{"上游", "先核对月令", "本轮仅按已计算大运、流年和关系事实观察", "本轮不输出风险判断", "扰动年"} {
		if strings.Contains(out, phrase) {
			t.Errorf("输出包含空泛过程说明 %q: %s", phrase, out)
		}
	}
	for _, phrase := range []string{"当前大运承接有限", "丁未", "乙未"} {
		if !strings.Contains(out, phrase) {
			t.Errorf("输出缺少该盘可核对的依据 %q: %s", phrase, out)
		}
	}
}

func TestYearReplyPreservesSpecificSupportedJudgmentAndLimits(t *testing.T) {
	input := FinalReplyInput{
		AnalysisPlan:    AnalysisPlan{WriterTemplate: "year"},
		StaticSynthesis: StaticSynthesis{CounterEvidence: "相关结构仍有反证。"},
		DynamicSynthesis: DynamicSynthesis{
			LiunianFocus:     "这一年的学习节奏可能受到环境变化影响，需结合现实作息观察。",
			CurrentTrend:     "当前大运对原局的承接有限。",
			ConsistencyFlags: []string{"吉中有阻"},
			Risks:            []string{"持续性仍待观察。"},
		},
	}
	output := RenderFinalReply(input)
	for _, text := range []string{input.DynamicSynthesis.LiunianFocus, input.DynamicSynthesis.CurrentTrend, input.DynamicSynthesis.ConsistencyFlags[0], input.DynamicSynthesis.Risks[0], input.StaticSynthesis.CounterEvidence} {
		if strings.Count(output, text) != 1 {
			t.Errorf("已支持的信息 %q 没有恰好展示一次: %s", text, output)
		}
	}
}

func TestAnnualReplyShowsOnlyRelevantContent(t *testing.T) {
	input := FinalReplyInput{
		AnalysisPlan:    AnalysisPlan{WriterTemplate: "year"},
		Facts:           ChartFacts{LiunianGanZhi: "丁未"},
		StaticSynthesis: StaticSynthesis{TopicFocusAnswer: "这是本命性格，非年度判断。"},
		DynamicSynthesis: DynamicSynthesis{
			LiunianFocus: "学习节奏可以结合现实作息观察。",
			CurrentTrend: "当前大运承接有限。",
		},
	}
	output := RenderFinalReply(input)
	for _, unwanted := range []string{"建议", "具体时间窗口", "这是本命性格", "重点应期", "受授权边界限制", "上游"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("出现未请求的栏目或本命结论 %q：%s", unwanted, output)
		}
	}
	for _, wanted := range []string{"学习节奏可以结合现实作息观察。", "当前大运承接有限。", "丁未"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("缺少已验证内容 %q：%s", wanted, output)
		}
	}
}

func TestAnnualFactsOnlyGivesHonestGapWithoutInternalProcess(t *testing.T) {
	input := FinalReplyInput{
		AnalysisPlan:     AnalysisPlan{WriterTemplate: "year"},
		Facts:            ChartFacts{LiunianGanZhi: "丁未", CurrentDayunGanZhi: "乙未"},
		StaticSynthesis:  StaticSynthesis{MainAxis: "本命判断", CounterEvidence: "本命反证"},
		DynamicSynthesis: DynamicSynthesis{FactsOnly: true, Risks: []string{"不可信的动态判断"}},
	}
	output := RenderFinalReply(input)
	for _, unwanted := range []string{"建议", "受授权边界限制", "动态综合", "本命判断", "本命反证", "不可信的动态判断", "重点应期", "上游"} {
		if strings.Contains(output, unwanted) {
			t.Errorf("事实降级包含无关内容 %q：%s", unwanted, output)
		}
	}
	for _, wanted := range []string{"目前", "不能", "丁未", "乙未"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("缺少事实或判断缺口 %q：%s", wanted, output)
		}
	}
}

func TestYearStaticFactsOnlyStaysSpecificToQuestion(t *testing.T) {
	input := FinalReplyInput{
		AnalysisPlan:     AnalysisPlan{WriterTemplate: "year"},
		Facts:            ChartFacts{LiunianGanZhi: "丁未"},
		StaticSynthesis:  StaticSynthesis{FactsOnly: true, MainAxis: "本命判断"},
		DynamicSynthesis: DynamicSynthesis{FactsOnly: true},
	}
	out := RenderFinalReply(input)
	for _, wanted := range []string{"## 年度判断", "不能回答你问的具体问题", "丁未"} {
		if !strings.Contains(out, wanted) {
			t.Errorf("missing %q: %s", wanted, out)
		}
	}
	for _, unwanted := range []string{"上游", "受授权边界限制", "本命判断", "## 全程运路"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q: %s", unwanted, out)
		}
	}
}
