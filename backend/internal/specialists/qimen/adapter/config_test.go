package adapter

import (
	"strings"
	"testing"
)

func TestToolNamesContainsCatalog(t *testing.T) {
	cfg := GetConfig()
	found := false
	for _, name := range cfg.ToolNames {
		if name == "knowledge_catalog" {
			found = true
			break
		}
	}
	if !found {
		t.Error("ToolNames should contain knowledge_catalog as first tool")
	}
	if len(cfg.ToolNames) == 0 || cfg.ToolNames[0] != "knowledge_catalog" {
		t.Error("knowledge_catalog should be the first tool in ToolNames")
	}
}

func TestInstructionGroundsTimeDutyAndClassicalEvidence(t *testing.T) {
	cfg := GetConfig()
	keywords := []string{
		"value_star", "value_door", "不能推荐具体钟点", "knowledge_catalog", "结束检索", "逐字原文",
	}
	for _, kw := range keywords {
		if !strings.Contains(cfg.Instruction, kw) {
			t.Errorf("instruction missing keyword: %q", kw)
		}
	}
}
