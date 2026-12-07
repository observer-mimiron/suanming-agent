package runtime

import (
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestLocalFactRoutePreservesSubjectAndQuestionBoundaries(t *testing.T) {
	s := state.NewSession("fact")
	s.MergeProfile(completeProfileForResolver(1991))
	s.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": currentBaziCalendarRule(), "dayGan": "辛", "dayGanWuxing": "金"}, "test")
	s.SetActiveSubject("女儿")
	s.MergeProfile(completeProfileForResolver(2020))
	e := &Executor{}
	route, ok := e.LocalFactRoute(s, "我的日主是什么？只回答这个问题。")
	if !ok || route.Slots.TargetSubject != "自己" || s.Subject != "女儿" {
		t.Fatalf("route=%+v ok=%v current=%s", route, ok, s.Subject)
	}
	for _, msg := range []string{
		"我的日主是什么？再看看事业。",
		"我女儿的日主是什么？",
		"她的日主是什么？",
		"今年我的日主是什么？",
		"我的生日更正为1992年5月20日，我的日主是什么？",
		"我的日主是什么？只给四柱就好。",
		"日主是什么意思？",
	} {
		if _, ok := e.LocalFactRoute(s, msg); ok {
			t.Errorf("不应将 %q 缩成本人盘面单字段", msg)
		}
	}
	s.Pending = &state.PendingRequest{}
	if _, ok = e.LocalFactRoute(s, "我的日主是什么？"); ok {
		t.Fatal("已有待答问题时不得走捷径")
	}
}
