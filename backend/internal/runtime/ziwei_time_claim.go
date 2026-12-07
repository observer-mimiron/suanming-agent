// 本文件属于 Manager 的紫微答复事实校验。
// 只修正能明确绑定当前出生钟点和时柱的时辰标注，不解释命盘或比较多人的盘。
package runtime

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	ziweiapp "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

var ziweiBirthTimeLabel = regexp.MustCompile(`([0-9]{1,2})(?:点|时)(?:([0-9]{1,2})分)?(?:整)?出生[（(]([子丑寅卯辰巳午未申酉戌亥])时[）)]`)

// correctZiweiBirthTimeClaim 用单人单盘的时柱修正明确贴在当前出生钟点后的时辰标签。
// 旧资料和否定句不作为当前盘陈述；其他表达留给内容核验，避免重写原意。
func correctZiweiBirthTimeClaim(plan ExecutionPlan, st *state.SessionState, text string) string {
	if st == nil || plan.Route.PrimaryDomain != "ziwei" || len(plan.Domains) != 1 || len(plan.Requirements) != 1 {
		return text
	}
	requirement := plan.Requirements[0]
	if requirement.Kind != state.AssetKindZiweiChart || len(requirement.SubjectIDs) != 1 {
		return text
	}
	var asset state.DomainAsset
	matchesAsset := 0
	for _, candidate := range st.Assets {
		if candidate.Ref.Kind == requirement.Kind && candidate.OwnerID == requirement.OwnerRef.ID && assetMatchesRequirement(candidate, requirement) && slices.Contains(st.ActiveFocus.PrimaryAssetRefs, candidate.Ref) {
			asset = candidate
			matchesAsset++
		}
	}
	if matchesAsset != 1 || len(asset.SubjectIDs) != 1 || asset.SubjectIDs[0] != requirement.SubjectIDs[0] {
		return text
	}
	var hour, minute int
	found := false
	for _, revision := range st.ProfileRevisions {
		if revision.ID == asset.OwnerID && revision.SubjectID == asset.SubjectIDs[0] {
			profileRef := state.AssetRef{Kind: state.AssetKindProfileRevision, ID: revision.ID, Version: revision.Version}
			if !slices.Contains(asset.InputRefs, profileRef) {
				return text
			}
			value, err := strconv.ParseFloat(fmt.Sprint(revision.BirthData["hour"]), 64)
			if err == nil && value >= 0 && value <= 23 && value == float64(int(value)) {
				hour, found = int(value), true
			}
			if raw, ok := revision.BirthData["minute"]; ok {
				value, err := strconv.ParseFloat(fmt.Sprint(raw), 64)
				if err != nil || value < 0 || value > 59 || value != float64(int(value)) {
					return text
				}
				minute = int(value)
			}
			break
		}
	}
	pillar := []rune(ziweiapp.ReadNatalFacts(asset.Payload).TimePillar)
	if !found || len(pillar) != 2 || !strings.ContainsRune("子丑寅卯辰巳午未申酉戌亥", pillar[1]) {
		return text
	}
	// 同一小时的旧资料可能落在另一个真太阳时辰，不能仅靠钟点区分正文中的新旧盘。
	for _, revision := range st.ProfileRevisions {
		if revision.ID == asset.OwnerID || revision.SubjectID != asset.SubjectIDs[0] {
			continue
		}
		oldHour, err := strconv.ParseFloat(fmt.Sprint(revision.BirthData["hour"]), 64)
		if err == nil && oldHour == float64(hour) {
			return text
		}
	}
	matches := ziweiBirthTimeLabel.FindAllStringSubmatchIndex(text, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		clockHour, err := strconv.Atoi(text[m[2]:m[3]])
		if err != nil || clockHour != hour || text[m[6]:m[7]] == string(pillar[1]) {
			continue
		}
		clockMinute := 0
		if m[4] >= 0 {
			clockMinute, err = strconv.Atoi(text[m[4]:m[5]])
			if err != nil {
				continue
			}
		}
		if clockMinute != minute {
			continue
		}
		prefix := text[:m[0]]
		if cut := strings.LastIndexAny(prefix, "，。；！？\n"); cut >= 0 {
			prefix = strings.TrimLeft(prefix[cut:], "，。；！？\n")
		}
		if containsAnyText([]string{prefix}, []string{"之前", "此前", "以前", "原先", "更正前", "旧", "不是", "并非", "不为", "比如", "例如", "示例", "母亲", "父亲", "妈妈", "爸爸", "妹妹", "姐姐", "哥哥", "弟弟", "朋友", "她", "他"}) {
			continue
		}
		suffix := strings.TrimSpace(text[m[1]:])
		if strings.HasPrefix(suffix, "不对") || strings.HasPrefix(suffix, "不准确") || strings.HasPrefix(suffix, "是错") || strings.HasPrefix(suffix, "错误") {
			continue
		}
		text = text[:m[6]] + string(pillar[1]) + text[m[7]:]
	}
	return text
}
