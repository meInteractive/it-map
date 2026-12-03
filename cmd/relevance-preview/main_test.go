package main

import (
	"testing"

	"itmap/internal/relevance"
)

func TestSyntheticComparison(t *testing.T) {
	want := []int{71, 50, 58, 0, 46, 64}
	for i, example := range examples {
		t.Run(example.name, func(t *testing.T) {
			got := relevance.Evaluate(example.Signals, relevance.DefaultRules())
			if got.Excluded != (i == 3) || (got.Score == nil) != got.Excluded || got.Score != nil && *got.Score != want[i] {
				t.Errorf("получено %+v, ожидался балл %d", got, want[i])
			}
		})
	}
}
