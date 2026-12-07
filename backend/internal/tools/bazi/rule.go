// This file belongs to the BaZi deterministic calculation layer.
// It owns BaZi calendar rule constants for this package.
// It computes reproducible BaZi facts; it must not generate narrative readings.
package bazi

const (
	// CalendarRuleVersion 标记整份八字缓存（含用神、格局）的可复用版本。
	// v3 统一藏干层级，按柱统计比肩，并以正官透干判断伤官见官。
	CalendarRuleVersion = "zi_zheng_true_solar_v3"
)
