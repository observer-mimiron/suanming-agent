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
		"我儿子的日主是什么？",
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

func TestLocalFactRouteReadsBothStoredZiweiOwners(t *testing.T) {
	s := state.NewSession("sibling-followup")
	for _, label := range []string{"自己", "我的妹妹"} {
		s.SetActiveSubject(label)
		s.MergeProfile(completeProfileForResolver(1990))
		s.StoreChart(state.AssetKindZiweiChart, map[string]any{"soul_palace_branch": "巳"}, "test")
	}
	e := &Executor{}
	for _, c := range []struct{ msg, label string }{
		{"妹妹的命宫主星是什么？只回答这一项。", "我的妹妹"},
		{"我的命宫主星是什么？只回答这一项。", "自己"},
	} {
		r, ok := e.LocalFactRoute(s, c.msg)
		if !ok || r.PrimaryDomain != "ziwei" || r.Slots.TargetSubject != c.label || s.Subject != "我的妹妹" {
			t.Fatalf("查错已存人物：%v %+v", ok, r)
		}
	}
	s.MergeProfile(map[string]any{"hour": 9.0})
	if route, ok := e.LocalFactRoute(s, "妹妹的命宫主星是什么？"); !ok || route.Slots.TargetSubject != "我的妹妹" || s.HasZiWeiResult() {
		t.Fatal("资料更正后应按新版本计算，不能带出旧盘")
	}
}
