// 本文件定义会话状态的数据结构和方法。包注释见 locker.go。

package state

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
)

// Turn 表示一轮对话中的一条消息（用户或助手）。
type Turn struct {
	TraceID   string `json:"trace_id,omitempty"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp string `json:"timestamp"`
}

// MaxRecentTurns 是 RecentTurns 保留窗口大小（约 4 轮问答）。
const MaxRecentTurns = 30

// RoutingSnapshot 记录写入会话状态的上一次 supervisor 路由决策。
type RoutingSnapshot struct {
	ConversationIntent    string   `json:"conversation_intent,omitempty"`
	PrimaryDomain         string   `json:"primary_domain,omitempty"`
	SecondaryDomains      []string `json:"secondary_domains,omitempty"`
	TaskIntent            string   `json:"task_intent,omitempty"`
	QimenMode             string   `json:"qimen_mode,omitempty"`
	AwaitingClarification bool     `json:"awaiting_clarification,omitempty"`
	Confidence            float64  `json:"confidence,omitempty"`
	TimeScope             string   `json:"time_scope,omitempty"`
	TargetSubject         string   `json:"target_subject,omitempty"`
}

// BaziState 存储八字领域的会话状态。
type BaziState struct {
	ProfileComplete bool `json:"profile_complete,omitempty"`
	ChartReady      bool `json:"chart_ready,omitempty"`
}

// QimenState 存储奇门遁甲领域的会话状态。
type QimenState struct {
	LastTimeScope string `json:"last_time_scope,omitempty"`
}

// ZiWeiState 存储紫微斗数领域的会话状态。
type ZiWeiState struct {
	ChartReady bool `json:"chart_ready,omitempty"`
}

// DomainStates 聚合会话中各个领域的独立状态。
type DomainStates struct {
	Bazi  BaziState  `json:"bazi,omitempty"`
	Qimen QimenState `json:"qimen,omitempty"`
	ZiWei ZiWeiState `json:"ziwei,omitempty"`
}

// GuidanceState 记录当前会话里的对话引导状态。
//
// 它只保存“引导到了哪一步”和少量复用信息，不负责决定如何迁移。
type GuidanceState struct {
	DirectiveKind string `json:"directive_kind,omitempty"`
	ChosenTopic   string `json:"chosen_topic,omitempty"`
	PendingSlot   string `json:"pending_slot,omitempty"`
	RetryCount    int    `json:"retry_count,omitempty"`
}

// SessionState 表示一个会话的完整状态，包含用户资料、命盘结果、路由快照、对话历史等。
type SessionState struct {
	SessionID string
	Pending   *PendingRequest `json:"pending_request,omitempty"`
	// Subjects, ProfileRevisions, Cases and Assets are the authoritative domain
	// state. The four legacy fields below are active-focus projections kept only
	// while runtime consumers are migrated to the typed asset API.
	Subjects         []Subject         `json:"subjects,omitempty"`
	ProfileRevisions []ProfileRevision `json:"profile_revisions,omitempty"`
	Cases            []Case            `json:"cases,omitempty"`
	Assets           []DomainAsset     `json:"assets,omitempty"`
	ActiveFocus      ActiveFocus       `json:"active_focus,omitempty"`
	// PublishedNatalCharts 记录已成功发送的领域与资料版本；缓存存在不代表用户见过。
	PublishedNatalCharts map[string]bool `json:"published_natal_charts,omitempty"`
	// DeclinedNatalCharts 记录用户明确拒绝展示的资料版本，直到用户改口索要。
	DeclinedNatalCharts       map[string]bool `json:"declined_natal_charts,omitempty"`
	LastPublishedChartSubject string          `json:"last_published_chart_subject,omitempty"`

	Profile             map[string]any // legacy active profile projection
	BaziResult          map[string]any // legacy active bazi chart projection
	QimenResult         map[string]any // legacy active qimen chart projection
	ZiWeiResult         map[string]any // legacy active ziwei chart projection
	ConversationStage   string         // "collecting" | "ready" | "completed"
	ConversationSummary string
	LastUserQuestion    string
	NeedsQimen          bool   // set by the approved route / specialist dispatch, consumed by followup execution
	Subject             string // 当前命盘归属（"自己"/"孩子"/"父亲"等），切换时清除旧盘

	// 上下文工程第一阶段：会话内最近多轮对话 + 滚动摘要
	RecentTurns    []Turn `json:"recent_turns,omitempty"`
	RunningSummary string `json:"running_summary,omitempty"`

	// Supervisor 架构：路由快照 + 领域状态
	Routing        RoutingSnapshot             `json:"routing,omitempty"`
	LastInput      contracts.LastInputState    `json:"last_input,omitempty"`
	Execution      contracts.ExecutionSnapshot `json:"execution,omitempty"`
	DomainStates   DomainStates                `json:"domain_states,omitempty"`
	ManagerContext ManagerContext              `json:"manager_context,omitempty"`
	DomainContexts LayeredDomainContexts       `json:"domain_contexts,omitempty"`

	// Guidance 只持久化对话引导状态，不承载迁移规则。
	Guidance *GuidanceState `json:"guidance,omitempty"`

	assetsMigrated         bool
	assetsMigrating        bool
	legacyProjectionHashes map[string]string
}

// NewSession 创建一个新的会话状态实例，初始化空资料和收集阶段。
func NewSession(id string) *SessionState {
	return &SessionState{
		SessionID:         id,
		Profile:           make(map[string]any),
		ConversationStage: "collecting",
		RecentTurns:       make([]Turn, 0),
	}
}

var requiredFields = []string{"year", "month", "day", "hour", "gender", "birthplace"}

// BirthHour 读取有效的 0–23 整点。旧资料也可能以数字字符串或十二时辰记载。
// 时辰以时段中点换算；明确晚子时按 23 时，缺失或不可辨识的资料返回 false。
func BirthHour(value any) (int, bool) {
	raw := strings.TrimSpace(fmt.Sprint(value))
	if raw == "晚子时" {
		return 23, true
	}
	if raw == "早子时" {
		return 0, true
	}
	for i, branch := range []rune("子丑寅卯辰巳午未申酉戌亥") {
		if raw == string(branch)+"时" {
			return i * 2, true
		}
	}
	h, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(h >= 0 && h <= 23) || h != math.Trunc(h) {
		return 0, false
	}
	return int(h), true
}

func (s *SessionState) MissingFields() []string {
	s.MigrateLegacyAssets()
	profile := s.ActiveProfile()
	var missing []string
	for _, f := range requiredFields {
		value, ok := profile[f]
		if f == "hour" {
			_, ok = BirthHour(value)
		}
		if !ok || value == nil || (f == "gender" && NormalizeGender(value) == "") {
			missing = append(missing, f)
		}
	}
	return missing
}

func (s *SessionState) IsProfileComplete() bool {
	return len(s.MissingFields()) == 0
}

// HasBaziResult 判断会话是否已有可复用的命盘上下文。
func (s *SessionState) HasBaziResult() bool {
	return s != nil && len(s.ActiveChart(AssetKindBaziChart)) > 0
}

// HasQimenResult 判断会话中是否已发出过奇门数据。
func (s *SessionState) HasQimenResult() bool {
	return s != nil && len(s.ActiveChart(AssetKindQimenChart)) > 0
}

// HasZiWeiResult 判断会话中是否存在紫微斗数命盘结果。
func (s *SessionState) HasZiWeiResult() bool {
	return s != nil && len(s.ActiveChart(AssetKindZiweiChart)) > 0
}

// RecordTurn 将一条新消息追加到最近对话历史中。
func (s *SessionState) RecordTurn(role, content string) {
	s.RecentTurns = append(s.RecentTurns, Turn{
		Role:      role,
		Content:   content,
		Timestamp: time.Now().Format(time.RFC3339),
	})
}

// TrimTurns 移除超出 MaxRecentTurns 的旧轮次并返回被截断的内容。
// 调用方应将返回的溢出轮次汇总到 RunningSummary 中。
func (s *SessionState) TrimTurns() []Turn {
	if len(s.RecentTurns) <= MaxRecentTurns {
		return nil
	}
	excess := len(s.RecentTurns) - MaxRecentTurns
	overflow := make([]Turn, excess)
	copy(overflow, s.RecentTurns[:excess])
	s.RecentTurns = append([]Turn{}, s.RecentTurns[excess:]...)
	return overflow
}

// ActivePrimaryDomain 返回当前活跃的主领域，默认为 "bazi"。
func (s *SessionState) ActivePrimaryDomain() string {
	if s.ConversationStage == "qimen" {
		return "qimen"
	}
	return "bazi"
}

// SetActivePrimaryDomain 记录当前活跃的主领域。
func (s *SessionState) SetActivePrimaryDomain(domain string) {
	if domain == "qimen" {
		s.ConversationStage = "qimen"
		return
	}
	s.ConversationStage = "ready"
}

// Clone 返回一个独立的会话状态副本，修改副本不影响原始会话。
func (s *SessionState) Clone() *SessionState {
	if s == nil {
		return nil
	}
	clone := &SessionState{
		SessionID:           s.SessionID,
		Pending:             clonePending(s.Pending),
		Subject:             s.Subject,
		ConversationStage:   s.ConversationStage,
		ConversationSummary: s.ConversationSummary,
		LastUserQuestion:    s.LastUserQuestion,
		NeedsQimen:          s.NeedsQimen,
		RunningSummary:      s.RunningSummary,
		Routing:             s.Routing,
		LastInput:           s.LastInput,
		Execution:           s.Execution,
		DomainStates:        s.DomainStates,
		ManagerContext:      s.ManagerContext,
		DomainContexts:      cloneLayeredDomainContexts(s.DomainContexts),
		Subjects:            append([]Subject(nil), s.Subjects...),
		ProfileRevisions:    cloneProfileRevisions(s.ProfileRevisions),
		Cases:               cloneCases(s.Cases),
		Assets:              cloneDomainAssets(s.Assets),
		ActiveFocus:         cloneActiveFocus(s.ActiveFocus),
		assetsMigrated:      s.assetsMigrated,
		assetsMigrating:     false,
	}
	if len(s.PublishedNatalCharts) > 0 {
		clone.PublishedNatalCharts = make(map[string]bool, len(s.PublishedNatalCharts))
		for k, v := range s.PublishedNatalCharts {
			clone.PublishedNatalCharts[k] = v
		}
	}
	if len(s.DeclinedNatalCharts) > 0 {
		clone.DeclinedNatalCharts = make(map[string]bool, len(s.DeclinedNatalCharts))
		for k, v := range s.DeclinedNatalCharts {
			clone.DeclinedNatalCharts[k] = v
		}
	}
	clone.LastPublishedChartSubject = s.LastPublishedChartSubject
	if len(s.legacyProjectionHashes) > 0 {
		clone.legacyProjectionHashes = make(map[string]string, len(s.legacyProjectionHashes))
		for kind, hash := range s.legacyProjectionHashes {
			clone.legacyProjectionHashes[kind] = hash
		}
	}
	if len(s.LastInput.SecondaryDomains) > 0 {
		clone.LastInput.SecondaryDomains = append([]string(nil), s.LastInput.SecondaryDomains...)
	}
	if len(s.Execution.SecondaryDomains) > 0 {
		clone.Execution.SecondaryDomains = append([]string(nil), s.Execution.SecondaryDomains...)
	}
	clone.Execution.Assignments = append([]contracts.AssignmentStatus(nil), s.Execution.Assignments...)
	if len(s.Execution.Domains) > 0 {
		clone.Execution.Domains = append([]string(nil), s.Execution.Domains...)
	}
	if len(s.Execution.RequiredArtifacts) > 0 {
		clone.Execution.RequiredArtifacts = append([]string(nil), s.Execution.RequiredArtifacts...)
	}
	if len(s.Execution.Gate.AllowedDomains) > 0 {
		clone.Execution.Gate.AllowedDomains = append([]string(nil), s.Execution.Gate.AllowedDomains...)
	}
	clone.Profile = cloneMap(s.Profile)
	for _, field := range []struct {
		from map[string]any
		to   *map[string]any
	}{
		{s.BaziResult, &clone.BaziResult}, {s.ZiWeiResult, &clone.ZiWeiResult}, {s.QimenResult, &clone.QimenResult},
	} {
		if field.from != nil {
			*field.to = cloneMap(field.from)
		}
	}
	if len(s.RecentTurns) > 0 {
		clone.RecentTurns = make([]Turn, len(s.RecentTurns))
		copy(clone.RecentTurns, s.RecentTurns)
	} else {
		clone.RecentTurns = make([]Turn, 0)
	}
	if s.Guidance != nil {
		clone.Guidance = &GuidanceState{
			DirectiveKind: s.Guidance.DirectiveKind,
			ChosenTopic:   s.Guidance.ChosenTopic,
			PendingSlot:   s.Guidance.PendingSlot,
			RetryCount:    s.Guidance.RetryCount,
		}
	}
	return clone
}
