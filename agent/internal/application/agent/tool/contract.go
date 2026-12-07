// 本文件属于应用工具层，定义工具注册时的能力和执行合同。
// 具体工具实现及结果的业务解释由各自调用方负责。
package tool

// RiskLevel 表示错误选择或重复调用工具时的风险等级。
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

// SideEffectLevel 表示工具是否会改变外部或持久状态。
type SideEffectLevel string

const (
	SideEffectNone        SideEffectLevel = "none"
	SideEffectRead        SideEffectLevel = "read"
	SideEffectWrite       SideEffectLevel = "write"
	SideEffectDestructive SideEffectLevel = "destructive"
)

// ToolErrorClass 表示工具调用失败的分类。
type ToolErrorClass string

const (
	ToolErrorInvalidParams    ToolErrorClass = "invalid_params"
	ToolErrorTransient        ToolErrorClass = "transient"
	ToolErrorPermissionDenied ToolErrorClass = "permission_denied"
	ToolErrorBusinessRejected ToolErrorClass = "business_rejected"
	ToolErrorInternal         ToolErrorClass = "internal_error"
	ToolErrorNotFound         ToolErrorClass = "not_found"
	ToolErrorApprovalRequired ToolErrorClass = "approval_required"
	ToolErrorCanceled         ToolErrorClass = "canceled"
)

// RetryPolicy 定义工具调用的尝试次数、等待时间和可重试错误。
type RetryPolicy struct {
	MaxAttempts       int
	BackoffMillis     int
	RetryErrorClasses []ToolErrorClass
}

// ParamSpec 定义调用前需要校验的单个参数。
type ParamSpec struct {
	Name     string
	Type     string
	Required bool
}

// ToolContract 定义注册工具的参数、风险、超时、重试和写入约束。
type ToolContract struct {
	Name                   string
	Version                string
	Description            string
	ReadOnly               bool
	Idempotent             bool
	RequiresApproval       bool
	RequiresIdempotencyKey bool
	SideEffect             SideEffectLevel
	RiskLevel              RiskLevel
	TimeoutMillis          int
	Retry                  RetryPolicy
	Params                 []ParamSpec
}

// DefaultContractFor 为既有工具返回默认合同，并设置知识检索等工具的专用参数。
func DefaultContractFor(name string) ToolContract {
	contract := ToolContract{
		Name:          name,
		Version:       "v1",
		ReadOnly:      true,
		Idempotent:    true,
		SideEffect:    SideEffectRead,
		RiskLevel:     RiskLow,
		TimeoutMillis: 10_000,
		Retry: RetryPolicy{
			MaxAttempts:   1,
			BackoffMillis: 0,
		},
	}

	switch name {
	case "bazi_calc", "yongshen", "dayun_analyzer", "bazi_liunian", "qimen_dunjia", "ziwei_calc", "ziwei_liunian":
		contract.SideEffect = SideEffectNone
		if name == "qimen_dunjia" {
			contract.Params = []ParamSpec{{Name: "question_time", Type: "string", Required: true}}
		}
	case "knowledge_search":
		contract.Params = []ParamSpec{
			{Name: "query", Type: "string", Required: true},
			{Name: "top_k", Type: "number", Required: false},
			{Name: "domain", Type: "string", Required: false},
		}
		contract.Retry = RetryPolicy{
			MaxAttempts:       2,
			BackoffMillis:     100,
			RetryErrorClasses: []ToolErrorClass{ToolErrorTransient, ToolErrorInternal},
		}
	case "knowledge_catalog":
		contract.Params = []ParamSpec{
			{Name: "prefix", Type: "string", Required: false},
			{Name: "domain", Type: "string", Required: false},
		}
		contract.Retry = RetryPolicy{
			MaxAttempts:       2,
			BackoffMillis:     100,
			RetryErrorClasses: []ToolErrorClass{ToolErrorTransient, ToolErrorInternal},
		}
	}

	return contract
}
