package relevance

import "testing"

func TestPreviewAdjustment(t *testing.T) {
	tests := []struct {
		name              string
		signals           Signals
		score, adjustment int
		skillPenalty      float64
	}{
		{"нет сведений о навыке", Signals{Base: 83.1, Preference: 0.97, Soft: 0.135}, 83, 17, 0},
		{"подтверждённый пробел", Signals{Base: 83.1, Preference: 0.97, Soft: 0.135, ConfirmedSkillGap: true}, 63, -3, -20},
		{"суммарный минус", Signals{Base: 83.1, Hidden: 1, Soft: 1, ConfirmedSkillGap: true}, 46, -20, -20},
		{"пожелания и история", Signals{Base: 100, Preference: 1, Applied: 1, Hidden: 1}, 100, 20, 0},
		{"только резюме и история", Signals{Base: 100, Applied: 1, Hidden: 1}, 80, 0, 0},
		{"нижняя граница", Signals{Base: 5, Soft: 1}, 0, -4, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.signals, DefaultRules())
			if got.Score == nil || *got.Score != tc.score || got.Adjustment == nil || *got.Adjustment != tc.adjustment || got.SkillPenalty != tc.skillPenalty ||
				got.AppliedSimilarity != tc.signals.Applied || got.HiddenSimilarity != tc.signals.Hidden {
				t.Fatalf("пробный результат: %+v", got)
			}
		})
	}
}

func TestCustomRules(t *testing.T) {
	got := Evaluate(Signals{Base: 100, Preference: 1, Soft: 1, ConfirmedSkillGap: true}, Rules{ResumeWeight: 70, SoftPenalty: 3, SkillPenalty: 4})
	if got.Base != 70 || got.Preference != 30 || got.Soft != -3 || got.SkillPenalty != -4 || got.Score == nil || *got.Score != 93 {
		t.Fatalf("настройки не применены: %+v", got)
	}
}
