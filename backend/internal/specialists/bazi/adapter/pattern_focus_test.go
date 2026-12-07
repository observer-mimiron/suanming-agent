package adapter

import "testing"

func TestPatternFollowupRunsStaticTopicWithoutPeriods(t *testing.T) {
	p := deterministicBaziAnalysisPlan("我的命格是啥", true)
	if p.WriterTemplate != "topic" || p.Mode != "topic_focus" || p.NeedDynamic || p.NeedLifetimeDayun {
		t.Fatalf("静态格局追问不得展开岁运：%+v", p)
	}
}
