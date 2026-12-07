package application_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
	"github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
)

func TestNatalProjectionMatchesFreshAndRestoredChart(t *testing.T) {
	result, err := (&adapter.ZiWeiCalcTool{}).Execute(context.Background(), map[string]any{
		"year": 1990.0, "month": 5.0, "day": 20.0, "hour": 10.0, "longitude": 116.4074, "gender": "男",
	})
	if err != nil {
		t.Fatal(err)
	}
	chart := result.(map[string]any)
	// 流年中即使有同名宫位，也不能为本命命宫提供主星。
	chart["liunian"] = map[string]any{"palaces": []any{map[string]any{"name": "命宫", "major_stars": []any{map[string]any{"name": "天同"}}}}}
	raw, err := json.Marshal(chart)
	if err != nil {
		t.Fatal(err)
	}
	var restored map[string]any
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}

	facts := application.ReadNatalFacts(chart)
	if !reflect.DeepEqual(facts, application.ReadNatalFacts(restored)) {
		t.Fatal("宫位、主星或五行局在恢复后变化")
	}
	if len(facts.Palaces) != 12 || facts.SoulPalace().Branch != "子" || facts.SoulPalace().MajorStars != "七杀" || facts.FiveElementsClass != "火六局" || facts.YearPillar != "庚午" {
		t.Fatalf("本命投影不符: %+v", facts)
	}
	block := application.BuildDataBlock(chart)
	if block != application.BuildDataBlock(restored) {
		t.Fatal("恢复后的解读输入与新盘不一致")
	}
	for _, label := range []string{"**命宫地支**：子", "**命宫主星**：七杀", "**身宫地支**：", "**身宫主星**：", "**官禄宫地支**：", "**五行局**：火六局", "**生年年柱**：庚午"} {
		if !strings.Contains(block, label) {
			t.Errorf("缺少 %q", label)
		}
	}
	if facts.TimePillar == "" || !strings.Contains(block, "**排盘时柱**："+facts.TimePillar) {
		t.Fatal("排盘时柱未投影到紫微事实")
	}
}

func TestNatalProjectionDistinguishesEmptyAndMissingStars(t *testing.T) {
	for _, tt := range []struct {
		name string
		row  map[string]any
		want string
	}{
		{"缺少星表", map[string]any{"name": "命宫"}, ""},
		{"空宫", map[string]any{"name": "命宫", "major_stars": nil}, "无主星"},
		{"空数组", map[string]any{"name": "命宫", "major_stars": []any{}}, "无主星"},
		{"星名缺失", map[string]any{"name": "命宫", "major_stars": []any{map[string]any{}}}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := application.ReadNatalFacts(map[string]any{"palaces": []any{tt.row}, "soul_palace_branch": "子"}).SoulPalace()
			if got.Branch != "子" || got.MajorStars != tt.want {
				t.Fatalf("%+v", got)
			}
		})
	}
}
