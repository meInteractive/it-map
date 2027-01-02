package parser

import (
	"testing"
	"time"
)

func TestVacancySearchWindow(t *testing.T) {
	for _, x := range []struct {
		hour, minute int
		open         bool
	}{
		{0, 59, true}, {1, 0, false}, {7, 59, false}, {8, 0, true}, {23, 59, true},
	} {
		now := time.Date(2026, time.December, 10, x.hour, x.minute, 0, 0, moscow).UnixMilli()
		if got := vacancySearchOpen(now); got != x.open {
			t.Errorf("%02d:%02d: open=%v", x.hour, x.minute, got)
		}
	}
}

func TestHHSearchCadence(t *testing.T) {
	for _, x := range []struct {
		transport, direction string
		roles, keywords      time.Duration
	}{
		{"rss", "root-it-manager", 2 * time.Hour, 150 * time.Minute},
		{"", "root-it-manager", 12 * time.Hour, 13 * time.Hour},
		{"rss", "root-journalist", 11 * time.Hour, 14 * time.Hour},
		{"", "root-journalist", 11 * time.Hour, 14 * time.Hour},
	} {
		if roles, words := hhSearchInterval(x.transport, x.direction, false), hhSearchInterval(x.transport, x.direction, true); roles != x.roles || words != x.keywords {
			t.Errorf("%s/%s: role=%v, keyword=%v", x.transport, x.direction, roles, words)
		}
	}
}
