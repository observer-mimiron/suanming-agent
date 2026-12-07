package application

import "testing"

func TestSingleChartTimingQuestionDistinguishesEventOutcome(t *testing.T) {
	cases := []struct {
		question string
		want     bool
	}{
		{"请用奇门看明天下午提交的读书会活动方案。问题是能否顺利通过。", false},
		{"今晚约客户谈合作，能否达成协议？", false},
		{"今天晚上面试结果怎么样？", false},
		{"明天下午提交方案合适吗？", true},
		{"上午九点还是下午三点提交比较好？", true},
		{"什么时候提交方案最好？", true},
	}
	for _, tc := range cases {
		t.Run(tc.question, func(t *testing.T) {
			if got := SingleChartTimingQuestion(tc.question); got != tc.want {
				t.Fatalf("SingleChartTimingQuestion(%q) = %v, want %v", tc.question, got, tc.want)
			}
		})
	}
}
