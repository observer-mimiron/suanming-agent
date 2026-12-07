// 本文件请求知识检索接口，将响应解码为带出处的片段。
// 是否采用引文由消费方判断。
package knowledgeclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

// Search 调用知识库 REST API 搜索。保留方法名向后兼容调用方。
//
// 之前先试 POST /search 通用 MCP 协议，但 wiki 服务未实现该路由（每次 404
// 返回 HTML，json.Decode 失败后降级到 SearchKnowledge），纯浪费一轮 HTTP。
// 直接走 REST API。
func (c *Client) Search(query string, topK int) ([]knowledge.Passage, error) {
	return c.SearchKnowledge(query, topK)
}

// SearchKnowledge 使用知识库 hybrid retrieval API 搜索 (/api/wiki/retrieve?q=xxx)
func (c *Client) SearchKnowledge(query string, topK int) ([]knowledge.Passage, error) {
	return c.SearchInDomain(context.Background(), query, topK, "")
}

// SearchInDomain 将已批准的术数传给检索服务。空值沿用旧调用的查询范围。
func (c *Client) SearchInDomain(ctx context.Context, query string, topK int, domain string) ([]knowledge.Passage, error) {
	params := url.Values{"q": {query}, "limit": {fmt.Sprint(topK)}}
	if domain != "" {
		params.Set("domain", domain)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/wiki/retrieve?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		logMCP("SearchKnowledge", err)
		return nil, fmt.Errorf("knowledge search: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, &searchFailure{kind: SearchFailureHTTP, err: fmt.Errorf("knowledge search returned %d", resp.StatusCode)}
	}

	var result struct {
		Results []struct {
			Slug    string `json:"slug"`
			Title   string `json:"title"`
			Snippet string `json:"snippet"`
			Quote   string `json:"quote"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &searchFailure{kind: SearchFailureParse, err: fmt.Errorf("knowledge parse: %w", err)}
	}

	var passages []knowledge.Passage
	for _, r := range result.Results {
		snippet := strings.TrimSpace(r.Snippet)
		if snippet == "" {
			continue
		}
		passages = append(passages, knowledge.Passage{
			Content: snippet,
			Source:  fmt.Sprintf("knowledge://%s (%s)", r.Slug, r.Title),
			Quote:   strings.TrimSpace(r.Quote),
		})
	}
	if len(passages) == 0 {
		return []knowledge.Passage{}, nil
	}
	return passages, nil
}
