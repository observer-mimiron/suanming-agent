// 只改变当前方法、期限或分题出处，验证同一份候选计划的执行边界。
package supervisor

import (
	"slices"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestMethodScopeHonorsCurrentRequest(t *testing.T) {
	st := state.NewSession("method-scope")
	st.Execution.PrimaryDomain = "bazi"
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{"不要紫微，只用八字说事业和家庭", []string{"bazi"}},
		{"不看八字，换紫薇看看", []string{"ziwei"}},
		{"八字紫微的说法听过，这次只看八字", []string{"bazi"}},
		{"只用八字和紫微比较家庭关系", []string{"bazi", "ziwei"}},
		{"不用八字，也不要紫微", nil},
		{"不用八字和紫微，先聊聊", nil},
		{"接着看我和妹妹，先说她", []string{"bazi"}},
	} {
		if got := natalMethodsForQuestion(tc.raw, st, "ziwei"); !slices.Equal(tc.want, got) {
			t.Errorf("%s got=%v want=%v", tc.raw, got, tc.want)
		}
	}
}

func TestMethodsAndQuestionsStayBoundToTheirOwnSource(t *testing.T) {
	st := state.NewSession("grounded-plan")
	st.Execution.PrimaryDomain = "bazi"
	makePart := func(anchor, who, method, year string) contracts.AnswerPart {
		return contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: anchor, Question: anchor, Subjects: []string{who}, MethodText: method, PeriodText: year}
	}
	one := makePart("八字看甲在2027年的学业", "甲", "八字", "2027年")
	two := makePart("紫微看乙在2028年的事业", "乙", "紫微", "2028年")
	msg := one.Anchor + "。" + two.Anchor
	for _, bad := range []string{"", "person", "year", "method"} {
		d := schemas.SupervisorDecision{PrimaryDomain: "bazi", AnswerParts: []contracts.AnswerPart{one, two}}
		switch bad {
		case "person":
			d.AnswerParts[0].Subjects, d.AnswerParts[1].Subjects = d.AnswerParts[1].Subjects, d.AnswerParts[0].Subjects
		case "year":
			d.AnswerParts[0].PeriodText, d.AnswerParts[1].PeriodText = d.AnswerParts[1].PeriodText, d.AnswerParts[0].PeriodText
		case "method":
			d.AnswerParts[0].MethodText, d.AnswerParts[1].MethodText = d.AnswerParts[1].MethodText, d.AnswerParts[0].MethodText
		}
		normalizeReadingMethods(&d, msg, st)
		if err := groundAnswerParts(d, msg, st); (err != nil) != (bad != "") {
			t.Errorf("mutated=%s err=%v", bad, err)
		}
	}
	d := schemas.SupervisorDecision{PrimaryDomain: "ziwei", AnswerParts: []contracts.AnswerPart{{Kind: "reading", Source: "context", Question: "平常怎么与人合作", Anchor: "平常怎么与人合作", MethodText: "紫微"}}}
	normalizeReadingMethods(&d, d.AnswerParts[0].Anchor, st)
	if d.PrimaryDomain != "bazi" || d.AnswerParts[0].MethodText != "bazi" {
		t.Fatalf("继承了模型臆选的方法 %+v", d)
	}
}

func TestSeparateRequestedMethodsAreNotRefusals(t *testing.T) {
	for _, q := range []string{"请分别看紫微和八字的结果", "请分别用紫微和八字说说我的特点"} {
		methods := natalMethodsForQuestion(q, nil, "bazi")
		if len(methods) != 2 {
			t.Errorf("%s: got %v", q, methods)
		}
	}
	if m := natalMethodsForQuestion("别用八字，只按紫微解读", nil, "ziwei"); len(m) != 1 || m[0] != "ziwei" {
		t.Fatal(m)
	}
}

// 用另一种合成协作情境验证行动期限不会产生第三位解读专家。
func TestPracticeDeadlineIsNotThirdForecast(t *testing.T) {
	read := contracts.AnswerPart{Kind: "reading", Source: "explicit", MethodText: "八字", Anchor: "用八字和紫微看看我协作上的习惯", Question: "看看我协作上的习惯", Subjects: []string{"我"}}
	second := read
	second.MethodText = "紫微"
	action := contracts.AnswerPart{Kind: "reading", Source: "explicit", Anchor: "请给我一条下周交接时能试的做法", Question: "下周怎么交接", Subjects: []string{"我"}, PeriodText: "下周"}
	d := schemas.SupervisorDecision{AnswerParts: []contracts.AnswerPart{read, second, action}}
	normalizeActionPart(&d, read.Anchor+"。"+action.Anchor)
	p := d.AnswerParts[2]
	if p.Kind != "synthesis" || !slices.Equal(p.DependsOn, []int{0, 1}) || p.PeriodText != "下周" {
		t.Fatalf("错误分派：%+v", p)
	}
	action.MethodText = "奇门"
	d.AnswerParts[2] = action
	normalizeActionPart(&d, read.Anchor+"。"+action.Anchor)
	if d.AnswerParts[2].Kind != "reading" {
		t.Fatal("不应删除用户点名的方法")
	}
}
func TestIndependentActionIsRetainedWhenBothReadingsAbsorbedIt(t *testing.T) {
	const anchor = "请用八字和紫微分别解释我的工作习惯"
	const action = "并给我一条下周交接时能试的做法"
	first := contracts.AnswerPart{Kind: "reading", Subjects: []string{"我"}, MethodText: "八字", Source: "explicit", Anchor: anchor, Question: "看工作习惯，也给一条做法"}
	second := first
	second.MethodText = "紫微"
	for _, suffix := range []string{"，" + action + "。", "。"} {
		d := schemas.SupervisorDecision{AnswerParts: []contracts.AnswerPart{first, second}}
		normalizeActionPart(&d, anchor+suffix)
		if suffix == "。" {
			if len(d.AnswerParts) != 2 {
				t.Fatal(d.AnswerParts)
			}
		} else if len(d.AnswerParts) != 3 || d.AnswerParts[2].Anchor != action || d.AnswerParts[2].Kind != "synthesis" || len(d.AnswerParts[2].DependsOn) != 2 {
			t.Fatal(d.AnswerParts)
		}
	}
}
