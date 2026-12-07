// 本文件定义路由候选问题和任务检查结果。
// 只验证结构，人物和命盘绑定由 Manager 负责。
package contracts

import (
	"fmt"
	"slices"
	"strings"
)

// AnswerPart 描述用户要的结果；依赖引用同一请求中先前的阅读。
// ReadingScope 仅用于 reading：full 为整体解读，topic 为本命专题；缺省兼容旧路由。
type AnswerPart struct {
	Kind         string   `json:"kind"`
	Question     string   `json:"question"`
	Source       string   `json:"source"`
	Anchor       string   `json:"anchor"`
	Subjects     []string `json:"subjects,omitempty"`
	PeriodText   string   `json:"period_text,omitempty"`
	ReadingScope string   `json:"reading_scope,omitempty"`
	MethodText   string   `json:"method_text,omitempty"`
	Style        string   `json:"style,omitempty"`
	DependsOn    []int    `json:"depends_on,omitempty"`
}

// ValidateAnswerParts 校验工具及文本输出共用的候选问题合同。
func ValidateAnswerParts(parts []AnswerPart) error {
	if parts != nil && len(parts) == 0 {
		return fmt.Errorf("answer_parts 为空")
	}
	for i, p := range parts {
		if strings.TrimSpace(p.Question) == "" || strings.TrimSpace(p.Anchor) == "" || !slices.Contains([]string{"explicit", "context", "inferred"}, p.Source) {
			return fmt.Errorf("第 %d 问缺少问题、原文或来源", i+1)
		}
		if p.ReadingScope != "" && (p.Kind != "reading" || !slices.Contains([]string{"full", "topic"}, p.ReadingScope)) {
			return fmt.Errorf("第 %d 问的解读范围无效", i+1)
		}
		switch p.Kind {
		case "comparison", "synthesis":
			if len(p.DependsOn) < 2 {
				return fmt.Errorf("综合问题至少需要两项来源")
			}
		case "reading", "rephrase":
			if len(p.DependsOn) != 0 {
				return fmt.Errorf("基础问题包含无效引用")
			}
		default:
			return fmt.Errorf("未知的问题类型 %q", p.Kind)
		}
		for k, j := range p.DependsOn {
			if j < 0 || j >= i || parts[j].Kind != "reading" || slices.Contains(p.DependsOn[:k], j) {
				return fmt.Errorf("第 %d 问的依据无效", i+1)
			}
		}
	}
	return nil
}

// CloneAnswerParts 隔离待补资料及领域工作副本的切片。
func CloneAnswerParts(parts []AnswerPart) []AnswerPart {
	out := slices.Clone(parts)
	for i := range out {
		out[i].Subjects = slices.Clone(parts[i].Subjects)
		out[i].DependsOn = slices.Clone(parts[i].DependsOn)
	}
	return out
}

// AssignmentStatus 用不含私密资料的引用记录任务进度。
type AssignmentStatus struct {
	ID            string `json:"id"`
	PartID        string `json:"part_id"`
	Domain        string `json:"domain,omitempty"`
	SubjectID     string `json:"subject_id,omitempty"`
	OwnerID       string `json:"owner_id,omitempty"`
	PeriodStart   string `json:"period_start,omitempty"`
	PeriodEnd     string `json:"period_end,omitempty"`
	ReferenceTime string `json:"reference_time,omitempty"`
	PeriodSource  string `json:"period_source,omitempty"`
	Coverage      string `json:"coverage,omitempty"`
	Delivery      string `json:"delivery,omitempty"`
	Period        string `json:"period,omitempty"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
	Attempt       int    `json:"attempt"`
}
