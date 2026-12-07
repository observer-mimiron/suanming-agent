package supervisor

import (
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestMarkdownBirthResumesOnlyOriginalPersonAndQuestion(t *testing.T) {
	st := state.NewSession("pending")
	st.SetActiveSubject("自己")
	st.MergeProfile(map[string]any{"year": 2012, "month": 11, "day": 10, "hour": 23, "gender": "女", "birthplace": "北京"})
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Question: "我想看看她明年的学业", Parts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: "我想看看她明年的学业", Question: "小麦明年的学业", Subjects: []string{"小麦"}, PeriodText: "明年"}}, Waiting: []int{0}}
	route, ok := pendingDetails("- 2016年9月8日 女 北京", st)
	if !ok || !route.ResumePending || route.Slots.Profile["year"] != float64(2016) || route.Slots.Profile["month"] != float64(9) || route.Slots.Profile["day"] != float64(8) || route.Slots.Profile["gender"] != "女" || route.Slots.Profile["birthplace"] != "北京" {
		t.Fatalf("route=%+v ok=%v", route, ok)
	}
	for _, msg := range []string{
		"- 2016年9月8日 女 北京\n- 明年事业怎么样？",
		"- 2016年9月8日 女 北京，顺便看姐姐的学业",
		"- 小麦2016年9月8日 女 北京\n- 豆豆2014年2月3日 女 北京",
		"- 豆豆2016年9月8日 女 北京",
		"-2016年9月8日 女 北京",
		"- 2点",
	} {
		if r, ok := pendingDetails(msg, st); ok {
			t.Errorf("不应当纯资料恢复 %q: %+v", msg, r)
		}
	}
}
