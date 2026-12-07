package intent

import (
	"strings"
	"testing"
)

func TestSplitNatalQuestionIgnoresListMarkerKeepsRealQuestions(t *testing.T) {
	profile := map[string]any{"year": 2016.0, "month": 9.0, "day": 8.0, "gender": "女", "birthplace": "北京"}
	cases := []struct {
		msg      string
		empty    bool
		contains string
	}{
		{"- 2016年9月8日 女 北京", true, ""},
		{"  * 2016年9月8日 女 北京。", true, ""},
		{"1. 2016年9月8日 女 北京", true, ""},
		{"- 2016年9月8日 女 北京\n- 明年事业怎么样？", false, "明年事业怎么样"},
		{"- 2016年9月8日 女 北京，顺便看姐姐的学业", false, "姐姐的学业"},
		{"-2016年9月8日 女 北京", false, "-"},
		{"- 2015年9月8日 女 北京", false, "2015"},
	}
	for _, tc := range cases {
		q, _ := SplitNatalQuestion(tc.msg, profile)
		if (strings.TrimSpace(q) == "") != tc.empty || tc.contains != "" && !strings.Contains(q, tc.contains) {
			t.Errorf("%q: question=%q", tc.msg, q)
		}
	}
}
