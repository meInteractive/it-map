package parser

import (
	"context"
	"database/sql"
	"encoding/json"
)

type CandidateImportReader struct{ DB *sql.DB }

type CandidateImportListItem struct {
	ID            int64   `json:"id"`
	Title         string  `json:"title"`
	CompanyID     *int64  `json:"companyId"`
	CompanyName   *string `json:"companyName"`
	MainVacancyID *int64  `json:"mainVacancyId"`
}

type CandidateImportBatch struct {
	ID        string            `json:"id"`
	State     string            `json:"state"`
	CreatedAt string            `json:"createdAt"`
	Items     []json.RawMessage `json:"items"`
	Completed int               `json:"completed"`
	Total     int               `json:"total"`
}

type CandidateImportDashboard struct {
	Candidates      []CandidateImportListItem `json:"candidates"`
	Batches         []CandidateImportBatch    `json:"batches"`
	AutomaticImport bool                      `json:"automaticImport"`
	BatchLimit      int                       `json:"batchLimit"`
}

type CandidateImportOperation struct {
	ID          string  `json:"id"`
	CandidateID *int64  `json:"candidate_id"`
	VacancyID   *int64  `json:"vacancy_id"`
	BatchID     *string `json:"batch_id"`
	Action      string  `json:"action"`
	Status      string  `json:"status"`
	ProcessedAt string  `json:"processed_at"`
	InputHash   *string `json:"input_hash"`
	Changes     string  `json:"changes_json"`
	ErrorCode   *string `json:"error_code"`
	Message     string  `json:"message"`
}

func (s CandidateImportReader) ImportDashboard(ctx context.Context) (CandidateImportDashboard, error) {
	if s.DB == nil {
		return CandidateImportDashboard{}, ErrSettingsStorage
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return CandidateImportDashboard{}, err
	}
	defer tx.Rollback()
	candidates, err := readImportCandidates(ctx, tx)
	if err != nil {
		return CandidateImportDashboard{}, err
	}
	batches, err := readImportBatches(ctx, tx)
	if err != nil {
		return CandidateImportDashboard{}, err
	}
	if err := tx.Commit(); err != nil {
		return CandidateImportDashboard{}, err
	}
	return CandidateImportDashboard{Candidates: candidates, Batches: batches, BatchLimit: 20}, nil
}

func readImportCandidates(ctx context.Context, tx *sql.Tx) ([]CandidateImportListItem, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.title_raw,c.company_id,i.company_name,c.main_vacancy_id
		FROM vacancy_candidates c LEFT JOIN company_identity i ON i.id=c.company_id
		WHERE EXISTS(SELECT 1 FROM vacancy_raw_snapshots s WHERE s.candidate_id=c.id AND s.content_status='valid')
		ORDER BY c.id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := []CandidateImportListItem{}
	for rows.Next() {
		var candidate CandidateImportListItem
		if err := rows.Scan(&candidate.ID, &candidate.Title, &candidate.CompanyID, &candidate.CompanyName, &candidate.MainVacancyID); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func readImportBatches(ctx context.Context, tx *sql.Tx) ([]CandidateImportBatch, error) {
	rows, err := tx.QueryContext(ctx, `SELECT b.id,b.state,b.created_at,b.items_json,
		EXISTS(SELECT 1 FROM vacancy_detail_leases l WHERE l.lease_key=CONCAT('import-batch:',b.id)
			AND l.generation=b.generation AND l.expires_at>UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000)
		FROM vacancy_import_batches b JOIN app_runtime_generation g ON g.id=1 AND g.generation=b.generation
		ORDER BY b.created_at DESC,b.id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batches := []CandidateImportBatch{}
	for rows.Next() {
		batch := CandidateImportBatch{Items: []json.RawMessage{}}
		var items []byte
		var active bool
		if err := rows.Scan(&batch.ID, &batch.State, &batch.CreatedAt, &items, &active); err != nil {
			return nil, err
		}
		if json.Unmarshal(items, &batch.Items) != nil || batch.Items == nil {
			return nil, ErrSettingsStorage
		}
		if batch.State == "running" && !active {
			batch.State = "paused"
		}
		batch.Total = len(batch.Items)
		for _, item := range batch.Items {
			var status struct{ Outcome string }
			if json.Unmarshal(item, &status) != nil {
				return nil, ErrSettingsStorage
			}
			if status.Outcome == "complete" {
				batch.Completed++
			}
		}
		batches = append(batches, batch)
	}
	return batches, rows.Err()
}

func (s CandidateImportReader) ImportHistory(ctx context.Context, candidateID int64) ([]CandidateImportOperation, error) {
	if s.DB == nil {
		return nil, ErrSettingsStorage
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,candidate_id,vacancy_id,batch_id,action,status,processed_at,input_hash,changes_json,error_code,message
		FROM vacancy_import_operations WHERE candidate_id=? ORDER BY processed_at DESC,id DESC LIMIT 100`, candidateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []CandidateImportOperation{}
	for rows.Next() {
		var op CandidateImportOperation
		if err := rows.Scan(&op.ID, &op.CandidateID, &op.VacancyID, &op.BatchID, &op.Action, &op.Status,
			&op.ProcessedAt, &op.InputHash, &op.Changes, &op.ErrorCode, &op.Message); err != nil {
			return nil, err
		}
		history = append(history, op)
	}
	return history, rows.Err()
}
