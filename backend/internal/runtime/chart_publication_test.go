package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func chartCount(events []Event, kind string) int {
	count := 0
	for _, evt := range events {
		data, _ := evt.Data.(map[string]any)
		if evt.Type == "component" && data["type"] == kind {
			count++
		}
	}
	return count
}

// 不调用真实模型：验证多题、跨轮和会话重载共用同一展示出口。
func TestChartPublicationAssignedTurns(t *testing.T) {
	s := state.NewSession("publication")
	s.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "适合循序渐进。"}, nil
	})
	route := assignedRoute(reading("八字", "学业"), reading("八字", "事业"))
	run := func(message string, want int) {
		t.Helper()
		sink := &recordingSink{}
		_, _, err := e.Execute(context.Background(), sink, s, route, message)
		if err != nil {
			t.Fatal(err)
		}
		if got := chartCount(sink.events, "bazi-chart"); got != want {
			t.Fatalf("%s: charts=%d want %d", message, got, want)
		}
	}
	run("学业和事业", 1)
	run("继续看学业和事业", 0)
	dir := t.TempDir()
	store := state.NewPersistentStore(dir)
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	s, _ = state.NewPersistentStore(dir).Peek(s.SessionID)
	run("继续看学业", 0)
	run("把命盘给我看", 1)
	run("不需要展示命盘，继续看事业", 0)
	run("看看命盘里的事业", 0)
	s.MergeProfile(map[string]any{"year": 2002})
	run("更正出生年份后看事业", 1)
}

type failingChartSink struct {
	fail   bool
	events []Event
}

func (s *failingChartSink) Emit(_ context.Context, e Event) error {
	if s.fail {
		return errors.New("disconnect")
	}
	s.events = append(s.events, e)
	return nil
}

// 资产已存在、未发送和发送失败均不等同于用户见过；私有结果不改变账本。
func TestChartPublicationTracksSuccessfulDelivery(t *testing.T) {
	st := state.NewSession("not-shown")
	st.MergeProfile(completeProfileForResolver(2001))
	st.StoreChart(state.AssetKindBaziChart, map[string]any{"birthday": "2001"}, "test")
	sink := &failingChartSink{fail: true}
	emit := func() {
		p := newChartPublicationSink(sink, st, policy.ApprovedRoute{}, "学业")
		emitChartFromToolResult(context.Background(), p, "bazi_calc", `{"birthday":"2001"}`)
		p.commit()
	}
	emit()
	if len(st.PublishedNatalCharts) != 0 {
		t.Fatal("failed send recorded")
	}
	sink.fail = false
	emit()
	if chartCount(sink.events, "bazi-chart") != 1 || len(st.PublishedNatalCharts) != 1 {
		t.Fatal("first delivery missing")
	}
	emit()
	if chartCount(sink.events, "bazi-chart") != 1 {
		t.Fatal("duplicate delivery")
	}
}

func TestChartPublicationOwnerAndCase(t *testing.T) {
	st := state.NewSession("owners")
	sink := &recordingSink{}
	a := state.DomainAsset{OwnerID: "profile-a", SubjectIDs: []string{"a"}}
	b := state.DomainAsset{OwnerID: "profile-b", SubjectIDs: []string{"b"}}
	route := assignedRoute(contracts.AnswerPart{Kind: "reading", Subjects: []string{"a"}}, contracts.AnswerPart{Kind: "reading", Subjects: []string{"b"}})
	for turn := 0; turn < 2; turn++ {
		p := newChartPublicationSink(sink, st, route, "比较两人")
		for _, owner := range []state.DomainAsset{a, a, b, b} {
			emitChartFromToolResult(withChartOwner(context.Background(), owner), p, "bazi_calc", `{}`)
		}
		p.commit()
	}
	if chartCount(sink.events, "bazi-chart") != 2 {
		t.Fatal("repeated or missing multi-person charts")
	}
	// 单人切换，即使目标的旧盘曾展示，仍要再次显示。
	p := newChartPublicationSink(sink, st, policy.ApprovedRoute{}, "看甲的事业")
	emitChartFromToolResult(withChartOwner(context.Background(), a), p, "bazi_calc", `{}`)
	p.commit()
	p = newChartPublicationSink(sink, st, policy.ApprovedRoute{}, "换看乙的事业")
	emitChartFromToolResult(withChartOwner(context.Background(), b), p, "bazi_calc", `{}`)
	p.commit()
	if chartCount(sink.events, "bazi-chart") != 3 {
		t.Fatal("switch did not redisplay")
	}
	p = newChartPublicationSink(sink, st, policy.ApprovedRoute{}, "事件")
	for _, owner := range []state.DomainAsset{{OwnerID: "case-1"}, {OwnerID: "case-1"}, {OwnerID: "case-2"}} {
		emitChartFromToolResult(withChartOwner(context.Background(), owner), p, "qimen_dunjia", `{}`)
	}
	emitChartFromToolResult(withChartOwner(context.Background(), a), p, "ziwei_liunian", `{}`)
	p.commit()
	if chartCount(sink.events, "qimen-chart") != 2 || chartCount(sink.events, "ziwei-chart") != 0 {
		t.Fatal("event case or annual projection")
	}
}

// 旧单问题链路也经过同一出口，预排缓存和工具回调不能把同盘再次公开。
func TestChartPublicationLegacyFactAndCallback(t *testing.T) {
	graph, err := buildOrchestrationGraph()
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	e := &Executor{orchestrationGraph: graph, manager: NewManager(nil), reg: reg, specialistRegistry: specialists.NewRegistry()}
	st := state.NewSession("legacy-publication")
	st.MergeProfile(completeProfileForResolver(2001))
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "interpret_chart"}
	run := func(want int) {
		t.Helper()
		sink := &recordingSink{}
		_, _, err := e.Execute(context.Background(), sink, st, route, "我的日主是什么？")
		if err != nil {
			t.Fatal(err)
		}
		if got := chartCount(sink.events, "bazi-chart"); got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
	_, _, err = e.Execute(context.Background(), nil, st, route, "我的日主是什么？")
	if err != nil || len(st.Assets) == 0 || len(st.PublishedNatalCharts) != 0 {
		t.Fatalf("cached but unseen: err=%v assets=%d published=%v", err, len(st.Assets), st.PublishedNatalCharts)
	}
	run(1)
	run(0)
	sink := &recordingSink{}
	p := newChartPublicationSink(sink, st, route, "继续追问")
	emitChartFromToolResult(context.Background(), p, "bazi_calc", `{"birthday":"2001"}`)
	p.commit()
	if chartCount(sink.events, "bazi-chart") != 0 {
		t.Fatal("callback repeated chart")
	}
}

func TestChartPublicationAssignedVerifiedButNotPreviouslySent(t *testing.T) {
	st := state.NewSession("verified-without-display")
	st.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "适合循序渐进。"}, nil
	})
	route := assignedRoute(reading("八字", "学业"))
	_, _, err := e.Execute(context.Background(), nil, st, route, "学业")
	if err != nil || len(st.Assets) == 0 || len(st.PublishedNatalCharts) != 0 {
		t.Fatalf("err=%v assets=%d published=%v", err, len(st.Assets), st.PublishedNatalCharts)
	}
	sink := &recordingSink{}
	_, _, err = e.Execute(context.Background(), sink, st, route, "继续问学业")
	if err != nil || chartCount(sink.events, "bazi-chart") != 1 {
		t.Fatalf("err=%v charts=%d", err, chartCount(sink.events, "bazi-chart"))
	}
}

func TestChartPublicationClarificationDoesNotDisplay(t *testing.T) {
	st := state.NewSession("clarification")
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		t.Fatal("资料不全不得调用专家")
		return specialists.Result{}, nil
	})
	sink := &recordingSink{}
	kind, _, err := e.Execute(context.Background(), sink, st, assignedRoute(reading("八字", "事业")), "看看事业")
	if err != nil || kind != "clarification" || chartCount(sink.events, "bazi-chart") != 0 || len(st.PublishedNatalCharts) != 0 {
		t.Fatalf("kind=%s err=%v events=%v published=%v", kind, err, sink.events, st.PublishedNatalCharts)
	}
}

func TestChartPublicationExplicitRefusalThenRequest(t *testing.T) {
	st := state.NewSession("declined")
	st.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "适合循序渐进。"}, nil
	})
	route := assignedRoute(reading("八字", "事业"))
	sink := &recordingSink{}
	_, _, err := e.Execute(context.Background(), sink, st, route, "只给文字，不要展示命盘")
	if err != nil || chartCount(sink.events, "bazi-chart") != 0 || len(st.PublishedNatalCharts) != 0 || len(st.Assets) == 0 {
		t.Fatalf("decline: err=%v charts=%d publications=%v assets=%d", err, chartCount(sink.events, "bazi-chart"), st.PublishedNatalCharts, len(st.Assets))
	}
	sink = &recordingSink{}
	_, _, err = e.Execute(context.Background(), sink, st, route, "继续说说事业")
	if err != nil || chartCount(sink.events, "bazi-chart") != 0 {
		t.Fatalf("followup: err=%v charts=%d", err, chartCount(sink.events, "bazi-chart"))
	}
	dir := t.TempDir()
	store := state.NewPersistentStore(dir)
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	st, _ = state.NewPersistentStore(dir).Peek(st.SessionID)
	sink = &recordingSink{}
	_, _, err = e.Execute(context.Background(), sink, st, route, "把命盘给我看看")
	if err != nil || chartCount(sink.events, "bazi-chart") != 1 {
		t.Fatalf("request: err=%v charts=%d", err, chartCount(sink.events, "bazi-chart"))
	}
}

func TestChartPublicationAdditionalExpertIsPrivateUntilRequested(t *testing.T) {
	st := state.NewSession("comparison")
	st.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "适合循序渐进。"}, nil
	})
	sink := &recordingSink{}
	_, _, err := e.Execute(context.Background(), sink, st, assignedRoute(reading("八字", "事业")), "我的事业")
	if err != nil || chartCount(sink.events, "bazi-chart") != 1 {
		t.Fatalf("first: %v %v", err, sink.events)
	}
	route := assignedRoute(reading("八字", "事业"), reading("紫微", "事业"))
	sink = &recordingSink{}
	_, _, err = e.Execute(context.Background(), sink, st, route, "用八字和紫微对照解读事业")
	if err != nil || chartCount(sink.events, "bazi-chart") != 0 || chartCount(sink.events, "ziwei-chart") != 0 {
		t.Fatalf("comparison: %v %v", err, sink.events)
	}
	var cached bool
	for _, a := range st.Assets {
		if a.Ref.Kind == state.AssetKindZiweiChart {
			cached = true
		}
	}
	if !cached {
		t.Fatal("紫微盘没有作为已核验资产保留")
	}
	sink = &recordingSink{}
	_, _, err = e.Execute(context.Background(), sink, st, route, "把紫微命盘给我看")
	if err != nil || chartCount(sink.events, "ziwei-chart") != 1 || chartCount(sink.events, "bazi-chart") != 0 {
		t.Fatalf("request: %v %v", err, sink.events)
	}
}

// 同一人物首次用两种方法解读时，默认只展示第一张盘，两个专家仍各自完成解读。
func TestChartPublicationFirstComparisonShowsOneChart(t *testing.T) {
	st := state.NewSession("first-comparison")
	st.MergeProfile(completeProfileForResolver(2001))
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: r.Domain, Summary: "适合循序渐进。"}, nil
	})
	sink := &recordingSink{}
	route := assignedRoute(reading("八字", "事业"), reading("紫微", "事业"))
	_, _, err := e.Execute(context.Background(), sink, st, route, "用八字和紫微对照解读事业")
	if err != nil || chartCount(sink.events, "bazi-chart") != 1 || chartCount(sink.events, "ziwei-chart") != 0 || len(st.Execution.Assignments) != 2 {
		t.Fatalf("err=%v published=%v tasks=%v", err, st.PublishedNatalCharts, st.Execution.Assignments)
	}
}

func TestChartDisplayIntentNarrowCases(t *testing.T) {
	for _, tc := range []struct {
		text               string
		refused, requested bool
	}{
		{"只给文字，不要展示命盘", true, false},
		{"请不要把命盘展示出来", true, false},
		{"不要展开，展示命盘", false, true},
		{"看看命盘里的事业", false, false},
		{"把紫微命盘给我看", false, true},
		{"请帮我排盘", false, true},
		{"紫微排盘", false, true},
		{"帮我排个盘", false, true},
		{"不要重新排盘，继续解读事业", false, false},
		{"不要重新排盘，展示命盘", false, true},
	} {
		if got := chartDisplayRefusal.MatchString(tc.text); got != tc.refused {
			t.Errorf("%q refusal=%v", tc.text, got)
		}
		if got := requestsChartDisplay(tc.text); got != tc.requested {
			t.Errorf("%q request=%v", tc.text, got)
		}
	}
}
