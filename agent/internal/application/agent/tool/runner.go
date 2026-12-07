// 本文件属于应用工具层，按已注册合同执行工具并记录结果。
// 本文件不选择业务工具，也不解释工具结果。
package tool

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/application/inspection"
)

// ToolRunStatus 表示工具调用的执行状态。
type ToolRunStatus string

const (
	ToolRunStatusOK       ToolRunStatus = "ok"
	ToolRunStatusFallback ToolRunStatus = "fallback"
	ToolRunStatusBlocked  ToolRunStatus = "blocked"
	ToolRunStatusError    ToolRunStatus = "error"
)

// ToolRunRequest 包含已注册工具的参数、决策来源和写入许可。
type ToolRunRequest struct {
	ToolName       string
	Params         map[string]any
	DecisionSource string
	IdempotencyKey string
	Approved       bool
}

// ToolRunResult 汇总工具调用结果、失败分类、尝试次数和耗时。
type ToolRunResult struct {
	ToolName       string
	Version        string
	Status         ToolRunStatus
	Data           any
	Error          error
	ErrorClass     ToolErrorClass
	Retryable      bool
	Fallback       bool
	Attempts       int
	DecisionSource string
	DurationMs     int64
}

// ToolRunner 根据注册合同校验并执行工具，记录重试和追踪结果。
type ToolRunner struct {
	reg *Registry
}

// NewToolRunner 使用共享注册表创建工具运行器。
func NewToolRunner(reg *Registry) *ToolRunner {
	return &ToolRunner{reg: reg}
}

// Run 按合同校验并执行工具，返回状态、数据或分类后的错误。
func (r *ToolRunner) Run(ctx context.Context, req ToolRunRequest) ToolRunResult {
	start := time.Now()
	result := ToolRunResult{
		ToolName:       req.ToolName,
		Status:         ToolRunStatusError,
		DecisionSource: req.DecisionSource,
	}

	if r == nil || r.reg == nil {
		result.ErrorClass = ToolErrorNotFound
		result.Error = fmt.Errorf("tool registry is nil")
		result.DurationMs = time.Since(start).Milliseconds()
		return result
	}

	tool, ok := r.reg.Get(req.ToolName)
	if !ok {
		result.ErrorClass = ToolErrorNotFound
		result.Error = fmt.Errorf("tool %s not found", req.ToolName)
		result.DurationMs = time.Since(start).Milliseconds()
		return result
	}

	contract, ok := r.reg.Contract(req.ToolName)
	if !ok {
		contract = DefaultContractFor(req.ToolName)
	}
	result.Version = contract.Version

	span := inspection.SpanFromContext(ctx, req.ToolName, inspection.KindTool)
	span.SetAttribute("tool.name", req.ToolName)
	span.SetAttribute("tool.version", contract.Version)
	span.SetAttribute("tool.risk_level", string(contract.RiskLevel))
	span.SetAttribute("tool.side_effect", string(contract.SideEffect))
	span.SetAttribute("tool.read_only", contract.ReadOnly)
	span.SetAttribute("tool.idempotent", contract.Idempotent)
	span.SetAttribute("tool.decision_source", req.DecisionSource)
	span.SetAttribute("tool.param_keys", summarizeParamKeys(req.Params))
	defer func() {
		span.SetAttribute("tool.attempts", result.Attempts)
		span.SetAttribute("tool.status", string(result.Status))
		span.SetAttribute("tool.duration_ms", result.DurationMs)
		if result.ErrorClass != "" {
			span.SetAttribute("tool.error_class", string(result.ErrorClass))
		}
		span.End()
	}()

	if err := validateParams(contract, req.Params); err != nil {
		result.Error = err
		result.ErrorClass = ToolErrorInvalidParams
		result.DurationMs = time.Since(start).Milliseconds()
		span.RecordError(err)
		span.SetStatus("error")
		return result
	}

	if contract.RequiresApproval && !req.Approved {
		err := fmt.Errorf("tool %s requires approval", req.ToolName)
		result.Status = ToolRunStatusBlocked
		result.Error = err
		result.ErrorClass = ToolErrorApprovalRequired
		result.DurationMs = time.Since(start).Milliseconds()
		span.RecordError(err)
		span.SetStatus("error")
		return result
	}

	if contract.RequiresIdempotencyKey && strings.TrimSpace(req.IdempotencyKey) == "" {
		err := fmt.Errorf("tool %s requires idempotency key", req.ToolName)
		result.Status = ToolRunStatusBlocked
		result.Error = err
		result.ErrorClass = ToolErrorInvalidParams
		result.DurationMs = time.Since(start).Milliseconds()
		span.RecordError(err)
		span.SetStatus("error")
		return result
	}

	attempts := normalizedAttempts(contract.Retry.MaxAttempts)
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			result.Error = err
			result.ErrorClass = ToolErrorCanceled
			result.Retryable = false
			break
		}
		result.Attempts = attempt

		execCtx := ctx
		cancel := func() {}
		if contract.TimeoutMillis > 0 {
			execCtx, cancel = context.WithTimeout(ctx, time.Duration(contract.TimeoutMillis)*time.Millisecond)
		}
		data, err := tool.Execute(execCtx, req.Params)
		cancel()

		if err == nil && data != nil {
			result.Status = ToolRunStatusOK
			result.Data = data
			result.DurationMs = time.Since(start).Milliseconds()
			if isFallbackResult(data) {
				result.Status = ToolRunStatusFallback
				result.Fallback = true
				span.SetStatus("fallback")
			}
			return result
		}

		if err == nil {
			err = fmt.Errorf("tool %s returned nil result", req.ToolName)
		}
		if parentErr := ctx.Err(); parentErr != nil {
			result.Error = parentErr
			result.ErrorClass = ToolErrorCanceled
			result.Retryable = false
			break
		}
		result.Error = err
		result.ErrorClass = ClassifyToolError(err)
		result.Retryable = canRetry(result.ErrorClass, contract.Retry)
		if !result.Retryable || attempt == attempts {
			break
		}
		slog.Info("工具调用将重试",
			"layer", "tool",
			"tool_name", req.ToolName,
			"attempt", attempt+1,
			"max_attempts", attempts,
			"error_class", result.ErrorClass,
		)
		if contract.Retry.BackoffMillis > 0 {
			if err := waitForRetry(ctx, time.Duration(contract.Retry.BackoffMillis)*time.Millisecond); err != nil {
				result.Error = err
				result.ErrorClass = ToolErrorCanceled
				result.Retryable = false
				break
			}
		}
	}

	result.DurationMs = time.Since(start).Milliseconds()
	span.RecordError(result.Error)
	span.SetStatus("error")
	return result
}

// ClassifyToolError 将工具错误映射为调用方使用的错误分类。
func ClassifyToolError(err error) ToolErrorClass {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return ToolErrorCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ToolErrorTransient
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "required"), strings.Contains(text, "invalid"), strings.Contains(text, "out of range"):
		return ToolErrorInvalidParams
	case strings.Contains(text, "permission"), strings.Contains(text, "unauthorized"), strings.Contains(text, "forbidden"):
		return ToolErrorPermissionDenied
	case strings.Contains(text, "business rejected"), strings.Contains(text, "rejected"):
		return ToolErrorBusinessRejected
	case strings.Contains(text, "timeout"), strings.Contains(text, "temporary"), strings.Contains(text, "rate limit"):
		return ToolErrorTransient
	default:
		return ToolErrorInternal
	}
}

// waitForRetry 等待重试间隔，并在调用方取消时结束等待。
func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// validateParams 按合同检查必填项、允许字段和参数类型。
func validateParams(contract ToolContract, params map[string]any) error {
	if len(contract.Params) > 0 {
		allowed := make(map[string]struct{}, len(contract.Params))
		for _, spec := range contract.Params {
			allowed[spec.Name] = struct{}{}
		}
		for name := range params {
			if _, ok := allowed[name]; !ok {
				return fmt.Errorf("unknown parameter %s", name)
			}
		}
	}
	for _, spec := range contract.Params {
		value, ok := params[spec.Name]
		if spec.Required && (!ok || value == nil || value == "") {
			return fmt.Errorf("%s is required", spec.Name)
		}
		if !ok || value == nil {
			continue
		}
		switch spec.Type {
		case "string":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("%s must be string", spec.Name)
			}
		case "number":
			switch value.(type) {
			case int, int64, float64, float32:
			default:
				return fmt.Errorf("%s must be number", spec.Name)
			}
		case "object":
			if _, ok := value.(map[string]any); !ok {
				return fmt.Errorf("%s must be object", spec.Name)
			}
		}
	}
	return nil
}

// normalizedAttempts 将未设置的尝试次数归一为一次。
func normalizedAttempts(maxAttempts int) int {
	if maxAttempts <= 0 {
		return 1
	}
	return maxAttempts
}

// canRetry 判断错误类别是否在合同允许的重试范围内。
func canRetry(class ToolErrorClass, policy RetryPolicy) bool {
	for _, allowed := range policy.RetryErrorClasses {
		if allowed == class {
			return true
		}
	}
	return false
}

// isFallbackResult 判断工具结果是否标记为降级。
func isFallbackResult(data any) bool {
	payload, ok := data.(map[string]any)
	if !ok {
		return false
	}
	fallback, _ := payload["fallback"].(bool)
	return fallback
}

// summarizeParamKeys 按稳定顺序记录参数名称，避免把参数值写入追踪。
func summarizeParamKeys(params map[string]any) string {
	if len(params) == 0 {
		return ""
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}
