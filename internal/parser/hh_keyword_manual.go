package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"itmap/internal/apifysettings"
)

type HHKeywordRunInput struct {
	Generation string `json:"generation"`
	RequestID  string `json:"requestId"`
	Direction  string `json:"direction"`
	Revision   int64  `json:"revision"`
	CompanyID  int64  `json:"companyId"`
}

type HHKeywordRunResult struct {
	JobID string `json:"jobId"`
}

func (r SettingsRepository) QueueHHKeywordRun(ctx context.Context, input HHKeywordRunInput) (HHKeywordRunResult, error) {
	var result HHKeywordRunResult
	if !generationPattern.MatchString(input.Generation) || !generationPattern.MatchString(input.RequestID) ||
		input.CompanyID < 1 || input.CompanyID > maxSafeInteger || input.Revision < 1 || input.Revision > maxSafeInteger ||
		(input.Direction != "root-it-manager" && input.Direction != "root-journalist") {
		return result, ErrSettingsInput
	}
	if r.DB == nil {
		return result, ErrSettingsStorage
	}
	tx, err := (RunRepository{DB: r.DB, Generation: input.Generation}).lockGeneration(ctx)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()

	key := stageHash("hh-keyword-manual:" + input.RequestID)
	var previousCompany int64
	var previousPayload json.RawMessage
	err = tx.QueryRowContext(ctx, `SELECT id,company_id,payload FROM scheduler_jobs
		WHERE generation=? AND dedupe_key=? FOR UPDATE`, input.Generation, key).
		Scan(&result.JobID, &previousCompany, &previousPayload)
	if err == nil {
		match := hhScanPayload(Job{Payload: previousPayload}).Keyword
		if previousCompany != input.CompanyID || match == nil || match.Direction != input.Direction || match.Revision != input.Revision {
			return HHKeywordRunResult{}, ErrRunBusy
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, ErrSettingsStorage
	}

	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return result, err
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return result, err
	}
	settings := DefaultSettings()
	if json.Unmarshal(view.PublicJSON(), &settings) != nil {
		return result, ErrSettingsStorage
	}
	selections, err := readHHKeywordSelections(row.raw)
	if err != nil {
		return result, err
	}
	saved := selections[input.Direction]
	keyword := &hhKeywordScan{Direction: input.Direction, Revision: saved.Revision, Phrases: saved.Phrases}
	if saved.Revision != input.Revision || !keyword.valid() {
		return result, ErrSettingsChanged
	}

	repository := apifysettings.NewRepository(r.DB, "")
	source, err := repository.ReadHHSourceTx(ctx, tx, input.CompanyID)
	if errors.Is(err, apifysettings.ErrSourceMissing) {
		return result, ErrHHListingChanged
	}
	if err != nil {
		return result, err
	}
	if !source.Enabled || !source.UsesRSS() {
		return result, ErrHHListingChanged
	}

	manual, hh := true, "hh"
	payload, err := json.Marshal(hhScheduledScan{
		hhRSSPayload: hhRSSPayload{Transport: "rss", SourceRevision: source.Revision, SourceURL: source.URL},
		Manual:       &manual, Keyword: keyword,
	})
	if err != nil {
		return result, ErrSettingsInput
	}
	job := Job{Generation: input.Generation, Type: "scan_source", CompanyID: &input.CompanyID, SourceID: &hh, Payload: payload}
	operation := apifysettings.OperationVersion{
		Generation: input.Generation, CompanyID: input.CompanyID, SourceURL: source.URL, SourceRevision: source.Revision,
	}
	executor := HHListingExecutor{Settings: repository, Owner: settings.OwnerName}
	if _, _, _, err = executor.hhRSSScope(ctx, tx, job, operation); err != nil {
		return result, err
	}
	var busy bool
	if tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scheduler_jobs WHERE generation=? AND company_id=?
		AND source_id='hh' AND type='scan_source' AND status IN ('pending','running'))`, input.Generation, input.CompanyID).Scan(&busy) != nil {
		return result, ErrSettingsStorage
	}
	if busy {
		return result, ErrRunBusy
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return result, ErrSettingsStorage
	}
	id, err := stageToken()
	if err != nil {
		return result, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduler_jobs
		(id,generation,dedupe_key,type,company_id,source_id,payload,priority,run_after,max_attempts,created_at,updated_at)
		VALUES(?,?,?,'scan_source',?,'hh',?,?,?,4,?,?)`, id, input.Generation, key, input.CompanyID, string(payload),
		settings.Priorities["scan_source"], now, now, now); err != nil || tx.Commit() != nil {
		return result, ErrSettingsStorage
	}
	return HHKeywordRunResult{JobID: id}, nil
}
