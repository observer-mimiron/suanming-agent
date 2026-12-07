// Package adapter 负责把 runtime 提供的共享能力接到八字 Graph。
//
// 本文件适配领域值对象和 repair/事件端口，将 Graph 终态转为带年度覆盖信息的领域结果。
// 不导入 runtime，不拥有 Manager 会话，也不定义新的 Runner 接口。
package adapter

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/adk"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	baziapplication "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/application"
	bazidomain "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/domain"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
)

// AgentBuilder 由 runtime 注入内层 agent 构建能力。
type AgentBuilder interface {
	BuildEphemeralInnerAgent(context.Context, specialists.Config, *specialists.SessionView) (adk.Agent, error)
}

type baziCharterInput = bazidomain.CharterInput
type baziCharterState = bazidomain.CharterState
type baziCanonicalSynthesis = bazidomain.CanonicalSynthesis
type baziCanonicalUnit = bazidomain.CanonicalUnit
type baziStaticSynthesis = bazidomain.StaticSynthesis
type baziDynamicSynthesis = bazidomain.DynamicSynthesis
type baziLifetimeDayunSynthesis = bazidomain.LifetimeDayunSynthesis
type baziAnalysisPlan = bazidomain.AnalysisPlan
type baziEvidencePlan = bazidomain.EvidencePlan
type baziEvidenceBundle = bazidomain.EvidenceBundle
type baziEvidenceQuality = bazidomain.EvidenceQuality
type baziQueryPacket = bazidomain.QueryPacket
type baziCitation = bazidomain.Citation
type baziAssertion = bazidomain.Assertion
type baziAssertionKind = bazidomain.AssertionKind
type baziFactRef = bazidomain.FactRef
type baziClaimRef = bazidomain.ClaimRef
type baziRelationRef = bazidomain.RelationRef
type baziStructuredClaim = bazidomain.StructuredClaim
type baziStructuredStaticClaim = bazidomain.StructuredStaticClaim
type baziStructuredStaticSynthesis = bazidomain.StructuredStaticSynthesis
type baziStructuredPeriodClaim = bazidomain.StructuredPeriodClaim
type baziStructuredDynamicSynthesis = bazidomain.StructuredDynamicSynthesis
type BaziFactCapsule = bazidomain.FactCapsule
type baziRuntimeCatalog = bazidomain.ReferenceCatalog
type baziContractAudit = bazidomain.ContractAudit
type baziContractFailure = bazidomain.ContractFailure
type baziCanonicalDayunUnit = bazidomain.CanonicalDayunUnit

const (
	baziAssertionMainAxis            = bazidomain.AssertionMainAxis
	baziAssertionStrength            = bazidomain.AssertionStrength
	baziAssertionTiaohou             = bazidomain.AssertionTiaohou
	baziAssertionPatternUsage        = bazidomain.AssertionPatternUsage
	baziAssertionDayunPeriod         = bazidomain.AssertionDayunPeriod
	baziAssertionLiunian             = bazidomain.AssertionLiunian
	baziViolationMethodContract      = bazidomain.ViolationMethodContract
	baziViolationScopeEscalation     = bazidomain.ViolationScopeEscalation
	baziViolationUndeclaredFactClaim = bazidomain.ViolationUndeclaredFactClaim
)

func baziStaticRuntimeCatalogView(state baziCharterState) map[string]any {
	return bazidomain.StaticRuntimeCatalogView(state)
}
func baziDynamicRuntimeCatalogView(state baziCharterState) map[string]any {
	return bazidomain.DynamicRuntimeCatalogView(state)
}
func buildBaziFactCapsule(state baziCharterState) BaziFactCapsule {
	return bazidomain.FactCapsuleForState(state)
}
func baziDynamicPeriodRefs(state baziCharterState) []string {
	return bazidomain.DynamicPeriodRefs(state)
}
func buildBaziFactCapsulePromptView(state baziCharterState, includeDynamic bool) map[string]any {
	return bazidomain.BuildFactCapsulePromptView(state, includeDynamic)
}
func buildDynamicFactsView(input baziCharterInput) map[string]any {
	return baziapplication.BuildDynamicFactsView(input)
}
func buildBaziRuntimeCatalog(state baziCharterState) baziRuntimeCatalog {
	return bazidomain.BuildRuntimeCatalog(state)
}
func mapValue(src map[string]any, key string) map[string]any { return bazidomain.MapValue(src, key) }
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
func baziViolationError(code bazidomain.ViolationCode, field, assertionID, message string, missing, allowed []string) error {
	return bazidomain.NewValidationError(code, field, assertionID, message, missing, allowed)
}
func currentDayunIndexForInput(input baziCharterInput) int {
	return bazidomain.CurrentDayunIndexForInput(input)
}
func factRefsToStrings(refs []baziFactRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if value := string(ref); value != "" {
			out = append(out, value)
		}
	}
	return out
}
func strengthEvidenceSummary(yongshen map[string]any) string {
	return bazidomain.StrengthEvidenceSummary(yongshen)
}
func capsuleTiaohouDisplay(c BaziFactCapsule) string { return bazidomain.TiaohouDisplay(c) }
func staticPatternFactSummary(input baziCharterInput) string {
	return bazidomain.StaticPatternFactSummary(input)
}
func firstNonEmptyTrim(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
func isFactsOnlyStaticSynthesis(s baziStaticSynthesis) bool {
	return bazidomain.IsFactsOnlyStaticSynthesis(s)
}
func isFactsOnlyDynamicSynthesis(s baziDynamicSynthesis) bool {
	return bazidomain.IsFactsOnlyDynamicSynthesis(s)
}
func baziContractAuditSummary(audit baziContractAudit) string {
	return bazidomain.ContractAuditSummary(audit)
}

const baziSynthesisSourceFactsOnlyDegraded = bazidomain.FactsOnlySource

func knownBaziFactRefs(state baziCharterState) map[string]struct{} {
	return bazidomain.KnownFactRefs(state)
}
func knownBaziClaimRefs(profile bazidomain.RuleProfile) map[string]struct{} {
	return bazidomain.KnownClaimRefs(profile)
}
func isKnownBaziFactRef(ref baziFactRef, known map[string]struct{}) bool {
	return bazidomain.IsKnownFactRef(ref, known)
}
func claimRefAllowsAssertionKind(profile bazidomain.RuleProfile, ref string, kind baziAssertionKind) bool {
	return bazidomain.ClaimRefAllowsAssertionKind(profile, ref, kind)
}
func baziTraceAttrsForContractFailure(stage string, err error) map[string]any {
	failure, ok := baziapplication.ContractFailureFromError(stage, err)
	if !ok {
		return nil
	}
	return map[string]any{
		"bazi.contract.failure_class":   failure.Class,
		"bazi.contract.recovery_policy": failure.RecoveryPolicy,
		"bazi.contract.finding_code":    failure.FindingCode,
		"bazi.contract.finding_field":   failure.Field,
	}
}
func baziViolationFromError(err error) (bazidomain.ValidationViolation, bool) {
	return bazidomain.ViolationFromError(err)
}
func baziContractFailureFromError(stage string, err error) (baziContractFailure, bool) {
	return baziapplication.ContractFailureFromError(stage, err)
}
func recordGraphFailure(_ context.Context, failure *graphFailure, domain, stage string, err error) error {
	if failure == nil || err == nil {
		return nil
	}
	failure.FailureClass = "invariant_failure"
	failure.FailureStage = stage
	failure.FailureCode = "BAZI_GRAPH_NODE_FAILED"
	failure.Domain = domain
	failure.Retryable = true
	failure.Message = err.Error()
	return nil
}
func graphFailureError(failure graphFailure) error {
	if failure.FailureClass == "" && failure.FailureCode == "" && failure.Message == "" {
		return nil
	}
	return fmt.Errorf("%s: %s", firstNonEmptyTrim(failure.FailureCode, failure.FailureClass), failure.Message)
}
func validateEvidenceBundlePreconditions(state baziCharterState) error {
	return bazidomain.ValidateEvidenceBundlePreconditions(state)
}
func validateStaticSynthesisResult(state baziCharterState, synthesis baziStaticSynthesis) error {
	return bazidomain.ValidateStaticSynthesisResult(state, synthesis)
}
func validateDynamicSynthesisAfterGraphNormalization(state baziCharterState) error {
	return bazidomain.ValidateDynamicSynthesisAfterGraphNormalization(state)
}
func projectCanonicalStaticSynthesis(state baziCharterState, canonical baziCanonicalSynthesis) baziStaticSynthesis {
	return baziapplication.ProjectCanonicalStaticSynthesis(state, canonical)
}
func projectCanonicalDynamicSynthesis(state baziCharterState, canonical baziCanonicalSynthesis, static baziStaticSynthesis) baziDynamicSynthesis {
	return baziapplication.ProjectCanonicalDynamicSynthesis(state, canonical, static)
}
func canonicalFailureFactsOnly(state baziCharterState, err error, auditCode, fallback string) (baziStaticSynthesis, baziDynamicSynthesis) {
	return baziapplication.CanonicalFailureFactsOnly(state, err, auditCode, fallback)
}
func canonicalDynamicFailureFactsOnly(state baziCharterState, static baziStaticSynthesis, err error) baziDynamicSynthesis {
	return baziapplication.CanonicalDynamicFailureFactsOnly(state, static, err)
}

// RuntimePort is the shared runtime capability surface used by the adapter.
// It contains only callbacks needed by the existing Graph and model stages.
type RuntimePort struct {
	Builder  AgentBuilder
	Registry *tools.Registry
	Sink     EventSink
}

// Executor 是八字 adapter 的单轮执行宿主，由 runtime 注入共享能力。
// 它不拥有 Manager 会话，也不负责跨领域调度。
type Executor struct {
	builder    AgentBuilder
	reg        *tools.Registry
	toolRunner *tools.ToolRunner
	port       RuntimePort
}

// graphFailure 是 adapter 内部的可序列化失败投影，不携带 runtime 错误对象。
type graphFailure struct {
	FailureClass string
	FailureStage string
	FailureCode  string
	Domain       string
	Retryable    bool
	Degraded     bool
	Message      string
	MissingRefs  []string
	AllowedRefs  []string
}

func (f graphFailure) hasFailure() bool {
	return f.FailureClass != "" || f.FailureCode != "" || f.Message != ""
}

// Runner 是八字 Graph 所需的运行时适配器。
// 它持有注入的共享能力，不拥有 Manager 会话或跨领域协调。
type Runner struct {
	Port RuntimePort
}

// Run 使用注入的能力执行所问八字任务，返回正文明细或执行错误。年度只有盘面事实时同时报告解读缺口。
func (r *Runner) Run(ctx context.Context, req specialists.Request) (specialists.Result, error) {
	if r == nil || r.Port.Builder == nil {
		return specialists.Result{}, fmt.Errorf("bazi adapter runner requires runtime capabilities")
	}
	if req.Session == nil {
		return specialists.Result{}, fmt.Errorf("bazi adapter runner requires session view")
	}
	executor := &Executor{
		builder:    r.Port.Builder,
		reg:        r.Port.Registry,
		toolRunner: tools.NewToolRunner(r.Port.Registry),
		port:       r.Port,
	}
	result, err := executor.runBaziDomainGraph(ctx, r.Port.Sink, req)
	if err != nil {
		return specialists.Result{}, err
	}
	text, err := baziGraphTerminalText(result)
	if err != nil {
		return specialists.Result{}, err
	}
	out := specialists.Result{Domain: "bazi", Summary: text, AssignmentID: req.AssignmentID, OwnerID: req.OwnerID}
	terminal, ok := result.Payload.(*baziInternalGraphState)
	if ok {
		recordAnnualMissingInterpretation(&out, terminal)
		if req.AssignmentID != "" && (req.BaziReadingScope == "topic" || req.BaziReadingScope == "full") {
			out.EvidenceSummary = readingMethodEvidence(terminal)
		}
	}
	if ok && terminal.EvidenceValidated && terminal.DynamicAccepted && terminal.AcceptedDynamic.Source != baziSynthesisSourceFactsOnlyDegraded && terminal.AcceptedDynamic.CurrentTrend != "" && terminal.RecoveryCode == "" {
		if y := terminal.ChartInput.Liunian["liunian_year"]; y != nil {
			out.ActualPeriod = fmt.Sprint(y) + "年"
			if req.AssignmentID != "" && req.Period != "" {
				out.EvidenceSummary = annualMethodEvidence(terminal, req.Period, out.ActualPeriod)
			}
		}
	}
	return out, nil
}

// readingMethodEvidence 区分通过领域合同的解读、它的限定条件与本轮实际检索到的引文。
// 模型裁断只作为待核验的解释；没有检索到原句时不能把裁断当成独立的古籍出处。
func readingMethodEvidence(terminal *baziInternalGraphState) string {
	static := terminal.AcceptedStatic
	if !terminal.EvidenceValidated || !terminal.StaticAccepted || !static.ContractAudit.Compliant ||
		terminal.RecoveryCode != "" || static.Source == baziSynthesisSourceFactsOnlyDegraded {
		return ""
	}
	bundle := terminal.ChartState.EvidenceBundle
	bundle.Background = nil
	source := baziapplication.BuildEvidenceBundleView(bundle, true)
	source["领域解读（仍须核对盘面及是否切题）"] = static.PatternOutcome
	source["盘面强弱依据"] = bazidomain.ChartStrengthEvidence(terminal.ChartState.Input)
	source["格局是否成立"] = static.PatternEvaluation
	if terminal.ChartState.AnalysisPlan.WriterTemplate == "full" {
		source["本命总断"] = static.MainAxis
		source["调候判断"] = static.TiaohouAnchor
		source["岁运盘面"] = bazidomain.BuildDynamicFactsView(bazidomain.ChartViewInput{
			Dayun: terminal.ChartState.Input.Dayun, Liunian: terminal.ChartState.Input.Liunian,
		})
	}
	source["依据与限制"] = static.PatternBasis + "。" + static.CounterEvidence
	raw, err := json.Marshal(source)
	if err != nil {
		return ""
	}
	return string(raw)
}

// annualMethodEvidence 仅向所问年份传递同年已核准的动态解读；检索阶段不符时不附年度引文。
func annualMethodEvidence(terminal *baziInternalGraphState, requested, actual string) string {
	dyn := terminal.AcceptedDynamic
	if requested == "" || actual != requested || !terminal.EvidenceValidated || !terminal.DynamicAccepted ||
		!dyn.ContractAudit.Compliant || dyn.Source == baziSynthesisSourceFactsOnlyDegraded || terminal.RecoveryCode != "" || dyn.CurrentTrend == "" {
		return ""
	}
	source := map[string]any{}
	bundle := terminal.ChartState.EvidenceBundle
	if bundle.Stage == "dynamic" {
		bundle.Background = nil
		source = baziapplication.BuildEvidenceBundleView(bundle, true)
	}
	source["所问年份"] = actual
	source["年度解读（仍须核对是否支持具体所问）"] = dyn.LiunianFocus
	source["趋势"] = dyn.CurrentTrend
	source["限制与反证"] = dyn.ConsistencyFlags
	raw, err := json.Marshal(source)
	if err != nil {
		return ""
	}
	return string(raw)
}

// recordAnnualMissingInterpretation 告诉主控年度问题只拿到了事实，不能作为已完成的年度解读。
func recordAnnualMissingInterpretation(out *specialists.Result, terminal *baziInternalGraphState) {
	if terminal == nil || terminal.ChartState.AnalysisPlan.WriterTemplate != "year" {
		return
	}
	staticFactsOnly := terminal.StaticAccepted && terminal.AcceptedStatic.Source == baziSynthesisSourceFactsOnlyDegraded
	dynamicFactsOnly := terminal.DynamicAccepted && terminal.AcceptedDynamic.Source == baziSynthesisSourceFactsOnlyDegraded
	if staticFactsOnly || dynamicFactsOnly {
		out.MissingSlots = append(out.MissingSlots, specialists.MissingAnnualInterpretation)
	}
}

// EventSink is the runtime-owned event callback projected into the adapter.
type EventSink func(context.Context, Event) error

// Event is the adapter's transport-neutral event envelope.
type Event struct {
	Type string
	Data any
}

// RuntimeFailure 保留旧名称，实际使用公共 runner 失败合同。
type RuntimeFailure = specialists.Failure

func graphFailureFromError(domain, stage string, err error) graphFailure {
	if err == nil {
		return graphFailure{}
	}
	return graphFailure{FailureClass: "invariant_failure", FailureStage: stage, FailureCode: "BAZI_GRAPH_NODE_FAILED", Domain: domain, Retryable: true, Message: err.Error()}
}

const (
	failureClassModelContractViolation = "model_contract_violation"
	failureClassArtifactMissing        = "artifact_missing"
	failureStageFinalWriter            = "final_writer"
	baziRecoveryPolicyHardError        = bazidomain.RecoveryPolicyHardError
	baziRecoveryPolicyRetryOnly        = bazidomain.RecoveryPolicyRetryOnly
	baziRecoveryPolicyStaticFactsOnly  = bazidomain.RecoveryPolicyStaticFactsOnly
	baziRecoveryPolicyDynamicFactsOnly = bazidomain.RecoveryPolicyDynamicFactsOnly
	baziRecoveryPolicyFullFactsOnly    = bazidomain.RecoveryPolicyFullFactsOnly
)

func emitEventWithTrace(ctx context.Context, sink EventSink, event Event, _ map[string]any) error {
	if sink == nil {
		return nil
	}
	return sink(ctx, event)
}

func baziSynthesisRuntimeFailure(stage, code string, cause error) error {
	return &RuntimeFailure{
		Class: failureClassModelContractViolation, Stage: stage, Domain: "bazi",
		Code: code, Retryable: true, UserVisible: true,
		Message: baziSynthesisFailureMessage(stage, cause),
		Cause:   cause,
	}
}

// baziSynthesisFailureMessage keeps user-visible contract failures specific without exposing candidate text.
func baziSynthesisFailureMessage(stage string, cause error) string {
	if failure, ok := baziapplication.ContractFailureFromError(stage, cause); ok {
		switch failure.Class {
		case bazidomain.ContractFailureEvidenceOverclaim:
			return "证据主题不足，已停止展示过度裁断。请稍后重试。"
		case bazidomain.ContractFailureDomainUnauthorized:
			return "岁运综合越过授权领域，已停止展示不稳定内容。请稍后重试。"
		case bazidomain.ContractFailureFactConflict, bazidomain.ContractFailureMethodContract:
			return "候选推演与事实或方法合同冲突，已停止展示不稳定内容。请稍后重试。"
		}
	}
	return "本轮八字综合未通过结构化合同校验，已停止展示不稳定内容。请稍后重试。"
}
