package hhapplication

import (
	"testing"
	"time"
)

func TestProjectedSlotsHundred(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	slots := ProjectedSlots(now, nil, 100)
	for i, slot := range slots {
		want := now.Add(time.Duration(i/50)*24*time.Hour + time.Duration(i%50)*3*time.Minute)
		if !slot.Equal(want) {
			t.Fatalf("slot %d: got %s, want %s", i, slot, want)
		}
	}
}

func TestProjectedSlotsWithExistingHistory(t *testing.T) {
	now := time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)
	t.Run("honors last start", func(t *testing.T) {
		slot := ProjectedSlots(now, []time.Time{now.Add(-time.Minute)}, 1)[0]
		if want := now.Add(2 * time.Minute); !slot.Equal(want) {
			t.Fatalf("got %s, want %s", slot, want)
		}
	})
	t.Run("over-limit history uses fiftieth newest start", func(t *testing.T) {
		starts := make([]time.Time, 51)
		for i := range starts {
			starts[i] = now.Add(-23*time.Hour - time.Duration(i)*time.Minute)
		}
		slot := ProjectedSlots(now, starts, 1)[0]
		if want := now.Add(11 * time.Minute); !slot.Equal(want) {
			t.Fatalf("got %s, want %s", slot, want)
		}
		if !starts[0].Equal(now.Add(-23 * time.Hour)) {
			t.Fatal("planner modified attempt history")
		}
	})
	t.Run("starts exactly one window old have expired", func(t *testing.T) {
		starts := make([]time.Time, 50)
		for i := range starts {
			starts[i] = now.Add(-24*time.Hour - time.Duration(i)*time.Minute)
		}
		if slot := ProjectedSlots(now, starts, 1)[0]; !slot.Equal(now) {
			t.Fatalf("got %s, want %s", slot, now)
		}
	})
}
