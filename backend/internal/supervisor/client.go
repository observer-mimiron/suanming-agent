// Package supervisor 提供三层防御的路由决策系统，将 LLM 输出转换为结构化 SupervisorDecision。
//
// # 架构概览
//
// 整个包围绕一个核心职责：将用户的自然语言消息转换为可执行的结构化路由决策。
// 这个转换过程通过三层防御机制实现：
//
//	第 1 层 — 结构化输出（structuredDecide / RouteEngine）：
//	  通过 tool calling 机制引导模型输出符合 SupervisorDecision JSON schema 的结构化数据。
//	  运行时将此 schema 绑定为强制工具调用，提供 schema 级约束。失败时附带校验错误反馈重试 1 次。
//
//	第 2 层 — 文本生成 + 校验重试（textDecide）：
//	  回退到纯文本生成，通过提示词引导模型输出 JSON，解析后在应用层校验。
//	  校验失败时注入具体错误反馈，最多重试 3 次。
//
//	第 3 层 — 安全降级（fallbackExtract / safeFallback）：
//	  文本不符合合同可继续尝试简化提取；服务拒绝请求或最终不可用时返回错误，
//	  避免使用假定的咨询意图要求用户重复提供资料。
//
// # 调用入口
//
//   - Client.Approve：orchestrator 的主入口，决策 → 策略应用 → 规范化
//   - Client.Decide：仅执行 LLM 决策，用于需要原始 Decision 的场景
//   - Client.ExtractProfile：轻量级资料补抽，不参与主路由
//
// # 文件分工
//
//   - client.go：核心 Client、三层防御、决策解析与校验
//   - adk_engine.go：Eino ADK 引擎实现（RouteEngine 接口）
//   - approved_route.go：路由审批与规范化修正
//   - decision_contract.go：工具参数类型、重试消息契约

package supervisor

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/observability"
	"github.com/observer-mimiron/suanming-agent/internal/prompts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/structured"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

const supervisorTextFallbackSchema = "supervisor.text_fallback"

// supervisorTextFallbackSchemaJSON 是 text fallback 使用的可审阅 Draft-07 合同唯一来源。
//
//go:embed schemas/supervisor-text-fallback-draft-07.json
var supervisorTextFallbackSchemaJSON []byte

func init() {
	if err := structured.RegisterJSON(supervisorTextFallbackSchema, supervisorTextFallbackSchemaJSON); err != nil {
		panic(err)
	}
}

// RouteEngine 是结构化路由引擎接口，当前固定由 Eino ADK 实现。
type RouteEngine interface {
	Decide(ctx context.Context, prompt, msg string) (schemas.SupervisorDecision, error)
}

// ClientOption 是 Client 构造函数的选项函数。
type ClientOption func(*Client)

func WithRouteEngine(engine RouteEngine) ClientOption {
	return func(c *Client) {
		c.routeEngine = engine
	}
}

// WithSemanticRouter 注入 semantic router，用于 applyExplicitMethodPreference。
// 传 nil 等于不启用（走 regex 兜底）。
func WithSemanticRouter(router intent.Router) ClientOption {
	return func(c *Client) {
		c.router = router
	}
}

// WithRouterMode 设置 semantic router 的运行模式：off | shadow | enforce。
func WithRouterMode(mode string) ClientOption {
	return func(c *Client) {
		c.routerMode = mode
	}
}

// WithCheapGateReporter 注入 cheap gate 命中样本记录器。
func WithCheapGateReporter(reporter *observability.CheapGateReporter) ClientOption {
	return func(c *Client) {
		c.reporter = reporter
	}
}

// loadSupervisorPrompt 在运行时指向 buildSupervisorPrompt，测试中可替换为返回固定提示词的函数。
var loadSupervisorPrompt = buildSupervisorPrompt

// Client 调用 LLM supervisor 并返回结构化路由决策。
type Client struct {
	flash       llm.Chat
	routeEngine RouteEngine
	router      intent.Router // semantic router；nil 走 regex 兜底
	routerMode  string        // off | shadow | enforce
	reporter    *observability.CheapGateReporter
}

// NewClient 创建一个由 flash 模型驱动的 supervisor 客户端，可传入选项配置路由引擎。
func NewClient(flash llm.Chat, opts ...ClientOption) *Client {
	client := &Client{flash: flash}
	for _, opt := range opts {
		opt(client)
	}
	return client
}

// Decide 通过三层防御机制运行 supervisor 决策：
//
//	第 1 层 — structuredDecide（结构化输出）：
//	  通过 Eino ADK route engine 使用 tool calling 获取受约束的结构化结果。
//
//	第 2 层 — textDecide（提示词 + 验证 + 重试）：
//	  如果第 1 层失败（API 错误或持续验证失败），回退到纯文本生成。
//	  提示模型输出 JSON，解析并验证响应，将具体的错误反馈注入重试提示词中。
//	  最多 3 次尝试。
//
//	第 3 层 — fallbackExtract / safeFallback：
//	  如果所有第 2 层尝试均失败，回退到简化的提取提示词，不进行复杂路由。
//	  请求被永久拒绝或模型最终不可用时返回空决策，由外层投影为服务错误。
func (c *Client) Decide(ctx context.Context, msg string, st *state.SessionState) (schemas.SupervisorDecision, error) {
	prompt, err := loadSupervisorPrompt()
	if err != nil {
		return schemas.SupervisorDecision{}, fmt.Errorf("supervisor prompt: %w", err)
	}

	// 注入会话上下文，使 supervisor 了解已有的数据。
	sessionCtx := buildSessionContext(st)
	if sessionCtx != "" {
		prompt += "\n\n## 当前会话状态\n\n" + sessionCtx
	}

	choices := routeAnchorChoices(msg, st)
	if len(choices) != 0 {
		prompt += fmt.Sprintf("\n本条用户原话按句号、问号、感叹号、分号或换行分为 %d 段，从 @1 开始。answer_parts.anchor 可填本项问题所在的段号，或其中一段连续原文。不同人物共享一问可引用同一段。不要拼接资料和问题。", len(choices))
	}
	messages := []llm.Message{{Role: "user", Content: msg}}

	// 第 1 层：尝试通过强制工具使用的约束解码。
	// 这保证响应 JSON 符合模式定义。
	decision, err := c.structuredDecide(ctx, prompt, messages)
	if err == nil {
		resolveRouteAnchors(decision.AnswerParts, choices)
		normalizeActionPart(&decision, msg)
		normalizeReadingMethods(&decision, msg, st)
		err = groundAnswerParts(decision, msg, st)
		if err != nil && repairAmbiguousDecision(msg, st, &decision) {
			err = groundAnswerParts(decision, msg, st)
		}
	}
	if err == nil {
		return decision, nil
	}
	if ctx.Err() != nil || rejectedRouteRequest(err, true) {
		return schemas.SupervisorDecision{}, err
	}
	log.Printf("[supervisor] layer-1 structuredDecide failed: %v, falling back to text-based routing", err)

	// 第 2+3 层：回退到基于文本的生成，带验证和重试。
	decision, err = c.textDecide(ctx, prompt, messages, st, msg)
	if err != nil {
		log.Printf("[supervisor] layer-2/3 textDecide also failed: %v, using degraded fallback", err)
	}
	return decision, err
}

// structuredDecide（第 1 层）：委托给 Eino ADK route engine 获取结构化输出。
func (c *Client) structuredDecide(ctx context.Context, prompt string, messages []llm.Message) (schemas.SupervisorDecision, error) {
	if c.routeEngine == nil {
		return schemas.SupervisorDecision{}, fmt.Errorf("structured: route engine not configured")
	}
	if len(messages) == 0 {
		return schemas.SupervisorDecision{}, fmt.Errorf("structured: missing user message")
	}
	return c.routeEngine.Decide(ctx, prompt, messages[len(messages)-1].Content)
}

// textDecide（第 2 层）：纯文本生成，带 JSON 解析、领域验证和最多 3 次重试。
// 每次验证失败时，将具体错误注入下一次提示词，使模型能够自我修正。
// 所有重试耗尽时回退到第 3 层（fallbackExtract）。
func (c *Client) textDecide(ctx context.Context, prompt string, messages []llm.Message, st *state.SessionState, msg string) (schemas.SupervisorDecision, error) {
	contract, err := structured.PromptContract(supervisorTextFallbackSchema)
	if err != nil {
		return schemas.SupervisorDecision{}, err
	}
	prompt += "\n\n" + contract
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		callCtx := ctx
		if llm.IsEinoChat(c.flash) {
			callCtx = tracing.WithEinoCallbackSpan(callCtx, tracing.EinoCallbackSpanConfig{
				Name: "supervisor_model",
				Kind: tracing.KindLLM,
			})
		}
		resp, _, err := c.flash.Generate(callCtx, prompt, messages)
		if err != nil {
			lastErr = fmt.Errorf("supervisor call: %w", err)
			if ctx.Err() != nil || rejectedRouteRequest(err, false) {
				return schemas.SupervisorDecision{}, lastErr
			}
			continue
		}

		decision, validationErr := parseAndValidate(resp)
		if validationErr == nil {
			resolveRouteAnchors(decision.AnswerParts, routeAnchorChoices(msg, st))
			normalizeActionPart(&decision, msg)
			normalizeReadingMethods(&decision, msg, st)
			validationErr = groundAnswerParts(decision, msg, st)
			if validationErr != nil && repairAmbiguousDecision(msg, st, &decision) {
				validationErr = groundAnswerParts(decision, msg, st)
			}
		}
		if validationErr == nil {
			return decision, nil
		}

		lastErr = validationErr
		// 附加错误反馈，使模型在下次尝试时能够自我修正。
		messages = append(messages,
			llm.Message{Role: "assistant", Content: resp},
			llm.Message{Role: "user", Content: decisionRetryPrompt(validationErr)},
		)
	}

	// 所有重试耗尽——回退到聚焦提取。
	decision, extractErr := c.fallbackExtract(ctx, msg, st)
	if extractErr != nil {
		return decision, extractErr
	}
	return decision, lastErr
}

// rejectedRouteRequest 对无法通过改变路由格式恢复的 4xx 停止调用供应商。
// 结构化接口明确拒绝工具时允许转文本一次，鉴权和模型名错误沿用同一配置重发没有意义。
func rejectedRouteRequest(err error, structured bool) bool {
	status, ok := llm.ModelHTTPStatus(err)
	if !ok || status < 400 || status >= 500 || llm.HTTPStatusRetryable(status) {
		return false
	}
	if structured && (status == 400 || status == 422) {
		detail := strings.ToLower(err.Error())
		toolOption := strings.Contains(detail, "tool") || strings.Contains(detail, "function_call")
		unsupported := strings.Contains(detail, "not support") || strings.Contains(detail, "unsupported") ||
			strings.Contains(detail, "unknown parameter") || strings.Contains(detail, "not allowed") ||
			strings.Contains(detail, "invalid schema")
		if toolOption && unsupported {
			return false
		}
	}
	return true
}

// ExtractProfile 使用聚焦的简化提取链从消息中抽取出生资料和问题文本。
//
// 与 Decide 不同，本方法不参与主路由决策——它只做提取，固定返回 collect_profile 意图。
// 适用场景：normalizeApprovedRoute 检测到消息明显包含出生时间但 LLM 未在 slots.profile 中填充，
// 此时调用本方法做一次轻量级的补抽，避免让 orchestrator 带着空 profile 进入后续流程。
func (c *Client) ExtractProfile(ctx context.Context, msg string, st *state.SessionState) (map[string]any, string, error) {
	decision, err := c.fallbackExtract(ctx, msg, st)
	if err != nil {
		return nil, "", err
	}
	profile := decision.Slots.Profile
	if profile == nil {
		profile = map[string]any{}
	}
	question := strings.TrimSpace(decision.Slots.QuestionText)
	if question == "" {
		question = msg
	}
	return profile, question, nil
}

// parseDecision 按 fallback Schema 严格解析文本路由输出。
// 成功路径不做默认值填充；缺字段、未知字段、fence 和尾随 JSON 都必须进入降级链。
func parseDecision(raw string) (schemas.SupervisorDecision, error) {
	var decision schemas.SupervisorDecision
	if err := structured.Decode(supervisorTextFallbackSchema, raw, &decision); err != nil {
		return schemas.SupervisorDecision{}, err
	}
	return decision, nil
}

// parseAndValidate 解析 LLM 响应并运行领域特定的验证。
func parseAndValidate(raw string) (schemas.SupervisorDecision, error) {
	d, err := parseDecision(raw)
	if err != nil {
		return schemas.SupervisorDecision{}, err
	}
	return validateDecisionSemantics(d)
}

// parseAndValidateToolOutput preserves InferTool's optional-field contract.
// Its success path is separate from text fallback: only the ADK output tool may
// apply the long-standing default projection after strict JSON parsing.
func parseAndValidateToolOutput(raw string) (schemas.SupervisorDecision, error) {
	var output decisionOutput
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil {
		return schemas.SupervisorDecision{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return schemas.SupervisorDecision{}, fmt.Errorf("trailing JSON value")
		}
		return schemas.SupervisorDecision{}, fmt.Errorf("trailing data: %w", err)
	}
	d := schemas.SupervisorDecision{
		PendingAction: output.PendingAction, AnswerParts: output.AnswerParts, ConversationIntent: output.ConversationIntent, PrimaryDomain: output.PrimaryDomain, SecondaryDomains: output.SecondaryDomains,
		TaskIntent: output.TaskIntent, NeedsClarification: output.NeedsClarification, ClarificationQuestion: output.ClarificationQuestion,
		Parallelizable: output.Parallelizable, Confidence: output.Confidence,
		Slots: schemas.DecisionSlots{Profile: output.Slots.Profile, QuestionText: output.Slots.QuestionText, TimeScope: output.Slots.TimeScope, TargetSubject: output.Slots.TargetSubject, Language: output.Slots.Language},
		PolicyHints: schemas.PolicyHints{
			BaziTopicOnly: output.PolicyHints.BaziTopicOnly, NeedsKnowledge: output.PolicyHints.NeedsKnowledge,
			NeedsQimen: output.PolicyHints.NeedsQimen, QimenMode: output.PolicyHints.QimenMode, ProfileRequirement: output.PolicyHints.ProfileRequirement,
			CanReuseSessionProfile: output.PolicyHints.CanReuseSessionProfile, CanReuseCachedResult: output.PolicyHints.CanReuseCachedResult,
		},
	}
	d.Normalize()
	return validateDecisionSemantics(d)
}

// validateDecisionSemantics checks the business rules shared by both route output forms.
func validateDecisionSemantics(d schemas.SupervisorDecision) (schemas.SupervisorDecision, error) {

	if err := contracts.ValidateAnswerParts(d.AnswerParts); err != nil {
		return d, err
	}
	// collect_profile + 空 profile 是合法状态：
	// 用户表示想排盘但还没提供出生信息，系统应该追问。
	// 出生信息被遗漏的情况由 normalizeApprovedRoute 的 extractBirthSlots 路径兜底。

	// 检测编造的资料：当 LLM 为缺失字段填入默认值时。
	// 如果资料有可疑的默认值（month=1, day=1, hour=0）且只有 1-2 个真实字段，
	// 很可能是模型编造了其余部分。拒绝并重试。
	if d.TaskIntent == "collect_profile" && len(d.Slots.Profile) >= 4 {
		if looksHallucinated(d.Slots.Profile) {
			return d, fmt.Errorf("slots.profile 疑似编造了默认值。只提取消息中明确出现的字段，缺字段就缺着不要补，让系统自动追问")
		}
	}

	if (d.TaskIntent == "timing_followup" || d.TaskIntent == "cross_domain_consult") && d.Slots.QuestionText == "" && len(d.AnswerParts) == 0 {
		return d, fmt.Errorf("task_intent 为 %s，但 slots.question_text 为空。必须提取用户的核心问题", d.TaskIntent)
	}
	if d.PolicyHints.QimenMode != "" && d.PolicyHints.QimenMode != "none" && d.PolicyHints.QimenMode != "supplement" && d.PolicyHints.QimenMode != "primary" {
		return d, fmt.Errorf("policy_hints.qimen_mode 非法：%s。必须为 none、supplement 或 primary", d.PolicyHints.QimenMode)
	}
	if d.PolicyHints.ProfileRequirement != "" && d.PolicyHints.ProfileRequirement != "none" && d.PolicyHints.ProfileRequirement != "full" {
		return d, fmt.Errorf("policy_hints.profile_requirement 非法：%s。必须为 none 或 full", d.PolicyHints.ProfileRequirement)
	}

	return d, nil
}

// looksHallucinated 检查资料是否可能包含编造的默认值。
// 信号：month=1、day=1 和 hour=0 同时出现——LLM 为缺失出生信息设置的经典默认值。
func looksHallucinated(profile map[string]any) bool {
	month, hasMonth := profile["month"].(float64)
	day, hasDay := profile["day"].(float64)
	hour, hasHour := profile["hour"].(float64)
	if !hasMonth || !hasDay || !hasHour {
		return false
	}
	return month == 1 && day == 1 && hour == 0
}

// fallbackExtract（第 3a 层）：所有重试均失败时的最后手段 LLM 提取。
// 使用重点明确的单一用途提示词——不进行复杂路由，只提取已有内容。
// 即使此步骤也失败时返回硬编码默认值。
// fallbackExtractPrompt 返回 fallback 提取器的提示词。
// 它只负责资料/问题提取。
func fallbackExtractPrompt() string {
	return `从用户消息中提取信息，只返回一个 JSON 对象。

如果消息包含出生时间（年份+月份+日期），设置 task_intent="collect_profile"，并在 slots.profile 中只提取用户明确说出的字段：
- year: 数字 (1900-2100)
- month: 数字 (1-12)
- day: 数字 (1-31)
- hour: 数字 (0-23, 24小时制, 上午0-11, 下午12-23)
- gender: "男" 或 "女"
- birthplace: 城市名称（如提及）

如果消息没有出生信息，把用户问题放进 slots.question_text；不要猜缺失资料。

资料和问题同时出现时保留两者。按下方合同输出完整 JSON，未提供的资料字段留空；不因本轮是在补抽就推定用户缺资料。

只返回 JSON，不要 markdown，不要额外说明。`
}

// errExtractionContract 只标记最后一次提取也未返回能读取的决策。
var errExtractionContract = errors.New("没有取得合约内的路由提取结果")

// fallbackExtract 尝试一轮聚焦提取；格式仍不合约时保守降级，模型调用失败时没有可执行路由。
func (c *Client) fallbackExtract(ctx context.Context, msg string, st *state.SessionState) (schemas.SupervisorDecision, error) {
	contract, err := structured.PromptContract(supervisorTextFallbackSchema)
	if err != nil {
		return schemas.SupervisorDecision{}, err
	}
	prompt := fallbackExtractPrompt() + "\n" + contract
	if needsPartList(msg, st) {
		prompt += "\n本轮包含多项请求，保留 answer_parts 及每项的对象、方法和连续原文 anchor；不要将多人的出生资料合并为一个 profile。"
	}
	if sessionCtx := buildSessionContext(st); sessionCtx != "" {
		prompt += "\n\n## 当前会话状态\n\n" + sessionCtx
	}
	messages := []llm.Message{{Role: "user", Content: msg}}
	resp, _, err := c.flash.Generate(ctx, prompt, messages)
	if err != nil {
		return schemas.SupervisorDecision{}, err
	}

	d, err := parseDecision(resp)
	if err != nil {
		return safeFallback(st), errors.Join(errExtractionContract, err)
	}
	// 确保回退后关键字段有合理的默认值。
	if d.ConversationIntent == "" {
		d.ConversationIntent = "consult"
	}
	if d.PrimaryDomain == "" {
		if intent.ContainsTimingKeyword(msg) {
			d.PrimaryDomain = "qimen"
		} else {
			d.PrimaryDomain = "bazi"
		}
	}
	if d.TaskIntent == "" {
		d.TaskIntent = "collect_profile"
	}
	return d, nil
}

// buildSessionContext 构建当前会话状态的摘要，注入到 supervisor 系统提示词中。
//
// 让 LLM 感知已有数据状态，从而做出更合理的路由决策。摘要包含：
//   - 已有资料（JSON 格式）及完整度评估
//   - 命盘状态（是否已有计算结果可复用）
//   - 仍等待用户回应的明确问题及等待原因，避免把已完成的咨询当作本轮目标
//   - 当前日期（用于判断"今天"/"最近"等相对时间表述）
func buildSessionContext(st *state.SessionState) string {
	now := time.Now().Format("2006-01-02")
	if st == nil {
		return fmt.Sprintf("会话状态：未知。\n当前日期：%s", now)
	}

	hasProfile := len(st.Profile) > 0
	hasChart := st.HasBaziResult()
	isComplete := st.IsProfileComplete()
	hasGuidance := st.Guidance != nil
	waiting := st.ManagerContext.WaitingOn == "user_reply"

	if st.Pending == nil && !hasProfile && !hasChart && !hasGuidance && st.LastUserQuestion == "" && !waiting {
		return fmt.Sprintf("会话状态：新会话，尚无任何用户资料或命盘。\n当前日期：%s", now)
	}

	parts := []string{fmt.Sprintf("当前日期：%s", now)}
	for _, person := range st.Subjects {
		parts = append(parts, "已有对象："+person.Display)
	}
	if st.Pending != nil {
		b, _ := json.Marshal(st.Pending.Parts)
		parts = append(parts, "待补充的问题（仅用户明确补资料或消歧时恢复）："+string(b))
	}
	if hasProfile {
		profileJSON, _ := json.Marshal(st.Profile)
		parts = append(parts, fmt.Sprintf("已有资料：%s", string(profileJSON)))
		parts = append(parts, fmt.Sprintf("可复用资料字段：%s", strings.Join(reusableProfileKeys(st.Profile), ", ")))
		if isComplete {
			parts = append(parts, "资料完整度：完整")
		} else {
			parts = append(parts, "资料完整度：不完整（缺少必填字段）")
		}
	} else {
		parts = append(parts, "已有资料：无")
	}
	if st.Subject != "" {
		parts = append(parts, fmt.Sprintf("当前命盘归属：%s", st.Subject))
	}
	parts = append(parts, fmt.Sprintf(
		"命盘状态：bazi=%t qimen=%t ziwei=%t",
		st.HasBaziResult(),
		st.HasQimenResult(),
		st.HasZiWeiResult(),
	))
	if hasGuidance {
		parts = append(parts, fmt.Sprintf("引导状态：active(kind=%s)", st.Guidance.DirectiveKind))
		if st.Guidance.ChosenTopic != "" {
			parts = append(parts, fmt.Sprintf("已选主题：%s", st.Guidance.ChosenTopic))
		}
		if st.Guidance.PendingSlot != "" {
			parts = append(parts, fmt.Sprintf("待补资料：%s", st.Guidance.PendingSlot))
		}
	} else {
		parts = append(parts, "引导状态：inactive")
	}
	if st.LastUserQuestion != "" {
		parts = append(parts, fmt.Sprintf("上一轮问题：%s", st.LastUserQuestion))
	}
	if waiting {
		if st.Execution.Gate.Reason == "consultation_goal_unclear" {
			parts = append(parts, "上轮等待用户选择咨询方向，出生资料本身不代表用户已选定问题。")
		} else if question := strings.TrimSpace(st.LastInput.QuestionText); question != "" {
			parts = append(parts, fmt.Sprintf("上轮待完成的问题：%s", question))
			if reason := strings.TrimSpace(st.Execution.Gate.Reason); reason != "" {
				parts = append(parts, fmt.Sprintf("上轮等待用户回应的原因：%s", reason))
			}
		}
	}

	return strings.Join(parts, "\n")
}

func reusableProfileKeys(profile map[string]any) []string {
	if len(profile) == 0 {
		return nil
	}
	keys := make([]string, 0, len(profile))
	for key, value := range profile {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// safeFallback 在有模型文本但无法解析结构时按当前会话给出保守默认值。
// 不进行网络调用——纯基于当前会话状态的逻辑判断。
func safeFallback(st *state.SessionState) schemas.SupervisorDecision {
	needsClarification := !st.IsProfileComplete() && !st.HasBaziResult()
	taskIntent := "collect_profile"
	if st.IsProfileComplete() || st.HasBaziResult() {
		taskIntent = "interpret_chart"
		needsClarification = false
	}

	return schemas.SupervisorDecision{
		ConversationIntent: "consult",
		PrimaryDomain:      "bazi",
		SecondaryDomains:   []string{},
		TaskIntent:         taskIntent,
		NeedsClarification: needsClarification,
		Confidence:         0.5,
		Slots: schemas.DecisionSlots{
			Profile:  map[string]any{},
			Language: "zh",
		},
		PolicyHints: schemas.PolicyHints{
			NeedsKnowledge:         true,
			CanReuseSessionProfile: st.IsProfileComplete() || st.HasBaziResult(),
			CanReuseCachedResult:   st.HasBaziResult(),
		},
	}
}

// buildSupervisorPrompt 返回 embed 嵌入的统一 supervisor 路由提示词。
//
// 提示词文件位于 internal/prompts/supervisor/unified_router.md，定义了 L0-L2 的三层路由
// 分类体系（对话意图 → 命理领域 → 任务意图）及完整的输出格式规范。
// embed 在编译期把内容打进二进制，加载不会失败——本函数保留 (string, error) 签名是为了
// 兼容 loadSupervisorPrompt var 的测试替换模式。
func buildSupervisorPrompt() (string, error) {
	return prompts.SupervisorUnifiedRouter, nil
}
