package domain

import "testing"

func TestBuildCoreChartViewDropsImplementationPlaceholder(t *testing.T) {
	view := BuildCoreChartView(ChartViewInput{
		BaziResult: map[string]any{
			"dayGan":  "甲",
			"pillars": []map[string]any{{"branch": "子"}, {"branch": "亥"}},
		},
		Yongshen: map[string]any{
			"tiao_hou":    "qiongtong_tiaohou_v1 规则表实现",
			"strength":    "中和附近",
			"geju_status": "待profile裁断", "geju_detail": "待 selected rule profile 裁断",
			"balance_status": "仅受力估计，待profile裁断", "xi_shen": []string{"水"}, "yong_shen": []string{"金"},
		},
	})
	if view["day_master"] != "甲" || view["month_pillar"].(map[string]any)["branch"] != "亥" {
		t.Fatalf("chart view = %#v", view)
	}
	for _, key := range []string{"tiao_hou", "geju_status", "geju_detail", "balance_status", "selected_rule_profile", "xi_shen", "yong_shen"} {
		if _, ok := view[key]; ok {
			t.Errorf("unexpected chart fact %q", key)
		}
	}
	usage := view["扶抑法基础候选"].(map[string]any)
	if usage["yong_shen"].([]string)[0] != "金" || usage["xi_shen"].([]string)[0] != "水" {
		t.Fatal(usage)
	}
	rules := BuildCoreChartView(ChartViewInput{SelectedRuleProfile: RuleProfile{ID: "declared"}})
	if rules["selected_rule_profile"].(RuleProfile).ID != "declared" {
		t.Fatal(rules)
	}
}

func TestBuildDynamicFactsViewKeepsOnlyBoundedFields(t *testing.T) {
	view := BuildDynamicFactsView(ChartViewInput{
		Dayun:   map[string]any{"dayun_analyzed": []any{"甲午"}, "private": "drop"},
		Liunian: map[string]any{"liunian_year": 2026, "liunian_ganzhi": "丙午", "private": "drop"},
	})
	if _, ok := view["dayun"].(map[string]any)["private"]; ok {
		t.Fatalf("private dayun field leaked: %#v", view)
	}
	if _, ok := view["liunian"].(map[string]any)["private"]; ok {
		t.Fatalf("private liunian field leaked: %#v", view)
	}
}

func TestBuildCoreChartViewProjectsBoundedPatternCandidates(t *testing.T) {
	view := BuildCoreChartView(ChartViewInput{Yongshen: map[string]any{
		"geju_candidate":   "伤官格",
		"geju_combination": "伤官生财；伤官佩印",
	}})
	candidates, ok := view["pattern_candidates"].([]map[string]any)
	if !ok || len(candidates) != 3 {
		t.Fatalf("pattern candidates = %#v", view["pattern_candidates"])
	}
	if candidates[0]["name"] != "伤官格" || candidates[0]["origin"] != "month_command" {
		t.Fatalf("month candidate = %#v", candidates[0])
	}
}

func TestPeriodFactsKeepRelationsWithoutLeakingToolStatus(t *testing.T) {
	row := map[string]any{"ganZhi": "戊子", "dayun_chonghe": "子午冲", "quality": "待profile裁断", "quality_reason": map[string]any{"summary": "待规则裁断"}}
	input := ChartViewInput{Dayun: map[string]any{"dayun_analyzed": []any{row}}, Liunian: map[string]any{"current_dayun": row}}
	view := BuildDynamicFactsView(input)
	for _, period := range []map[string]any{DayunPeriods(view["dayun"].(map[string]any))[0], view["liunian"].(map[string]any)["current_dayun"].(map[string]any)} {
		if period["quality"] != nil || period["quality_reason"] != nil || period["dayun_chonghe"] != "子午冲" {
			t.Fatal(period)
		}
	}
	if row["quality"] == nil {
		t.Fatal("changed saved chart")
	}
}
