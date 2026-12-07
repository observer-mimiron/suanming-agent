package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/adapter"
)

func TestAnnualPalaceLabelsSeparateSmallLimitFromAnnualLifePalace(t *testing.T) {
	params := map[string]any{"year": 1993.0, "month": 9.0, "day": 16.0, "hour": 10.0, "minute": 20.0, "longitude": 116.4074, "gender": "女", "target_year": 2027.0, "age": 35.0}
	raw, err := (&adapter.ZiWeiCalcTool{}).Execute(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	annual, err := (&adapter.ZiWeiLiuNianTool{}).Execute(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	chart := raw.(map[string]any)
	chart["liunian"] = annual
	encoded, err := json.Marshal(chart)
	var restored map[string]any
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	for _, source := range []map[string]any{chart, restored} {
		got := BuildDataBlock(source)
		for _, want := range []string{"**命宫地支**：", "**小限宫位**：交友宫", "**流年命宫**：未提供", `"year":2027`, `"year_branch":"未"`, "化禄"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %s", want, got)
			}
		}
		if source["liunian"].(map[string]any)["age_palace"] != "交友" || strings.Contains(got, "age_palace") {
			t.Fatal("应保留原工具字段，对专家使用明确的宫位名称")
		}
	}
}

func TestBuildDataBlockPreservesZiweiPromptContract(t *testing.T) {
	got := BuildDataBlock(map[string]any{
		"palaces": []interface{}{
			map[string]interface{}{
				"name": "命宫",
				"major_stars": []interface{}{
					map[string]interface{}{"name": "紫微"},
					map[string]interface{}{"name": "天机"},
				},
			},
			map[string]interface{}{
				"name": "身宫",
				"major_stars": []interface{}{
					map[string]interface{}{"name": "天相"},
				},
			},
		},
		"four_pillars": map[string]interface{}{"年柱": "甲子"},
		"wuxing_ju":    "水二局",
		"liunian":      map[string]interface{}{"year": 2026},
	})

	want := "**命宫主星**：紫微、天机\n" +
		"**身宫主星**：天相\n" +
		"**生年年柱**：甲子\n" +
		"**五行局**：水二局\n" +
		"**流年数据**：{\"year\":2026}\n\n" +
		"**⚠️ 紫微命盘数据已就绪，直接引用解读，禁止调用 ziwei_calc/ziwei_liunian。**\n"
	if got != want {
		t.Fatalf("BuildDataBlock() = %q, want %q", got, want)
	}
}

func TestBuildDataBlockUsesJSONFallbackForSparsePayload(t *testing.T) {
	got := BuildDataBlock(map[string]any{"raw": "value"})
	want := "<!-- 完整紫微命盘 JSON（供推理引用）\n{\"raw\":\"value\"}\n-->\n\n" +
		"**⚠️ 紫微命盘数据已就绪，直接引用解读，禁止调用 ziwei_calc/ziwei_liunian。**\n"
	if got != want {
		t.Fatalf("BuildDataBlock() sparse payload = %q, want %q", got, want)
	}
}

func TestBuildDataBlockReturnsEmptyForNilPayload(t *testing.T) {
	if got := BuildDataBlock(nil); got != "" {
		t.Fatalf("BuildDataBlock(nil) = %q, want empty", got)
	}
}

func TestBuildDataBlockKeepsEmptyPayloadFallback(t *testing.T) {
	got := BuildDataBlock(map[string]any{})
	want := "<!-- 完整紫微命盘 JSON（供推理引用）\n{}\n-->\n\n" +
		"**⚠️ 紫微命盘数据已就绪，直接引用解读，禁止调用 ziwei_calc/ziwei_liunian。**\n"
	if got != want {
		t.Fatalf("BuildDataBlock() empty payload = %q, want %q", got, want)
	}
}

func TestNatalProjectionShowsRecordedStarDetails(t *testing.T) {
	chart := map[string]any{"palaces": []map[string]any{{"name": "福德", "major_stars": []map[string]string{{"name": "天机", "brightness": "旺", "mutagen": "化科"}}, "minor_stars": []map[string]string{{"name": "文曲", "brightness": "平"}, {"name": "右弼"}}}}}
	got := BuildDataBlock(chart)
	for _, want := range []string{"**福德宫主星**：天机\n", "**福德宫主星状态**：天机（旺、化科）", "**福德宫辅星**：文曲（平）、右弼"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少 %s", want)
		}
	}
}

func TestNatalProjectionDistinguishesDimBrightnessFromNegatedTransformation(t *testing.T) {
	for _, tc := range []struct {
		name, brightness, mutagen, want string
	}{
		{"真实盘的亮度与化权", "不", "化权", "太阴（亮度不、化权）"},
		{"其他亮度与化权", "旺", "化权", "太阴（旺、化权）"},
		{"仅亮度", "不", "", "太阴（亮度不）"},
		{"仅化权", "", "化权", "太阴（化权）"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chart := map[string]any{"palaces": []any{map[string]any{"name": "夫妻", "is_body_palace": true, "major_stars": []any{map[string]any{"name": "太阳", "brightness": "得"}, map[string]any{"name": "太阴", "brightness": tc.brightness, "mutagen": tc.mutagen}}}}}
			if got := BuildDataBlock(chart); !strings.Contains(got, tc.want) {
				t.Fatalf("亮度与四化应区分：%s", got)
			}
		})
	}
}
