// 本文件读取知识库目录与章节之间的链接。
// 目录聚合和展示由知识工具负责。
package knowledgeclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

// GetGraph 获取知识库完整的图结构（节点 + 边）。
//
// 边由 markdown 正文链接生成，不是系统目录树——但目录页（tags 含 "目录"）的正文
// 恰好以链接形式列出了章节，可用作章节统计。
func (c *Client) GetGraph() ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
	return c.GetGraphInDomain(context.Background(), "")
}

// GetGraphInDomain 获取指定术数的目录和章节，空值保持旧目录范围。
func (c *Client) GetGraphInDomain(ctx context.Context, domain string) ([]knowledge.GraphNode, []knowledge.GraphEdge, error) {
	endpoint := c.baseURL + "/api/wiki/graph"
	if domain != "" {
		endpoint += "?domain=" + url.QueryEscape(domain)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		logMCP("GetGraph", err)
		return nil, nil, fmt.Errorf("get graph: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("get graph returned %d", resp.StatusCode)
	}
	var result struct {
		Nodes []knowledge.GraphNode `json:"nodes"`
		Edges []knowledge.GraphEdge `json:"edges"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, nil, fmt.Errorf("decode graph: %w", err)
	}
	return result.Nodes, result.Edges, nil
}
