package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"itmap/internal/dbretry"
)

type ManualImportRepository struct{ DB *sql.DB }

type ManualImportPreviewInput struct {
	CandidateIDs []int64                     `json:"candidateIds"`
	Resolutions  map[string]ImportResolution `json:"resolutions"`
	RequestID    string                      `json:"requestId"`
}

type ManualImportPreview struct {
	Batch   CandidateImportBatch `json:"batch"`
	Plans   []ManualImportPlan   `json:"plans"`
	Summary map[string]int       `json:"summary"`
}

type manualImportItem struct {
	ID          int64                   `json:"id"`
	Resolution  ImportResolution        `json:"resolution"`
	Hash        string                  `json:"reviewHash"`
	OperationID string                  `json:"operationId"`
	Outcome     string                  `json:"outcome"`
	Action      string                  `json:"action"`
	Reason      string                  `json:"reason,omitempty"`
	Code        string                  `json:"code,omitempty"`
	Result      *manualImportItemResult `json:"result,omitempty"`
}

type manualImportItemResult struct {
	Action    string `json:"action"`
	VacancyID int64  `json:"vacancyId"`
}

var ErrManualImportMissing = errors.New("manual import batch not found")
var ErrManualImportConfirmation = errors.New("manual import batch needs confirmation")

func (r ManualImportRepository) Generation(ctx context.Context) (string, error) {
	return (ClassificationDashboardRepository{DB: r.DB}).ClassificationGeneration(ctx)
}

func validateManualImportPreview(in ManualImportPreviewInput) ([]int64, error) {
	if len(in.CandidateIDs) < 1 || len(in.CandidateIDs) > 20 || !generationPattern.MatchString(in.RequestID) {
		return nil, ErrJobInput
	}
	seen := map[int64]bool{}
	ids := []int64{}
	for _, id := range in.CandidateIDs {
		if id < 1 || id > 9007199254740991 {
			return nil, ErrJobInput
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	for key, res := range in.Resolutions {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || !seen[id] || strconv.FormatInt(id, 10) != key ||
			res.ExistingVacancyID != nil && (*res.ExistingVacancyID < 1 || *res.ExistingVacancyID > 9007199254740991 || res.CreateNew) {
			return nil, ErrJobInput
		}
	}
	return ids, nil
}

func (r ManualImportRepository) Preview(ctx context.Context, expected string, in ManualImportPreviewInput) (ManualImportPreview, error) {
	ids, err := validateManualImportPreview(in)
	if err != nil {
		return ManualImportPreview{}, err
	}
	if r.DB == nil {
		return ManualImportPreview{}, ErrSettingsStorage
	}
	return dbretry.Run(ctx, func() (ManualImportPreview, error) { return r.preview(ctx, expected, in, ids) })
}

func (r ManualImportRepository) preview(ctx context.Context, expected string, in ManualImportPreviewInput, ids []int64) (ManualImportPreview, error) {
	out := ManualImportPreview{Plans: []ManualImportPlan{}, Summary: map[string]int{"create": 0, "update": 0, "unchanged": 0, "possible_duplicate": 0, "blocked": 0}}
	tx, generation, err := r.begin(ctx, expected)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	settings, err := readManualDetailSettings(ctx, tx)
	if err != nil {
		return out, err
	}
	items := []manualImportItem{}
	fingerprints := []string{}
	for _, id := range ids {
		res := in.Resolutions[strconv.FormatInt(id, 10)]
		p, err := prepareManualImport(ctx, tx, generation, id, settings, res)
		plan := p.plan
		item := manualImportItem{ID: id, Resolution: res, Hash: p.fingerprint, Outcome: "pending"}
		if err != nil {
			plan.Status = "blocked"
			plan.Code, plan.Reason = manualImportError(err)
			if plan.Code == "" {
				return out, err
			}
			item.Outcome, item.Reason, item.Code = "blocked", plan.Reason, plan.Code
			var duplicates *possibleImportDuplicates
			if errors.As(err, &duplicates) {
				plan.Status, plan.PossibleDuplicates = "possible_duplicate", duplicates.matches
			}
		} else if item.OperationID, err = stageToken(); err != nil {
			return out, err
		}
		item.Action = plan.Status
		publicHash, err := canonicalHash([]any{plan, p.fingerprint, res})
		if err != nil {
			return out, err
		}
		fingerprints = append(fingerprints, publicHash)
		out.Summary[plan.Status]++
		out.Plans = append(out.Plans, plan)
		items = append(items, item)
	}
	hash, err := canonicalHash([]any{in.RequestID, fingerprints})
	if err != nil {
		return out, err
	}
	key := "go:manual-import:" + hash
	id, err := stageToken()
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return out, err
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO vacancy_import_batches(id,generation,request_key,items_json,state,created_at)
		VALUES(?,?,?,?,'preview',?) ON DUPLICATE KEY UPDATE id=id`, id, generation, key, string(raw), stamp); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT id FROM vacancy_import_batches WHERE generation=? AND request_key=?", generation, key).Scan(&id); err != nil {
		return out, err
	}
	out.Batch, _, err = readManualImportBatch(ctx, tx, generation, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (r ManualImportRepository) begin(ctx context.Context, expected string) (*sql.Tx, string, error) {
	if r.DB == nil {
		return nil, "", ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, "", err
	}
	generation, err := lockClassificationGeneration(ctx, tx)
	if err == nil && expected != generation {
		err = ErrSettingsGeneration
	}
	if err != nil {
		tx.Rollback()
		return nil, "", err
	}
	return tx, generation, nil
}

func readManualImportBatch(ctx context.Context, tx *sql.Tx, generation, id string) (CandidateImportBatch, []manualImportItem, error) {
	batch := CandidateImportBatch{ID: id}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT state,created_at,items_json FROM vacancy_import_batches WHERE id=? AND generation=? FOR UPDATE", id, generation).Scan(&batch.State, &batch.CreatedAt, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return batch, nil, ErrManualImportMissing
	}
	if err != nil {
		return batch, nil, err
	}
	var items []manualImportItem
	if json.Unmarshal(raw, &items) != nil || json.Unmarshal(raw, &batch.Items) != nil || len(items) < 1 || len(items) > 20 {
		return batch, nil, ErrSettingsStorage
	}
	batch.Total = len(items)
	for _, item := range items {
		if item.Outcome == "complete" {
			batch.Completed++
		}
	}
	return batch, items, nil
}

func (r ManualImportRepository) ReadBatch(ctx context.Context, expected, id string) (CandidateImportBatch, error) {
	tx, generation, err := r.begin(ctx, expected)
	if err != nil {
		return CandidateImportBatch{}, err
	}
	defer tx.Rollback()
	b, _, err := readManualImportBatch(ctx, tx, generation, id)
	return b, err
}

func (r ManualImportRepository) Confirm(ctx context.Context, expected, id string) (CandidateImportBatch, error) {
	b, err := dbretry.Run(ctx, func() (CandidateImportBatch, error) {
		tx, generation, err := r.begin(ctx, expected)
		if err != nil {
			return CandidateImportBatch{}, err
		}
		defer tx.Rollback()
		b, items, err := readManualImportBatch(ctx, tx, generation, id)
		if err != nil {
			return b, err
		}
		if err := verifyGoImportBatch(ctx, tx, generation, id); err != nil {
			return b, err
		}
		if b.State == "preview" {
			for _, item := range items {
				if item.Outcome == "pending" && (item.Hash == "" || !generationPattern.MatchString(item.OperationID)) {
					return b, ErrManualImportConfirmation
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE vacancy_import_batches SET state='pending' WHERE id=? AND generation=?", id, generation); err != nil {
				return b, err
			}
			b.State = "pending"
		}
		return b, tx.Commit()
	})
	if err != nil || b.State == "completed" {
		return b, err
	}
	return r.Run(ctx, expected, id)
}

func verifyGoImportBatch(ctx context.Context, tx *sql.Tx, generation, id string) error {
	var valid bool
	err := tx.QueryRowContext(ctx, "SELECT request_key LIKE 'go:manual-import:%' FROM vacancy_import_batches WHERE id=? AND generation=?", id, generation).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return ErrManualImportConfirmation
	}
	return nil
}

func (r ManualImportRepository) Run(ctx context.Context, expected, id string) (CandidateImportBatch, error) {
	var out CandidateImportBatch
	for i := 0; i < 3; i++ {
		b, err := dbretry.Run(ctx, func() (CandidateImportBatch, error) { return r.runOne(ctx, expected, id) })
		if err != nil {
			return b, err
		}
		out = b
		if b.State != "pending" {
			return b, nil
		}
	}
	return out, nil
}

func (r ManualImportRepository) runOne(ctx context.Context, expected, id string) (CandidateImportBatch, error) {
	tx, generation, err := r.begin(ctx, expected)
	if err != nil {
		return CandidateImportBatch{}, err
	}
	defer tx.Rollback()
	b, items, err := readManualImportBatch(ctx, tx, generation, id)
	if err != nil || b.State == "completed" {
		return b, err
	}
	if b.State == "preview" {
		return b, ErrManualImportConfirmation
	}
	if err := verifyGoImportBatch(ctx, tx, generation, id); err != nil {
		return b, err
	}
	token, err := acquireImportGlobal(ctx, tx, Job{Generation: generation})
	if err != nil {
		return b, err
	}
	for i := range items {
		item := &items[i]
		if item.Outcome != "pending" {
			continue
		}
		if err := runManualImportItem(ctx, tx, generation, id, item); err != nil {
			return b, err
		}
		break
	}
	state := "completed"
	for _, item := range items {
		if item.Outcome == "pending" {
			state = "pending"
			break
		}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return b, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE vacancy_import_batches SET state=?,items_json=? WHERE id=? AND generation=?", state, string(raw), id, generation); err != nil {
		return b, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM vacancy_detail_leases WHERE lease_key='import:global' AND generation=? AND owner_token=?", generation, token); err != nil {
		return b, err
	}
	b, _, err = readManualImportBatch(ctx, tx, generation, id)
	if err != nil {
		return b, err
	}
	return b, tx.Commit()
}

func runManualImportItem(ctx context.Context, tx *sql.Tx, generation, batch string, item *manualImportItem) error {
	if item.Hash == "" || !generationPattern.MatchString(item.OperationID) {
		return ErrManualImportConfirmation
	}
	settings, err := readManualDetailSettings(ctx, tx)
	if err != nil {
		return err
	}
	p, err := prepareManualImport(ctx, tx, generation, item.ID, settings, item.Resolution)
	if err != nil {
		code, _ := manualImportError(err)
		if code == "" {
			return err
		}
	}
	if err != nil || p.fingerprint != item.Hash {
		item.Outcome, item.Code, item.Reason = "blocked", "preview_changed", "Данные изменились после предпросмотра. Проверьте импорт ещё раз."
		_, err = tx.ExecContext(ctx, `INSERT INTO vacancy_import_operations(id,candidate_id,batch_id,action,status,processed_at,changes_json,error_code,message)
			VALUES(?,?,?,'skip','error',?,'{}',?,?)`, item.OperationID, item.ID, batch, time.Now().UTC().Format(time.RFC3339Nano), item.Code, item.Reason)
		return err
	}
	p.job.ID, p.job.DedupeKey = item.OperationID, item.Hash
	result, err := applyImportMutation(ctx, tx, p.job, p.plan.CompanyName, p.url, p.canonical, p.namespace, p.external, p.snapshot, p.leaf, p.mutation, &batch)
	if err != nil {
		return err
	}
	item.Outcome, item.Result = "complete", &manualImportItemResult{result.Action, result.VacancyID}
	return nil
}

func (r ManualImportRepository) QueueRoles(ctx context.Context, expected string, id int64) (ClassificationJobSubmission, error) {
	result := ClassificationJobSubmission{JobIDs: []string{}, Execution: "worker"}
	if id < 1 || id > 9007199254740991 {
		return result, ErrJobInput
	}
	tx, generation, err := r.begin(ctx, expected)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	settings, err := readManualDetailSettings(ctx, tx)
	if err != nil {
		return result, err
	}
	p, err := readManualImportCandidate(ctx, tx, generation, id, settings)
	if err != nil {
		return result, err
	}
	cached, err := readLeafCache(ctx, tx, p.snapshot)
	if err != nil {
		return result, err
	}
	if cached != nil {
		result.Reused = 1
		return result, nil
	}
	if *p.job.SourceID == "hh" {
		verified, _, err := readVerifiedHHLineage(ctx, tx, generation)
		if err != nil {
			return result, err
		}
		if !verified[hhCandidateKey{*p.job.CompanyID, id}] {
			return result, ErrCandidateChanged
		}
	}
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scheduler_jobs j WHERE j.generation=? AND j.candidate_id=? AND j.type='assign_roles'
		AND (j.status IN ('pending','running') OR EXISTS(SELECT 1 FROM scheduler_attempts a WHERE a.job_id=j.id AND a.reserved_usd>0 AND a.cost_usd IS NULL)))`, generation, id).Scan(&blocked)
	if err != nil {
		return result, err
	}
	if blocked {
		return result, ErrDetailBusy
	}
	hash, err := manualClassificationInputHash(p.snapshot.Extraction.Title)
	if err != nil {
		return result, err
	}
	jobID, err := stageToken()
	if err != nil {
		return result, err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return result, err
	}
	p.job.ID = jobID
	payload := manualDetailPayload{BatchID: jobID, InputHash: hash}
	if isFirecrawlSource(*p.job.SourceID) {
		payload.FirecrawlVersion = 1
	}
	if err := insertManualDetailJob(ctx, tx, p.job, payload, settings, now); err != nil {
		return result, err
	}
	result.JobIDs, result.Queued = []string{jobID}, 1
	return result, tx.Commit()
}
