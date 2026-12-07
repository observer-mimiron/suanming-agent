// 本文件识别整句只有一个本命盘字段的请求，供路由审批与执行计划共用。
package intent

import (
	"regexp"
	"strings"
	"unicode"
)

// NatalFact 只在当前执行计划内标记要读取的字段，不写入会话资产。
type NatalFact string

const (
	DayMasterFact   NatalFact = "day_master"
	DayPillarFact   NatalFact = "day_pillar"
	HourPillarFact  NatalFact = "hour_pillar"
	FourPillarsFact NatalFact = "four_pillars"
	SoulBranchFact  NatalFact = "soul_branch"
	SoulStarsFact   NatalFact = "soul_stars"
	SoulPalaceFact  NatalFact = "soul_branch_and_stars"
	FiveClassFact   NatalFact = "five_elements_class"
)

const (
	factLead   = `(?:请问|请|直接|只要|只需|只想|只|仅|我想知道|想知道|想先对一下|想看看|帮我|告诉我|回答|说|只列|列出|给出|查一下|查|看一下|看下|看看|看|确认一下|单凭这些资料|能否|能不能|可以|能|确定|用|按|八字|紫[微薇](?:斗数)?|本命盘?|命盘(?:里|中)?|盘上|的)*`
	factPerson = `(?:我家|我的|我)?(?:哥哥|姐姐|弟弟|妹妹|孩子|儿子|女儿|父亲|母亲|爸爸|妈妈|丈夫|妻子|老公|老婆|伴侣|朋友|同事)|我自己|我|自己|本人|self|他|她|对方`
	factField  = `日柱|时柱|日主|日干|日元|四柱(?:干支|八字)?|五行局|命宫(?:的)?(?:宫位|位置|地支|主星)?(?:和|及|与|、)?(?:主星|宫位|地支)?`
	factEnding = `(?:分别)?(?:是(?:什么|哪些|哪两个字|啥|哪[个颗]|哪颗星)|有(?:哪些|哪几颗)|(?:落|位)?在(?:哪里|哪儿|哪(?:个|一)?(?:地支|宫位|宫)?|哪)|呢|吗)?`
)

var factQuestionPattern = regexp.MustCompile("^" + factLead + "(?:(" + factPerson + ")的?)?" + factLead + "(" + factField + ")" + factEnding + "$")
var factSubjectPattern = regexp.MustCompile("^(?:换成|换回|换|改看|再看|现在看|回到)(" + factPerson + ")$")
var factFormatPattern = regexp.MustCompile(`^(?:请)?(?:(?:只|仅)(?:回答|说|给)(?:这个问题|这一项|结果|答案)|(?:不用|无需|不要)(?:展开|分析|解读|解释)|直接(?:说明|回答))$`)
var factSameFieldFormatPattern = regexp.MustCompile(`^(?:只|仅)(?:给|说|回答)(四柱|日主|日干|日元)(?:就好|就行|即可)?$`)
var factBirthPattern = regexp.MustCompile(`^(?:(?:我是|我的|实际|出生(?:年月日|日期|时间|地)?|生日|时辰|更正(?:为)?|改(?:为|成)|是|于|在|公历|阳历|农历|阴历|男女|男(?:性|命|生)?|女(?:性|命|生)?|上午|下午|早上|晚上|凌晨|中午|(?:早子|晚子|[子丑寅卯辰巳午未申酉戌亥])时)|[0-9年月日号点时分整半:/：.\-\s])+$`)
var factBirthplacePattern = regexp.MustCompile(`^(?:出生在[\p{Han}]{2,8}|[\p{Han}]{2,8}出生)$`)

var dayPillarQuestion = regexp.MustCompile(`^(?:排盘上|盘上)?哪两个字是(我的|本人的)?日柱$`)
var dayMasterRelation = regexp.MustCompile(`^日主(?:跟|和|与)(?:它|日柱)(?:有什么关系|是什么关系|的关系)$`)
var hourPillarQuestion = regexp.MustCompile(`^(?:我|本人)?出生时间落在哪个时柱$`)
var hourPrecision = regexp.MustCompile(`^(?:我家|家人|我)(?:只)?记得整点$`)
var factMethodIntro = regexp.MustCompile(`^(?:能|可以)?(?:帮我)?(?:想用|看看|看一下|看)(?:紫微(?:斗数)?|八字)(?:盘|命盘)?(?:看看)?$`)
var palaceStarsQuestion = regexp.MustCompile(`^` + factLead + `(?:(` + factPerson + `)的?)?` + factLead + `(财帛|夫妻|兄弟|子女|疾厄|迁移|交友|官禄|田宅|福德|父母)宫(?:里|中|的)?(?:都)?(?:坐|有)?(?:有哪些|有哪几颗|哪些|哪几颗|是什么|是哪些|是哪几颗)?主星(?:有哪些|是什么|是哪些|有哪几颗)?(?:吗)?$`)

// MatchNatalFact 接受整句中唯一的字段查询，其他分句只允许出生资料、对象选择或回答格式。
// 整句匹配可避免“日主是什么，对事业有何影响”被截断成一个字段。
func MatchNatalFact(message string, profile map[string]any) (fact NatalFact, subject string, birth bool) {
	// 明确停止旧对象并转问本人时，旧请求的取消语不是新查值的一部分。
	if before, after, ok := strings.Cut(message, "改问"); ok && strings.Contains(before, "不看") &&
		(strings.HasPrefix(after, "我自己") || strings.HasPrefix(after, "本人")) {
		message = after
	}
	for _, clause := range strings.FieldsFunc(message, func(r rune) bool {
		return strings.ContainsRune("，,。！？!?；;\n", r)
	}) {
		clause = strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, clause)
		if clause == "" || factFormatPattern.MatchString(clause) {
			continue
		}
		// “只给四柱就好”是已问字段的格式约束；不同字段仍保留给正常路由。
		if match := factSameFieldFormatPattern.FindStringSubmatch(clause); len(match) == 2 {
			if (fact == FourPillarsFact && match[1] == "四柱") || (fact == DayMasterFact && match[1] != "四柱") {
				continue
			}
			return "", "", false
		}
		if IsUnknownHourStatement(clause) {
			birth = true
			continue
		}
		// 方法声明和“日主与日柱的关系”均可用同一张盘的字段完整回答。
		if factMethodIntro.MatchString(clause) || clause == "刚才那张盘" || (birth && hourPrecision.MatchString(clause)) || (fact == DayPillarFact && dayMasterRelation.MatchString(clause)) {
			continue
		}
		if m := dayPillarQuestion.FindStringSubmatch(clause); m != nil {
			clause = m[1] + "日柱是什么"
		}
		if hourPillarQuestion.MatchString(clause) {
			clause = "我的时柱是什么"
		}
		var person string
		if match := palaceStarsQuestion.FindStringSubmatch(clause); match != nil {
			if fact != "" {
				return "", "", false
			}
			person = match[1]
			fact = NatalFact("palace_stars:" + match[2] + "宫")
		} else if match := factQuestionPattern.FindStringSubmatch(clause); match != nil {
			if fact != "" {
				return "", "", false
			}
			person = match[1]
			switch field := match[2]; {
			case field == "日柱":
				fact = DayPillarFact
			case field == "时柱":
				fact = HourPillarFact
			case field == "日主" || field == "日干" || field == "日元":
				fact = DayMasterFact
			case strings.HasPrefix(field, "四柱"):
				fact = FourPillarsFact
			case field == "五行局":
				fact = FiveClassFact
			case strings.Contains(field, "主星"):
				if strings.ContainsAny(field, "位支") {
					fact = SoulPalaceFact
				} else {
					fact = SoulStarsFact
				}
			case field != "命宫" || strings.Contains(clause, "在"):
				fact = SoulBranchFact
			default:
				return "", "", false
			}
		} else if match := factSubjectPattern.FindStringSubmatch(clause); match != nil {
			person = match[1]
		} else {
			if place, _ := profile["birthplace"].(string); place != "" {
				clause = strings.ReplaceAll(clause, place, "")
			}
			if clause != "" && !factBirthPattern.MatchString(clause) && !factBirthplacePattern.MatchString(clause) {
				return "", "", false
			}
			birth = true
		}
		if person != "" {
			switch person {
			case "我", "本人", "我自己":
				person = "自己"
			default:
				person = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(person, "我家"), "我的"), "我")
			}
			if subject != "" && person != subject {
				return "", "", false
			}
			subject = person
		}
	}
	if fact != "" && ((fact.Domain() == "bazi" && MentionsZiweiMethod(message)) ||
		(fact.Domain() == "ziwei" && MentionsBaziMethod(message))) {
		return "", "", false
	}
	return fact, subject, birth
}

// Domain 选择唯一拥有该字段的本命盘，避免按继承的阶段运势路由执行其他领域。
func (fact NatalFact) Domain() string {
	if fact == DayMasterFact || fact == DayPillarFact || fact == HourPillarFact || fact == FourPillarsFact {
		return "bazi"
	}
	return "ziwei"
}
