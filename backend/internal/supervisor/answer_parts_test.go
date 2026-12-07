package supervisor

import (
	"encoding/json"

	"github.com/observer-mimiron/suanming-agent/internal/contracts"
	"github.com/observer-mimiron/suanming-agent/internal/schemas"
	"strings"
	"testing"
)

func TestToolAnswerPartReferences(t *testing.T) {
	part := `{"kind":"reading","source":"explicit","question":"学业","anchor":"学业"}`
	obj := `{"answer_parts":[` + part + `,` + part + `,{"kind":"comparison","source":"explicit","question":"比较","anchor":"比较","depends_on":[0,1]}]}`
	d, err := parseAndValidateToolOutput(obj)
	if err != nil || len(d.AnswerParts) != 3 {
		t.Fatal(d, err)
	}
	if _, err = parseAndValidateToolOutput(strings.Replace(obj, "0,1", "0,3", 1)); err == nil {
		t.Fatal("accepted invalid reference")
	}
}

func TestAnswerPartReadingScopeBothDecisionFormats(t *testing.T) {
	base := schemas.SupervisorDecision{ConversationIntent: "consult", PrimaryDomain: "bazi", TaskIntent: "interpret_chart", SecondaryDomains: []string{}, Confidence: 0.95, Slots: schemas.DecisionSlots{Profile: map[string]any{}, Language: "zh"}}
	for _, scope := range []string{"", "full", "topic"} {
		d := base
		d.AnswerParts = []contracts.AnswerPart{{Kind: "reading", Source: "explicit", Question: "看命盘", Anchor: "看命盘", ReadingScope: scope}}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, parse := range []func(string) (schemas.SupervisorDecision, error){parseAndValidate, parseAndValidateToolOutput} {
			got, err := parse(string(raw))
			if err != nil || got.AnswerParts[0].ReadingScope != scope {
				t.Fatalf("scope=%q got=%+v err=%v", scope, got, err)
			}
		}
	}
	for _, part := range []contracts.AnswerPart{
		{Kind: "reading", Source: "explicit", Question: "看命盘", Anchor: "看命盘", ReadingScope: "year"},
		{Kind: "rephrase", Source: "explicit", Question: "简述", Anchor: "简述", ReadingScope: "full"},
	} {
		d := base
		d.AnswerParts = []contracts.AnswerPart{part}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, parse := range []func(string) (schemas.SupervisorDecision, error){parseAndValidate, parseAndValidateToolOutput} {
			if _, err := parse(string(raw)); err == nil {
				t.Fatalf("非法范围被接受: %+v", part)
			}
		}
	}
}
