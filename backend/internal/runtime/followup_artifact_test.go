// This test file belongs to the manager-owned runtime layer.
// It verifies follow-up artifact reuse and protects the related contract from regressions.
// It owns execution contracts and Manager flow; specialists do not own final answers.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestFollowupRecalculatesInterpretationFromOldBaziRule(t *testing.T) {
	st := state.NewSession("followup-before-bazi-fact-fix")
	st.MergeProfile(map[string]any{"year": 1993.0, "month": 1.0, "day": 18.0, "hour": 10.0, "gender": "女"})
	st.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": "zi_zheng_true_solar_v2"}, "test")
	st.StoreInterpretation("bazi", map[string]any{"domain": "bazi", "summary": "旧口径将日主判为偏弱。"})
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup"}
	if text, ok := maybeReuseFollowupArtifactCtx(context.Background(), NewManager(nil), st, route, []string{"bazi"}, "继续说说刚才的命盘"); ok {
		t.Fatalf("stale chart interpretation reused: %q", text)
	}
}

func TestFollowupRecalculatesReadingForMistakenBirthPeriod(t *testing.T) {
	const profile = "2001年6月12日16点25分 女 上海"
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup"}
	for _, tc := range []struct {
		source string
		scope  string
		reuse  bool
	}{
		{profile, "2001年6月", false},
		{profile + " 回看2001年6月的运势", "2001年6月", true},
		{profile, "", true},
	} {
		st := state.NewSession("replay-year-reading")
		st.MergeProfile(completeProfileForResolver(2001))
		st.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": currentBaziCalendarRule()}, "test")
		st.StoreInterpretation("bazi", map[string]any{"domain": "bazi", "summary": "上轮解读", "source_question": tc.source})
		st.Execution.PrimaryDomain, st.Execution.TimeScope = "bazi", tc.scope
		_, ok := maybeReuseFollowupArtifactCtx(context.Background(), NewManager(coveredArtifactChat("上轮解读")), st, route, []string{"bazi"}, "接着解读刚才的命盘")
		if ok != tc.reuse {
			t.Errorf("原问题 %q，已算时间 %q，复用=%t，预期 %t", tc.source, tc.scope, ok, tc.reuse)
		}
	}
}

func TestExplicitRereadBypassesStoredAnswerAfterAnotherTurn(t *testing.T) {
	st := state.NewSession("reread-after-followup")
	st.MergeProfile(completeProfileForResolver(2001))
	st.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": currentBaziCalendarRule()}, "test")
	st.StoreInterpretation("bazi", map[string]any{"domain": "bazi", "summary": "已存的解读"})
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup"}
	for message, reuse := range map[string]bool{
		"请根据刚才的资料重新完整分析我的八字。": false,
		"不用重新分析，接着说说刚才的判断。":   true,
	} {
		if _, ok := maybeReuseFollowupArtifactCtx(context.Background(), NewManager(coveredArtifactChat("已存的解读")), st, route, []string{"bazi"}, message); ok != reuse {
			t.Errorf("%q 复用=%t，预期 %t", message, ok, reuse)
		}
	}
}

type rejectingFollowupChat struct {
	generateCalls int
}

func (c *rejectingFollowupChat) Stream(context.Context, string, []llm.Message, func(string)) error {
	return nil
}

func (c *rejectingFollowupChat) Generate(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
	c.generateCalls++
	return "must not be called", llm.TokenUsage{}, nil
}

func TestMaybeReuseFollowupArtifact_ProfileBoundaryNeverCallsLLM(t *testing.T) {
	boundary := "## 本轮结果\n\n**结论：本次仅输出已确认的命盘事实。**\n\n### 本轮不作裁断\n- 旺衰与格局层次。"
	st := state.NewSession("profile-boundary-followup")
	st.MergeProfile(map[string]any{
		"year": 1991.0, "month": 5.0, "day": 20.0, "hour": 8.0, "gender": "男",
	})
	st.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": currentBaziCalendarRule()}, "test")
	st.StoreInterpretation("bazi", map[string]any{
		"domain":           "bazi",
		"summary":          boundary,
		"profile_boundary": true,
	})
	chat := &rejectingFollowupChat{}
	text, ok := maybeReuseFollowupArtifactCtx(context.Background(), NewManager(chat), st, policy.ApprovedRoute{
		PrimaryDomain: "bazi",
		TaskIntent:    "fortune_followup",
	}, []string{"bazi"}, "继续解读刚才的命盘")
	if !ok || text != boundary {
		t.Fatalf("profile boundary must return the stored deterministic result, got ok=%v text=%q", ok, text)
	}
	if chat.generateCalls != 0 {
		t.Fatalf("profile boundary follow-up must not call the generic LLM, calls=%d", chat.generateCalls)
	}
}

// coveredArtifactChat 模拟语义核验明确指出旧稿中可复用的原句。
func coveredArtifactChat(quote string) llm.Chat {
	return &llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
		raw, err := json.Marshal(map[string]any{"covered": true, "quote": quote, "answer": quote})
		return string(raw), llm.TokenUsage{}, err
	}}
}

func TestFollowupNeverSubstitutesPreviousAnswerWhenSupportIsMissing(t *testing.T) {
	st := state.NewSession("different-question")
	st.MergeProfile(completeProfileForResolver(2001))
	st.StoreChart(state.AssetKindBaziChart, map[string]any{"calendar_rule_version": currentBaziCalendarRule()}, "test")
	st.StoreInterpretation("bazi", map[string]any{"domain": "bazi", "summary": "格局以伤官格为框架。", "source_question": "这张盘主要成什么格局？"})
	route := policy.ApprovedRoute{PrimaryDomain: "bazi", TaskIntent: "fortune_followup"}
	for _, tc := range []struct {
		name, reply string
		err         error
	}{
		{"无引文", `{"covered":true,"answer":"照旧看格局"}`, nil},
		{"伪引文", `{"covered":true,"quote":"善于听课","answer":"跟课"}`, nil},
		{"未覆盖", `{"covered":false}`, nil},
		{"纯文本", "直接沿用旧回答", nil},
		{"调用失败", "", errors.New("offline")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chat := &llm.NoopClient{GenerateFn: func(context.Context, string, []llm.Message) (string, llm.TokenUsage, error) {
				return tc.reply, llm.TokenUsage{}, tc.err
			}}
			if text, ok := maybeReuseFollowupArtifactCtx(context.Background(), NewManager(chat), st, route, []string{"bazi"}, "我更适合听课还是自己练习"); ok || text != "" {
				t.Fatalf("误复用旧解读：%q", text)
			}
		})
	}
}
