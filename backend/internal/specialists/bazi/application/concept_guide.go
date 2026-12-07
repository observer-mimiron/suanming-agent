// 本文件提供无需个人命盘即可核对的通用八字教学依据。案例均为有前提的假设，只用于解释术语。
package application

import "strings"

// ConceptTeachingNotes 在用户讨论具体取法时提供固定的五行关系、反例条件和判断边界。
func ConceptTeachingNotes(question string) string {
	var notes []string
	if strings.Contains(question, "扶抑") && (strings.Contains(question, "格局") || strings.Contains(question, "调候")) {
		notes = append(notes, "区分三种取法时可用这个假设：冬月甲木，日主偏弱又寒。火在调候上可温暖，在扶抑上木生火、食伤泄木，会消耗偏弱日主，两种作用同时存在。格局还要看月令何气透干以及与其他十神的配合；条件没给就说明不足。不用‘与扶抑无关’来解释两种取舍不同。")
	}
	missing := strings.Contains(question, "五行缺") || strings.Contains(question, "缺什么") || strings.Contains(question, "缺啥") || strings.Contains(question, "缺哪")
	if missing && strings.Contains(question, "补") {
		notes = append(notes, "关于五行缺失，用这个假设解释反例：木日主得令、多根，木已经偏旺，盘中看不到水。按扶抑取法，水生木会进一步扶旺日主，所以缺水本身不能推出宜补水。这个例子只解释扶抑；没有完整格局和寒暖资料，不能据此断定其他取法或给个人开建议。")
	}
	return strings.Join(notes, "\n")
}
