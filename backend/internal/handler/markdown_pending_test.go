// 复验用户补充带列表格式的生辰后，待答问题和已有会话人物仍准确绑定。
package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
	"github.com/observer-mimiron/suanming-agent/internal/supervisor"
)

func TestMarkdownBirthCarriesSelectedSubjectThroughChat(t *testing.T) {
	const question = "家里两个女儿，老大叫小麦，老二叫豆豆。我想看看她明年的学业，得先给你什么资料？ 不是豆豆，是小麦。"
	var calls int
	advisor := supervisor.NewClient(&llm.NoopClient{}, supervisor.WithRouteEngine(chatRouteFunc(func(_ context.Context, _, msg string) (schemas.SupervisorDecision, error) {
		calls++
		if msg != question {
			return schemas.SupervisorDecision{}, fmt.Errorf("补资料不应重新路由: %s", msg)
		}
		return schemas.SupervisorDecision{
			PendingAction: "resume", ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "cross_domain_consult", Confidence: .82, NeedsClarification: true,
			Slots:       schemas.DecisionSlots{TargetSubject: "小麦", QuestionText: "小麦明年的学业运势", TimeScope: "2027年"},
			AnswerParts: []contracts.AnswerPart{{Kind: "reading", Question: "小麦明年的学业运势", Source: "explicit", Anchor: "我想看看她明年的学业", Subjects: []string{"小麦"}, PeriodText: "明年"}},
		}, nil
	})))
	e := replayExecutor(t, func(_ context.Context, r specialists.Request) (specialists.Result, error) {
		if r.Session.Subject != "小麦" || r.Session.Profile["birthplace"] != "北京" || !strings.Contains(r.UserMessage, "学业") {
			return specialists.Result{}, fmt.Errorf("专家取得了错误的资料或问题")
		}
		return specialists.Result{Domain: r.Domain, ActualPeriod: r.Period, Summary: "小麦在" + r.Period + "可以观察学习节奏。"}, nil
	}, false)
	dir := t.TempDir()
	const id = "markdown-selected"
	postTurn(t, e, advisor, dir, id, "八字　2012年11月10日23点10分 女 北京")
	first := postTurn(t, e, advisor, dir, id, question)
	if !strings.Contains(first, "请补充小麦") {
		t.Fatal(first)
	}
	second := postTurn(t, e, advisor, dir, id, "- 2016年9月8日 女 北京")
	if second != "请补充小麦的出生时间。" {
		t.Fatal(second)
	}
	st := state.NewPersistentStore(dir).LoadOrCreate(id)
	younger, ok := st.FindSubject("小麦")
	if !ok || st.Pending == nil {
		t.Fatalf("待续问题丢失: %+v", st.Pending)
	}
	view := st.Clone()
	view.SetActiveSubject("小麦")
	p := view.ActiveProfile()
	if p["year"] != float64(2016) || p["month"] != float64(9) || p["day"] != float64(8) || p["birthplace"] != "北京" || p["gender"] != "女" || p["hour"] != nil {
		t.Fatalf("选中人物的资料不完整或错人：%v", p)
	}
	view.SetActiveSubject("自己")
	if view.ActiveProfile()["year"] != float64(2012) {
		t.Fatalf("原有资料被覆盖：%v", view.ActiveProfile())
	}
	final := postTurn(t, e, advisor, dir, id, "20点")
	st = state.NewPersistentStore(dir).LoadOrCreate(id)
	if calls != 1 || st.Pending != nil || !strings.Contains(final, "小麦") || len(st.Execution.Assignments) != 1 || st.Execution.Assignments[0].SubjectID != younger.ID {
		t.Fatalf("续答或人物错误，calls=%d，answer=%s，assignments=%+v", calls, final, st.Execution.Assignments)
	}
}
