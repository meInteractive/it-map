package main

import "testing"

func TestSyntheticComparison(t *testing.T) {
	want := [][2]float64{{77, 86}, {49, 49}, {70, 71}, {}, {61, 61}, {80, 80}}
	for i, example := range examples {
		t.Run(example.name, func(t *testing.T) {
			for j, profile := range profiles {
				got := evaluate(example.signals, profile.rules)
				if got.score != want[i][j] || got.excluded != (i == 3) {
					t.Errorf("правила %s: получено %+v, ожидался балл %.0f", profile.name, got, want[i][j])
				}
			}
		})
	}
}

func TestScoreBounds(t *testing.T) {
	r := profiles[1].rules
	if got := evaluate(signals{base: 99, preference: 1}, r); got.score != 100 {
		t.Errorf("верхняя граница: %+v", got)
	}
	if got := evaluate(signals{base: 1, softExclusion: 1}, r); got.score != 0 {
		t.Errorf("нижняя граница: %+v", got)
	}
}
