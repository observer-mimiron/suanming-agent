// package adapter 包含 Manager 拥有的执行主链。
//
// 本文件分别配置古籍检索规划和八字解读节点所需的指令、模型与输出合同；
// 不负责 Graph 拓扑、会话所有权或最终答复。
package adapter

import (
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/prompts"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
)

// baziEvidencePlannerConfig 构造受限证据规划模型，将当前问题和命盘事实改写为最多两条按典籍限定的查询。
func baziEvidencePlannerConfig() specialists.Config {
	return specialists.Config{
		Domain: "bazi", Name: "bazi_evidence_planner", Description: "八字证据规划器",
		Instruction: prompts.BaziEvidencePlannerInstruction, StructuredSchema: structuredSchemaBaziEvidencePlan,
		UseFastModel: true, UseJSONMode: true,
	}
}

// baziStaticSynthesisConfig 为本命综合配置完整判读规则及四项裁断合同。
func baziStaticSynthesisConfig() specialists.Config {
	return newBaziSynthesisConfig("bazi_static_synthesis", "八字静态综合器", prompts.BaziStaticSynthesisInstruction, structuredSchemaBaziStaticSynthesis)
}

// baziDynamicSynthesisConfig 为当前大运与流年配置对应的裁断合同。
func baziDynamicSynthesisConfig() specialists.Config {
	return newBaziSynthesisConfig("bazi_dynamic_synthesis", "八字动态综合器", prompts.BaziDynamicSynthesisInstruction, structuredSchemaBaziDynamicSynthesis)
}

// baziLifetimeDayunSynthesisConfig owns the all-period reading and must remain
// separate from the current-period dynamic contract.
func baziLifetimeDayunSynthesisConfig() specialists.Config {
	return newBaziSynthesisConfig("bazi_lifetime_dayun_synthesis", "八字全程大运综合器", prompts.BaziLifetimeDayunSynthesisInstruction, structuredSchemaBaziLifetimeDayunSynthesis)
}

// newBaziSynthesisConfig 给实际作出解读的节点提供共同方法、边界和本阶段指令。
func newBaziSynthesisConfig(name, description, instruction, schemaName string) specialists.Config {
	return specialists.Config{
		UseJSONMode:          true,
		Domain:               "bazi",
		Name:                 name,
		Description:          description,
		Instruction:          strings.TrimSpace(prompts.BaziMethodologyCharterInstruction + "\n\n" + prompts.BaziConstitutionInstruction + "\n\n" + instruction),
		InjectSessionContext: false,
		StructuredSchema:     schemaName,
	}
}
