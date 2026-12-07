// 本文件属于 Manager 的盘面查询层，将明确的本命字段请求绑定到一个排盘领域。
// 只投影本轮资产已经给出的事实，术语解释、动态问题与综合解读沿用原有流程。
package runtime

import (
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/intent"
	bazidomain "github.com/observer-mimiron/suanming-agent/internal/specialists/bazi/domain"
	ziweiapplication "github.com/observer-mimiron/suanming-agent/internal/specialists/ziwei/application"
)

// natalFact 将原话识别出的字段投影为可交付的盘面事实。
type natalFact intent.NatalFact

const (
	dayMasterFact   = natalFact(intent.DayMasterFact)
	dayPillarFact   = natalFact(intent.DayPillarFact)
	hourPillarFact  = natalFact(intent.HourPillarFact)
	fourPillarsFact = natalFact(intent.FourPillarsFact)
	soulBranchFact  = natalFact(intent.SoulBranchFact)
	soulStarsFact   = natalFact(intent.SoulStarsFact)
	soulPalaceFact  = natalFact(intent.SoulPalaceFact)
	fiveClassFact   = natalFact(intent.FiveClassFact)
)

func matchNatalFact(message string, profile map[string]any) (natalFact, string, bool) {
	field, subject, birth := intent.MatchNatalFact(message, profile)
	return natalFact(field), subject, birth
}

func (fact natalFact) domain() string { return intent.NatalFact(fact).Domain() }

// answer 从已经通过对象、资料版本和历法检查的资产读取字段；缺少字段时明确反馈。
func (fact natalFact) answer(chart map[string]any) string {
	text, _ := fact.lookup(chart)
	return text
}

// lookup 同时返回字段是否存在，交付追踪沿用同一次读取结果。
func (fact natalFact) lookup(chart map[string]any) (string, bool) {
	switch fact {
	case dayMasterFact:
		if stem := stringValue(chart["dayGan"]); stem != "" {
			return "日主是" + stem + stringValue(chart["dayGanWuxing"]) + "。", true
		}
	case dayPillarFact:
		if stem, branch := bazidomain.DayPillar(chart["pillars"]); stem != "" && branch != "" {
			return "日柱是" + stem + branch + "。日主就是日柱的天干，这里是" + stem + "。", true
		}
	case hourPillarFact:
		if stem, branch := bazidomain.NamedPillar(chart["pillars"], "时柱"); stem != "" && branch != "" {
			return "时柱是" + stem + branch + "。", true
		}
	case fourPillarsFact:
		if text := bazidomain.CompletePillarFactSummary(chart["pillars"]); text != "" {
			return text + "。", true
		}
	default:
		facts := ziweiapplication.ReadNatalFacts(chart)
		if name, ok := strings.CutPrefix(string(fact), "palace_stars:"); ok {
			for _, palace := range facts.Palaces {
				if strings.TrimSuffix(palace.Name, "宫") == strings.TrimSuffix(name, "宫") && palace.MajorStars != "" {
					if palace.MajorStars == "无主星" {
						return name + "无主星。", true
					}
					return name + "主星是" + palace.MajorStars + "。", true
				}
			}
			break
		}
		palace := facts.SoulPalace()
		switch fact {
		case fiveClassFact:
			if facts.FiveElementsClass != "" {
				return "五行局是" + facts.FiveElementsClass + "。", true
			}
		case soulBranchFact:
			if palace.Branch != "" {
				return "命宫在" + palace.Branch + "宫。", true
			}
		case soulStarsFact, soulPalaceFact:
			if palace.MajorStars == "" || (fact == soulPalaceFact && palace.Branch == "") {
				break
			}
			where := "命宫"
			if fact == soulPalaceFact {
				where += "在" + palace.Branch + "宫，"
			}
			if palace.MajorStars == "无主星" {
				return where + "无主星。", true
			}
			return where + "主星是" + palace.MajorStars + "。", true
		}
	}
	return "这张本命盘缺少所问字段，暂时无法确认。", false
}
