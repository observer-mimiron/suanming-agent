package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/llm"
	"github.com/observer-mimiron/suanming-agent/internal/policy"
	"github.com/observer-mimiron/suanming-agent/internal/specialists"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

func TestZiweiRevisionEvidenceUsesOnlyTheSamePersonsPreviousChart(t *testing.T) {
	oldRef := state.AssetRef{Kind: state.AssetKindProfileRevision, ID: "old", Version: 1}
	newRef := state.AssetRef{Kind: state.AssetKindProfileRevision, ID: "new", Version: 2}
	newChart := state.DomainAsset{Ref: state.AssetRef{Kind: state.AssetKindZiweiChart, ID: "new-chart", Version: 1}, OwnerKind: newRef.Kind, OwnerID: newRef.ID, InputRefs: []state.AssetRef{newRef}, SubjectIDs: []string{"self"}, Payload: map[string]any{"soul_palace_branch": "酉", "body_palace_branch": "未"}}
	oldChart := state.DomainAsset{Ref: state.AssetRef{Kind: state.AssetKindZiweiChart, ID: "old-chart", Version: 1}, OwnerKind: oldRef.Kind, OwnerID: oldRef.ID, InputRefs: []state.AssetRef{oldRef}, SubjectIDs: []string{"self"}, Payload: map[string]any{"soul_palace_branch": "未", "body_palace_branch": "酉"}}
	oldChart.Payload["palaces"] = []any{map[string]any{"name": "命宫", "major_stars": []any{map[string]any{"name": "天同"}}}, map[string]any{"name": "福德", "is_body_palace": true, "major_stars": []any{map[string]any{"name": "天梁"}}}}
	newChart.Payload["palaces"] = []any{map[string]any{"name": "命宫", "major_stars": []any{map[string]any{"name": "天机"}}}, map[string]any{"name": "夫妻", "is_body_palace": true, "major_stars": []any{map[string]any{"name": "太阳"}}}}
	view := &state.SessionState{ProfileRevisions: []state.ProfileRevision{{ID: "old", SubjectID: "self", Version: 1}, {ID: "new", SubjectID: "self", Version: 2, Supersedes: "old"}}, Assets: []state.DomainAsset{oldChart, newChart}, ActiveFocus: state.ActiveFocus{PrimaryAssetRefs: []state.AssetRef{newChart.Ref}}}
	part := &boundPart{view: view, status: contracts.AssignmentStatus{Domain: "ziwei", SubjectID: "self"}, proposal: contracts.AnswerPart{Question: "时辰说错了，请比较更正前后的命宫身宫"}, plan: ExecutionPlan{Requirements: []ArtifactRequirement{{Kind: state.AssetKindZiweiChart, OwnerRef: newRef, SubjectIDs: []string{"self"}}}}}
	got := ziweiRevisionEvidence(part)
	if !strings.Contains(got, "更正前的命宫在未、身宫在酉") || !strings.Contains(got, "更正后的命宫在酉、身宫在未") {
		t.Fatalf("错误的版本对照：%s", got)
	}
	for _, want := range []string{"更正前命宫主星天同", "更正前身宫主星天梁", "更正后命宫主星天机", "更正后身宫主星太阳"} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺少本版主星 %q：%s", want, got)
		}
	}
	view.Assets[0].InputRefs[0].Version = 99
	if got = ziweiRevisionEvidence(part); !strings.Contains(got, "未找到更正前的命盘") {
		t.Fatalf("版本引用不匹配不能作为旧盘：%s", got)
	}
	view.Assets[0].InputRefs[0].Version = 1
	view.Assets[0].SubjectIDs = []string{"sister"}
	if got = ziweiRevisionEvidence(part); !strings.Contains(got, "未找到更正前的命盘") || strings.Contains(got, "更正前的命宫在未") {
		t.Fatalf("不应使用其他人的旧盘：%s", got)
	}
	part.proposal.Question = "时辰说错了，重新看命宫身宫"
	if got = ziweiRevisionEvidence(part); !strings.Contains(got, "用户只问当前结果") || strings.Contains(got, "更正前的命宫") {
		t.Fatalf("单问当前盘不应展开旧盘：%s", got)
	}
	part.proposal.Question = "怎么改善人际关系"
	if got = ziweiRevisionEvidence(part); got != "" {
		t.Fatalf("普通咨询不应带入旧盘：%s", got)
	}
}

func TestScalarZiweiFullReadingUsesReviewAndKeepsPureChartRequest(t *testing.T) {
	plan := ExecutionPlan{Domains: []string{"ziwei"}, Route: policy.ApprovedRoute{PrimaryDomain: "ziwei", ConsultationKind: contracts.ConsultationKindNatalChart, Gate: contracts.GateContract{Admitted: true, ExecutionMode: "execute"}}}
	for _, tc := range []struct {
		question string
		want     bool
	}{
		{"请帮我排一下紫微，先简单说说这个盘", true},
		{"排紫微盘", false},
		{"", false},
	} {
		plan.natalQuestion = tc.question
		part, ok := scalarReadingPart(plan, tc.question)
		if ok != tc.want || ok && part.ReadingScope != "full" {
			t.Fatalf("%q: %+v, %v", tc.question, part, ok)
		}
	}
	plan.natalQuestion = "请简单说说这个盘"
	plan.ChartFact = soulPalaceFact
	if _, ok := scalarReadingPart(plan, plan.natalQuestion); ok {
		t.Fatal("单字段查询不应转为解读")
	}
}

func TestZiweiSpecialistViewHidesUnrequestedAnnualDataWithoutChangingStoredChart(t *testing.T) {
	st := state.NewSession("ziwei-view")
	st.MergeProfile(completeProfileForResolver(1988))
	st.StoreChart(state.AssetKindZiweiChart, map[string]any{"soul_palace_branch": "未", "liunian": map[string]any{"year": 2026}}, "test")
	plan := ExecutionPlan{Route: policy.ApprovedRoute{PrimaryDomain: "ziwei", ConsultationKind: contracts.ConsultationKindNatalChart}}
	view := specialistSessionView(st, plan, "ziwei")
	if _, ok := view.ZiWeiResult["liunian"]; ok {
		t.Fatal("本命咨询不应注入未请求的流年")
	}
	if _, ok := st.ZiWeiResult["liunian"]; !ok {
		t.Fatal("投影不能删除已保存的流年")
	}
	plan.Route.ConsultationKind = contracts.ConsultationKindPeriodFortune
	view = specialistSessionView(st, plan, "ziwei")
	if _, ok := view.ZiWeiResult["liunian"]; !ok {
		t.Fatal("明确询问期间应保留流年")
	}
}

func TestMethodEvidenceReferenceRequiresExactSameItemID(t *testing.T) {
	item := reviewItem{ID: "part-1", Kind: "reading", Candidate: "温和是传统取象。", MethodEvidence: `[{"source":"knowledge://test","content":"天同联系福德与温和。巨门借暗及口舌谈争议。"}]`}
	for _, tc := range []struct {
		ref   string
		valid bool
	}{
		{"M1", true},
		{"WM1", false},
		{"M999", false},
		{"M1、M2", false},
		{"天同联系福德与温和。不存在的材料。", false},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			model := &llm.NoopClient{GenerateFn: func(_ context.Context, _ string, _ []llm.Message) (string, llm.TokenUsage, error) {
				raw, err := json.Marshal([]reviewMark{{ID: item.ID, Status: "covered", Quote: item.Candidate, Evidence: map[string]string{"方法": tc.ref}}})
				return string(raw), llm.TokenUsage{}, err
			}}
			mark := assessParts(context.Background(), &Executor{flashChat: model}, []reviewItem{item})[item.ID]
			acceptedReference := mark.Evidence["方法"] != "" && strings.Contains(item.MethodEvidence, mark.Evidence["方法"])
			if acceptedReference != tc.valid {
				t.Fatalf("引用 %q 结果=%q", tc.ref, mark.Evidence["方法"])
			}
		})
	}
}

func TestZiweiSimpleReadingDoesNotRequireInventedLifeEvents(t *testing.T) {
	var question string
	e := deliveryExecutor(t, &reviewFixture{}, func(_ context.Context, request specialists.Request) (specialists.Result, error) {
		question = request.UserMessage
		return specialists.Result{Domain: "ziwei", Summary: "命宫的传统取象需要结合实际情境观察。"}, nil
	})
	part := reading("紫微", "简单说说这个盘")
	part.ReadingScope = "topic"
	route := assignedRoute(part)
	route.PrimaryDomain = "ziwei"
	runDelivery(t, e, route)
	if !strings.Contains(question, "不要编造具体行为") || strings.Contains(question, "一种可能遇到的具体情况") {
		t.Fatalf("紫微任务不应要求编造现实经历：%s", question)
	}
}
