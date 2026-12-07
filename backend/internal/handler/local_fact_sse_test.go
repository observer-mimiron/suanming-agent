package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/runtime"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/supervisor"
	"github.com/observer-mimiron/suanming-agent/internal/tools"
	"github.com/observer-mimiron/suanming-agent/internal/tools/bazi"
)

func TestHTTPExactFactAndPunctuatedBirth(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(&bazi.CalcTool{})
	reg.Register(&bazi.YongShenTool{})
	reg.Register(&bazi.DayunAnalyzer{})
	reg.Register(&bazi.BaziLiuNianTool{})
	sr := specialists.NewRegistry()
	readings := 0
	sr.Register(specialists.Config{Domain: "bazi", Name: "bazi_specialist"}, chatReadingFunc(func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		readings++
		if r.BaziTopicOnly {
			return specialists.Result{}, fmt.Errorf("首问不得限制为专题")
		}
		return specialists.Result{Domain: "bazi", Summary: simulatedFullReading}, nil
	}))
	e, err := runtime.NewExecutor(reg, sr, nil, localReadingReview(), nil, runtime.ExecutorConfig{})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		calls++
		return schemas.SupervisorDecision{}, fmt.Errorf("unexpected model routing: %s", msg)
	})))
	dir := t.TempDir()
	postTurn(t, e, advisor, dir, "a", "排八字")
	birth, birthWire := postTurnWithWire(t, e, advisor, dir, "a", "1988年3月6日10点，女，上海。")
	if birth != simulatedFullReading || calls != 0 || readings != 1 || !strings.Contains(birthWire, "bazi-chart") {
		t.Fatalf("birth=%q calls=%d", birth, calls)
	}
	day := postTurn(t, e, advisor, dir, "a", "我的日主是什么？只回答这个问题。")
	if day != "日主是庚金。" || calls != 0 || readings != 1 {
		t.Fatalf("day=%q calls=%d", day, calls)
	}
	pillars := postTurn(t, e, advisor, dir, "a", "我的四柱是什么？只给四柱就好。")
	if !strings.Contains(pillars, "年柱：戊辰") || !strings.Contains(pillars, "时柱：辛巳") || calls != 0 || readings != 1 {
		t.Fatalf("pillars=%q calls=%d", pillars, calls)
	}
}
