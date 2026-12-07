// 验证分题核验员收到的命理方法依据来自这一次成功检索到的原文。
package adapter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReadingMethodEvidenceRetainsSourceAndConflict(t *testing.T) {
	state := &baziInternalGraphState{StaticAccepted: true, EvidenceValidated: true}
	state.AcceptedStatic.ContractAudit.Compliant = true
	state.AcceptedStatic.StrengthBalance = "精力与放手空间受挤压"
	state.ChartState.Input.Yongshen = map[string]any{"strength": "偏弱"}
	state.AcceptedStatic.PatternEvaluation = "暂不定评"
	state.ChartState.EvidenceBundle = baziEvidenceBundle{Citations: []baziCitation{{Classic: "合成书", Quotes: []string{"测试引文"}}}, Background: []string{"未核实片段"}, Conflicts: []string{"另有相反规则"}}
	got := readingMethodEvidence(state)
	if strings.Contains(got, "放手空间") || !strings.Contains(got, "日主偏弱") || !strings.Contains(got, "暂不定评") || !strings.Contains(got, "测试引文") || !strings.Contains(got, "另有相反规则") || strings.Contains(got, "未核实片段") {
		t.Fatal(got)
	}
	state.AcceptedStatic.Source = baziSynthesisSourceFactsOnlyDegraded
	if got := readingMethodEvidence(state); got != "" {
		t.Fatalf("仅盘面降级仍携带解读材料：%s", got)
	}
}

func TestAnnualReadingEvidenceBoundToAcceptedYear(t *testing.T) {
	s := &baziInternalGraphState{DynamicAccepted: true, EvidenceValidated: true}
	s.AcceptedDynamic.ContractAudit.Compliant = true
	s.AcceptedDynamic.LiunianFocus = "合成年度解释，成立条件待观察"
	s.AcceptedDynamic.CurrentTrend = "合成趋势"
	s.ChartState.EvidenceBundle = baziEvidenceBundle{Stage: "dynamic", Citations: []baziCitation{{Classic: "测试用书", Quotes: []string{"合成年度引文"}}}, Background: []string{"未核片段"}}
	for _, tc := range []struct {
		request, actual string
		degraded        bool
		want            bool
	}{{"2032年", "2032年", false, true}, {"2031年", "2032年", false, false}, {"2032年", "2032年", true, false}, {"", "", false, false}} {
		s.AcceptedDynamic.Source = "model"
		if tc.degraded {
			s.AcceptedDynamic.Source = baziSynthesisSourceFactsOnlyDegraded
		}
		got := annualMethodEvidence(s, tc.request, tc.actual)
		if (got != "") != tc.want || tc.want && (!strings.Contains(got, "合成年度引文") || !strings.Contains(got, "成立条件待观察") || strings.Contains(got, "未核片段")) {
			t.Fatalf("年度证据绑定错误 %+v %s", tc, got)
		}
	}
}

func TestTopicStaticJudgmentOnlyReceivesChartSources(t *testing.T) {
	const question = "我改稿时老删开头，可能遇到什么困难"
	var state baziCharterState
	state.Input.UserQuestion = question
	state.AnalysisPlan.WriterTemplate = "topic"
	state.EvidencePlan.EvidenceGaps = []string{question}
	state.EvidenceBundle = baziEvidenceBundle{Background: []string{question}, Citations: []baziCitation{{Classic: "合成书", Quotes: []string{"核实引文"}}}}
	task, data := staticJudgmentInput(state, question)
	raw, err := json.Marshal(data)
	if err != nil || strings.Contains(task+string(raw), "改稿") || !strings.Contains(string(raw), "核实引文") {
		t.Fatalf("专题静态裁断输入错误：%s %s %v", task, raw, err)
	}
	state.AnalysisPlan.WriterTemplate = "year"
	task, _ = staticJudgmentInput(state, question)
	if task != question {
		t.Fatal("年度原问丢失")
	}
}
