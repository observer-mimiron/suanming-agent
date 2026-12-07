package intent

import (
	"slices"
	"strings"
	"testing"
)

func TestRequestedPeriodSeparatesProfileDatesFromQuestions(t *testing.T) {
	for _, tc := range []struct {
		message string
		years   []string
		month   string
	}{
		{"2001年6月12日16点25分 女 上海", nil, ""},
		{"女 2001-06-12 16:25:30 上海", nil, ""},
		{"2001年 6月 12日 16时25分 上海 男", nil, ""},
		{"出生日期是2001年6月12日 16点25分，想看事业", nil, ""},
		{"2001年6月12日16点25分 女 上海 想看2027年的事业", []string{"2027"}, ""},
		{"2001年6月12日16点25分，女，上海，明年3月事业如何", []string{"明年"}, "3月"},
		{"2001年6月12日16点25分 女 上海 看看2027年3月15日的事业运", []string{"2027"}, "3月"},
		{"想看2027年3月15日的事业运", []string{"2027"}, "3月"},
		{"2027年3月15日适合换工作吗", []string{"2027"}, "3月"},
		{"2027年3月15日 女排比赛那天的运势如何", []string{"2027"}, "3月"},
		{"不看2027年，只看选科", nil, ""},
		{"不看2027年，改看2026年", []string{"2026"}, ""},
		{"比较2027和2028年的事业运", []string{"2027", "2028"}, ""},
	} {
		got := RequestedPeriod(tc.message)
		if !slices.Equal(got.Years, tc.years) || got.Month != tc.month {
			t.Errorf("%q: got %v %q, want %v %q", tc.message, got.Years, got.Month, tc.years, tc.month)
		}
	}
}

func TestProfileDateRemainsSeparateFromRequestedPeriod(t *testing.T) {
	for _, tc := range []struct {
		message string
		years   []string
		month   string
	}{
		{"八字 \t2001年6月12日16点25分 女 上海", nil, ""},
		{"我的资料　2001年6月12日16点25分 女 上海", nil, ""},
		{"2001年6月12日16点25分 女 上海 八字", nil, ""},
		{"八字 2001年6月12日16点25分 女 上海 想看2027年的事业", []string{"2027"}, ""},
		{"八字 2001年6月12日16点25分 女 上海 回看2001年的事业", []string{"2001"}, ""},
		{"我于2001年6月12日出生，回看2001年6月12日的事业", []string{"2001"}, "6月"},
		{"看看2027年3月15日的事业运", []string{"2027"}, "3月"},
		{"2001年6月12日适合面试吗？", []string{"2001"}, "6月"},
	} {
		got := RequestedPeriod(tc.message)
		if !slices.Equal(got.Years, tc.years) || got.Month != tc.month {
			t.Errorf("%q: got %v %q, want %v %q", tc.message, got.Years, got.Month, tc.years, tc.month)
		}
	}
}

func TestSplitNatalQuestionKeepsUserIntent(t *testing.T) {
	profile := map[string]any{"year": 2001.0, "month": 6.0, "day": 12.0, "hour": 16.0, "minute": 25.0, "gender": "女", "birthplace": "上海"}
	for _, tc := range []struct {
		message  string
		hasBirth bool
		empty    bool
		want     []string
	}{
		{"八字 \t2001年6月12日16点25分 女 上海", true, true, nil},
		{"2001年6月12日16点25分 女 上海 八字", true, true, nil},
		{"我的资料　2001年6月12日16点25分 女 上海", true, true, nil},
		{"出生日期是2001年6月12日16点25分，女，上海", true, true, nil},
		{"出生资料是2001年6月12日16点25分 女上海", true, true, nil},
		{"这是我的出生信息，2001年6月12日16点25分 女 上海", true, true, nil},
		{"资料如下 2001年6月12日16点25分 上海", true, true, nil},
		{"（八字）", false, true, nil},
		{"【紫微斗数】", false, true, nil},
		{"我想用八字看看事业", false, false, []string{"事业"}},
		{"资料如下 2001年6月12日16点25分 上海 看明年事业", true, false, []string{"明年", "事业"}},
		{"女 2001-06-12 16:25:30 上海", true, true, nil},
		{"八字 2001年6月12日16点25分 女 上海 看2027年的事业", true, false, []string{"2027", "事业"}},
		{"请帮我分析八字，2001年6月12日16点25分 女 上海", true, false, []string{"分析八字"}},
		{"2001年6月12日16点25分 女 上海 回看2001年事业", true, false, []string{"2001", "事业"}},
		{"我于2001年6月12日出生，回看2001年6月12日的事业", true, false, []string{"2001", "事业"}},
		{"出生日期是2001年6月12日16点25分，女，上海，想看事业", true, false, []string{"事业"}},
		{"八字 2002年6月12日16点25分 女 上海", false, false, []string{"2002"}},
		{"2001年6月12日适合面试吗？", false, false, []string{"2001", "面试"}},
	} {
		got, hasBirth := SplitNatalQuestion(tc.message, profile)
		if hasBirth != tc.hasBirth || (strings.TrimSpace(got) == "") != tc.empty {
			t.Errorf("%q: got question %q and hasBirth=%t", tc.message, got, hasBirth)
		}
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%q: question %q missing %q", tc.message, got, want)
			}
		}
	}
}
