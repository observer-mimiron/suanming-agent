// 本文件属于 Manager，将已保存人物的明确本命盘字段查询准备为本地路由。
// 它按原话点名的人物和最新资料版本选盘，排盘、解读与含糊指代留给正常执行流程。
package runtime

import (
	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// LocalFactRoute 在没有待答问题且所指人物已有对应本命盘或完整出生资料时，批准对该盘的单字段查询。
func (e *Executor) LocalFactRoute(st *state.SessionState, message string) (policy.ApprovedRoute, bool) {
	if st == nil || st.Pending != nil {
		return policy.ApprovedRoute{}, false
	}
	fact, subject, birth := matchNatalFact(message, nil)
	if birth || fact == "" || subject == "" || isAmbiguousSubjectReference(subject) {
		return policy.ApprovedRoute{}, false
	}
	view := st.Clone()
	view.MigrateLegacyAssets()
	label, ok := boundLabel(view, contracts.AnswerPart{Subjects: []string{subject}})
	if !ok {
		return policy.ApprovedRoute{}, false
	}
	if _, found := view.FindSubject(label); !found {
		return policy.ApprovedRoute{}, false
	}
	view.SetActiveSubject(label)
	domain := fact.domain()
	// 解释未通过核验时可能只有资料入库。仍可用该人的最新版本重新计算请求的字段。
	hasChart := domain == "bazi" && view.HasBaziResult() || domain == "ziwei" && view.HasZiWeiResult()
	if !hasChart && !view.IsProfileComplete() {
		return policy.ApprovedRoute{}, false
	}
	return policy.ApprovedRoute{
		ConsultationKind:   contracts.ConsultationKindNatalChart,
		ConversationIntent: "consult",
		PrimaryDomain:      domain,
		TaskIntent:         "interpret_chart",
		Confidence:         1,
		Slots:              schemas.DecisionSlots{QuestionText: message, TargetSubject: label},
		Gate:               contracts.GateContract{Admitted: true, ExecutionMode: "execute", AllowedDomains: []string{domain}},
	}, true
}
