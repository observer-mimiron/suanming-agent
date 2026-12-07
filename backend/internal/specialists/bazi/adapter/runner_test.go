package adapter

import (
	"context"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/specialists"
)

func TestRunnerRejectsMissingRuntimeCapabilities(t *testing.T) {
	_, err := (&Runner{}).Run(context.Background(), specialists.Request{Session: &specialists.SessionView{}})
	if err == nil {
		t.Fatal("Run() error = nil, want missing runtime capabilities")
	}
}

func TestRunnerRejectsMissingSessionView(t *testing.T) {
	runner := &Runner{Port: RuntimePort{}}
	_, err := runner.Run(context.Background(), specialists.Request{})
	if err == nil {
		t.Fatal("Run() error = nil, want missing runtime capabilities or session view")
	}
}

func TestAnnualFactsOnlyReportsMissingInterpretation(t *testing.T) {
	for _, tc := range []struct {
		name, template, static, dynamic string
		wantMissing                     bool
	}{
		{"年度动态降级", "year", "model", baziSynthesisSourceFactsOnlyDegraded, true},
		{"年度本命降级", "year", baziSynthesisSourceFactsOnlyDegraded, "model", true},
		{"年度动态已形成", "year", "model", "model", false},
		{"普通专题事实降级", "topic", "model", baziSynthesisSourceFactsOnlyDegraded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terminal := &baziInternalGraphState{StaticAccepted: true, DynamicAccepted: true}
			terminal.ChartState.AnalysisPlan.WriterTemplate = tc.template
			terminal.AcceptedStatic.Source = tc.static
			terminal.AcceptedDynamic.Source = tc.dynamic
			result := specialists.Result{}
			recordAnnualMissingInterpretation(&result, terminal)
			if (len(result.MissingSlots) == 1 && result.MissingSlots[0] == "annual_interpretation") != tc.wantMissing {
				t.Fatalf("意图缺口=%v", result.MissingSlots)
			}
		})
	}
}
