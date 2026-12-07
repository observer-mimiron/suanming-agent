// 本文件属于 Manager 的紫微资料更正上下文投影。
// 它只比较同一人物的相邻资料版本及对应命盘，不计算命盘或生成解读。
package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	ziweiapp "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

var ziweiCorrectionClock = regexp.MustCompile(`[0-9]{1,2}(?:点|时)`)

// ziweiRevisionEvidence 为明确的资料更正提供同一人物旧盘和新盘的位置，旧盘缺失时保留缺口。
func ziweiRevisionEvidence(a *boundPart) string {
	questions := []string{a.proposal.Question, a.proposal.Anchor}
	if a.view == nil || a.status.Domain != "ziwei" ||
		!containsAnyText(questions, []string{"更正", "改成", "改为", "改到", "改正", "说错", "修正", "纠正"}) ||
		(!containsAnyText(questions, []string{"出生", "生辰", "生日", "时辰", "几点", "出生地", "年份"}) && !ziweiCorrectionClock.MatchString(strings.Join(questions, " "))) {
		return ""
	}
	current, ok := a.boundAsset()
	if !ok || len(current.SubjectIDs) != 1 || current.SubjectIDs[0] != a.status.SubjectID {
		return ""
	}
	var previousID string
	var currentRef state.AssetRef
	for _, revision := range a.view.ProfileRevisions {
		if revision.ID == current.OwnerID && revision.SubjectID == a.status.SubjectID {
			previousID = revision.Supersedes
			currentRef = state.AssetRef{Kind: state.AssetKindProfileRevision, ID: revision.ID, Version: revision.Version}
			break
		}
	}
	if previousID == "" || !slices.Contains(current.InputRefs, currentRef) {
		return ""
	}
	newSoul := ziweiapp.ReadNatalFacts(current.Payload).SoulBranch
	newBody := stringValue(current.Payload["body_palace_branch"])
	if newSoul == "" || newBody == "" {
		return ""
	}
	if !containsAnyText(questions, []string{"比较", "相比", "对比", "区别", "变化", "不同", "改变", "和之前", "跟之前", "与之前", "和以前", "跟以前", "与以前"}) {
		return fmt.Sprintf("更正后的命宫在%s、身宫在%s。用户只问当前结果，不要推测更正前的盘或断言前后是否变化。", newSoul, newBody)
	}
	var previousRef state.AssetRef
	for _, revision := range a.view.ProfileRevisions {
		if revision.ID == previousID && revision.SubjectID == a.status.SubjectID {
			previousRef = state.AssetRef{Kind: state.AssetKindProfileRevision, ID: revision.ID, Version: revision.Version}
			break
		}
	}
	if previousRef.ID == "" {
		return ""
	}
	for _, previous := range a.view.Assets {
		if previous.Ref.Kind != state.AssetKindZiweiChart || previous.OwnerKind != state.AssetKindProfileRevision || previous.OwnerID != previousID || !slices.Equal(previous.SubjectIDs, current.SubjectIDs) || !slices.Contains(previous.InputRefs, previousRef) {
			continue
		}
		oldFacts := ziweiapp.ReadNatalFacts(previous.Payload)
		newFacts := ziweiapp.ReadNatalFacts(current.Payload)
		oldSoul := oldFacts.SoulBranch
		oldBody := stringValue(previous.Payload["body_palace_branch"])
		if oldSoul != "" && oldBody != "" {
			return fmt.Sprintf("同一人更正前的命宫在%s、身宫在%s；更正后的命宫在%s、身宫在%s。%s%s比较时分别以两版盘面为准，星曜缺失时不能推测。", oldSoul, oldBody, newSoul, newBody, ziweiRevisionStars("更正前", oldFacts), ziweiRevisionStars("更正后", newFacts))
		}
	}
	return fmt.Sprintf("更正后的命宫在%s、身宫在%s。未找到更正前的命盘，不能判断更正前后是否变化。", newSoul, newBody)
}

// ziweiRevisionStars 只提供各版盘面实际列出的命身宫主星，不从另一版推算。
func ziweiRevisionStars(label string, facts ziweiapp.NatalFacts) string {
	var out strings.Builder
	if stars := facts.SoulPalace().MajorStars; stars != "" {
		fmt.Fprintf(&out, "%s命宫主星%s。", label, stars)
	}
	for _, palace := range facts.Palaces {
		if palace.Body && palace.MajorStars != "" {
			fmt.Fprintf(&out, "%s身宫主星%s。", label, palace.MajorStars)
			break
		}
	}
	return out.String()
}
