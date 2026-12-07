// 本文件属于紫微 application 层，负责从工具结果或恢复后的 JSON 读取本命宫位事实。
// 本命资料只取自同一张盘的十二宫，不使用流年的宫位或星曜。
package application

import (
	"encoding/json"
	"strings"
)

// PalaceFact 是单宫的本命事实。主星字段缺失时为空，已排出的空宫记为“无主星”。
type PalaceFact struct {
	Name         string
	Branch       string
	MajorStars   string
	MajorDetails string
	MinorStars   string
	Body         bool
}

// NatalFacts 保存可供解读和问答共用的出生盘事实，宫位顺序与排盘工具一致。
type NatalFacts struct {
	Palaces           []PalaceFact
	SoulBranch        string
	YearPillar        string
	TimePillar        string
	FiveElementsClass string
}

// ReadNatalFacts 通过工具的 JSON 合同读取新盘和历史会话，兼容早期五行局键。
func ReadNatalFacts(chart map[string]any) NatalFacts {
	var facts NatalFacts
	facts.FiveElementsClass, _ = chart["five_elements_class"].(string)
	if facts.FiveElementsClass == "" {
		facts.FiveElementsClass, _ = chart["wuxing_ju"].(string)
	}
	facts.SoulBranch, _ = chart["soul_palace_branch"].(string)
	bodyBranch, _ := chart["body_palace_branch"].(string)
	switch pillars := chart["four_pillars"].(type) {
	case map[string]string:
		facts.YearPillar = pillars["年柱"]
		facts.TimePillar = pillars["时柱"]
	case map[string]any:
		facts.YearPillar, _ = pillars["年柱"].(string)
		facts.TimePillar, _ = pillars["时柱"].(string)
	}

	// 新工具使用带类型的星曜切片，存盘重读后变成 map。只解码本命十二宫，
	// 避免把同样包含星曜的流年数据误当作本命盘。
	var palaces []struct {
		Name   string          `json:"name"`
		Branch string          `json:"earthly_branch"`
		Body   bool            `json:"is_body_palace"`
		Stars  json.RawMessage `json:"major_stars"`
		Minor  json.RawMessage `json:"minor_stars"`
	}
	raw, err := json.Marshal(chart["palaces"])
	if err != nil || json.Unmarshal(raw, &palaces) != nil {
		return facts
	}
	for _, palace := range palaces {
		if palace.Name == "" {
			continue
		}
		branch := palace.Branch
		if palace.Name == "命宫" && branch == "" {
			branch = facts.SoulBranch
		}
		if (palace.Body || palace.Name == "身宫") && branch == "" {
			branch = bodyBranch
		}
		major, details := natalStarList(palace.Stars, true)
		_, minor := natalStarList(palace.Minor, false)
		facts.Palaces = append(facts.Palaces, PalaceFact{
			Name: palace.Name, Branch: branch, Body: palace.Body, MajorStars: major, MajorDetails: details, MinorStars: minor,
		})
	}
	return facts
}

// SoulPalace 按宫名定位命宫；缺少宫表时仍可单独读取工具明确给出的命宫地支。
func (facts NatalFacts) SoulPalace() PalaceFact {
	for _, palace := range facts.Palaces {
		if palace.Name == "命宫" {
			return palace
		}
	}
	return PalaceFact{Name: "命宫", Branch: facts.SoulBranch}
}

// natalStarList 保留主星的既有查值口径，另给专家提供工具实际返回的亮度、四化及辅星。
func natalStarList(raw json.RawMessage, major bool) (string, string) {
	var stars []struct{ Name, Brightness, Mutagen string }
	if len(raw) == 0 || json.Unmarshal(raw, &stars) != nil {
		return "", ""
	}
	if major && len(stars) == 0 {
		return "无主星", ""
	}
	var names, details []string
	for _, star := range stars {
		if star.Name == "" {
			return "", ""
		}
		names = append(names, star.Name)
		brightness := star.Brightness
		// “不”是星曜亮度，与后面的化权等连写时容易被读成否定，输入中明确标出字段名。
		if brightness == "不" {
			brightness = "亮度不"
		}
		state := strings.Trim(strings.Join([]string{brightness, star.Mutagen}, "、"), "、")
		if state != "" {
			details = append(details, star.Name+"（"+state+"）")
		} else if !major {
			details = append(details, star.Name)
		}
	}
	return strings.Join(names, "、"), strings.Join(details, "、")
}
