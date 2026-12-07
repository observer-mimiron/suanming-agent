// Package expert 提供专家调用所需的受限能力。
// 本文件绑定批准的术数与知识工具白名单，不负责选择专家或解释材料。
package expert

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/observer-mimiron/suanming-agent/internal/application/agent/model"
	apptool "github.com/observer-mimiron/suanming-agent/internal/application/agent/tool"
)

type knowledgeSearchInput struct {
	Query string `json:"query" jsonschema_description:"搜索查询文本"`
	TopK  int    `json:"top_k" jsonschema_description:"返回结果数量 (默认 5)"`
}

// Eino 需要输入结构体；目录不接受模型指定的术数。
type knowledgeCatalogInput struct{}

// BuildKnowledgeAdapters 为本轮获准的专家工具创建 Eino 适配器。
// allowedNames 来自专家配置的工具白名单，approvedDomain 来自程序已批准的术数。
// 未注册或不属于知识工具的名称被跳过；每次构造独立计量本轮调用次数。
func BuildKnowledgeAdapters(reg *apptool.Registry, allowedNames []string, approvedDomain string, flashChat model.Chat) ([]einotool.BaseTool, error) {
	if reg == nil {
		return nil, fmt.Errorf("tool registry is nil")
	}
	if strings.TrimSpace(approvedDomain) == "" {
		return nil, fmt.Errorf("approved domain is required")
	}
	adapters := make([]einotool.BaseTool, 0, len(allowedNames))
	for _, name := range allowedNames {
		if _, ok := reg.Get(name); !ok {
			continue
		}
		var adapter einotool.BaseTool
		var err error
		switch name {
		case "knowledge_search":
			adapter, err = newKnowledgeSearchAdapter(reg, flashChat, approvedDomain)
		case "knowledge_catalog":
			adapter, err = newKnowledgeCatalogAdapter(reg, approvedDomain)
		default:
			continue
		}
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	return adapters, nil
}

// runKnowledgeTool 经工具合同执行专家发起的调用。
func runKnowledgeTool(ctx context.Context, reg *apptool.Registry, name string, params map[string]any) apptool.ToolRunResult {
	return apptool.NewToolRunner(reg).Run(ctx, apptool.ToolRunRequest{
		ToolName: name, Params: params, DecisionSource: "adk_specialist",
	})
}

// newKnowledgeSearchAdapter 将检索调用绑定到批准术数并保留原来的三次上限。
func newKnowledgeSearchAdapter(reg *apptool.Registry, flashChat model.Chat, domain string) (einotool.BaseTool, error) {
	var calls atomic.Int32
	return utils.InferTool("knowledge_search", "在命理古籍知识库中检索原文。每轮限3次调用，请在前3次内覆盖所有关键词。query 使用核心术语，优先用典籍名+章节名限定范围。",
		func(ctx context.Context, input knowledgeSearchInput) (string, error) {
			if calls.Add(1) > 3 {
				return `{"passages":[],"budget_exceeded":true,"message":"本轮知识检索已达上限（3次），请基于已有资料回答。"}`, nil
			}
			params := map[string]any{"query": input.Query, "top_k": float64(input.TopK), "domain": domain}
			run := runKnowledgeTool(ctx, reg, "knowledge_search", params)
			if run.Status != apptool.ToolRunStatusOK && run.Status != apptool.ToolRunStatusFallback {
				if run.ErrorClass == apptool.ToolErrorInvalidParams {
					return "", run.Error
				}
				return `{"passages":[],"fallback":true,"degrade_reason":"knowledge_unavailable"}`, nil
			}
			if result, ok := run.Data.(map[string]any); ok {
				if passages, ok := result["passages"].([]interface{}); ok && len(passages) > 3 {
					result["passages"] = passages[:3]
				}
				if flashChat != nil {
					if compressed := compressPassagesWithFlash(ctx, flashChat, result); compressed != nil {
						for k, v := range compressed {
							result[k] = v
						}
					}
				} else {
					truncatePassages(result, 400)
				}
			}
			encoded, err := json.Marshal(run.Data)
			if err != nil {
				return `{"passages":[]}`, nil
			}
			return string(encoded), nil
		})
}

// newKnowledgeCatalogAdapter 将目录绑定到批准术数并保留原来的一次上限。
func newKnowledgeCatalogAdapter(reg *apptool.Registry, domain string) (einotool.BaseTool, error) {
	var calls atomic.Int32
	return utils.InferTool("knowledge_catalog", "获取知识库目录（古籍名称、章节数、前5个章节标题），用于规划检索。限1次调用，超出自动阻断——请基于已有目录信息调 knowledge_search 检索。",
		func(ctx context.Context, _ knowledgeCatalogInput) (string, error) {
			if calls.Add(1) > 1 {
				return "目录已在上一条 knowledge_catalog 工具结果中提供。你现在必须调用 knowledge_search 检索古籍原文，不要再调 knowledge_catalog。", nil
			}
			run := runKnowledgeTool(ctx, reg, "knowledge_catalog", map[string]any{"domain": domain})
			if run.Status != apptool.ToolRunStatusOK && run.Status != apptool.ToolRunStatusFallback {
				return `{"error":"tool_call_failed"}`, nil
			}
			encoded, err := json.Marshal(run.Data)
			if err != nil || run.Data == nil {
				return "{}", nil
			}
			return string(encoded), nil
		})
}

// compressPassagesWithFlash 对旧 map 形态材料生成摘要，同时保留原始片段。
func compressPassagesWithFlash(ctx context.Context, flashChat model.Chat, result map[string]any) map[string]any {
	passages, ok := result["passages"].([]interface{})
	if !ok || len(passages) == 0 {
		return nil
	}
	var body strings.Builder
	for _, passage := range passages {
		if item, ok := passage.(map[string]interface{}); ok {
			if source, ok := item["source"].(string); ok {
				body.WriteString("【" + source + "】")
			}
			if content, ok := item["content"].(string); ok {
				body.WriteString(content)
			}
		}
		body.WriteString("\n---\n")
	}
	text := body.String()
	if len(text) > 6000 {
		text = text[:6000]
	}
	prompt := "将以下古籍原文提炼为关键命理要点，保留典籍出处（用【书名】标注），每条不超过80字。只输出要点，不要解释。"
	summary, _, err := flashChat.Generate(ctx, prompt, []model.Message{{Role: "user", Content: text}})
	if err != nil || summary == "" {
		return nil
	}
	return map[string]any{"summary": summary, "passages": passages}
}

// truncatePassages 按旧规则限制 map 形态片段的正文长度。
func truncatePassages(result map[string]any, maxLen int) {
	passages, ok := result["passages"].([]interface{})
	if !ok {
		return
	}
	for _, passage := range passages {
		if item, ok := passage.(map[string]interface{}); ok {
			if content, ok := item["content"].(string); ok && len(content) > maxLen {
				item["content"] = content[:maxLen] + "..."
			}
		}
	}
}
