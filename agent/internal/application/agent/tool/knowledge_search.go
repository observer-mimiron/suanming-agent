// 本文件属于确定性工具层，按查询词和可选的术数范围读取知识原文。
// 工具返回知识库提供的出处和内容，最终呈现由调用方负责。
package tool

import (
	"context"
	"fmt"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

// KnowledgeSearchTool 知识库检索工具，按输入读取可供解读使用的资料。
type KnowledgeSearchTool struct {
	client knowledge.Searcher
}

// NewKnowledgeSearchTool 使用注入的检索能力创建工具。
func NewKnowledgeSearchTool(client knowledge.Searcher) *KnowledgeSearchTool {
	return &KnowledgeSearchTool{client: client}
}

// Name 返回注册和模型调用使用的知识检索工具名。
func (t *KnowledgeSearchTool) Name() string { return "knowledge_search" }

// Description 返回供模型选择检索工具时使用的能力说明。
func (t *KnowledgeSearchTool) Description() string {
	return "在命理古籍知识库中检索原文。query 使用核心术语，优先用典籍名+章节名限定范围。" +
		"返回 passages 数组（content=原文片段, source=来源页面标题）。" +
		"评估质量：content 是否聚焦、是否可引用、source 来自哪部典籍。"
}

// Label 返回供调用方展示的知识检索名称。
func (t *KnowledgeSearchTool) Label() string { return "知识检索" }

// Execute 按必填查询词和可选数量、术数范围检索资料；参数无效或外部失败时返回 error。
func (t *KnowledgeSearchTool) Execute(ctx context.Context, params map[string]any) (any, error) {
	query, ok := params["query"].(string)
	if !ok || query == "" {
		return nil, fmt.Errorf("query is required")
	}
	topK := 3
	if v, ok := params["top_k"].(float64); ok {
		topK = int(v)
	}
	domain, _ := params["domain"].(string)
	passages, err := t.client.SearchInDomain(ctx, query, topK, domain)
	if err != nil {
		return nil, fmt.Errorf("knowledge search: %w", err)
	}
	return map[string]any{"passages": passages}, nil
}
