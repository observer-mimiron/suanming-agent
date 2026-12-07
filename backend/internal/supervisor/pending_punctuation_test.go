package supervisor

import (
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestPunctuatedBirthDoesNotConsumeFollowupQuestion(t *testing.T) {
	st := state.NewSession("pending")
	st.Pending = &state.PendingRequest{Version: 1, AskedAt: time.Now(), Parts: []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Anchor: "排八字", Question: "排八字", Subjects: []string{"自己"}}}, Waiting: []int{0}}
	for _, suffix := range []string{"。", "！", "！  "} {
		route, ok := pendingDetails("1988年3月6日10点，女，上海"+suffix, st)
		if !ok || route.Slots.Profile["birthplace"] != "上海" || route.Slots.Profile["hour"] != float64(10) {
			t.Fatalf("suffix=%q route=%+v ok=%t", suffix, route, ok)
		}
	}
	for _, msg := range []string{"1988年3月6日10点，女，上海。明年事业怎样？", "1988年3月6日10点，女，上海。孩子的学业如何？"} {
		if _, ok := pendingDetails(msg, st); ok {
			t.Errorf("误吞新增问题 %q", msg)
		}
	}
}
