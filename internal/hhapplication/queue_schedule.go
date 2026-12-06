package hhapplication

import (
	"context"
	"errors"
	"slices"
	"time"
)

const (
	hhAttemptLimit    = 50
	hhAttemptWindow   = 24 * time.Hour
	hhAttemptInterval = 3 * time.Minute
	hhPlanLimit       = 100
)

// ProjectedSlots calculates earliest possible starts from a fixed clock.
// Starts exactly 24 hours old are outside the rolling window. History can
// contain too many attempts (for example, after lowering a limit).
func ProjectedSlots(now time.Time, history []time.Time, count int) []time.Time {
	starts := slices.Clone(history)
	slices.SortFunc(starts, time.Time.Compare)
	next := now.UTC()
	slots := make([]time.Time, 0, count)
	for range count {
		if len(starts) > 0 {
			next = nextMax(next, starts[len(starts)-1].Add(hhAttemptInterval))
		}
		if len(starts) >= hhAttemptLimit {
			next = nextMax(next, starts[len(starts)-hhAttemptLimit].Add(hhAttemptWindow))
		}
		slots = append(slots, next)
		starts = append(starts, next)
	}
	return slots
}

func nextMax(first, second time.Time) time.Time {
	if second.After(first) {
		return second.UTC()
	}
	return first
}

type QueueSlot struct {
	QueueItem
	EarliestAt time.Time `json:"earliestAt"`
}

type QueueProjection struct {
	Slots           []QueueSlot `json:"slots"`
	AttemptLimit    int         `json:"attemptLimit"`
	WindowHours     int         `json:"windowHours"`
	IntervalSeconds int         `json:"intervalSeconds"`
	Provisional     bool        `json:"provisional"`
}

// QueueSchedule estimates the current user's potential slots if a browser
// were available now. Account-wide HH history and browser availability are
// not known yet, so this projection never authorizes a send.
func (r Repository) QueueSchedule(ctx context.Context, user string, now time.Time) (QueueProjection, error) {
	if r.DB == nil || user == "" {
		return QueueProjection{}, errors.New("HH queue storage unavailable")
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id,vacancy_id,hh_vacancy_id,status,created_at
		FROM hh_application_queue WHERE user_name=? AND status='waiting_browser'
		ORDER BY created_at,id LIMIT ?`, user, hhPlanLimit)
	if err != nil {
		return QueueProjection{}, err
	}
	defer rows.Close()

	projection := QueueProjection{
		Slots: make([]QueueSlot, 0), AttemptLimit: hhAttemptLimit,
		WindowHours: int(hhAttemptWindow / time.Hour), IntervalSeconds: int(hhAttemptInterval / time.Second),
		Provisional: true,
	}
	for rows.Next() {
		var slot QueueSlot
		if err := rows.Scan(&slot.ID, &slot.VacancyID, &slot.HHVacancyID, &slot.Status, &slot.CreatedAt); err != nil {
			return QueueProjection{}, err
		}
		projection.Slots = append(projection.Slots, slot)
	}
	if err := rows.Err(); err != nil {
		return QueueProjection{}, err
	}

	slots := ProjectedSlots(now, nil, len(projection.Slots))
	for i := range slots {
		projection.Slots[i].EarliestAt = slots[i]
	}
	return projection, nil
}
