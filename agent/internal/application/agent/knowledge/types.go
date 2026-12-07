// Package knowledge 保存知识查询消费方共享的结果与出处合同。
// 调用知识服务及组织检索结果由基础设施负责。
package knowledge

import (
	"regexp"
	"strings"
)

// Passage 是一条知识库检索结果；Content 供模型参考，Quote 是可选的完整短引文。
type Passage struct {
	Content string `json:"content"`
	Source  string `json:"source"`
	Quote   string `json:"quote,omitempty"`
}

var chapterSource = regexp.MustCompile(`^knowledge://ref-bazi-([a-z]+)-s[0-9]{3} \(([^\n]+)\)$`)
var bookNames = map[string]string{
	"qiongtong": "穷通宝鉴", "ditiansui": "滴天髓", "ziping": "子平真诠",
	"yuanhai": "渊海子平", "sanming": "三命通会", "gelulunming": "格局论命",
}

// MentionsClassic 识别带书名号的来源，或用户直接写出的已收录古籍名称。
func MentionsClassic(question string) bool {
	if start := strings.Index(question, "《"); start >= 0 && strings.Index(question[start+len("《"):], "》") > 0 {
		return true
	}
	for _, title := range bookNames {
		if strings.Contains(question, title) {
			return true
		}
	}
	return false
}

// ClassicalReference 解析本库章节标识，返回书名和收录版本的篇名；目录或未知来源返回空值。
func (p Passage) ClassicalReference() (string, string) {
	match := chapterSource.FindStringSubmatch(strings.TrimSpace(p.Source))
	if match == nil || bookNames[match[1]] == "" {
		return "", ""
	}
	return bookNames[match[1]], strings.TrimSpace(match[2])
}

// GraphNode 是知识库图谱中的一个页面节点。
type GraphNode struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Tags      []string `json:"tags"`
	LinkCount int      `json:"linkCount"`
	Tenant    string   `json:"tenant"`
}

// GraphEdge 是知识库图谱中的一条链接边。边由页面正文中的 markdown 链接扫描生成。
// Source 和 Target 都是 page slug。
type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
}
