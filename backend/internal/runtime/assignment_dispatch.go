// 本文件属于 Manager 的外层执行图，按问题编号调度有界 worker。
// 所有尝试使用私有状态，晚到的结果不能修改会话，也不能向客户端发消息。
package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/intent"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tracing"
)

type privateSink struct{}

// Emit 丢弃 worker 原始事件，命盘仅由主控根据核准资产重建。
func (privateSink) Emit(context.Context, Event) error { return nil }

// 进程许可只由实际 worker 归还，超时返回的请求无法再增加后台占用。
type assignmentPool struct {
	slots   chan struct{}
	mu      sync.Mutex
	active  map[*time.Time]context.Context
	alerted bool
}

var assignmentWorkers = assignmentPool{slots: make(chan struct{}, 4), active: map[*time.Time]context.Context{}}

func (p *assignmentPool) acquire(ctx context.Context) (func(), bool) {
	now := time.Now()
	p.mu.Lock()
	expired := 0
	oldest := time.Duration(0)
	for start, c := range p.active {
		age := now.Sub(*start)
		oldest = max(oldest, age)
		if deadline, ok := c.Deadline(); ok && c.Err() != nil && now.Sub(deadline) >= 120*time.Second {
			expired++
		}
	}
	unavailable := expired == cap(p.slots)
	if unavailable && !p.alerted {
		log.Printf("specialist capacity unavailable: live=%d expired=%d oldest=%s; drain and restart this process", len(p.active), expired, oldest)
		p.alerted = true
	}
	p.mu.Unlock()
	if unavailable || ctx.Err() != nil {
		return nil, false
	}
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, false
	}
	if ctx.Err() != nil {
		<-p.slots
		return nil, false
	}
	start := time.Now()
	p.mu.Lock()
	p.active[&start] = ctx
	p.mu.Unlock()
	return func() { p.mu.Lock(); delete(p.active, &start); p.alerted = false; p.mu.Unlock(); <-p.slots }, true
}

type assignmentTurn struct {
	parts       []*boundPart
	workerCtx   context.Context
	assessments int
	question    string
	resumed     bool
	askedAt     time.Time
}
type attemptResult struct {
	index int
	part  boundPart
	err   error
}

// readyIndexes 优先执行首次任务，再执行一次符合条件的补答。
func (t *assignmentTurn) readyIndexes() []int {
	var out []int
	for attempt := 0; attempt < 2; attempt++ {
		for i, p := range t.parts {
			if p.status.State == "ready" && p.status.Attempt == attempt {
				out = append(out, i)
			}
		}
	}
	return out
}

// dispatch 在 graph 的一个批次收取至多两个结果；实际退出前不会释放进程许可。
func (t *assignmentTurn) dispatch(e *Executor) {
	ids := t.readyIndexes()
	available := max(1, cap(assignmentWorkers.slots)-len(assignmentWorkers.slots))
	ids = ids[:min(len(ids), 2, available)]
	ch := make(chan attemptResult, len(ids))
	pending := map[int]bool{}
	for _, i := range ids {
		p := t.parts[i]
		release, ok := assignmentWorkers.acquire(t.workerCtx)
		if !ok {
			p.stop("blocked", "capacity", "本轮未能取得专家执行时间。")
			continue
		}
		p.status.State = "running"
		p.status.Attempt++
		pending[i] = true
		work := *p
		work.view = p.view.Clone()
		go func() {
			defer release()
			attemptCtx := tracing.LocalTaskContext(t.workerCtx, work.status.ID, work.status.Attempt)
			start := time.Now()
			tracing.RecordTaskStep(attemptCtx, tracing.TaskStep{Stage: "dispatch", Result: "started"}, start)
			err := e.runAssigned(attemptCtx, &work)
			step := tracing.TaskStep{Stage: "dispatch", Result: "candidate"}
			if err != nil {
				step.Result, step.Class, step.Code = "failed", "execution", "specialist"
				var failure *specialists.Failure
				if errors.As(err, &failure) {
					step.Class, step.Code = failure.Class, failure.Code
				}
			} else if work.status.State != "checking" {
				step.Result, step.Class, step.Code = "failed", "candidate", work.status.Reason
			}
			tracing.RecordTaskStep(attemptCtx, step, start)
			ch <- attemptResult{i, work, err}
		}()
	}
	accept := func(v attemptResult) {
		delete(pending, v.index)
		p := t.parts[v.index]
		if v.err != nil {
			var failure *specialists.Failure
			if p.status.Attempt == 1 && errors.As(v.err, &failure) && failure.Retryable && t.workerCtx.Err() == nil {
				p.status.State = "ready"
				return
			}
			reason := "specialist"
			if errors.Is(v.err, llm.ErrTurnBudget) {
				reason = "budget"
			}
			p.stop("failed", reason, "这一项没有取得可核实的结果。")
			return
		}
		*p = v.part
	}
	for len(pending) > 0 {
		select {
		case v := <-ch:
			accept(v)
			continue
		default:
		}
		select {
		case v := <-ch:
			accept(v)
		case <-t.workerCtx.Done():
			for i := range pending {
				t.parts[i].stop("failed", "deadline", "这一项未能在时限内完成。")
			}
			return
		}
	}
}

// assignedZiweiChart 给专家和核验员同一范围的紫微盘；原资产保留流年供年度问题使用。
func assignedZiweiChart(chart map[string]any, period string) map[string]any {
	if period != "" {
		return chart
	}
	natal := maps.Clone(chart)
	delete(natal, "liunian")
	return natal
}

// runAssigned 只把经过确定性准备的本任务命盘交给领域；原始工具流永不直接对外。
func (e *Executor) runAssigned(ctx context.Context, a *boundPart) error {
	ctx = withEventSink(tracing.PrivateWorkerContext(ctx), privateSink{})
	if err := ctx.Err(); err != nil {
		return err
	}
	e.prefill(ctx, nil, a.view, a.plan, map[string]any{})
	if err := validatePlanArtifacts(a.view, a.plan); err != nil {
		return err
	}
	for _, facts := range dynamicFactsForPlan(a.view, a.plan) {
		if facts.Status != dynamicFactsStatusReady {
			a.stop("blocked", "period", "缺少这个期间可核实的盘面数据。")
			return nil
		}
	}
	if e.specialistRegistry == nil {
		return fmt.Errorf("没有注册专家")
	}
	runner, ok := e.specialistRegistry.RunnerFor(a.status.Domain)
	if !ok {
		return fmt.Errorf("未注册该方法")
	}
	v := specialistSessionView(a.view, a.plan, a.status.Domain)
	if a.status.Domain == "ziwei" {
		v.ZiWeiResult = assignedZiweiChart(v.ZiWeiResult, a.status.Period)
	}
	v.QuestionTime = a.plan.TurnContext.QuestionTime
	req := specialists.Request{AssignmentID: a.status.ID, OwnerID: a.status.OwnerID, Period: a.status.Period, Domain: a.status.Domain, Role: specialists.RolePrimary, Session: v, UserMessage: a.plan.natalQuestion, BaziTopicOnly: a.status.Domain == "bazi" && a.status.Period == "" && a.plan.Route.PolicyHints.BaziTopicOnly, BaziReadingScope: a.proposal.ReadingScope}
	if comparison := ziweiRevisionEvidence(a); comparison != "" {
		req.UserMessage += "。已核实的资料更正对照：" + comparison
	}
	if a.background != "" {
		req.UserMessage += "。用户描述的背景（仅在与本问题相关时参考）：" + a.background
	}
	if a.status.Attempt > 1 {
		req.UserMessage += "。这是补答，请重新核实对象和期间，直接回答上述问题，并给出支持判断的依据。"
		if a.reviewIssue != "" {
			req.UserMessage += "。上次核验意见（只作待核对的问题，不能作为事实来源）：" + a.reviewIssue
		}
		if a.status.Reason == "missing" {
			req.UserMessage += " 请用一两句通俗的话说清对这个问题能判断什么、依据是什么。只能确认盘面时，请明确所问的哪一点还判断不了。"
		}
	}
	if a.proposal.Style != "" {
		req.UserMessage += "。表达要求：" + a.proposal.Style
	}
	if a.proposal.ReadingScope == "topic" && a.status.Period == "" {
		// 专题任务只需可核对的一项判断，避免整盘或流年扩写混入其他任务。
		if a.status.Domain == "ziwei" {
			req.UserMessage += "。只回答用户的问题，用日常语言解释已提供盘面与有依据的传统取象。用户未描述现实经历时，不要编造具体行为、性格或他人的反应；方法资料不足以支持具体结论时，说明可确认的事实和缺口。"
		} else {
			req.UserMessage += "。本次仅回答这个专题：用一两句日常语言说明一种可能遇到的具体情况，再说明支持它的一处已提供的命盘依据与不确定条件。不要展开其他宫位或无关预测；盘面不足以支持判断就说明具体缺口，不要猜。"
		}
	}
	var contradicted atomic.Bool
	bound, ok := a.boundAsset()
	if !ok {
		return fmt.Errorf("缺少任务所绑定的命盘")
	}
	req.SaveToolResult = func(name, raw string) {
		if !a.chartResultMatches(bound, name, raw) {
			contradicted.Store(true)
		}
	}
	r, err := runner.Run(ctx, req)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if contradicted.Load() || r.Domain != req.Domain || r.AssignmentID != "" && r.AssignmentID != req.AssignmentID || r.OwnerID != "" && r.OwnerID != req.OwnerID || r.ActualPeriod != "" && a.status.Period != "" && strings.TrimSpace(r.ActualPeriod) != a.status.Period {
		a.retryOrFail("binding")
		return nil
	}
	if a.proposal.ReadingScope == "topic" && a.status.Period == "" && strings.TrimSpace(r.ActualPeriod) != "" {
		// 专题没有授权预测时期，明确标记了时期的候选不能交付。
		a.retryOrFail("period")
		return nil
	}
	years := intent.RequestedPeriod(r.NormalizedSummary()).Years
	if len(years) > 0 && a.status.Period != "" {
		found := false
		for _, year := range years {
			if strings.Contains(a.status.Period, year) {
				found = true
				break
			}
		}
		if !found {
			a.retryOrFail("period")
			return nil
		}
	}
	// 领域已判定只取得年度事实。主控只能交付已校验的盘面信息，核验模型不能把它升级为专题结论。
	if req.Domain == "bazi" && slices.Contains(r.MissingSlots, specialists.MissingAnnualInterpretation) {
		gap := "现有盘面不足以回答「" + a.proposal.Question + "」。"
		annual, _ := bound.Payload["liunian"].(map[string]any)
		if ganzhi := stringValue(annual["liunian_ganzhi"]); ganzhi != "" && fmt.Sprint(annual["liunian_year"])+"年" == req.Period {
			gap = "能确认的是" + req.Period + "为" + ganzhi + "年。仅凭这一点，无法判断「" + a.proposal.Question + "」。"
		}
		a.stop("partial", specialists.MissingAnnualInterpretation, gap)
		return nil
	}
	if strings.TrimSpace(r.NormalizedSummary()) == "" {
		a.retryOrFail("empty")
		return nil
	}
	if a.status.Domain == "ziwei" {
		original := r.NormalizedSummary()
		if corrected := correctZiweiBirthTimeClaim(a.plan, a.view, original); corrected != original {
			r.Summary = corrected
		}
	}
	a.candidate = r
	a.status.State = "checking"
	return nil
}

// retryOrFail 对可恢复的错绑或漏答仅允许原任务再执行一次。
func (a *boundPart) retryOrFail(reason string) {
	a.candidate = specialists.Result{}
	a.text = ""
	if a.status.Attempt < 2 {
		a.status.State = "ready"
		a.status.Reason = reason
		return
	}
	a.stop("failed", reason, "补答后仍缺少可核实的依据。")
}

// chartResultMatches 核对工具回传与本任务私有盘面；知识检索不产生盘面。
func (a *boundPart) chartResultMatches(bound state.DomainAsset, name, raw string) bool {
	if chartComponentType(name) == "" && name != "bazi_liunian" {
		return true
	}
	want := bound.Payload
	if name == "bazi_liunian" || name == "ziwei_liunian" {
		want, _ = want["liunian"].(map[string]any)
	}
	var got map[string]any
	if !strings.HasPrefix(name, a.status.Domain+"_") || json.Unmarshal([]byte(raw), &got) != nil || len(got) == 0 || len(want) == 0 {
		return false
	}
	for key, v := range got {
		w, exists := want[key]
		l, _ := json.Marshal(v)
		r, _ := json.Marshal(w)
		if !exists || !bytes.Equal(l, r) {
			return false
		}
	}
	if (name == "bazi_calc" || name == "ziwei_calc") && got["birthday"] == nil {
		return false
	}
	return true
}
