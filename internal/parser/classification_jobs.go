package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"itmap/internal/aiproviders"
	"itmap/internal/dbretry"
)

type ClassificationJobInput struct {
	RequestID   string `json:"requestId"`
	CandidateID *int64 `json:"candidateId"`
	CompanyID   *int64 `json:"companyId"`
	AgencyID    *int64 `json:"agencyId"`
	SourceID    string `json:"sourceId"`
	Limit       int    `json:"limit"`
	Force       bool   `json:"force"`
	Confirmed   bool   `json:"confirmed"`
}

type ClassificationJobSubmission struct {
	JobIDs    []string `json:"jobIds"`
	Queued    int      `json:"queued"`
	Reused    int      `json:"reused"`
	Reason    *string  `json:"reason"`
	Execution string   `json:"execution"`
}

type manualClassificationPayload struct {
	BatchID          string `json:"classificationBatchId"`
	InputHash        string `json:"classificationInputHash"`
	ForceThroughID   *int64 `json:"classificationForceThroughId,omitempty"`
	FirecrawlVersion int    `json:"firecrawlVersion,omitempty"`
}

type classificationQueueItem struct {
	ID    int64  `json:"id"`
	JobID string `json:"schedulerJobId"`
}

func (input ClassificationJobInput) validate() error {
	if !generationPattern.MatchString(input.RequestID) || input.Limit < 1 || input.Limit > 50 ||
		input.Force && !input.Confirmed || input.CompanyID != nil && input.AgencyID != nil ||
		input.SourceID != "" && !slices.Contains([]string{"hh", "companySite", "getmatch"}, input.SourceID) {
		return ErrJobInput
	}
	for _, id := range []*int64{input.CandidateID, input.CompanyID, input.AgencyID} {
		if id != nil && (*id < 1 || *id > 9007199254740991) {
			return ErrJobInput
		}
	}
	return nil
}

func (r ClassificationDashboardRepository) ClassificationGeneration(ctx context.Context) (string, error) {
	if r.DB == nil {
		return "", ErrSettingsStorage
	}
	var generation string
	err := r.DB.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&generation)
	return generation, err
}

func (r ClassificationDashboardRepository) SubmitClassification(ctx context.Context, expected string, input ClassificationJobInput) (ClassificationJobSubmission, error) {
	if err := input.validate(); err != nil {
		return ClassificationJobSubmission{}, err
	}
	if r.DB == nil {
		return ClassificationJobSubmission{}, ErrSettingsStorage
	}
	return dbretry.Run(ctx, func() (ClassificationJobSubmission, error) {
		return r.submitClassification(ctx, expected, input)
	})
}

func lockClassificationGeneration(ctx context.Context, tx *sql.Tx) (string, error) {
	var generation string
	err := tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1 FOR UPDATE").Scan(&generation)
	return generation, err
}

func (r ClassificationDashboardRepository) submitClassification(ctx context.Context, expected string, input ClassificationJobInput) (ClassificationJobSubmission, error) {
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
	key := stageHash("go:manual-classification:" + input.RequestID)
	intent, err := canonicalHash(input)
	if err != nil {
		return result, err
	}
	var batchID, priorIntent string
	var priorItems []byte
	err = tx.QueryRowContext(ctx, "SELECT id,reason,items_json FROM vacancy_classification_jobs WHERE generation=? AND request_key=? FOR UPDATE", generation, key).Scan(&batchID, &priorIntent, &priorItems)
	if err == nil {
		var items []classificationQueueItem
		if priorIntent != intent || json.Unmarshal(priorItems, &items) != nil {
			return result, ErrCandidateChanged
		}
		result.Queued = len(items)
		result.JobIDs = append(result.JobIDs, batchID)
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	settingsRow, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return result, err
	}
	view, err := settingsView(ctx, tx, settingsRow)
	if err != nil {
		return result, err
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil {
		return result, ErrSettingsStorage
	}
	if !settings.Enabled || settings.OwnerName == "" {
		return result, &SettingsError{Message: "Включите планировщик, чтобы очередь классификации могла принять задания."}
	}
	_, active, err := readManualTitleRoles(ctx, tx)
	if err != nil {
		return result, err
	}
	if len(active) == 0 {
		reason := "Нет активных корневых ролей с промтом."
		result.Reason = &reason
		return result, nil
	}
	candidates, err := readClassificationSelection(ctx, tx, generation, input, settings)
	if err != nil {
		return result, err
	}
	batchID, err = stageToken()
	if err != nil {
		return result, err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return result, err
	}
	var forceThrough *int64
	if input.Force {
		var latest int64
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id),0) FROM vacancy_classifications").Scan(&latest); err != nil {
			return result, err
		}
		forceThrough = &latest
	}
	store := TitleStageStore{Owner: settings.OwnerName}
	items := []classificationQueueItem{}
	for _, job := range candidates {
		snapshot, err := store.read(ctx, tx, job)
		if errors.Is(err, ErrCandidateChanged) {
			continue
		}
		if err != nil {
			return result, err
		}
		hash, err := manualClassificationInputHash(snapshot)
		if err != nil {
			return result, err
		}
		payload := manualClassificationPayload{BatchID: batchID, InputHash: hash, ForceThroughID: forceThrough}
		if isFirecrawlSource(*job.SourceID) {
			payload.FirecrawlVersion = 1
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return result, err
		}
		jobID, err := stageToken()
		if err != nil {
			return result, err
		}
		key := stageHash(fmt.Sprintf("manual-title:%s:%d", batchID, *job.CandidateID))
		if _, err = tx.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,agency_id,candidate_id,source_id,payload,priority,run_after,max_attempts,created_at,updated_at)
			VALUES(?,?,?,'classify_title',?,?,?,?,?,?,?,4,?,?)`, jobID, generation, key, job.CompanyID, job.AgencyID, job.CandidateID, job.SourceID, string(raw), settings.Priorities["classify_title"], now, now, now); err != nil {
			return result, err
		}
		items = append(items, classificationQueueItem{ID: *job.CandidateID, JobID: jobID})
		if len(items) == input.Limit {
			break
		}
	}
	if len(items) == 0 {
		reason := "В выбранной области нет ожидающих кандидатов, доступных Go-воркеру."
		result.Reason = &reason
		return result, nil
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO vacancy_classification_jobs(id,generation,request_key,items_json,state,created_at,updated_at,reason)
		VALUES(?,?,?,?,'queued',?,?,?)`, batchID, generation, key, string(raw), now, now, intent); err != nil {
		return result, err
	}
	result.JobIDs = append(result.JobIDs, batchID)
	result.Queued = len(items)
	return result, tx.Commit()
}

func manualClassificationInputHash(snapshot titleSnapshot) (string, error) {
	roles := make([]any, 0, len(snapshot.Roles))
	for _, r := range snapshot.Roles {
		roles = append(roles, []any{r.Role.RoleID, r.Role.Revision, r.Hash})
	}
	return canonicalHash([]any{snapshot.CandidateID, snapshot.Hash, snapshot.Revision, roles})
}

func readClassificationSelection(ctx context.Context, tx *sql.Tx, generation string, input ClassificationJobInput, settings Settings) ([]Job, error) {
	query := `SELECT c.id,c.company_id,c.agency_id,c.source_id FROM vacancy_candidates c WHERE c.main_vacancy_id IS NULL
		AND c.source_id IN ('hh','companySite','getmatch') AND (c.company_id IS NULL)<>(c.agency_id IS NULL)
		AND NOT EXISTS(SELECT 1 FROM scheduler_jobs j WHERE j.generation=? AND j.candidate_id=c.id AND j.type='classify_title' AND
			(j.status IN ('pending','running') OR EXISTS(SELECT 1 FROM scheduler_attempts a WHERE a.job_id=j.id AND a.reserved_usd>0 AND a.cost_usd IS NULL)))`
	args := []any{generation}
	if !settings.AgenciesEnabled {
		query += " AND c.agency_id IS NULL"
	}
	for _, field := range []struct {
		name string
		id   *int64
	}{{"id", input.CandidateID}, {"company_id", input.CompanyID}, {"agency_id", input.AgencyID}} {
		if field.id != nil {
			query += " AND c." + field.name + "=?"
			args = append(args, *field.id)
		}
	}
	if input.SourceID != "" {
		query += " AND c.source_id=?"
		args = append(args, input.SourceID)
	}
	if !input.Force {
		query += ` AND EXISTS(SELECT 1 FROM vacancy_roles r JOIN vacancy_role_classification p ON p.role_id=r.id
			WHERE r.parent_id IS NULL AND p.parsing_enabled=1 AND ` + activeClassificationPromptSQL + `
			AND NOT EXISTS(SELECT 1 FROM vacancy_classifications d WHERE d.candidate_id=c.id AND d.root_role_id=r.id
				AND d.title_revision=c.title_revision AND d.title_hash=c.title_hash AND d.prompt_version=SHA2(p.markdown,256)
				AND d.model_key=? AND d.decision IN ('match','reject')))`
		args = append(args, aiproviders.JEVModelID)
	}
	var verified map[hhCandidateKey]bool
	if input.SourceID == "" || input.SourceID == "hh" {
		var err error
		verified, _, err = readVerifiedHHLineage(ctx, tx, generation)
		if err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY c.id LIMIT 500", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var id int64
		var company, agency sql.NullInt64
		var source string
		if err := rows.Scan(&id, &company, &agency, &source); err != nil {
			return nil, err
		}
		if !slices.Contains(settings.SourceIDs, source) || source == "hh" && (!company.Valid || !verified[hhCandidateKey{company.Int64, id}]) {
			continue
		}
		jobs = append(jobs, Job{Type: "classify_title", Generation: generation, CompanyID: nullableInt(company), AgencyID: nullableInt(agency), CandidateID: &id, SourceID: &source})
	}
	return jobs, rows.Err()
}

func readManualClassificationPayload(job Job) manualClassificationPayload {
	var payload manualClassificationPayload
	if json.Unmarshal(job.Payload, &payload) != nil || !generationPattern.MatchString(payload.BatchID) || len(strings.TrimSpace(payload.InputHash)) != 64 {
		return manualClassificationPayload{}
	}
	return payload
}

var ErrClassificationResumeBlocked = errors.New("classification batch cannot be safely resumed")

const retryableClassificationJob = `j.status='failed'
	AND j.reason_code NOT IN ('money_uncertain','historical_ai_unknown')
	AND NOT EXISTS (SELECT 1 FROM scheduler_attempts a WHERE a.job_id=j.id
		AND (a.status='running' OR (a.reserved_usd>0 AND a.cost_usd IS NULL)))`

func (r ClassificationDashboardRepository) ResumeClassification(ctx context.Context, expected, id string) error {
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
		err = tx.QueryRowContext(ctx, "SELECT items_json FROM vacancy_classification_jobs WHERE id=? AND generation=? FOR UPDATE", id, generation).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return struct{}{}, ErrClassificationJobMissing
		}
		if err != nil {
			return struct{}{}, err
		}
		var items []classificationQueueItem
		if json.Unmarshal(raw, &items) != nil || len(items) < 1 || items[0].JobID == "" {
			return struct{}{}, ErrClassificationResumeBlocked
		}
		now, err := runClock(ctx, tx)
		if err != nil {
			return struct{}{}, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE scheduler_jobs j
			JOIN JSON_TABLE(?,'$[*]' COLUMNS(job_id VARCHAR(36) PATH '$.schedulerJobId')) selection ON BINARY selection.job_id=BINARY j.id
			SET j.status='pending',j.attempts=0,j.run_after=?,j.last_error='',j.reason_code='',j.completed_at=NULL,j.updated_at=?
			WHERE j.generation=? AND j.type='classify_title'
			AND JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.classificationBatchId'))=? AND `+retryableClassificationJob, string(raw), now, now, generation, id)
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

func (b *ClassificationBatch) readSchedulerJobs(ctx context.Context, tx *sql.Tx) error {
	if len(b.Items) == 0 || b.Items[0].schedulerJobID == "" {
		return nil
	}
	items := make(map[string]*ClassificationBatchItem, len(b.Items))
	ids := make([]string, 0, len(b.Items))
	for i := range b.Items {
		item := &b.Items[i]
		items[item.schedulerJobID] = item
		ids = append(ids, item.schedulerJobID)
		item.Outcome = "error"
		item.Error = json.RawMessage(`{"message":"Задание больше недоступно."}`)
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `WITH selected AS (
		SELECT j.* FROM JSON_TABLE(?,'$[*]' COLUMNS(job_id VARCHAR(36) PATH '$')) i
		JOIN scheduler_jobs j ON BINARY j.id=BINARY i.job_id
		JOIN app_runtime_generation g ON g.id=1 AND g.generation=j.generation
		WHERE j.type='classify_title' AND JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.classificationBatchId'))=?
	), totals AS (
		SELECT a.job_id, COALESCE(SUM(a.cost_usd),0) AS cost,
		SUM(a.reserved_usd>0 OR a.cost_usd>0) AS requests,
		SUM(a.reserved_usd>0 AND a.cost_usd IS NULL) AS unknown_cost,
		SUM(COALESCE(JSON_UNQUOTE(JSON_EXTRACT(a.result_json,'$.reused'))='true',0)) AS reused,
		SUM(GREATEST(0,COALESCE(a.finished_at,a.started_at)-a.started_at)) AS duration
		FROM scheduler_attempts a JOIN selected j ON a.job_id=j.id GROUP BY a.job_id
	)
	SELECT j.id,j.status,j.reason_code,j.attempts,j.updated_at,(`+retryableClassificationJob+`),
	COALESCE(t.cost,0),COALESCE(t.requests,0),COALESCE(t.unknown_cost,0),COALESCE(t.reused,0),COALESCE(t.duration,0),
	EXISTS(SELECT 1 FROM vacancy_candidates c JOIN vacancy_roles r ON r.parent_id IS NULL
		JOIN vacancy_role_classification p ON p.role_id=r.id AND p.parsing_enabled=1
		WHERE c.id=j.candidate_id AND 'match'=(SELECT d.decision FROM vacancy_classifications d
		WHERE d.candidate_id=c.id AND d.root_role_id=r.id AND d.title_hash=c.title_hash
		AND d.title_revision=c.title_revision AND d.prompt_version=SHA2(p.markdown,256) AND d.model_key=?
		ORDER BY d.id DESC LIMIT 1))
	FROM selected j LEFT JOIN totals t ON t.job_id=j.id`, string(data), b.ID, aiproviders.JEVModelID)
	if err != nil {
		return err
	}
	defer rows.Close()
	b.State, b.Reason = "queued", ""
	var active, pending int
	for rows.Next() {
		var id, state, code string
		var attempts, requests, reused, unknown int
		var updated, duration int64
		var cost float64
		var matched, retryable bool
		if err := rows.Scan(&id, &state, &code, &attempts, &updated, &retryable, &cost, &requests, &unknown, &reused, &duration, &matched); err != nil {
			return err
		}
		item := items[id]
		item.Attempts, item.Error = attempts, nil
		b.CanResume = b.CanResume || retryable
		switch state {
		case "completed":
			status := "rejected"
			b.Completed++
			if matched {
				status = "accepted"
				b.Accepted++
			} else {
				b.Rejected++
			}
			item.Status, item.Outcome = &status, "complete"
		case "running":
			item.Outcome = "running"
			active++
		case "pending":
			item.Outcome = "queued"
			pending++
			if code == "budget" {
				b.Reason = "Очередь ожидает доступного бюджета."
			}
		default:
			item.Outcome = "error"
			message := "Не удалось завершить классификацию."
			if unknown > 0 || code == "money_uncertain" {
				message = "Стоимость или исход запроса неизвестны. Повтор заблокирован."
			}
			item.Error, _ = json.Marshal(map[string]string{"code": code, "message": message})
		}
		b.CostUSD += cost
		b.Requests += requests
		b.UnknownCostRequests += unknown
		b.Reused += reused
		b.DurationMS += duration
		if updated > b.UpdatedAt.UnixMilli() {
			b.UpdatedAt = time.UnixMilli(updated).UTC()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range b.Items {
		if item.Outcome == "error" {
			b.Errors++
		}
	}
	b.Remaining = b.Selected - b.Completed
	switch {
	case active > 0:
		b.State = "running"
	case pending > 0:
		b.State = "queued"
	case b.Errors > 0:
		b.State = "paused"
	default:
		b.State = "completed"
	}
	return nil
}
