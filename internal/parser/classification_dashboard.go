package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"itmap/internal/aiproviders"
)

type ClassificationDashboardRepository struct{ DB *sql.DB }

var ErrClassificationJobMissing = errors.New("classification job not found")

type ClassificationStatistics struct {
	Total         int            `json:"total"`
	Pending       int            `json:"pending"`
	Accepted      int            `json:"accepted"`
	Rejected      int            `json:"rejected"`
	Errors        int            `json:"errors"`
	Imported      int            `json:"imported"`
	NoActiveRoles int            `json:"noActiveRoles"`
	ActiveRoles   int            `json:"activeRoles"`
	Counts        map[string]int `json:"counts"`
}

type ClassificationLimits struct {
	BatchSize        int   `json:"batchSize"`
	Concurrency      int   `json:"concurrency"`
	MaxRetries       int   `json:"maxRetries"`
	RetryDelaysMS    []int `json:"retryDelaysMs"`
	SliceMS          int   `json:"sliceMs"`
	RequestTimeoutMS int   `json:"requestTimeoutMs"`
	JobLeaseMS       int   `json:"jobLeaseMs"`
	ModelLeaseMS     int   `json:"modelLeaseMs"`
}

type ClassificationDashboard struct {
	Statistics ClassificationStatistics `json:"statistics"`
	Limits     ClassificationLimits     `json:"limits"`
	Jobs       []ClassificationBatch    `json:"jobs"`
}

type ClassificationBatch struct {
	ID                  string                    `json:"id"`
	State               string                    `json:"state"`
	Reason              string                    `json:"reason"`
	Selected            int                       `json:"selected"`
	Completed           int                       `json:"completed"`
	CanResume           bool                      `json:"canResume"`
	Remaining           int                       `json:"remaining"`
	Accepted            int                       `json:"accepted"`
	Rejected            int                       `json:"rejected"`
	Errors              int                       `json:"errors"`
	Requests            int                       `json:"requests"`
	Reused              int                       `json:"reused"`
	UnknownCostRequests int                       `json:"unknownCostRequests"`
	CostUSD             float64                   `json:"costUsd"`
	DurationMS          int64                     `json:"durationMs"`
	CreatedAt           time.Time                 `json:"createdAt"`
	UpdatedAt           time.Time                 `json:"updatedAt"`
	Items               []ClassificationBatchItem `json:"items"`
}

type ClassificationBatchItem struct {
	schedulerJobID string
	CandidateID    int64             `json:"candidateId"`
	Outcome        string            `json:"outcome"`
	Status         *string           `json:"status"`
	Attempts       int               `json:"attempts"`
	Error          json.RawMessage   `json:"error"`
	Log            []json.RawMessage `json:"log"`
}

const currentTitleDecision = `SELECT x.decision FROM vacancy_classifications x
	WHERE x.candidate_id=c.id AND x.root_role_id=a.role_id AND x.title_revision=c.title_revision
	AND x.title_hash=c.title_hash AND x.prompt_version=a.prompt_version AND x.model_key=?
	ORDER BY x.id DESC LIMIT 1`

const activeClassificationPromptSQL = `TRIM(REGEXP_REPLACE(p.markdown,'[[:space:]\\x{00A0}\\x{1680}\\x{2000}-\\x{200A}\\x{2028}\\x{2029}\\x{202F}\\x{205F}\\x{3000}\\x{FEFF}]',''))<>''`

const classificationStatisticsSQL = `WITH active AS (
	SELECT r.id AS role_id,SHA2(p.markdown,256) AS prompt_version
	FROM vacancy_roles r JOIN vacancy_role_classification p ON p.role_id=r.id
	WHERE r.parent_id IS NULL AND p.parsing_enabled=1
		AND ` + activeClassificationPromptSQL + `
), projected AS (
	SELECT c.id,c.main_vacancy_id,
		EXISTS(SELECT 1 FROM active a WHERE (` + currentTitleDecision + `)='match') AS matched,
		EXISTS(SELECT 1 FROM active a WHERE (` + currentTitleDecision + `) IS NULL) AS missing,
		EXISTS(SELECT 1 FROM vacancy_classification_attempts t
			JOIN JSON_TABLE(t.errors_json,'$[*]' COLUMNS(role_id BIGINT PATH '$.roleId',prompt_version VARCHAR(64) PATH '$.promptVersion')) e
			JOIN active a ON a.role_id=e.role_id AND a.prompt_version=e.prompt_version
			WHERE t.candidate_id=c.id AND t.title_revision=c.title_revision
				AND t.title_hash=c.title_hash AND t.model_key=? AND (` + currentTitleDecision + `) IS NULL) AS technical
	FROM vacancy_candidates c
), outcomes AS (
	SELECT missing, CASE
		WHEN main_vacancy_id IS NOT NULL THEN 'imported'
		WHEN NOT EXISTS(SELECT 1 FROM active) THEN 'no_active_roles'
		WHEN matched THEN 'accepted'
		WHEN NOT missing THEN 'rejected'
		WHEN technical THEN 'classification_error'
		ELSE 'pending_classification' END AS status
	FROM projected
)
SELECT status,COUNT(*),SUM(IF(status='imported',0,missing)) FROM outcomes GROUP BY status
UNION ALL SELECT 'active_roles',COUNT(*),0 FROM active`

func readClassificationStatistics(ctx context.Context, tx *sql.Tx) (ClassificationStatistics, error) {
	model := aiproviders.JEVModelID
	rows, err := tx.QueryContext(ctx, classificationStatisticsSQL, model, model, model, model)
	if err != nil {
		return ClassificationStatistics{}, err
	}
	defer rows.Close()
	stats := ClassificationStatistics{Counts: map[string]int{
		"pending_classification": 0, "accepted": 0, "rejected": 0, "classification_error": 0, "imported": 0, "no_active_roles": 0,
	}}
	for rows.Next() {
		var status string
		var count, pending int
		if err := rows.Scan(&status, &count, &pending); err != nil {
			return ClassificationStatistics{}, err
		}
		if status == "active_roles" {
			stats.ActiveRoles = count
			continue
		}
		stats.Total += count
		stats.Pending += pending
		stats.Counts[status] = count
	}
	stats.Accepted = stats.Counts["accepted"]
	stats.Rejected = stats.Counts["rejected"]
	stats.Errors = stats.Counts["classification_error"]
	stats.Imported = stats.Counts["imported"]
	stats.NoActiveRoles = stats.Counts["no_active_roles"]
	return stats, rows.Err()
}

const classificationBatchQuery = `SELECT j.id,j.state,j.reason,j.lease_until,j.created_at,j.updated_at,j.duration_ms,j.items_json
	FROM vacancy_classification_jobs j JOIN app_runtime_generation g ON g.id=1 AND g.generation=j.generation`

func (r ClassificationDashboardRepository) ReadClassificationDashboard(ctx context.Context) (ClassificationDashboard, error) {
	if r.DB == nil {
		return ClassificationDashboard{}, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ClassificationDashboard{}, err
	}
	defer tx.Rollback()
	p := ClassificationDashboard{Jobs: []ClassificationBatch{}, Limits: ClassificationLimits{
		BatchSize: 50, Concurrency: 2, MaxRetries: 3, RetryDelaysMS: []int{250, 1000, 4000}, SliceMS: 24000,
		RequestTimeoutMS: 20000, JobLeaseMS: 90000, ModelLeaseMS: 300000,
	}}
	p.Statistics, err = readClassificationStatistics(ctx, tx)
	if err != nil {
		return p, err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return p, err
	}
	rows, err := tx.QueryContext(ctx, classificationBatchQuery+" ORDER BY j.created_at DESC,j.id DESC LIMIT 20")
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		job, err := scanClassificationBatch(rows, now)
		if err != nil {
			return p, err
		}
		p.Jobs = append(p.Jobs, job)
	}
	if err := rows.Err(); err != nil {
		return p, err
	}
	rows.Close()
	for i := range p.Jobs {
		if err := p.Jobs[i].readSchedulerJobs(ctx, tx); err != nil {
			return p, err
		}
	}
	return p, tx.Commit()
}

func (r ClassificationDashboardRepository) ReadClassificationBatch(ctx context.Context, id string) (ClassificationBatch, error) {
	if r.DB == nil {
		return ClassificationBatch{}, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ClassificationBatch{}, err
	}
	defer tx.Rollback()
	now, err := runClock(ctx, tx)
	if err != nil {
		return ClassificationBatch{}, err
	}
	batch, err := scanClassificationBatch(tx.QueryRowContext(ctx, classificationBatchQuery+" WHERE j.id=?", id), now)
	if errors.Is(err, sql.ErrNoRows) {
		return batch, ErrClassificationJobMissing
	}
	if err != nil {
		return batch, err
	}
	if err := batch.readSchedulerJobs(ctx, tx); err != nil {
		return batch, err
	}
	return batch, tx.Commit()
}

func scanClassificationBatch(row interface{ Scan(...any) error }, now int64) (ClassificationBatch, error) {
	b := ClassificationBatch{Items: []ClassificationBatchItem{}}
	var lease, created, updated int64
	var raw []byte
	if err := row.Scan(&b.ID, &b.State, &b.Reason, &lease, &created, &updated, &b.DurationMS, &raw); err != nil {
		return b, err
	}
	if b.State == "running" && lease <= now {
		b.State = "paused"
		b.Reason = "Предыдущий обработчик прервался."
	}
	b.CreatedAt, b.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	err := b.readItems(raw)
	return b, err
}

func (b *ClassificationBatch) readItems(raw []byte) error {
	var items []struct {
		classificationQueueItem
		ClassificationBatchItem
	}
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return ErrSettingsStorage
	}
	for _, entry := range items {
		item := entry.ClassificationBatchItem
		item.CandidateID = entry.ID
		item.schedulerJobID = entry.JobID
		switch item.Outcome {
		case "complete":
			b.Completed++
			if item.Status != nil {
				switch *item.Status {
				case "accepted":
					b.Accepted++
				case "rejected":
					b.Rejected++
				}
			}
		case "error":
			b.Errors++
		}
		if item.Log == nil {
			item.Log = []json.RawMessage{}
		}
		for _, log := range item.Log {
			var cost struct {
				Reused  bool     `json:"reused"`
				CostUSD *float64 `json:"costUsd"`
			}
			if err := json.Unmarshal(log, &cost); err != nil {
				return ErrSettingsStorage
			}
			if cost.Reused {
				b.Reused++
			} else {
				b.Requests++
				if cost.CostUSD == nil {
					b.UnknownCostRequests++
				}
			}
			if cost.CostUSD != nil {
				b.CostUSD += *cost.CostUSD
			}
		}
		b.Items = append(b.Items, item)
	}
	b.Selected = len(b.Items)
	b.Remaining = b.Selected - b.Completed
	return nil
}
