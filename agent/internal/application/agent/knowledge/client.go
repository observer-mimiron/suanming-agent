// 本文件定义知识工具消费的访问能力。
// 服务地址、HTTP 传输和错误分类由基础设施实现。
package knowledge

import "context"

// Searcher 按查询、数量及术数范围读取知识片段。
type Searcher interface {
	SearchInDomain(ctx context.Context, query string, topK int, domain string) ([]Passage, error)
}

// CatalogReader 读取指定术数范围内的知识图谱。
type CatalogReader interface {
	GetGraphInDomain(ctx context.Context, domain string) ([]GraphNode, []GraphEdge, error)
}
