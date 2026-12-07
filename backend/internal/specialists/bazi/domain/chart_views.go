// Package domain 包含不需要 runtime 服务的八字确定性计算。
//
// 本文件负责把排盘、用神、大运和流年事实裁剪为模型输入视图；
// 不负责调用模型、执行 Graph 或发送用户事件。
package domain

import "strings"

// ChartViewInput 是模型输入视图所需的最小事实载荷。
type ChartViewInput struct {
	BaziResult          map[string]any
	Yongshen            map[string]any
	Dayun               map[string]any
	Liunian             map[string]any
	SelectedRuleProfile RuleProfile
}

// BuildCoreChartView 供专家和正文核验共用，只投影本命事实、分方法的候选与实际声明的规则。
func BuildCoreChartView(input ChartViewInput) map[string]any {
	view := map[string]any{}
	if profile := input.SelectedRuleProfile; profile.ID != "" || len(profile.Claims) > 0 || len(profile.Verdicts) > 0 || len(profile.Overlays) > 0 {
		view["selected_rule_profile"] = profile
	}
	if len(input.BaziResult) > 0 {
		if pillars, ok := input.BaziResult["pillars"]; ok && pillars != nil {
			view["pillars"] = pillars
			if monthPillar := ExtractMonthPillar(pillars); len(monthPillar) > 0 {
				view["month_pillar"] = monthPillar
			}
		}
		if dayGan, ok := input.BaziResult["dayGan"].(string); ok && dayGan != "" {
			view["day_master"] = dayGan
		}
		if dayWx, ok := input.BaziResult["dayGanWuxing"]; ok && dayWx != nil {
			view["day_master_wuxing"] = dayWx
		}
		if wx, ok := input.BaziResult["wuxing"]; ok && wx != nil {
			view["wuxing"] = wx
		}
	}
	for _, key := range coreYongshenKeys {
		value, ok := input.Yongshen[key]
		if !ok || value == nil || key == "tiao_hou" && IsTiaohouImplementationPlaceholder(value) {
			continue
		}
		view[key] = value
	}
	// 原始工具也服务于盘面查询。只在模型视图中标明这三项是按扶抑法算出的基础候选。
	usage := selectedMapFields(input.Yongshen, []string{"xi_shen", "yong_shen", "ji_shen"})
	if len(usage) > 0 {
		view["扶抑法基础候选"] = usage
	}
	if candidates := patternCandidates(input.Yongshen); len(candidates) > 0 {
		view["pattern_candidates"] = candidates
	}
	return view
}

// patternCandidates turns deterministic tool strings into a bounded candidate list.
// It exposes possibilities to the model without treating any candidate as a verdict.
func patternCandidates(yongshen map[string]any) []map[string]any {
	seen := map[string]struct{}{}
	out := []map[string]any{}
	add := func(name, origin string) {
		name = normalizePatternCandidateName(name)
		if name == "" || name == "无明显组合关系" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, map[string]any{"name": name, "origin": origin})
	}
	add(stringValue(yongshen["geju_candidate"]), "month_command")
	for _, part := range strings.FieldsFunc(stringValue(yongshen["geju_combination"]), func(r rune) bool {
		return r == '；' || r == ';' || r == '，' || r == ',' || r == '\n'
	}) {
		part = strings.TrimSpace(strings.TrimLeft(part, "[主][次]"))
		add(part, "combination")
	}
	return out
}

// BuildDynamicFactsView 投影确定性工具已经计算的大运与流年事实。
func BuildDynamicFactsView(input ChartViewInput) map[string]any {
	view := map[string]any{}
	if dayun := BuildDayunFactsView(input.Dayun); len(dayun) > 0 {
		view["dayun"] = dayun
	}
	if liunian := BuildLiunianFactsView(input.Liunian); len(liunian) > 0 {
		view["liunian"] = liunian
	}
	return view
}

// BuildDayunFactsView 保留动态模型需要的大运目录和当前运绑定字段。
func BuildDayunFactsView(dayun map[string]any) map[string]any {
	view := selectedMapFields(dayun, []string{"dayun_analyzed", "current_dayun", "periods"})
	if periods := DayunPeriods(dayun); len(periods) > 0 {
		rows := make([]map[string]any, 0, len(periods))
		for _, period := range periods {
			rows = append(rows, periodFactsView(period))
		}
		view["dayun_analyzed"] = rows
	}
	if current, ok := view["current_dayun"].(map[string]any); ok {
		view["current_dayun"] = periodFactsView(current)
	}
	return view
}

// periodFactsView 保留干支、交运日期和冲合，去掉未定吉凶的工具状态，不回写会话原盘。
func periodFactsView(period map[string]any) map[string]any {
	row := CopyAnyMap(period)
	if row["quality"] == "待profile裁断" || row["quality_base"] == "待profile裁断" {
		delete(row, "quality")
		delete(row, "quality_base")
		delete(row, "quality_reason")
	}
	return row
}

// BuildLiunianFactsView 保留动态模型需要的流年字段和当前大运引用。
func BuildLiunianFactsView(liunian map[string]any) map[string]any {
	view := selectedMapFields(liunian, []string{
		"liunian_year", "liunian_ganzhi", "liunian_stem", "liunian_branch",
		"liunian_shi_shen", "current_dayun", "liunian_chonghe",
	})
	if current, ok := view["current_dayun"].(map[string]any); ok {
		view["current_dayun"] = periodFactsView(current)
	}
	return view
}

// TiaohouCoverage 报告证据覆盖状态，不泄露工程实现状态。
func TiaohouCoverage(covered, missing []string) string {
	if containsString(covered, "tiaohou") {
		return "authority_evidence_covered"
	}
	if containsString(missing, "tiaohou") {
		return "missing_authority_evidence"
	}
	return "not_required"
}

// IsTiaohouImplementationPlaceholder 从模型输入中移除过期的工程状态占位文本。
func IsTiaohouImplementationPlaceholder(value any) bool {
	text := strings.TrimSpace(stringValue(value))
	return strings.Contains(text, "qiongtong_tiaohou_v1") || strings.Contains(text, "规则表实现")
}

// DayPillar 从有名称的日柱读取干支，缺少字段时交给调用方说明无法核对。
func DayPillar(raw any) (stem, branch string) {
	return NamedPillar(raw, "日柱")
}

// NamedPillar 从工具结果或恢复的会话中按柱名读取干支，缺少字段时返回空值。
func NamedPillar(raw any, name string) (stem, branch string) {
	for _, p := range anyMapSlice(raw) {
		if stringValue(p["name"]) == name {
			return stringValue(p["stem"]), stringValue(p["branch"])
		}
	}
	return "", ""
}

// ExtractMonthPillar 从支持的解码形态中读取第二柱月柱。
func ExtractMonthPillar(raw any) map[string]any {
	pillars := anyMapSlice(raw)
	if len(pillars) < 2 {
		return nil
	}
	return CopyAnyMap(pillars[1])
}

// CopyAnyMap 复制一层 map，避免视图修改源事实容器。
func CopyAnyMap(src map[string]any) map[string]any {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]any, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

// selectedMapFields 只保留非 nil 字段，并维持旧的 nil/空值合同。
func selectedMapFields(src map[string]any, keys []string) map[string]any {
	if len(src) == 0 {
		return nil
	}
	view := make(map[string]any)
	for _, key := range keys {
		if value, ok := src[key]; ok && value != nil {
			view[key] = value
		}
	}
	if len(view) == 0 {
		return nil
	}
	return view
}

var coreYongshenKeys = []string{
	"day_master", "day_master_wuxing", "strength", "strength_method", "strength_evidence",
	"month_score", "root_count", "same_element", "generate_count", "total_support",
	"official_visibility", "season", "tiao_hou",
	"tiaohou_fire",
	"balance_yong_shen", "tiaohou_yong_shen", "conditional_yong_shen",
	"geju", "geju_candidate", "geju_basis",
	"geju_combination", "chonghe", "shi_shen_power",
}
