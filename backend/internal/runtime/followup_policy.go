// This file belongs to the manager-owned runtime layer.
// It owns follow-up policy selection for this package.
// It owns execution contracts and Manager flow; specialists do not own final answers.
package runtime

import (
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// resolveFollowupPolicy 优先处理可直接查询的术语；其余追问默认重新解读，Manager 另行核实旧稿是否足以回答。
func resolveFollowupPolicy(st *state.SessionState, route policy.ApprovedRoute, message string) (mode string, directAnswer string) {
	if route.TaskIntent != "fortune_followup" {
		return "", ""
	}
	if text, ok := maybeDirectBaziGlossaryFollowup(st, route, message); ok {
		return followupModeDirect, text
	}
	return followupModeRerunSpecialist, ""
}
