package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestTwoListedProfilesWaitForChoice(t *testing.T) {
	const msg = "想按紫微问问搭档。第一位是男，公历1985年5月20日7点，成都出生；第二位是女，公历1993年7月11日9点，武汉出生。想看其中一个人今年的工作节奏。"
	st := state.NewSession("listed")
	d := schemas.SupervisorDecision{PrimaryDomain: "ziwei", ConversationIntent: "consult", TaskIntent: "collect_profile", Confidence: .92, NeedsClarification: true, ClarificationQuestion: "请问要看第一位还是第二位？"}
	r, err := liveDecisionClient(d).Approve(context.Background(), msg, st)
	if err != nil || len(r.AnswerParts) != 1 || len(r.AnswerParts[0].Subjects) != 2 || len(r.Slots.Profile) > 0 {
		t.Fatalf("%+v %v", r, err)
	}
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Question: msg, Parts: r.AnswerParts, Waiting: []int{0}}
	resume, ok := pendingDetails("先看第一位。", st)
	if !ok || resume.Slots.Profile["year"] != float64(1985) || resume.Slots.Profile["birthplace"] != "成都" || resume.Slots.Profile["gender"] != "男" {
		t.Fatalf("%+v", resume)
	}
}
func TestPendingUnambiguousBirthStatement(t *testing.T) {
	st := state.NewSession("resume")
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Question: "按八字看我明年学业", Parts: []contracts.AnswerPart{{Kind: "reading", Subjects: []string{"自己"}}}, Waiting: []int{0}}
	r, ok := pendingDetails("男，公历 1998 年 8 月 2 日 8:15，广州出生。", st)
	if !ok || !r.ResumePending || r.Slots.Profile["birthplace"] != "广州" || r.Slots.Profile["minute"] != float64(15) {
		t.Fatalf("%+v", r)
	}
	if _, ok := pendingDetails("男，公历 1998 年 8 月 2 日 8:15，广州出生。换个问题。", st); ok {
		t.Fatal("吞掉新问题")
	}
}

func TestDeclaredProfilesBindOnlyToTheirOwnReading(t *testing.T) {
	msg := "我是男，公历1985年5月20日7点，成都出生；同事小周是女，公历1993年7月11日9点，武汉出生。"
	first := declaredForSubject(msg, "自己")
	second := declaredForSubject(msg, "小周")
	if first["year"] != float64(1985) || second["year"] != float64(1993) || declaredForSubject(msg, "阿周") != nil || declaredForSubject(msg+msg, "小周") != nil {
		t.Fatal(first, second)
	}
}

// 模型的“本人”只有在原话能确认自指时才能作为显式对象，不接受把亲属误写成本人。
func TestGroundFirstPersonSubjectInExplicitQuestion(t *testing.T) {
	for _, tc := range []struct {
		q  string
		ok bool
	}{
		{"请用八字分析我沟通时容易遇到的问题", true},
		{"请用八字分析我朋友沟通时容易遇到的问题", false},
		{"请用八字分析我的表妹沟通时容易遇到的问题", false},
	} {
		d := schemas.SupervisorDecision{PrimaryDomain: "bazi", AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", MethodText: "八字", Subjects: []string{"本人"}, Question: tc.q, Anchor: tc.q}}}
		if err := groundAnswerParts(d, tc.q, nil); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.q, err)
		}
	}
}

// 标量澄清和分题澄清可能返回整段生辰作候选，需以原文中的序号接续下轮选择。
func TestOrdinalClarificationUsesStableNames(t *testing.T) {
	const msg = "两位搭档只看其中一个。第一位是男，公历1985年5月20日7点，成都出生；第二位是女，公历1993年7月11日9点，武汉出生。想用八字看今年的工作节奏，从哪位开始？"
	d := schemas.SupervisorDecision{ConversationIntent: "clarify", PrimaryDomain: "bazi", Confidence: 0.9, NeedsClarification: true, ClarificationQuestion: "你要看哪一个？"}
	r, ok := listedChoiceRoute(msg, d)
	if !ok || len(r.AnswerParts) != 1 || r.AnswerParts[0].Subjects[1] != "第二位" {
		t.Fatalf("没有保留稳定的序号：%+v", r)
	}
}

// 低置信度降级仍能从原话逐项确认资料、方法、所问年份和待选对象；缺少其中一项时保持澄清。
func TestDegradedOrdinalChoiceRequiresExplicitMethodAndQuestion(t *testing.T) {
	const prefix = "第一位是男，公历1985年5月20日7点，成都出生；第二位是女，公历1993年7月11日9点，武汉出生。"
	d := safeFallback(state.NewSession("declared"))
	for _, tc := range []struct{ q, want string }{
		{"想用紫微看2031年的合作，该从哪位开始？", "ziwei"},
		{"想用八字看2031年的合作，该从哪位开始？", "bazi"},
		{"想看2031年的合作，该从哪位开始？", ""},
		{"想用紫微看第二位2031年的合作。", ""},
	} {
		r, ok := listedChoiceRoute(prefix+tc.q, d)
		if ok != (tc.want != "") || ok && (r.PrimaryDomain != tc.want || len(r.AnswerParts) != 1 || r.AnswerParts[0].PeriodText != "2031" || len(r.Slots.Profile) != 0) {
			t.Errorf("%s: %#v", tc.q, r)
		}
	}
}

func TestFreshBirthFieldLookupDoesNotDependOnModelClarification(t *testing.T) {
	const birth = "公历1995年8月11日7点35分，女，武汉出生。"
	st := state.NewSession("fresh")
	d := safeFallback(st)
	r, err := liveDecisionClient(d).Approve(context.Background(), birth+"请按八字只列四柱。", st)
	if err != nil || r.NeedsClarification || len(r.AnswerParts) != 0 || r.Slots.Profile["birthplace"] != "武汉" || r.Slots.Profile["minute"] != float64(35) {
		t.Fatalf("已给齐的资料仍须澄清：%+v %v", r, err)
	}
	for _, q := range []string{birth + "请列我朋友的四柱。", birth + birth + "请只列四柱。", birth + "请按八字只列四柱，再解释我的事业。"} {
		if _, ok := declaredFieldRoute(q, st); ok {
			t.Fatalf("错误缩为本人查值：%s", q)
		}
	}
}

func TestFreshDeclaredHourAndPalaceLookup(t *testing.T) {
	st := state.NewSession("fresh-lookup")
	for _, q := range []string{
		"女，公历1990年9月4日6点整在香港出生。我家只记得整点，想先对一下八字的时柱。",
		"女，公历1995年12月24日16点整在香港出生。想用紫微看看。想看看财帛宫里都有哪些主星。",
	} {
		r, ok := declaredFieldRoute(q, st)
		if !ok || r.Slots.Profile["birthplace"] != "香港" || r.NeedsClarification {
			t.Errorf("已给齐资料仍未识别: %q, %+v", q, r)
		}
	}
	for _, q := range []string{
		"女，公历1990年9月4日6点整在香港出生。时柱是什么，事业怎么样？",
		"女，公历1995年12月24日16点整在香港出生。财帛宫主星是什么，对收入有什么影响？",
		"女，公历1990年9月4日6点整在香港出生。朋友的时柱是什么？",
	} {
		if _, ok := declaredFieldRoute(q, st); ok {
			t.Errorf("错误缩成本人单字段: %q", q)
		}
	}
}

// 同一份出生声明可用自然语言或 24 小时制，其他人的声明和错误时分均不能写入本人资料。
func TestDeclaredClockAndOwner(t *testing.T) {
	for _, gender := range []string{"女生", "男生", "女性", "男性"} {
		msg := "我是" + gender + "，公历2000年8月16日凌晨4点在上海出生。能帮我看看紫微盘，我的命宫在哪？"
		profile := declaredForSubject(msg, "自己")
		if profile["gender"] != string([]rune(gender)[0]) || profile["hour"] != float64(4) || profile["birthplace"] != "上海" {
			t.Fatalf("未绑定本人声明 %q: %+v", msg, profile)
		}
		if declaredForSubject(msg, "妹妹") != nil {
			t.Fatalf("本人资料不应绑定妹妹 %q", msg)
		}
	}
	for _, clock := range []string{"下午两点半，在苏州", "14:30，苏州", "下午2点三十分在苏州"} {
		msg := "同事阿梅是女，公历1991年11月8日" + clock + "出生。"
		p := declaredForSubject(msg, "阿梅")
		if p["hour"] != float64(14) || p["minute"] != float64(30) || p["birthplace"] != "苏州" || declaredForSubject(msg, "本人") != nil {
			t.Fatal(msg, p)
		}
	}
	for _, clock := range []string{"26点", "下午16点", "7点六十分", "八九点", "八点或九点"} {
		if _, p := birthStatement("男，公历1991年11月8日" + clock + "，苏州出生"); p != nil {
			t.Fatal(clock, p)
		}
	}
}

// 编号只指本轮原句，模型未拿到的编号仍须被原文校验拒绝。
func TestRouteAnchorResolvesOnlyProvidedSentences(t *testing.T) {
	msg := "今天和同事开会。请分别用八字和紫微看我的沟通特点。"
	choices := routeAnchorChoices(msg, nil)
	parts := []contracts.AnswerPart{{Anchor: "@2"}, {Anchor: "@99"}}
	resolveRouteAnchors(parts, choices)
	if parts[0].Anchor != "请分别用八字和紫微看我的沟通特点" || parts[1].Anchor != "@99" {
		t.Fatal(parts)
	}
}
