// 本文件属于主控交付，区分独立请求的实践建议与必须由命盘共同支持的综合结论。
package runtime

import (
	"regexp"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/intent"
)

const userSituation = "用户自述"

// 无主语的续句仅引用共同场景中的选择困难。
var jointChoiceContext = regexp.MustCompile(`^(?:面对|遇到|碰到)(?:许多|很多|多种|不同|几个|两种|多个)?(?:路线|选择|选项|方案|安排|机会|可能性)(?:时|总是|常常|经常|就会)(?:反复犹豫|犹豫不决|拿不定主意|难以取舍|不知怎么选)$`)

// 对明确要求合参或按特定来源给建议的原问，不得撤掉该来源约束。
var requiresMethodAdvice = regexp.MustCompile(`合参|综合|结合|根据|依据|基于|两盘|两种方法的|两个方法的|从命盘|按(?:照)?(?:命盘|两种|两者|两份|以上|上述|前面)`)

// “我和同事一起排班”可作为两人正在做这件事的依据；只引用本分句，不把另一人的习惯归给本人。
var sharedActivity = regexp.MustCompile(`^我(?:和|跟|与)[\p{Han}]{1,8}?(?:一起|共同|计划|商量着|准备)(?:一起|共同)?[^？?！!]{1,48}$`)

// standaloneAdvice 仅在方法结论尚未核准时，把独立请求的行动绑定到当事人已确认的原话。
// 用户若要求综合两盘，或无法确认同一对象的背景，继续使用原有依赖和缺口说明。
func (t *assignmentTurn) standaloneAdvice(a *boundPart) (string, bool) {
	p := a.proposal
	if p.Kind != "synthesis" || p.Source != "explicit" || !strings.Contains(t.question, p.Anchor) ||
		!intent.IsActionRequest(p.Anchor) || requiresMethodAdvice.MatchString(t.question) {
		return "", false
	}
	joint := ""
	for _, clause := range strings.FieldsFunc(t.question, func(r rune) bool { return strings.ContainsRune("。！？!?；;，,\n", r) }) {
		if sharedActivity.MatchString(strings.TrimSpace(clause)) {
			if joint != "" {
				return "", false
			}
			joint = strings.TrimSpace(clause)
		}
	}
	background := ""
	waiting := false
	for _, j := range p.DependsOn {
		b := t.parts[j]
		source := b.background
		if source == "" {
			source = joint
		}
		if b.proposal.Kind != "reading" || !isSelfAlias(b.label) || source == "" ||
			(background != "" && background != source) {
			return "", false
		}
		background = source
		waiting = waiting || b.status.State != "succeeded"
	}
	return background, waiting && background != ""
}
