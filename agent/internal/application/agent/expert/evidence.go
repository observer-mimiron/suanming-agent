// 本文件收集专家检索得到的原文与出处。
// 汇总稿和未标明出处的内容不能作为检索证据。
package expert

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/application/agent/knowledge"
)

// CollectReadingPassages 从知识工具结果中追加有效且不重复的出处和片段。
func CollectReadingPassages(dst []knowledge.Passage, raw string) []knowledge.Passage {
	var result struct {
		Passages []knowledge.Passage `json:"passages"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return dst
	}
	for _, passage := range result.Passages {
		if strings.TrimSpace(passage.Source) != "" && strings.TrimSpace(passage.Content) != "" && !slices.Contains(dst, passage) {
			dst = append(dst, passage)
		}
	}
	return dst
}
