// 本文件属于路由准入层，负责核对出生盘方法的选择与原话和会话的关系。
// 它约束可以派发的专家，不根据学业、工作等题材猜测用户要换术数。
package supervisor

import (
	"regexp"
	"slices"
	"strings"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"github.com/observer-mimiron/suanming-agent/internal/state"
)

const natalMethodName = "(?:八字|四柱|紫[微薇](?:斗数)?|斗数|星盘)"

var natalMethodNames = regexp.MustCompile(natalMethodName)
var declinedMethod = regexp.MustCompile("(?:不要|不用|无需|不必|不想|不需要|别|不)(?:再|另外|额外)?(?:用|看|算|排|考虑|参考|结合|谈|讲|加|提|按|是)?$")
var declinedAfterMethod = regexp.MustCompile("^(?:就|这次|先)?(?:不看|不用|不算|免了|先放一边)")
var onlyMethod = regexp.MustCompile("(?:只|仅)(?:想|要|需要)?(?:用|看|按|算|读|讲|分析|考虑|参考)?$")
var natalMethodGroup = regexp.MustCompile(natalMethodName + "(?:(?:和|跟|与|同|及|加上|以及|、|[+＋])" + natalMethodName + ")*")

// natalMethodID 统一术数别名，保留空值给不属于出生盘的方法。
func natalMethodID(name string) string {
	switch name {
	case "bazi", "八字", "四柱":
		return "bazi"
	case "ziwei", "紫微", "紫薇", "斗数", "紫微斗数", "紫薇斗数", "星盘":
		return "ziwei"
	default:
		return ""
	}
}

// natalMethodsForQuestion 根据明确限制、已选方法和模型主方法，按优先次序生成领域范围。
// 两种术数只是同时出现时仍服从语义路由；并列请求或明确对照才允许一起执行。
func natalMethodsForQuestion(msg string, st *state.SessionState, proposed string, parts ...contracts.AnswerPart) []string {
	raw := strings.Join(strings.Fields(msg), "")
	var named, excluded, only []string
	joint := false
	for _, span := range natalMethodGroup.FindAllStringIndex(raw, -1) {
		terms := natalMethodNames.FindAllString(raw[span[0]:span[1]], -1)
		prefix, suffix := raw[:span[0]], raw[span[1]:]
		// “分别用”中的“别”属于“分别”，不能当作否定词；“分别说，别用”仍按否定处理。
		negative := declinedMethod.FindStringIndex(prefix)
		refused := negative != nil && !(strings.HasPrefix(prefix[negative[0]:], "别") && strings.HasSuffix(prefix[:negative[0]], "分")) || declinedAfterMethod.MatchString(suffix)
		for _, term := range terms {
			method := natalMethodID(term)
			if refused {
				excluded = append(excluded, method)
				continue
			}
			if onlyMethod.MatchString(prefix) {
				only = append(only, method)
			}
			if !slices.Contains(named, method) {
				named = append(named, method)
			}
		}
		if !refused && len(terms) > 1 {
			joint = true
		}
	}
	named = slices.DeleteFunc(named, func(m string) bool { return slices.Contains(excluded, m) })
	// 分题里逐条引用的方法本身就是依据；不限制用户用哪种连接词表达两个独立请求。
	perPart := map[string]bool{}
	for _, p := range parts {
		if p.Kind == "reading" && p.Source == "explicit" && strings.Contains(p.Anchor, p.MethodText) {
			perPart[natalMethodID(p.MethodText)] = true
		}
	}
	if len(only) > 0 && slices.Contains(named, only[0]) && !joint && !(len(only) > 1 && perPart["bazi"] && perPart["ziwei"]) {
		return []string{only[0]}
	}
	if len(named) > 1 && (joint || perPart["bazi"] && perPart["ziwei"] || strings.Contains(raw, "分别") || strings.Contains(raw, "对照") || strings.Contains(raw, "合参")) {
		return named
	}
	if len(named) == 1 {
		return named
	}
	// “用刚才两种方法”引用既有双方法咨询。仅有历史盘或只说“继续”都不足以再派第二位专家。
	prior := ""
	if st != nil {
		prior = natalMethodID(st.Execution.PrimaryDomain)
		if prior == "" {
			prior = natalMethodID(st.LastInput.PreferredDomain)
		}
		if prior != "" && len(named) == 0 && len(excluded) == 0 && (strings.Contains(raw, "两种方法") || strings.Contains(raw, "两种术数")) {
			for _, domain := range append(slices.Clone(st.Execution.SecondaryDomains), st.Execution.Domains...) {
				if other := natalMethodID(domain); other != "" && other != prior {
					return []string{prior, other}
				}
			}
		}
	}
	if len(named) == 0 && len(excluded) > 0 && (prior == "" || slices.Contains(excluded, prior)) {
		return nil
	}
	for _, domain := range []string{prior, proposed, "bazi"} {
		if m := natalMethodID(domain); m != "" && !slices.Contains(excluded, m) && (len(named) == 0 || slices.Contains(named, m)) {
			return []string{m}
		}
	}
	return nil
}

// normalizeReadingMethods 让逐题候选与兼容单问遵循同样的方法范围，禁止把无依据的多方法拆分转成重复问题。
func normalizeReadingMethods(d *schemas.SupervisorDecision, msg string, st *state.SessionState) {
	if len(d.AnswerParts) == 0 {
		return
	}
	methods := natalMethodsForQuestion(msg, st, d.PrimaryDomain, d.AnswerParts...)
	if len(methods) != 1 {
		return
	}
	dispatched := map[string]bool{}
	for _, part := range d.AnswerParts {
		if m := natalMethodID(part.MethodText); part.Kind == "reading" && m != "" {
			dispatched[m] = true
		}
	}
	if len(dispatched) > 1 {
		return
	}
	d.AnswerParts = contracts.CloneAnswerParts(d.AnswerParts)
	if natalMethodID(d.PrimaryDomain) != "" {
		d.PrimaryDomain = methods[0]
	}
	for i, p := range d.AnswerParts {
		if m := natalMethodID(p.MethodText); p.Kind == "reading" && p.Source != "explicit" && m != "" && m != methods[0] {
			d.AnswerParts[i].MethodText = methods[0]
		}
	}
}
