package runtime

import (
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

// TestAssignmentMethodEventGrounding 回放真实模型拆题，并核对同轮其他事件不会误伤。
func TestAssignmentMethodEventGrounding(t *testing.T) {
	const userMessage = "我最近第一次带新人，工作总忍不住自己接回来。能用八字和紫微分别看看，我带人有什么容易踩的坑？最后给我一条明天就能试的建议。说人话就行。"
	const anchor = "能用八字和紫微分别看看，我带人有什么容易踩的坑？"
	cases := []struct {
		name, message, question, anchor, method, want string
	}{
		{"真实回包八字", userMessage, "用八字看第一次带新人、容易把工作接回来这件事，带人时容易踩的坑", anchor, "八字", "ready"},
		{"真实回包紫微", userMessage, "用紫微看带新人的宫位结构（如命宫、事业、人际），容易踩的坑", anchor, "紫微", "ready"},
		{"同轮另一问题是面试", "能用八字看看我带人有什么容易踩的坑？另外我明天面试能成吗？", "用八字看带新人这件事，带人时容易踩的坑", "能用八字看看我带人有什么容易踩的坑？", "八字", "ready"},
		{"改述混入另一题的事件", "能用八字看看我带人有什么坑？另外明天有面试，能成吗？", "用八字看面试和带人有什么坑", "能用八字看看我带人有什么坑？", "八字", "blocked"},
		{"原文本命话题含这件事", "能用八字看看带人这件事有什么容易踩的坑吗？", "带人容易踩的坑", "能用八字看看带人这件事有什么容易踩的坑吗？", "八字", "ready"},
		{"同一话题同时指定奇门", "能用八字和奇门分别看看我带人的坑吗？", "八字看带人容易踩的坑", "能用八字和奇门分别看看我带人的坑吗？", "八字", "ready"},
		{"事件原文在锚点外", "明天要面试，能用八字看看吗？", "用八字看看明天面试能否成功", "能用八字看看吗？", "八字", "blocked"},
		{"事件原文在锚点内", "能用八字看看明天面试能否成功吗？", "面试能否成功", "能用八字看看明天面试能否成功吗？", "八字", "blocked"},
		{"事件原文允许奇门", "能用奇门看看明天面试能否成功吗？", "面试能否成功", "能用奇门看看明天面试能否成功吗？", "奇门", "ready"},
		{"事件含健康风险仍阻断", "能用奇门看看这次就医这件事吗？", "这次就医", "能用奇门看看这次就医这件事吗？", "奇门", "blocked"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := state.NewSession("method-grounding")
			s.MergeProfile(completeProfileForResolver(2001))
			p := contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: c.anchor, Question: c.question, Subjects: []string{"我"}, MethodText: c.method}
			route := policy.ApprovedRoute{PrimaryDomain: "bazi", Confidence: 1, AnswerParts: []contracts.AnswerPart{p}}
			turn := prepareAssignedTurn(s, route, c.message, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
			if got := turn.parts[0].status.State; got != c.want {
				t.Fatalf("状态 = %s，原因 = %s，期望 %s", got, turn.parts[0].status.Reason, c.want)
			}
			if c.name == "改述混入另一题的事件" && turn.parts[0].status.Reason != "question" {
				t.Fatalf("改述混题应请求确认，实际原因 = %s", turn.parts[0].status.Reason)
			}
		})
	}
}
