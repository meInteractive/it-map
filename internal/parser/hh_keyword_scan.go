package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	Direction string         `json:"hhDirection,omitempty"`
	Manual    *bool          `json:"manual"`
	Keyword   *hhKeywordScan `json:"hhKeyword"`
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

func validateHHKeywordSource(job Job, sourceURL string, sourceRevision int64) error {
	payload := hhScanPayload(job)
	if payload.Direction != "" && (payload.SourceURL != sourceURL || payload.SourceRevision != sourceRevision ||
		(payload.Direction != "root-it-manager" && payload.Direction != "root-journalist") ||
		(payload.Keyword != nil && payload.Keyword.Direction != payload.Direction)) {
		return ErrHHListingChanged
	}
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
