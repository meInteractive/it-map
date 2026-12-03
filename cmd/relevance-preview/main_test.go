package main

import (
	"itmap/internal/relevance"
	"testing"
)

func TestSyntheticComparison(t *testing.T) {
	want := [][2]int{{77, 84}, {55, 64}, {70, 71}, {}, {61, 61}, {80, 80}}
	for i, example := range examples {
		t.Run(example.name, func(t *testing.T) {
			for j, profile := range profiles {
				got := relevance.Evaluate(example.Signals, profile.Rules)
				if got.Excluded != (i == 3) || (got.Score == nil) != got.Excluded || got.Score != nil && *got.Score != want[i][j] {
					t.Errorf("правила %s: получено %+v, ожидался балл %d", profile.name, got, want[i][j])
				}
			}
		})
	}
}

func TestScoreBounds(t *testing.T) {
	r := profiles[1].Rules
	if got := relevance.Evaluate(relevance.Signals{Base: 99, Preference: 1}, r); got.Score == nil || *got.Score != 100 {
		t.Errorf("верхняя граница: %+v", got)
	}
	if got := relevance.Evaluate(relevance.Signals{Base: 1, Soft: 1}, r); got.Score == nil || *got.Score != 0 {
		t.Errorf("нижняя граница: %+v", got)
	}
}
