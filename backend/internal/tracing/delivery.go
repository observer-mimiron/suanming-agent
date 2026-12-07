// 本文件属于本地追踪层，汇合各分题的结构化执行记录和最终交付快照。
// 私有专家只能追加阶段结果，没有取得主追踪、写提示词或导出 OTel 的入口。
package tracing

import (
	"context"
	"regexp"
	"slices"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
)

// TaskStep 描述一次派发内的阶段结果。字段只接受程序生成的标签和合同路径。
type TaskStep struct {
	Dispatch   int    `json:"dispatch"`
	Stage      string `json:"stage"`
	Attempt    int    `json:"attempt,omitempty"`
	Result     string `json:"result"`
	Class      string `json:"class,omitempty"`
	Code       string `json:"code,omitempty"`
	Exhausted  bool   `json:"exhausted,omitempty"`
	Field      string `json:"field,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

// TaskDiagnosis 复用任务身份和终态；相同任务 ID 仅在当前 trace 内有效。
type TaskDiagnosis struct {
	contracts.AssignmentStatus
	Kind         string     `json:"kind"`
	Question     string     `json:"question"`
	Subject      string     `json:"subject,omitempty"`
	Steps        []TaskStep `json:"steps,omitempty"`
	FirstFailure *TaskStep  `json:"first_failure,omitempty"`
	Recovered    bool       `json:"recovered"`
	FinalBlock   *TaskStep  `json:"final_block,omitempty"`
}

// QuestionRef 引用同会话中的上一问。老会话仍可按原话和时间核对。
type QuestionRef struct {
	SubjectID string `json:"subject_id,omitempty"`
	OwnerID   string `json:"owner_id,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	Question  string `json:"question"`
	Timestamp string `json:"timestamp"`
	TraceID   string `json:"trace_id,omitempty"`
}

// DeliveryDiagnosis 只在本地请求结束时封存，保留交付证据与专业正确性的界限。
type DeliveryDiagnosis struct {
	Outcome            string          `json:"outcome"`
	ConversationIntent string          `json:"conversation_intent,omitempty"`
	Intent             string          `json:"intent,omitempty"`
	Previous           *QuestionRef    `json:"previous_question,omitempty"`
	Tasks              []TaskDiagnosis `json:"tasks,omitempty"`
}

type taskContext struct {
	trace    *TurnTrace
	id       string
	dispatch int
}
type taskContextKey struct{}

// BindLocalTask 保存 Manager 已绑定的问题和资产，供并行工作线程按编号追加记录。
func BindLocalTask(ctx context.Context, s contracts.AssignmentStatus, kind, question, subject string) {
	if t := TraceFromContext(ctx); t != nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.pendingDelivery.Tasks = append(t.pendingDelivery.Tasks, TaskDiagnosis{AssignmentStatus: s, Kind: kind, Question: localQuestionPreview(question), Subject: localQuestionPreview(subject)})
	}
}

// LocalTaskContext 把记录限定到本轮的一项任务和一次派发，私有上下文继承此引用。
func LocalTaskContext(ctx context.Context, id string, dispatch int) context.Context {
	if t := TraceFromContext(ctx); t != nil {
		return context.WithValue(ctx, taskContextKey{}, taskContext{t, id, dispatch})
	}
	return ctx
}

// RecordTaskStep 仅记录调用点提供的结构化事件；超时后迟到的工作线程不能改写已发布诊断。
func RecordTaskStep(ctx context.Context, step TaskStep, start time.Time) {
	ref, ok := ctx.Value(taskContextKey{}).(taskContext)
	if !ok {
		return
	}
	t := ref.trace
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Delivery != nil {
		return
	}
	step.Dispatch = ref.dispatch
	if !start.IsZero() {
		step.DurationMS = time.Since(start).Milliseconds()
	}
	for i := range t.pendingDelivery.Tasks {
		task := &t.pendingDelivery.Tasks[i]
		if task.ID == ref.id {
			task.Steps = append(task.Steps, step)
			return
		}
	}
}

// RecordTurnIntent 记录实际执行路由的意图，以及承接问题在同一会话内的可核对引用。
func RecordTurnIntent(ctx context.Context, intent string, previous *QuestionRef) {
	if t := TraceFromContext(ctx); t != nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.pendingDelivery.Intent = intent
		if previous != nil {
			ref := *previous
			ref.Question = localQuestionPreview(ref.Question)
			t.pendingDelivery.Previous = &ref
		}
	}
}

// FinishLocalDelivery 在 SSE 面板和磁盘序列化之前生成同一份不可变诊断。
func (t *TurnTrace) FinishLocalDelivery(kind string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Delivery != nil {
		return
	}
	d := t.pendingDelivery
	if snap, ok := executionSnapshotFromTrace(t); ok {
		d.ConversationIntent = snap.ConversationIntent
		if snap.TaskIntent != "" {
			d.Intent = snap.TaskIntent
		}
		for _, s := range snap.Assignments {
			found := false
			for i := range d.Tasks {
				if d.Tasks[i].ID == s.ID {
					d.Tasks[i].AssignmentStatus = s
					found = true
					break
				}
			}
			if !found {
				d.Tasks = append(d.Tasks, TaskDiagnosis{AssignmentStatus: s})
			}
		}
	}
	covered, waiting, missing, partial := 0, 0, 0, 0
	for i := range d.Tasks {
		a := &d.Tasks[i]
		var last *TaskStep
		for j := range a.Steps {
			step := &a.Steps[j]
			if step.Stage == "delivery" && step.Result == "facts" && a.State == "partial" {
				a.Delivery = "facts"
			}
			if step.Result == "failed" {
				if a.FirstFailure == nil {
					a.FirstFailure = step
				}
				// 外层只知道专家失败时，保留本次派发内更具体的末次失败。
				if last == nil || last.Dispatch != step.Dispatch || (step.Stage != "dispatch" && step.Stage != "internal_repair") {
					last = step
				}
			}
		}
		switch {
		case a.State == "succeeded" && a.Coverage == "covered":
			covered++
			a.Recovered = a.FirstFailure != nil
		case a.State == "blocked" && (a.Reason == "profile" || a.Reason == "subject"):
			waiting++
		case a.State == "partial" && a.Delivery == "facts":
			partial++
		case slices.Contains([]string{"partial", "blocked", "failed"}, a.State):
			missing++
		}
		if a.State != "succeeded" && a.Reason != "" {
			if last == nil || (last.Code != a.Reason && a.Reason != "specialist") {
				last = &TaskStep{Dispatch: a.Attempt, Stage: "delivery", Result: "failed", Code: a.Reason}
			}
			a.FinalBlock = last
		}
	}
	n := len(d.Tasks)
	d.Outcome = "unknown"
	switch {
	case kind == "request_error" || kind == "guardrail_blocked" || kind == "routing_error" || kind == "agent_error" || kind == "conversation_error":
		d.Outcome = "undelivered"
	case n > 0 && covered == n:
		d.Outcome = "delivered"
	case partial > 0 || covered > 0:
		d.Outcome = "partial"
	case n > 0 && waiting == n:
		d.Outcome = "needs_input"
	case missing > 0:
		d.Outcome = "undelivered"
	case kind == "ask_missing_profile" || kind == "clarification" || kind == "awaiting_confirm":
		d.Outcome = "needs_input"
	case n == 0 && t.Attributes["output.value"] != nil && (kind == "conversation" || kind == "fortune_followup" || kind == "smalltalk" || kind == "meta_help"):
		d.Outcome = "delivered"
	case t.Status == "error":
		d.Outcome = "undelivered"
	}
	t.Delivery = &d
}

// 凭据声明整段隐去，避免只遮掉带引号或空格的秘密的一部分。
var sensitiveQuestion = regexp.MustCompile(`(?i)(authorization|api[_-]?key|bearer|password|cookie|token|密码|密钥|口令)\s*[:：= ]`)

// localQuestionPreview 只保留能辨认任务的有界原话；完整用户输入沿用本地原始追踪。
func localQuestionPreview(text string) string {
	if sensitiveQuestion.MatchString(text) {
		return "[已隐藏]"
	}
	r := []rune(redactTracePreview(text))
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return string(r)
}
