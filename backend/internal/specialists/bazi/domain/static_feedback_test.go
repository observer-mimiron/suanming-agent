package domain

import "testing"

func TestValidateStaticStrengthAgainstEvidenceRejectsAxisConflict(t *testing.T) {
	for _, synthesis := range []StaticSynthesis{
		{MainAxis: "日主强旺，以七杀制刃为用。"},
		{PatternOutcome: "日主强旺，食神制杀有力。"},
	} {
		err := ValidateStaticStrengthAgainstEvidence(map[string]any{"strength": "偏弱"}, synthesis)
		violation, ok := ValidationViolationFromError(err)
		if !ok || violation.Code != ViolationFactConflict {
			t.Fatalf("err = %v, violation = %#v, want strength conflict", err, violation)
		}
	}
}

func TestStaticStrengthConditionIsNotAChartVerdict(t *testing.T) {
	const condition = "主格伤官，见官有破格风险，财官与伤官生财路线需身强承接。"
	for _, tc := range []struct {
		label, balance, verdict, pattern string
		conflict                         bool
	}{
		{"实际解读的格局条件", "偏弱", "乙木偏弱，根浅受泄耗克，需水木生扶，但印比皆不透。", condition, false},
		{"否定相反判断", "偏弱", "并非日主偏强，乙木偏弱。", "", false},
		{"相反方向的假设", "偏强", "日主偏强。", "若日主身弱，才需印比生扶。", false},
		{"条件之后确有反向断言", "偏弱", "乙木偏弱。", condition + "本盘身强，足以任财。", true},
		{"确实反断为身弱", "偏强", "日主身弱，需印星生扶。", "", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			err := ValidateStaticStrengthAgainstEvidence(map[string]any{"strength": tc.balance},
				StaticSynthesis{StrengthBalance: tc.verdict, PatternOutcome: tc.pattern})
			if (err != nil) != tc.conflict {
				t.Errorf("error = %v, want conflict %t", err, tc.conflict)
			}
		})
	}
}
