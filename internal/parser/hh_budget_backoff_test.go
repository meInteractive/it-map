package parser

import (
	"testing"
	"time"
)

func TestHHBudgetProbeDelay(t *testing.T) {
	for _, tc := range []struct {
		rejections int
		want       time.Duration
	}{
		{1, 5 * time.Minute},
		{2, 10 * time.Minute},
		{3, 20 * time.Minute},
		{5, 80 * time.Minute},
		{6, 2 * time.Hour},
		{999, 2 * time.Hour},
	} {
		if got := hhBudgetProbeDelay(tc.rejections); got != tc.want {
			t.Errorf("%d refusals: got %v, want %v", tc.rejections, got, tc.want)
		}
	}
}
