package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	ziweiapp "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestZiweiBirthTimeClaimUsesBoundCurrentChart(t *testing.T) {
	owner := state.AssetRef{Kind: state.AssetKindProfileRevision, ID: "new", Version: 2}
	chart := state.DomainAsset{Ref: state.AssetRef{Kind: state.AssetKindZiweiChart, ID: "chart", Version: 1}, OwnerKind: owner.Kind, OwnerID: owner.ID, InputRefs: []state.AssetRef{owner}, SubjectIDs: []string{"self"}, Payload: map[string]any{"four_pillars": map[string]any{"时柱": "辛巳"}}}
	st := &state.SessionState{ProfileRevisions: []state.ProfileRevision{{ID: "new", SubjectID: "self", Version: 2, BirthData: map[string]any{"hour": 10, "minute": 0}}}, Assets: []state.DomainAsset{chart}, ActiveFocus: state.ActiveFocus{PrimaryAssetRefs: []state.AssetRef{chart.Ref}}}
	plan := ExecutionPlan{Route: policy.ApprovedRoute{PrimaryDomain: "ziwei"}, Domains: []string{"ziwei"}, Requirements: []ArtifactRequirement{{Kind: state.AssetKindZiweiChart, OwnerRef: owner, SubjectIDs: []string{"self"}}}}
	for _, tc := range []struct{ name, text, want string }{
		{"更正标签", "10时出生（辰时），命宫在辰宫。", "10时出生（巳时），命宫在辰宫。"},
		{"旧新分句", "之前14时出生（未时），现在10时出生（辰时）。", "之前14时出生（未时），现在10时出生（巳时）。"},
		{"否定旧资料", "不是10时出生（辰时）。", "不是10时出生（辰时）。"},
		{"事后否定", "10时出生（辰时）不对。", "10时出生（辰时）不对。"},
		{"指旧盘", "旧盘10时出生（辰时）。", "旧盘10时出生（辰时）。"},
		{"其他人物", "妹妹10时出生（辰时）。", "妹妹10时出生（辰时）。"},
		{"假设示例", "例如10时出生（辰时）。", "例如10时出生（辰时）。"},
		{"非出生时刻", "10时（辰时）开会。", "10时（辰时）开会。"},
		{"分钟不同", "10点15分出生（辰时）。", "10点15分出生（辰时）。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := correctZiweiBirthTimeClaim(plan, st, tc.text); got != tc.want {
				t.Fatalf("得到 %q，期望 %q", got, tc.want)
			}
		})
	}
	_, got := guardFinalAnswerWithPlan(context.Background(), plan, st, "10时出生（辰时）。")
	if got != "10时出生（巳时）。" {
		t.Fatalf("最终交付未修正：%q", got)
	}
	st.ProfileRevisions = append(st.ProfileRevisions, state.ProfileRevision{ID: "old", SubjectID: "self", BirthData: map[string]any{"hour": 10, "minute": 15}})
	if got := correctZiweiBirthTimeClaim(plan, st, "10时出生（辰时）。"); got != "10时出生（辰时）。" {
		t.Fatalf("同小时旧版本不能推定所指：%q", got)
	}
	plan.Requirements[0].SubjectIDs = []string{"self", "sister"}
	if got := correctZiweiBirthTimeClaim(plan, st, "10时出生（辰时）。"); got != "10时出生（辰时）。" {
		t.Fatalf("多人不能套用单盘：%q", got)
	}
}

func TestAssignedZiweiReadingChecksTimeBeforeReviewAndDelivery(t *testing.T) {
	var expected, reviewed string
	reviewer := &reviewFixture{mark: func(item reviewItem, _ int, _ *reviewMark) { reviewed = item.Candidate }}
	executor := deliveryExecutor(t, reviewer, func(_ context.Context, request specialists.Request) (specialists.Result, error) {
		pillar := []rune(ziweiapp.ReadNatalFacts(request.Session.ZiWeiResult).TimePillar)
		if len(pillar) != 2 {
			t.Fatal("缺少时柱")
		}
		wrong := "辰"
		if string(pillar[1]) == wrong {
			wrong = "巳"
		}
		expected = "12时出生（" + string(pillar[1]) + "时）。"
		return specialists.Result{Domain: "ziwei", Summary: "12时出生（" + wrong + "时）。"}, nil
	})
	route := assignedRoute(reading("紫微", "看命宫"))
	route.PrimaryDomain = "ziwei"
	answer, st, _ := runDelivery(t, executor, route)
	if reviewed != expected || !strings.Contains(answer, expected) {
		t.Fatalf("核验正文=%q，交付正文=%q，期望=%q，资产=%+v，资料=%+v", reviewed, answer, expected, st.Assets, st.ProfileRevisions)
	}
}
