package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"itmap/internal/apifysettings"
)

// scheduleHH добавляет источники из каталога в выбранной области.
// Блокировки поколения и run не выпускаются до записи заданий.
func scheduleHH(ctx context.Context, runs RunRepository, settingsRepo apifysettings.Repository, runID, owner string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := runs.lockGeneration(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now, err := activeRun(ctx, tx, runs.Generation, runID)
	if err != nil {
		return err
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return ErrSettingsStorage
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return ErrSettingsStorage
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil || !settings.Enabled || settings.OwnerName != owner {
		return ErrSettingsChanged
	}
	if !slices.Contains(settings.SourceIDs, "hh") || !vacancySearchOpen(now) {
		return nil
	}
	if err := queueHHStreams(ctx, tx, runs.Generation, settingsRepo, settings, row, now); err != nil {
		return err
	}
	if _, err := activeRun(ctx, tx, runs.Generation, runID); err != nil {
		return err
	}
	return tx.Commit()
}

// completeScheduledHH сохраняет срок следующего сканирования в одной транзакции с receipt.
func completeScheduledHH(ctx context.Context, tx *sql.Tx, job Job, owner string, code string) error {
	if job.CompanyID == nil {
		return ErrJobInput
	}
	cursor, exists, err := readHHListingCursor(ctx, tx, "go399:"+job.ID, owner, job)
	if err != nil {
		return err
	}
	if !exists || !cursor.Done {
		return ErrHHListingChanged
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return ErrSettingsStorage
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return ErrSettingsStorage
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil || !settings.Enabled || settings.OwnerName != owner {
		return ErrSettingsChanged
	}
	if settings.IntervalDays != 1 && settings.IntervalDays != 3 && settings.IntervalDays != 7 {
		return ErrSettingsStorage
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return ErrSettingsStorage
	}
	if cursor.Keyword != nil || hhScanPayload(job).Direction == "root-journalist" {
		return nil
	}

	result, message := "success", ""
	if code != "" {
		result, message = "partial", "Полнота списка не подтверждена."
	}
	successAt := time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z")
	next := now + int64(settings.IntervalDays)*86400000
	if p := hhScanPayload(job); p.Direction != "" {
		next = now + hhSearchInterval(p.Transport, p.Direction, false).Milliseconds()
	}
	update, err := tx.ExecContext(ctx, `UPDATE vacancy_source_parsing SET next_run_at=?,last_attempt_at=?,last_result=?,last_error=?,last_success_at=CASE WHEN ?='success' THEN ? ELSE last_success_at END,interval_days=? WHERE company_id=? AND source_id='hh' AND enabled=1 AND revision=? AND source_url=?`, next, now, result, message, result, successAt, settings.IntervalDays, job.CompanyID, cursor.Operation.SourceRevision, cursor.Operation.SourceURL)
	if err != nil {
		return ErrSettingsStorage
	}
	changed, err := update.RowsAffected()
	if err != nil {
		return ErrSettingsStorage
	}
	if changed != 1 {
		return ErrHHListingChanged
	}
	return nil
}
