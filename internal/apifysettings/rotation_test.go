package apifysettings

import (
	"testing"
	"time"
)

func TestRotationDateUsesLastDayOfShortMonth(t *testing.T) {
	now := time.Date(2026, time.February, 15, 12, 0, 0, 0, time.UTC)
	expected := time.Date(2026, time.February, 27, 21, 0, 0, 0, time.UTC)
	if got := nextRotation(now, 31); !got.Equal(expected) {
		t.Fatalf("next rotation = %s", got)
	}
	end := now.Add(time.Hour)
	if got := rotationRetryAt(now, end, 31); !got.Equal(end) {
		t.Fatal("provider reset should allow an earlier recheck")
	}
}

func TestRotationInputRequiresExplicitMonthDayAndRevision(t *testing.T) {
	for _, raw := range []string{
		`{"name":"Free","rotationDay":1,"revision":0}`,
		`{"slot":1,"name":"Free","rotationDay":32,"revision":0}`,
		`{"slot":1,"name":"Free","rotationDay":1,"revision":null}`,
	} {
		if _, err := ParseRotationKey([]byte(raw)); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
