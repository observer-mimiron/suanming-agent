// 本文件属于紫微 application 层。
// 本文件负责把已准备好的紫微命盘 payload 投影为 specialist instruction 数据块；
// 不负责读取 Session、调用模型/工具、写回状态、发送 trace/SSE 或生成最终用户文本。
package application

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// BuildDataBlock 将紫微命盘 payload 按既有字段顺序投影为 specialist 输入。
// nil payload 返回空字符串；非 nil payload 保留旧的稀疏 JSON 兜底和禁止重复排盘提示。
func BuildDataBlock(zr map[string]any) string {
	if zr == nil {
		return ""
	}

	var sb strings.Builder

	facts := ReadNatalFacts(zr)
	for _, palace := range facts.Palaces {
		name := palace.Name
		if !strings.HasSuffix(name, "宫") {
			name += "宫"
		}
		writePalaceFacts(&sb, name, palace)
		if palace.Body && name != "身宫" {
			writePalaceFacts(&sb, "身宫", palace)
		}
	}
	if len(facts.Palaces) == 0 && facts.SoulBranch != "" {
		writePalaceFacts(&sb, "命宫", facts.SoulPalace())
	}
	if facts.YearPillar != "" {
		fmt.Fprintf(&sb, "**生年年柱**：%s\n", facts.YearPillar)
	}
	if facts.TimePillar != "" {
		fmt.Fprintf(&sb, "**排盘时柱**：%s（时支取自此时柱；排盘时间可能与出生地钟表时间不同）\n", facts.TimePillar)
	}
	if facts.FiveElementsClass != "" {
		fmt.Fprintf(&sb, "**五行局**：%s\n", facts.FiveElementsClass)
	}

	// 流年
	if liunian, ok := zr["liunian"].(map[string]interface{}); ok {
		if palace, present := liunian["age_palace"]; present {
			if name, _ := palace.(string); strings.TrimSpace(name) != "" {
				fmt.Fprintf(&sb, "**小限宫位**：%s宫\n", strings.TrimSuffix(strings.TrimSpace(name), "宫"))
			}
			// 当前流年工具只算小限。保留原资产字段，给专家展示有明确口径的名称。
			sb.WriteString("**流年命宫**：未提供\n")
			liunian = maps.Clone(liunian)
			delete(liunian, "age_palace")
		}
		sb.WriteString("**流年数据**：")
		if j, err := json.Marshal(liunian); err == nil {
			sb.WriteString(string(j))
		}
		sb.WriteString("\n")
	}

	// 兜底 JSON
	if sb.Len() == 0 {
		if bj, err := json.Marshal(zr); err == nil {
			sb.WriteString("<!-- 完整紫微命盘 JSON（供推理引用）\n")
			sb.WriteString(string(bj))
			sb.WriteString("\n-->\n")
		}
	}

	sb.WriteString("\n**⚠️ 紫微命盘数据已就绪，直接引用解读，禁止调用 ziwei_calc/ziwei_liunian。**\n")
	return sb.String()
}

// writePalaceFacts 将宫位、主辅星及已有的本命星曜状态并列投影；资料缺失时不推断其值。
func writePalaceFacts(sb *strings.Builder, name string, palace PalaceFact) {
	if palace.Branch != "" {
		fmt.Fprintf(sb, "**%s地支**：%s\n", name, palace.Branch)
	}
	if palace.MajorStars != "" {
		fmt.Fprintf(sb, "**%s主星**：%s\n", name, palace.MajorStars)
	}
	if palace.MajorDetails != "" {
		fmt.Fprintf(sb, "**%s主星状态**：%s\n", name, palace.MajorDetails)
	}
	if palace.MinorStars != "" {
		fmt.Fprintf(sb, "**%s辅星**：%s\n", name, palace.MinorStars)
	}
}
