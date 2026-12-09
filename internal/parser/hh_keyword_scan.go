package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"reflect"
	"time"
)

type hhKeywordScan struct {
	Direction string   `json:"direction"`
	Revision  int64    `json:"revision"`
	Phrases   []string `json:"phrases"`
}

type hhScheduledScan struct {
	hhRSSPayload
	Manual  *bool          `json:"manual"`
	Keyword *hhKeywordScan `json:"hhKeyword"`
}

func hhScanPayload(job Job) (p hhScheduledScan) {
	_ = json.Unmarshal(job.Payload, &p)
	return p
}

func (k *hhKeywordScan) valid() bool {
	if k == nil || k.Revision < 1 || k.Revision > maxSafeInteger ||
		(k.Direction != "root-it-manager" && k.Direction != "root-journalist") {
		return false
	}
	phrases, err := normalizeHHKeywords(k.Phrases)
	return err == nil && len(phrases) > 0 && reflect.DeepEqual(phrases, k.Phrases)
}

func hhKeywordWindow(now time.Time) (*string, *string) {
	from := now.Add(-hhRSSAgeDays * 24 * time.Hour).UTC().Format(time.RFC3339)
	to := now.UTC().Format(time.RFC3339)
	return &from, &to
}

// Schedule the follow-up from the first executed role attempt for this job.
// The follow-up survives a later scan failure; replay cannot move it.
func scheduleHHKeywords(ctx context.Context, tx *sql.Tx, job Job, cursor hhListingCursor, row settingsRow, priority, now int64) error {
	parent := hhScanPayload(job)
	if parent.Manual == nil || *parent.Manual || parent.Keyword != nil ||
		!hhCurrentScanFilter(cursor) || cursor.TitleQuery != nil || apifysettings.HHRSSSourceEmployer(cursor.Operation.SourceURL) == "" {
		return nil
	}
	directions, err := readHHKeywordSelections(row.raw)
	if err != nil {
		return err
	}
	if len(directions["root-it-manager"].Phrases) == 0 && len(directions["root-journalist"].Phrases) == 0 {
		return nil
	}
	var started sql.NullInt64
	if cursor.Profile != "rss" {
		options := cursor.options()
		options.Page = 0
		operation := cursor.Operation
		if cursor.PreviousOperation != nil {
			operation = *cursor.PreviousOperation
		}
		key, err := apifyruns.HHOperationIdentity(operation, "listing:go399:"+job.ID+":0", options)
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT MIN(created_at) FROM apify_runs WHERE generation=? AND operation_key=?", job.Generation, key).Scan(&started); err != nil {
			return ErrSettingsStorage
		}
	}
	if !started.Valid {
		if err := tx.QueryRowContext(ctx, `SELECT MIN(started_at) FROM scheduler_attempts
			WHERE job_id=? AND status IN ('running','completed')`, job.ID).Scan(&started); err != nil || !started.Valid {
			return ErrSettingsStorage
		}
	}
	for _, schedule := range []struct {
		direction string
		delay     time.Duration
	}{
		{"root-it-manager", 6 * time.Hour},
		{"root-journalist", 7 * time.Hour},
	} {
		direction := schedule.direction
		due := started.Int64 + schedule.delay.Milliseconds()
		selection := directions[direction]
		if len(selection.Phrases) == 0 {
			continue
		}
		payload, err := json.Marshal(hhScheduledScan{
			hhRSSPayload: hhRSSPayload{Transport: parent.Transport, SourceRevision: cursor.Operation.SourceRevision, SourceURL: cursor.Operation.SourceURL},
			Manual:       parent.Manual,
			Keyword:      &hhKeywordScan{Direction: direction, Revision: selection.Revision, Phrases: selection.Phrases},
		})
		if err != nil {
			return ErrJobInput
		}
		id, err := stageToken()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_jobs
			(id,generation,dedupe_key,type,company_id,source_id,payload,priority,run_after,max_attempts,created_at,updated_at)
			VALUES(?,?,?,'scan_source',?,'hh',?,?,?,4,?,?) ON DUPLICATE KEY UPDATE id=id`,
			id, job.Generation, stageHash("hh-keywords:"+job.ID+":"+direction), job.CompanyID, string(payload), priority, due, now, now)
		if err != nil {
			return ErrSettingsStorage
		}
	}
	return nil
}

func scheduleHHKeywordsOwned(ctx context.Context, tx *sql.Tx, job Job, cursor hhListingCursor) error {
	parent := hhScanPayload(job)
	if parent.Manual == nil || *parent.Manual || parent.Keyword != nil {
		return nil
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return ErrSettingsStorage
	}
	settings := DefaultSettings()
	if json.Unmarshal(row.raw, &settings) != nil {
		return ErrSettingsStorage
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return err
	}
	return scheduleHHKeywords(ctx, tx, job, cursor, row, settings.Priorities["scan_source"], now)
}

func validateHHKeywordSource(job Job, sourceURL string, sourceRevision int64) error {
	payload := hhScanPayload(job)
	if payload.Keyword == nil {
		return nil
	}
	if !payload.Keyword.valid() || payload.Manual == nil || (*payload.Manual && payload.Transport != "rss") ||
		payload.SourceURL != sourceURL || payload.SourceRevision != sourceRevision {
		return ErrHHListingChanged
	}
	return nil
}

func validateHHKeywordCurrent(ctx context.Context, tx *sql.Tx, keyword *hhKeywordScan) error {
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return ErrSettingsStorage
	}
	settings, err := readHHKeywordSelections(row.raw)
	if err != nil {
		return err
	}
	active := settings[keyword.Direction]
	if active.Revision != keyword.Revision || !reflect.DeepEqual(active.Phrases, keyword.Phrases) {
		return ErrSettingsChanged
	}
	var enabled int
	err = tx.QueryRowContext(ctx, `SELECT c.parsing_enabled FROM vacancy_roles r
		JOIN vacancy_role_classification c ON c.role_id=r.id
		WHERE r.stable_key=? AND r.parent_id IS NULL`, keyword.Direction).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) || err == nil && enabled != 1 {
		return ErrHHRoleFilter
	}
	if err != nil {
		return ErrSettingsStorage
	}
	return nil
}
