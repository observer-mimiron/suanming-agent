// 本文件属于 Manager，将已保存命盘的明确字段查询准备为本地路由。
// 它只识别可读取的本人事实，不负责排盘、解读或推断新的用户意图。
package runtime

import (
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// LocalFactRoute 在无待答问题且已有本人有效八字盘时，批准单项明确字段查询。
func (e *Executor) LocalFactRoute(st *state.SessionState, message string) (policy.ApprovedRoute, bool) {
	if st == nil || st.Pending != nil {
		return policy.ApprovedRoute{}, false
	}
	fact, subject, birth := matchNatalFact(message, nil)
	if birth || subject != "自己" || (fact != dayMasterFact && fact != fourPillarsFact) {
		return policy.ApprovedRoute{}, false
	}
	view := st.Clone()
	self := resolveSelfAlias(view, nil)
	if self == "" {
		return policy.ApprovedRoute{}, false
	}
	view.SetActiveSubject(self)
	if !view.HasBaziResult() {
		return policy.ApprovedRoute{}, false
	}
	return policy.ApprovedRoute{
		ConsultationKind:   contracts.ConsultationKindNatalChart,
		ConversationIntent: "consult",
		PrimaryDomain:      "bazi",
		TaskIntent:         "interpret_chart",
		Confidence:         1,
		Slots:              schemas.DecisionSlots{QuestionText: message, TargetSubject: self},
		Gate:               contracts.GateContract{Admitted: true, ExecutionMode: "execute", AllowedDomains: []string{"bazi"}},
	}, true
}
