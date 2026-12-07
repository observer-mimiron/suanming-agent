package adapter

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/prompts"
	"testing"
)

func TestBaziRecoverFactsNodeMarksMissingCurrentPeriod(t *testing.T) {
	in := &baziInternalGraphState{Phase: baziPhaseDynamic}

	if _, err := (&Executor{}).baziRecoverFactsNode(context.Background(), in); err != nil {
		t.Fatalf("baziRecoverFactsNode() error = %v", err)
	}
	if in.TerminationReason != "current_period_unavailable" {
		t.Fatalf("termination reason = %q, want current_period_unavailable", in.TerminationReason)
	}
}

func TestDeterministicBaziAnalysisPlanUsesStableTemplates(t *testing.T) {
	full := deterministicBaziAnalysisPlan("男，1990年5月20日巳时，北京，分析八字", false)
	if full.WriterTemplate != "full" || !full.NeedLifetimeDayun || !full.NeedDynamic {
		t.Fatalf("full chart plan = %+v", full)
	}
	topic := deterministicBaziAnalysisPlan("我的财运怎么样", false)
	if topic.WriterTemplate != "topic" || topic.NeedLifetimeDayun || topic.NeedDynamic {
		t.Fatalf("topic plan = %+v", topic)
	}
	year := deterministicBaziAnalysisPlan("今年财运如何", false)
	if year.WriterTemplate != "year" || year.RetrievalStage != "dynamic" || !year.NeedDynamic || year.NeedLifetimeDayun {
		t.Fatalf("year plan = %+v", year)
	}
}

func TestExplicitTopicSelectsWorkIndependentlyOfSubjectVocabulary(t *testing.T) {
	for _, question := range []string{"只看学业", "只看选科偏好", "请分析八字，只聊人际相处", "先看学习习惯", "不用看大运和流年，只看学业"} {
		plan := deterministicBaziAnalysisPlan(question, false)
		if plan.WriterTemplate != "topic" || plan.NeedLifetimeDayun || plan.NeedDynamic {
			t.Errorf("%q unexpectedly selected %+v", question, plan)
		}
	}
}

func TestBaziYearFocusUsesRequestedPeriodWithoutTreatingBirthYearAsTarget(t *testing.T) {
	for _, msg := range []string{"2027年事业如何？", "我明年的事业如何？", "1990年5月20日出生，2027年财运如何？", "2001年6月12日16点25分 女 上海 看2027年事业"} {
		if plan := deterministicBaziAnalysisPlan(msg, false); plan.WriterTemplate != "year" || !plan.NeedDynamic {
			t.Fatalf("%q: %+v", msg, plan)
		}
	}
	if plan := deterministicBaziAnalysisPlan("1990年5月20日巳时，北京，帮我看看我的事业", false); plan.WriterTemplate != "topic" {
		t.Fatalf("%+v", plan)
	}
	if plan := deterministicBaziAnalysisPlan("2001年6月12日16点25分 女 上海", false); plan.WriterTemplate != "full" || !plan.NeedLifetimeDayun {
		t.Errorf("只交出生资料应走完整本命解读: %+v", plan)
	}
	if plan := deterministicBaziAnalysisPlan("2001年6月12日16点25分 女 上海 想看事业", false); plan.WriterTemplate != "topic" {
		t.Errorf("问事业应走专题解读: %+v", plan)
	}
}

// TestTopicHintAndExplicitBounds 检查新旧决策、方法名和用户指定年份的优先级。
func TestTopicHintAndExplicitBounds(t *testing.T) {
	for _, tc := range []struct {
		q    string
		hint bool
		want string
	}{
		{"更适合团队创作还是个人设计", true, "topic"}, {"请完整分析我的八字", true, "full"}, {"先看整体", true, "full"},
		{"只看八字", false, "full"}, {"不只看学业，还要完整分析", false, "full"}, {"只问2027年选科", true, "year"}, {"只看3月的学业", true, "year"},
		{"不看2027年，只看选科", false, "topic"}, {"不用看大运，只问明年的学业", true, "year"},
	} {
		plan := deterministicBaziAnalysisPlan(tc.q, tc.hint)
		if plan.WriterTemplate != tc.want || plan.NeedLifetimeDayun != (tc.want == "full") || plan.NeedDynamic != (tc.want != "topic") {
			t.Errorf("%q (%v) = %+v", tc.q, tc.hint, plan)
		}
	}
}

// TestStageInputsKeepContentAndApplicableInstructions 核对紧凑编码保留字符串内容，判读节点保留方法合同。
func TestStageInputsKeepContentAndApplicableInstructions(t *testing.T) {
	const value = "第一行  有空格。\n第二行含引号“月令”。"
	const question = "学业 {{payload}}"
	prompt := buildBaziCharterPrompt("静态综合", question, map[string]string{"原句": value})
	instruction, payload, ok := strings.Cut(prompt, "输入数据：\n")
	if !strings.Contains(instruction, "当前阶段：静态综合\n用户问题："+question+"\n") {
		t.Fatal("stage task template must preserve the stage and the original question")
	}
	if !strings.Contains(instruction, "JSON") {
		t.Fatal("JSON mode requires an explicit JSON instruction in the task message")
	}
	var decoded map[string]string
	if !ok || strings.Contains(payload, "\n") || json.Unmarshal([]byte(payload), &decoded) != nil || decoded["原句"] != value {
		t.Fatalf("unexpected encoded payload %q", payload)
	}
	planner := baziEvidencePlannerConfig()
	if planner.Instruction != prompts.BaziEvidencePlannerInstruction || !planner.UseFastModel || !planner.UseJSONMode || planner.StructuredSchema != structuredSchemaBaziEvidencePlan {
		t.Fatalf("planner lost retrieval contract")
	}
	for _, instruction := range []string{baziStaticSynthesisConfig().Instruction, baziDynamicSynthesisConfig().Instruction, baziLifetimeDayunSynthesisConfig().Instruction} {
		if !strings.Contains(instruction, strings.TrimSpace(prompts.BaziMethodologyCharterInstruction)) || !strings.Contains(instruction, strings.TrimSpace(prompts.BaziConstitutionInstruction)) {
			t.Fatal("judgment node lost methodology")
		}
	}
}

func TestReadingScopeHonorsExplicitQuestionBounds(t *testing.T) {
	for _, tc := range []struct {
		q, scope, want string
		hint           bool
	}{
		{"姐姐的财运和命盘", "full", "full", true},
		{"妹妹与同学相处", "topic", "topic", true},
		{"只看学业，不看大运", "full", "topic", false},
		{"整体解读我的八字命盘（本命格局、五行取用、大运与当前流年）", "full", "full", false},
		{"2027年学业", "full", "year", false},
		{"不看2027年，只看学业", "topic", "topic", true},
		{"我的财运怎么样", "", "topic", false},
	} {
		plan := deterministicBaziAnalysisPlanForScope(tc.q, tc.hint, tc.scope)
		if plan.WriterTemplate != tc.want || plan.NeedLifetimeDayun != (tc.want == "full") || plan.NeedDynamic != (tc.want != "topic") {
			t.Errorf("%q scope=%q: %+v", tc.q, tc.scope, plan)
		}
	}
}
