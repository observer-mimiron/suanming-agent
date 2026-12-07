package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestAssignmentPassesSharedContextAndStyleToBothExperts(t *testing.T) {
	const message = "我最近第一次带新人，工作总忍不住自己接回来。能用八字和紫微分别看看，我带人有什么容易踩的坑？最后给我一条明天就能试的建议。说人话就行。"
	parts := []contracts.AnswerPart{
		{Kind: "reading", Question: "用八字看，我带人容易踩什么坑？", Source: "explicit", Anchor: "能用八字和紫微分别看看，我带人有什么容易踩的坑？", Subjects: []string{"自己"}, MethodText: "八字"},
		{Kind: "reading", Question: "用紫微看，我带人容易踩什么坑？", Source: "explicit", Anchor: "能用八字和紫微分别看看，我带人有什么容易踩的坑？", Subjects: []string{"自己"}, MethodText: "紫微"},
		{Kind: "synthesis", Question: "综合两盘，给一条明天就能试的带人建议。", Source: "explicit", Anchor: "最后给我一条明天就能试的建议", Subjects: []string{"自己"}, Style: "说人话", DependsOn: []int{0, 1}},
	}
	var mu sync.Mutex
	got := map[string]string{}
	reviewStyles := map[string]string{}
	reviewQuestions := map[string]string{}
	m := &reviewFixture{
		mark: func(item reviewItem, _ int, _ *reviewMark) {
			if item.Kind == "reading" {
				reviewStyles[item.Method] = item.Style
				reviewQuestions[item.Method] = item.Question
			}
		},
		draft: func(reviewItem) string { return "可以约定检查时间，留出让新人完成任务的空间。" },
	}
	e := deliveryExecutor(t, m, func(_ context.Context, request specialists.Request) (specialists.Result, error) {
		mu.Lock()
		got[request.Domain] = request.UserMessage
		mu.Unlock()
		return specialists.Result{Domain: request.Domain, Summary: "可以约定检查时间，留出让新人完成任务的空间。"}, nil
	})
	s := state.NewSession("context")
	s.MergeProfile(completeProfileForResolver(2001))
	route := assignedRoute(parts...)
	route.Slots = schemas.DecisionSlots{QuestionText: "最近第一次带新人，工作总忍不住自己接回来。用八字和紫微分别看看我带人容易踩的坑，并给一条明天就能试的建议。"}
	_, _, err := e.Execute(context.Background(), &recordingSink{}, s, route, message)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"bazi", "ziwei"} {
		if !strings.Contains(got[method], "第一次带新人") || !strings.Contains(got[method], "接回来") || !strings.Contains(got[method], "说人话") {
			t.Errorf("%s 专家任务丢失问题背景或表达要求：%q", method, got[method])
		}
		if !strings.Contains(reviewQuestions[method], "第一次带新人") || !strings.Contains(reviewQuestions[method], "接回来") {
			t.Errorf("%s 核验丢失具体背景：%q", method, reviewQuestions[method])
		}
		if reviewStyles[method] != "说人话" {
			t.Errorf("%s 核验丢失表达要求：%q", method, reviewStyles[method])
		}
	}
}

func TestSingleReadingPassesVerifiedBackgroundToExpert(t *testing.T) {
	const message = "我最近第一次带新人，工作总忍不住自己接回来。请用八字看看我带人有什么容易踩的坑，说人话。"
	parts := []contracts.AnswerPart{
		{Kind: "reading", Question: "用八字看我带人容易踩的坑", Source: "explicit", Anchor: "请用八字看看我带人有什么容易踩的坑", Subjects: []string{"自己"}, MethodText: "八字", Style: "说人话"},
	}
	var expertQuestion, reviewQuestion, reviewStyle string
	m := &reviewFixture{mark: func(item reviewItem, _ int, _ *reviewMark) {
		expert := item.Kind == "reading"
		if expert {
			reviewQuestion = item.Question
			reviewStyle = item.Style
		}
	}}
	e := deliveryExecutor(t, m, func(_ context.Context, request specialists.Request) (specialists.Result, error) {
		expertQuestion = request.UserMessage
		return specialists.Result{Domain: request.Domain, Summary: "可以约定检查时间，让新人先独立完成任务。"}, nil
	})
	s := state.NewSession("single-context")
	s.MergeProfile(completeProfileForResolver(2001))
	route := assignedRoute(parts...)
	route.Slots = schemas.DecisionSlots{QuestionText: "最近第一次带新人，工作总忍不住自己接回来。用八字看带人容易踩的坑。"}
	_, _, err := e.Execute(context.Background(), &recordingSink{}, s, route, message)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{"专家": expertQuestion, "核验": reviewQuestion} {
		if !strings.Contains(got, "工作总忍不住自己接回来") {
			t.Errorf("%s 没收到已确认属于咨询者的背景：%q", name, got)
		}
	}
	if !strings.Contains(expertQuestion, "说人话") || reviewStyle != "说人话" {
		t.Fatalf("表达要求未传递：专家 %q，核验 %q", expertQuestion, reviewStyle)
	}
}

func TestSharedReadingContextDoesNotMixSubjectsOrOtherQuestions(t *testing.T) {
	base := []contracts.AnswerPart{
		{Kind: "reading", Anchor: "八字紫微看事业", Subjects: []string{"自己"}},
		{Kind: "reading", Anchor: "八字紫微看事业", Subjects: []string{"自己"}},
		{Kind: "synthesis", Style: "说人话", DependsOn: []int{0, 1}},
	}
	for _, tc := range []struct {
		name, msg         string
		change            func([]contracts.AnswerPart)
		background, style string
	}{
		{"同人同题", "我最近带新人。八字紫微看事业。说人话就行。", nil, "我最近带新人", "说人话"},
		{"其他口语叙述", "我最近琢磨怎么安排工作，脑子乱糟糟的。八字紫微看事业。说人话就行。", nil, "我最近琢磨怎么安排工作，脑子乱糟糟的", "说人话"},
		{"两句背景保留最后一句", "我以前做研发。我最近第一次带新人，工作总忍不住自己接回来。八字紫微看事业。说人话就行。", nil, "我最近第一次带新人，工作总忍不住自己接回来", "说人话"},
		{"同事的情况", "同事告诉我她准备辞职。八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"妹妹的情况", "我妹妹最近要离职。八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"代词指代别人", "我听说她准备辞职。八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"我的妹妹", "我的妹妹最近要离职。八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"另一人", "我最近带新人。八字紫微看事业。说人话就行。", func(p []contracts.AnswerPart) { p[1].Subjects = []string{"妹妹"} }, "", ""},
		{"另一题", "我最近带新人。八字紫微看事业。说人话就行。", func(p []contracts.AnswerPart) { p[1].Anchor = "八字看学业" }, "", ""},
		{"他人资料", "我出生于1990年6月15日。八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"上个独立问题", "我应不应该辞职？八字紫微看事业。说人话就行。", nil, "", "说人话"},
		{"只要求建议说人话", "我最近带新人。八字紫微看事业。最后的建议说人话。", nil, "我最近带新人", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := contracts.CloneAnswerParts(base)
			if tc.change != nil {
				tc.change(parts)
			}
			background, style := sharedReadingContext(parts, tc.msg, tc.msg)
			if background != tc.background || style != tc.style {
				t.Fatalf("背景 %q 风格 %q", background, style)
			}
		})
	}
}

func TestSharedReadingContextRequiresMatchingQuestionText(t *testing.T) {
	parts := []contracts.AnswerPart{
		{Kind: "reading", Anchor: "八字紫微看事业", Subjects: []string{"自己"}},
		{Kind: "reading", Anchor: "八字紫微看事业", Subjects: []string{"自己"}},
		{Kind: "synthesis", Style: "说人话", DependsOn: []int{0, 1}},
	}
	message := "我最近琢磨怎么安排工作，脑子乱糟糟的。八字紫微看事业。说人话就行。"
	for _, summary := range []string{"", "最近琢磨怎么安排工作", "用户最近在带新人"} {
		background, style := sharedReadingContext(parts, message, summary)
		if background != "" || style != "说人话" {
			t.Fatalf("摘要 %q 不支持背景，却得到 %q 风格 %q", summary, background, style)
		}
	}
	background, style := sharedReadingContext(parts, message, "最近琢磨怎么安排工作，脑子乱糟糟的。八字和紫微看事业")
	if background != "我最近琢磨怎么安排工作，脑子乱糟糟的" || style != "说人话" {
		t.Fatalf("背景 %q 风格 %q", background, style)
	}
}

func TestSingleReadingBackgroundRequiresConfirmedOwnerAndMatchingSummary(t *testing.T) {
	part := contracts.AnswerPart{Kind: "reading", Anchor: "八字看事业", Subjects: []string{"自己"}}
	for _, tc := range []struct {
		name, message, summary, subject, want string
	}{
		{"本人背景", "我最近带新人。八字看事业。", "最近带新人，八字看事业", "自己", "我最近带新人"},
		{"不同对象", "我最近带新人。八字看事业。", "最近带新人，八字看事业", "妹妹", ""},
		{"别人背景", "我妹妹最近要离职。八字看事业。", "妹妹最近要离职，八字看事业", "自己", ""},
		{"表亲的经历", "我表妹最近总是失眠。八字看事业。", "表妹最近总是失眠，八字看事业", "自己", ""},
		{"转述有姓名的人", "我最近听说小王准备离职。八字看事业。", "最近听说小王准备离职，八字看事业", "自己", ""},
		{"摘要不一致", "我最近带新人。八字看事业。", "八字看事业", "自己", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part.Subjects = []string{tc.subject}
			background, _ := sharedReadingContext([]contracts.AnswerPart{part}, tc.message, tc.summary)
			if background != tc.want {
				t.Fatalf("背景 = %q，期望 %q", background, tc.want)
			}
		})
	}
}

func TestResumeDoesNotUseCurrentSummaryAsOriginalBackground(t *testing.T) {
	parts := []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Question: "八字看事业", Anchor: "八字紫微看事业", Subjects: []string{"自己"}, MethodText: "八字"},
		{Kind: "reading", Source: "explicit", Question: "紫微看事业", Anchor: "八字紫微看事业", Subjects: []string{"自己"}, MethodText: "紫微"},
		{Kind: "synthesis", Source: "explicit", Question: "综合建议", Anchor: "综合建议", Style: "说人话", DependsOn: []int{0, 1}},
	}
	old := "我最近琢磨怎么安排工作，脑子乱糟糟的。八字紫微看事业。综合建议，说人话就行。"
	s := state.NewSession("resume-background")
	s.Pending = &state.PendingRequest{Version: 1, Question: old, AskedAt: time.Now(), Parts: parts, Waiting: []int{0, 1}}
	r := policy.ApprovedRoute{ResumePending: true, Slots: schemas.DecisionSlots{QuestionText: "最近琢磨怎么安排工作，脑子乱糟糟的"}}
	turn := prepareAssignedTurn(s, r, "10点", time.Now())
	for _, p := range turn.parts[:2] {
		if p.background != "" {
			t.Fatalf("恢复时不应把当前回合摘要当作旧背景：%q", p.background)
		}
	}
}

// 原文紧邻两句都明确描述本人行为时，摘要漏写背景也能把该背景送给同题专家。
func TestExplicitFirstPersonQuestionRetainsAdjacentBackground(t *testing.T) {
	const msg = "我最近负责交接，工作总忍不住自己接回来。请用八字和紫微分别看看，我工作时有什么容易忽略的地方？最后给我一条建议。说人话就行。"
	p := contracts.AnswerPart{Kind: "reading", Subjects: []string{"我"}, Anchor: "我工作时有什么容易忽略的地方", Question: "我工作时有什么容易忽略的地方"}
	parts := []contracts.AnswerPart{p, p, {Kind: "synthesis", DependsOn: []int{0, 1}}}
	bg, style := sharedReadingContext(parts, msg, p.Question)
	if bg != "我最近负责交接，工作总忍不住自己接回来" || style != "说人话" {
		t.Fatalf("专家收到的背景=%q 表达=%q", bg, style)
	}
}

func TestSharedActivityPreservesSituationWithoutAttributingAnotherPerson(t *testing.T) {
	const joint = "我和同事共同安排出差"
	const anchor = "请分别解释我做选择时可能碰到什么困难"
	p := contracts.AnswerPart{Kind: "reading", Subjects: []string{"本人"}, Anchor: anchor}
	parts := []contracts.AnswerPart{p, p, {Kind: "synthesis", DependsOn: []int{0, 1}}}
	for _, tc := range []struct{ continuation, want string }{
		{"面对很多方案总是反复犹豫", joint + "，面对很多方案总是反复犹豫"},
		{"同事面对很多方案总是反复犹豫", joint},
	} {
		got, _ := sharedReadingContext(parts, joint+"，"+tc.continuation+"。"+anchor+"。", anchor)
		if got != tc.want {
			t.Fatalf("背景=%q，预期=%q", got, tc.want)
		}
	}
}

func TestSeparateNamedHabitsSurviveAQuestionSummary(t *testing.T) {
	parts := []contracts.AnswerPart{{Kind: "reading", Subjects: []string{"自己"}}, {Kind: "reading", Subjects: []string{"阿宁"}}}
	const first, second = "我写东西容易拖到最后", "阿宁出门经常忘记钥匙"
	for _, sentence := range []string{first + "，" + second, second + "，" + first} {
		got := pairedHabitContext(parts, sentence+"。请分别解释。")
		if got["我"] != first || got["阿宁"] != second {
			t.Fatalf("归属错误 %v", got)
		}
	}
	if got := pairedHabitContext(parts, "我表妹写东西容易拖到最后，"+second+"。请分别解释。"); len(got) != 0 {
		t.Fatalf("第三人经历被误认 %v", got)
	}
}

// 未取得两盘结论时，只允许基于该用户已确认的原话作答其独立行动请求。
func TestIndependentActionKeepsItsActualSource(t *testing.T) {
	const bg = "我最近负责交接，工作总忍不住自己接回来"
	p := contracts.AnswerPart{Kind: "synthesis", Source: "explicit", Anchor: "最后给我一条下周能试的建议", DependsOn: []int{0, 1}}
	for _, tc := range []struct {
		msg, otherBG string
		ok           bool
	}{
		{bg + "。从两种角度看我的习惯。" + p.Anchor, bg, true},
		{bg + "。所有建议必须综合两种解读。" + p.Anchor, bg, false},
		{bg + "。从两种角度看我的习惯。" + p.Anchor, "", false},
	} {
		tu := assignmentTurn{question: tc.msg, parts: []*boundPart{{label: "自己", background: bg, proposal: contracts.AnswerPart{Kind: "reading"}}, {label: "自己", background: tc.otherBG, proposal: contracts.AnswerPart{Kind: "reading"}}, {proposal: p}}}
		item, ok := tu.candidateItem(2, false)
		if ok != tc.ok || (ok && (item.Kind != "practical_advice" || item.Sources[userSituation] != bg || len(item.Sources) != 1)) {
			t.Fatalf("行动来源错误 %+v %v", item, ok)
		}
	}
}

// 整轮交付时应同时保留方法缺口和有用户自述支持的独立行动，不能误贴为两盘建议。
func TestDeliverIndependentAdviceAlongsideReadingGap(t *testing.T) {
	const bg = "我最近负责交接，工作总忍不住自己接回来"
	const anchor = "请用八字和紫微看看我工作时容易忽略什么"
	const action = "最后给我一条下周能试的建议"
	msg := bg + "。" + anchor + "。" + action + "。"
	parts := []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Subjects: []string{"我"}, MethodText: "八字", Anchor: anchor, Question: anchor},
		{Kind: "reading", Source: "explicit", Subjects: []string{"我"}, MethodText: "紫微", Anchor: anchor, Question: anchor},
		{Kind: "synthesis", Source: "explicit", Anchor: action, Question: "综合两盘给建议", DependsOn: []int{0, 1}},
	}
	const answer = "按你描述的情况，下周交接一件任务时，先和接手的人约好一次检查时间。"
	model := &reviewFixture{mark: func(item reviewItem, _ int, m *reviewMark) {
		if item.Kind == "reading" {
			m.Status = "missing"
		}
	}, draft: func(item reviewItem) string {
		if item.Kind != "practical_advice" || item.Sources[userSituation] != bg {
			t.Errorf("草稿来源 %+v", item)
		}
		return answer
	}}
	executor := deliveryExecutor(t, model, func(_ context.Context, req specialists.Request) (specialists.Result, error) {
		return specialists.Result{Domain: req.Domain, Summary: "目前只有盘面，无法支持所问倾向。"}, nil
	})
	st := state.NewSession("advice-source")
	st.MergeProfile(completeProfileForResolver(2001))
	route := assignedRoute(parts...)
	route.Slots.QuestionText = msg
	_, out, err := executor.Execute(context.Background(), &recordingSink{}, st, route, msg)
	if err != nil || !strings.Contains(out, answer) || strings.Contains(out, "综合两盘给建议") || len(st.Execution.Assignments) != 3 || st.Execution.Assignments[2].State != "succeeded" || st.Execution.Assignments[0].State == "succeeded" {
		t.Fatalf("独立行动和方法缺口未正确交付：%s %+v %v", out, st.Execution.Assignments, err)
	}
}

// 一起安排活动只证明共同处境，不把同伴在下一句中的经历配给咨询者。
func TestIndependentAdviceUsesOnlyJointActivityClause(t *testing.T) {
	const anchor = "再给我一条这周能试的建议"
	msg := "我与同事一起排班，同事每次都忘了带表。请分别解释我做决定的习惯。" + anchor
	tu := assignmentTurn{question: msg, parts: []*boundPart{{label: "自己", proposal: contracts.AnswerPart{Kind: "reading"}}, {label: "自己", proposal: contracts.AnswerPart{Kind: "reading"}}, {proposal: contracts.AnswerPart{Kind: "synthesis", Source: "explicit", Anchor: anchor, DependsOn: []int{0, 1}}}}}
	src, ok := tu.standaloneAdvice(tu.parts[2])
	if !ok || src != "我与同事一起排班" {
		t.Fatalf("行动依据越界：%q", src)
	}
}

func TestSharedReadingAnchorCanIncludePreviousSelfStatement(t *testing.T) {
	const background = "我最近负责交接，工作总忍不住自己接回来"
	const question = "能用八字和紫微分别看看，我交接时要留意什么"
	const action = "再给我一条下周能试的建议"
	for _, tc := range []struct{ lead, want string }{{background, background}, {"我表妹最近负责交接", ""}} {
		anchor := tc.lead + "。" + question + "？"
		p := contracts.AnswerPart{Kind: "reading", Subjects: []string{"自己"}, Anchor: anchor}
		short := p
		short.Anchor = question + "？"
		parts := []contracts.AnswerPart{p, short, {Kind: "synthesis", DependsOn: []int{0, 1}}}
		msg := anchor + action + "。"
		got, _ := sharedReadingContext(parts, msg, msg)
		if got != tc.want {
			t.Errorf("引用含上句时背景=%q，预期=%q", got, tc.want)
		}
	}
}

// 真实路由会把分题指到前一整句背景。只在下一句仍明确问本人时接受这份来源。
func TestReadingAnchoredOnBackgroundCanSupplyIndependentAdvice(t *testing.T) {
	const bg = "我最近第一次带新人，工作总忍不住自己接回来"
	const action = "最后给我一条明天就能试的建议"
	for _, tc := range []struct{ question, want string }{
		{"能用八字和紫微分别看看，我带人有什么容易踩的坑", bg},
		{"能用八字和紫微分别看看，她带人有什么容易踩的坑", ""},
	} {
		msg := bg + "。" + tc.question + "？" + action + "。"
		read := contracts.AnswerPart{Kind: "reading", Subjects: []string{"我"}, Anchor: bg}
		advice := contracts.AnswerPart{Kind: "synthesis", Source: "explicit", Anchor: action, DependsOn: []int{0, 1}}
		source, _ := sharedReadingContext([]contracts.AnswerPart{read, read, advice}, msg, msg)
		if source != tc.want {
			t.Fatalf("问题 %s：背景 %q", tc.question, source)
		}
		tu := assignmentTurn{question: msg, parts: []*boundPart{{label: "自己", background: source, proposal: read}, {label: "自己", background: source, proposal: read}, {proposal: advice}}}
		if _, ok := tu.standaloneAdvice(tu.parts[2]); ok != (tc.want != "") {
			t.Fatalf("建议依据与自述归属不符：%s", tc.question)
		}
	}
}
