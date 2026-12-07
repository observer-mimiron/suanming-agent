package adapter

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/specialists"
)

type readingStub struct {
	text  string
	calls int
}

func (s *readingStub) Run(context.Context, specialists.Request) (specialists.Result, error) {
	s.calls++
	return specialists.Result{Domain: "qimen", Summary: s.text}, nil
}

func TestRunnerUsesQuestionTimeChartForTimingAndDuty(t *testing.T) {
	ctx := context.Background()
	raw, err := (&Tool{}).Execute(ctx, map[string]any{"question_time": "2026-12-04T16:18:47+08:00"})
	if err != nil {
		t.Fatal(err)
	}
	chart := raw.(map[string]any)
	for _, tc := range []struct {
		name, question, reading string
		calls                   int
		want, absent            []string
	}{
		{"读书会原问", "用奇门遁甲看看，读书会的活动提案明天下午提交合适吗？", "", 0, []string{"没有分别起盘", "无法判断计划时段", "确认收件"}, []string{"申时", "15:00", "17:00", "开门当值"}},
		{"用户列两个时刻", "14:00和16:00选哪个？", "", 0, []string{"无法据此选出具体钟点"}, []string{"14:00", "16:00"}},
		{"中文候选钟点", "三点还是四点提交？", "", 0, []string{"无法据此选出具体钟点"}, []string{"三点", "四点"}},
		{"普通事件出现自选吉时", "看看读书会活动提案有哪些注意点？", "开门当值，建议申时（15:00–17:00）行动。", 1, []string{"没有分别起盘"}, []string{"申时", "15:00", "开门当值"}},
		{"普通事件分开准备建议和无据吉时", "读书会活动提案需要准备什么？", "建议安排在申时。请确认场地、预算和收件人。", 1, []string{"请确认场地、预算和收件人"}, []string{"申时", "没有分别起盘"}},
		{"普通事件不比较候选时段", "读书会活动提案要注意什么？", "上午比下午好。请核对报名名单。", 1, []string{"请核对报名名单"}, []string{"上午比下午好"}},
		{"普通事件保留可靠建议", "明天下午读书会提案要准备好哪些材料？", "开门当值，值符天任星。建议先核对提案的预算。", 1, []string{"建议先核对提案的预算"}, []string{"开门当值", "天任星", "没有分别起盘"}},
		{"列举注意点不是选择钟点", "读书会的活动提案要注意什么？", "有两点需要核对。第一，确认收件人。第二，问清对方什么时候方便回复。", 1, []string{"有两点需要核对", "什么时候方便回复"}, []string{"没有分别起盘"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			interpreter := &readingStub{text: tc.reading}
			result, err := (Runner{Interpreter: interpreter}).Run(ctx, specialists.Request{
				Domain: "qimen", UserMessage: tc.question, Session: &specialists.SessionView{QimenResult: chart},
			})
			if err != nil || interpreter.calls != tc.calls {
				t.Fatalf("error = %v, interpreter calls = %d", err, interpreter.calls)
			}
			for _, want := range append(tc.want, "值符天蓬星落坤宫", "值使休门落乾宫", "开门位于兑宫") {
				if !strings.Contains(result.Summary, want) {
					t.Errorf("missing %q: %s", want, result.Summary)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(result.Summary, absent) {
					t.Errorf("unexpected %q: %s", absent, result.Summary)
				}
			}
		})
	}
}

func TestRunnerReadsDifferentDutyAndJSONCellsFromStoredChart(t *testing.T) {
	var chart map[string]any
	if err := json.Unmarshal([]byte(`{"time_source":"question_time","value_star":"心","duty_star_palace":"巽","value_door":"开","duty_door_palace":"离","cells":[{"door":"开","palace":"离"}]}`), &chart); err != nil {
		t.Fatal(err)
	}
	result, err := (Runner{Interpreter: &readingStub{}}).Run(context.Background(), specialists.Request{
		Domain: "qimen", UserMessage: "何时宜出发？", Session: &specialists.SessionView{QimenResult: chart},
	})
	if err != nil || !strings.Contains(result.Summary, "值符天心星落巽宫。值使开门落离宫") || strings.Contains(result.Summary, "值使休门") {
		t.Fatalf("error = %v, summary = %s", err, result.Summary)
	}
}
