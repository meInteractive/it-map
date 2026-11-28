package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"itmap/internal/aiproviders"
	"itmap/internal/apifysettings"
	"itmap/internal/dbretry"
)

type ManualDetailInput struct {
	RequestID   string `json:"requestId"`
	CandidateID *int64 `json:"candidateId"`
	Limit       int    `json:"limit"`
	Action      string `json:"action"`
	Confirmed   bool   `json:"confirmed"`
}

type ManualDetailRepository struct{ DB *sql.DB }

type manualDetailPayload struct {
	BatchID          string  `json:"detailBatchId"`
	NextID           string  `json:"detailNextId,omitempty"`
	RefreshSnapshot  *string `json:"detailRefreshSnapshot,omitempty"`
	InputHash        string  `json:"detailInputHash"`
	FirecrawlVersion int     `json:"firecrawlVersion,omitempty"`
}

type manualDetailItem struct {
	ID     int64  `json:"id"`
	Action string `json:"action"`
	JobID  string `json:"schedulerJobId"`
	NextID string `json:"schedulerNextId,omitempty"`
}

func manualDetailJob(job Job) manualDetailPayload {
	var p manualDetailPayload
	if json.Unmarshal(job.Payload, &p) != nil || !generationPattern.MatchString(p.BatchID) {
		return manualDetailPayload{}
	}
	return p
}

func (r ManualDetailRepository) DetailGeneration(ctx context.Context) (string, error) {
	return (ClassificationDashboardRepository{DB: r.DB}).ClassificationGeneration(ctx)
}

func (r ManualDetailRepository) SubmitDetails(ctx context.Context, expected string, in ManualDetailInput) (ClassificationJobSubmission, error) {
	if !generationPattern.MatchString(in.RequestID) || in.Limit < 1 || in.Limit > 20 ||
		!slices.Contains([]string{"pipeline", "fetch", "llm", "refresh"}, in.Action) ||
		in.Action == "refresh" && (!in.Confirmed || in.CandidateID == nil) ||
		in.CandidateID != nil && (*in.CandidateID < 1 || *in.CandidateID > 9007199254740991) {
		return ClassificationJobSubmission{}, ErrJobInput
	}
	if r.DB == nil {
		return ClassificationJobSubmission{}, ErrSettingsStorage
	}
	return dbretry.Run(ctx, func() (ClassificationJobSubmission, error) {
		return r.submitDetails(ctx, expected, in)
	})
}

func (r ManualDetailRepository) submitDetails(ctx context.Context, expected string, in ManualDetailInput) (ClassificationJobSubmission, error) {
	result := ClassificationJobSubmission{JobIDs: []string{}, Execution: "worker"}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	generation, err := lockClassificationGeneration(ctx, tx)
	if err != nil {
		return result, err
	}
	if generation != expected {
		return result, ErrSettingsGeneration
	}
	key := stageHash("go:manual-details:" + in.RequestID)
	intent, err := canonicalHash(in)
	if err != nil {
		return result, err
	}
	var batch, storedIntent string
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT id,reason,items_json FROM vacancy_detail_jobs WHERE generation=? AND request_key=? FOR UPDATE", generation, key).Scan(&batch, &storedIntent, &raw)
	if err == nil {
		var items []manualDetailItem
		if storedIntent != intent || json.Unmarshal(raw, &items) != nil {
			return result, ErrCandidateChanged
		}
		result.JobIDs, result.Queued = []string{batch}, len(items)
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	settings, err := readManualDetailSettings(ctx, tx)
	if err != nil {
		return result, err
	}
	if !settings.Enabled || settings.OwnerName == "" {
		return result, &SettingsError{Message: "Включите планировщик для ручной обработки текста."}
	}
	candidates, err := selectManualDetails(ctx, tx, generation, in, settings)
	if err != nil {
		return result, err
	}
	batch, err = stageToken()
	if err != nil {
		return result, err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return result, err
	}
	items := []manualDetailItem{}
	for _, job := range candidates {
		item, err := enqueueManualDetail(ctx, tx, job, batch, in.Action, settings, now)
		if err != nil {
			return result, err
		}
		if item != nil {
			items = append(items, *item)
		}
		if len(items) == in.Limit {
			break
		}
	}
	if len(items) == 0 {
		if in.CandidateID != nil {
			reason := "У кандидата нет доступных этапов для выбранного действия либо он уже в очереди."
			result.Reason = &reason
		}
		return result, nil
	}
	raw, err = json.Marshal(items)
	if err != nil {
		return result, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO vacancy_detail_jobs(id,generation,request_key,items_json,state,created_at,updated_at,reason)
		VALUES(?,?,?,?,'queued',?,?,?)`, batch, generation, key, string(raw), now, now, intent)
	if err != nil {
		return result, err
	}
	result.JobIDs, result.Queued = []string{batch}, len(items)
	return result, tx.Commit()
}

func readManualDetailSettings(ctx context.Context, tx *sql.Tx) (Settings, error) {
	var settings Settings
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return settings, err
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return settings, err
	}
	err = json.Unmarshal(view.PublicJSON(), &settings)
	return settings, err
}

func selectManualDetails(ctx context.Context, tx *sql.Tx, generation string, in ManualDetailInput, settings Settings) ([]Job, error) {
	view, _, err := readVerifiedHHLineage(ctx, tx, generation)
	if err != nil {
		return nil, err
	}
	query := `SELECT c.id,c.company_id,c.source_id FROM vacancy_candidates c WHERE c.main_vacancy_id IS NULL
	AND c.company_id IS NOT NULL AND c.agency_id IS NULL AND c.source_id IN ('hh','companySite','getmatch')
	AND EXISTS(SELECT 1 FROM vacancy_roles r JOIN vacancy_role_classification p ON p.role_id=r.id AND p.parsing_enabled=1
		WHERE r.parent_id IS NULL AND ` + activeClassificationPromptSQL + ` AND 'match'=(SELECT d.decision FROM vacancy_classifications d
		WHERE d.candidate_id=c.id AND d.root_role_id=r.id AND d.title_revision=c.title_revision AND d.title_hash=c.title_hash
		AND d.prompt_version=SHA2(p.markdown,256) AND d.model_key=? ORDER BY d.id DESC LIMIT 1))
	AND NOT EXISTS(SELECT 1 FROM scheduler_jobs j WHERE j.generation=? AND j.candidate_id=c.id AND j.type IN ('fetch_full_text','extract_vacancy')
		AND (j.status IN ('pending','running') OR EXISTS(SELECT 1 FROM scheduler_attempts a WHERE a.job_id=j.id AND a.reserved_usd>0 AND a.cost_usd IS NULL)
		OR EXISTS(SELECT 1 FROM firecrawl_usage_events f WHERE f.id=` + detailFirecrawlEventID + ` AND f.outcome IN ('reserved','uncertain'))))`
	args := []any{aiproviders.JEVModelID, generation}
	if in.CandidateID != nil {
		query += " AND c.id=?"
		args = append(args, *in.CandidateID)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY c.id LIMIT 200", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var id, company int64
		var source string
		if err := rows.Scan(&id, &company, &source); err != nil {
			return nil, err
		}
		if !slices.Contains(settings.SourceIDs, source) || source == "hh" && !view[hhCandidateKey{company, id}] {
			continue
		}
		jobs = append(jobs, Job{Generation: generation, CompanyID: &company, CandidateID: &id, SourceID: &source})
	}
	return jobs, rows.Err()
}

func enqueueManualDetail(ctx context.Context, tx *sql.Tx, job Job, batch, action string, settings Settings, now int64) (*manualDetailItem, error) {
	job.Type = "classify_title"
	snapshot, err := (TitleStageStore{Owner: settings.OwnerName}).read(ctx, tx, job)
	if errors.Is(err, ErrCandidateChanged) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	hash, err := manualClassificationInputHash(snapshot)
	if err != nil {
		return nil, err
	}
	payload := manualDetailPayload{BatchID: batch, InputHash: hash}
	job.Type = "fetch_full_text"
	var cached bool
	var lastSnapshot string
	if *job.SourceID == "hh" {
		executor := HHFullTextExecutor{Owner: settings.OwnerName, Settings: apifysettings.Repository{}}
		plan, err := executor.readHHFullTextPlan(ctx, tx, job)
		if errors.Is(err, ErrCandidateChanged) || errors.Is(err, apifysettings.ErrDisabled) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		cached, lastSnapshot = plan.Cached != nil, plan.LastSnapshotID
	} else {
		payload.FirecrawlVersion = 1
		plan, err := (firecrawlFullTextExecutor{owner: settings.OwnerName}).read(ctx, tx, job)
		if errors.Is(err, ErrCandidateChanged) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		cached, lastSnapshot = plan.Cached, plan.SnapshotID
	}
	if action == "refresh" {
		payload.RefreshSnapshot = &lastSnapshot
	}
	if action == "llm" && !cached || action == "fetch" && cached {
		return nil, nil
	}
	if cached && action != "refresh" {
		job.Type = "extract_vacancy"
		x, err := (ExtractionStageStore{Owner: settings.OwnerName}).read(ctx, tx, job)
		if errors.Is(err, ErrCandidateChanged) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		existing, err := readExtractionCache(ctx, tx, x)
		if err != nil || existing != nil {
			return nil, err
		}
	}
	if job.Type == "fetch_full_text" && action != "fetch" {
		payload.NextID, err = stageToken()
		if err != nil {
			return nil, err
		}
	}
	job.ID, err = stageToken()
	if err != nil {
		return nil, err
	}
	if err := insertManualDetailJob(ctx, tx, job, payload, settings, now); err != nil {
		return nil, err
	}
	return &manualDetailItem{ID: *job.CandidateID, Action: action, JobID: job.ID, NextID: payload.NextID}, nil
}

func insertManualDetailJob(ctx context.Context, tx *sql.Tx, job Job, payload manualDetailPayload, settings Settings, now int64) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	key := stageHash(fmt.Sprintf("manual-details:%s:%s:%d", payload.BatchID, job.Type, *job.CandidateID))
	_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,candidate_id,source_id,payload,priority,run_after,created_at,updated_at)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE id=id`, job.ID, job.Generation, key, job.Type, job.CompanyID, job.CandidateID, job.SourceID, string(raw), settings.Priorities[job.Type], now, now, now)
	return err
}

func handoffManualDetail(ctx context.Context, tx *sql.Tx, job Job, payload manualDetailPayload) error {
	if job.Type != "fetch_full_text" || payload.NextID == "" {
		return nil
	}
	if !generationPattern.MatchString(payload.NextID) {
		return ErrJobInput
	}
	settings, err := readManualDetailSettings(ctx, tx)
	if err != nil {
		return err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return err
	}
	job.Type, job.ID = "extract_vacancy", payload.NextID
	payload.NextID, payload.RefreshSnapshot = "", nil
	return insertManualDetailJob(ctx, tx, job, payload, settings, now)
}

func (r ManualDetailRepository) ResumeDetails(ctx context.Context, expected, id string) error {
	if r.DB == nil {
		return ErrSettingsStorage
	}
	if !generationPattern.MatchString(id) {
		return ErrJobInput
	}
	_, err := dbretry.Run(ctx, func() (struct{}, error) {
		tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return struct{}{}, err
		}
		defer tx.Rollback()
		generation, err := lockClassificationGeneration(ctx, tx)
		if err != nil {
			return struct{}{}, err
		}
		if generation != expected {
			return struct{}{}, ErrSettingsGeneration
		}
		var raw []byte
		err = tx.QueryRowContext(ctx, "SELECT items_json FROM vacancy_detail_jobs WHERE id=? AND generation=? FOR UPDATE", id, generation).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return struct{}{}, ErrDetailMissing
		}
		if err != nil {
			return struct{}{}, err
		}
		var items []manualDetailItem
		if json.Unmarshal(raw, &items) != nil || len(items) == 0 || items[0].JobID == "" {
			return struct{}{}, ErrClassificationResumeBlocked
		}
		now, err := runClock(ctx, tx)
		if err != nil {
			return struct{}{}, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE scheduler_jobs j SET status='pending',attempts=0,run_after=?,last_error='',reason_code='',completed_at=NULL,updated_at=?
			WHERE j.generation=? AND j.type IN ('fetch_full_text','extract_vacancy')
			AND JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.detailBatchId'))=? AND `+retryableDetailJob, now, now, generation, id)
		if err != nil {
			return struct{}{}, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, err
		}
		if n == 0 {
			return struct{}{}, ErrClassificationResumeBlocked
		}
		return struct{}{}, tx.Commit()
	})
	return err
}
