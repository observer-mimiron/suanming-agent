// Package application 包含八字用例层的合同辅助函数。
//
// 本文件只保留共享的文本选择和错误分类辅助；
// 不负责改写模型综合结果、接受 partial 输出或执行恢复状态机。
package application

import "strings"

const (
	dynamicFlagMixedConstraint     = "吉中有阻"
	dynamicFlagVolatileOpportunity = "机会伴随强变动"
	dynamicFlagLimitationRemains   = "限制仍在"
	dynamicFlagStructureOnly       = "仅作结构观察"
)

var allowedDynamicConsistencyFlags = []string{
	dynamicFlagMixedConstraint,
	dynamicFlagVolatileOpportunity,
	dynamicFlagLimitationRemains,
	dynamicFlagStructureOnly,
}

// recoveryReasonText 把内部失败原因转为恢复记录；没有原因时使用固定降级说明。
func recoveryReasonText(cause error, fallback string) string {
	if cause == nil || strings.TrimSpace(cause.Error()) == "" {
		return fallback
	}
	return cause.Error()
}

// normalizeByAlias 只服务分析计划兼容值，不改写静态或动态综合结果。
func normalizeByAlias(value string, aliases map[string]string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if canonical, ok := aliases[value]; ok {
		return canonical
	}
	return value
}

// NormalizeByAlias maps a planner compatibility value to its canonical enum.
func NormalizeByAlias(value string, aliases map[string]string) string {
	return normalizeByAlias(value, aliases)
}

// firstNonEmptyTrim 返回第一个非空文本，供 runtime 投影选择确定性回退值。
func firstNonEmptyTrim(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
