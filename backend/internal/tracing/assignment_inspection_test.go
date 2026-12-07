// 任务交付有缺口时，即使 HTTP 正常，也要在运行检查中提示。
package tracing

import (
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
)

func TestInspectionDistinguishesMissingAnswersFromClarification(t *testing.T) {
	for _, tc := range []struct {
		state, reason, coverage string
		warn                    bool
	}{
		{"partial", "annual_interpretation", "unknown", true}, {"failed", "period", "missing", true}, {"blocked", "profile", "missing", false}, {"succeeded", "", "covered", false},
	} {
		tr := &TurnTrace{Status: "ok", TurnType: "agent_reading"}
		SetLocalExecutionSnapshot(tr, contracts.ExecutionSnapshot{PrimaryDomain: "bazi", Assignments: []contracts.AssignmentStatus{{PartID: "part-1", Domain: "bazi", State: tc.state, Reason: tc.reason, Coverage: tc.coverage}}})
		i := tr.BuildRunInspection()
		if hasDiagnostic(i.Diagnostics, "assignment.incomplete") != tc.warn || tc.warn && !strings.Contains(i.Summary.InspectionText, "未") {
			t.Fatal(tc, i)
		}
	}
}
