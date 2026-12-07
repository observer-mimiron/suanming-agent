// 本文件属于紫微应用层，把安命宫的输入关系提供给通用概念讲解。
// 这里只提供方法依据；具体历法转换和个人排盘由排盘工具负责。
package application

import "strings"

// ConceptTeachingNotes 解释命宫地支随哪些输入变化，对应 domain.GetSoulAndBody 的月序和时支参数。
func ConceptTeachingNotes(question string) string {
	ziwei := strings.Contains(question, "紫微") || strings.Contains(question, "紫薇") || strings.Contains(question, "斗数")
	if !ziwei || (!strings.Contains(question, "命宫") && !strings.Contains(question, "安命")) {
		return ""
	}
	return "\n核对紫微命宫地支时，先比较两盘实际用于安命的农历月序、时支。23点至次日1点前同属子时。晚子时可以按当天或次日记；若恰逢农历月底，按次日取月可能已是下月，按当天取月则仍是原月，时支相同也可出现不同命宫。若月序和时支都相同，单改日柱不能用这条规则解释命宫移动。用几句话回答用户实际所问；日期未经历表核实时按条件说明，不猜农历日期、软件默认设置或盘面。"
}
