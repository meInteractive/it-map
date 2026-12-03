package relevance

import "testing"

func TestPreviewAdjustment(t *testing.T) {
	tests := []struct {
		name              string
		signals           Signals
		rules             Rules
		score, adjustment int
		skillPenalty      float64
	}{
		{"нет сведений о навыке", Signals{Base: 83.1, Preference: 0.97, Soft: 0.135}, ProfileA(), 91, 8, 0},
		{"подтверждённый пробел", Signals{Base: 83.1, Preference: 0.97, Soft: 0.135, ConfirmedSkillGap: true}, ProfileA(), 71, -12, -20},
		{"суммарный минус", Signals{Base: 83.1, Hidden: 1, Soft: 1, ConfirmedSkillGap: true}, ProfileA(), 63, -20, -20},
		{"суммарный плюс", Signals{Base: 64, Preference: 1, Applied: 1}, Rules{PreferenceBonus: 20, ApplicationBonus: 5}, 84, 20, 0},
		{"верхняя граница", Signals{Base: 95, Preference: 1}, ProfileA(), 100, 5, 0},
		{"нижняя граница", Signals{Base: 5, Soft: 1}, ProfileA(), 0, -5, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.signals, tc.rules)
			if got.Score == nil || *got.Score != tc.score || got.Adjustment == nil || *got.Adjustment != tc.adjustment || got.SkillPenalty != tc.skillPenalty {
				t.Fatalf("пробный результат: %+v", got)
			}
		})
	}
}
