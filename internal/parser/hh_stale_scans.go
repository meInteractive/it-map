package parser

import (
	"context"
	"database/sql"
	"encoding/json"

	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
)

// Старое pending-задание удерживает уникальный слот даже когда проверка
// происхождения уже запретила воркеру брать его в работу. Источник и
// поколение заблокированы вызывающим планировщиком до конца транзакции.
func retireStaleHHScans(ctx context.Context, tx *sql.Tx, generation string, sources []apifysettings.HHSource, now int64) error {
	revisions := make(map[int64]int64, len(sources))
	for _, s := range sources {
		revisions[s.CompanyID] = s.Revision
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,COALESCE(company_id,-agency_id),payload,attempts FROM scheduler_jobs
 WHERE generation=? AND type='scan_source' AND source_id='hh' AND status='pending'
 AND (company_id IS NOT NULL OR agency_id IS NOT NULL) AND candidate_id IS NULL
 AND JSON_TYPE(JSON_EXTRACT(payload,'$.sourceRevision'))='INTEGER'
 AND locked_until=0 AND locked_by='' FOR UPDATE`, generation)
	if err != nil {
		return err
	}
	defer rows.Close()
	type staleScan struct {
		id                string
		company, attempts int64
		p                 hhScheduledScan
	}
	var stale []staleScan
	for rows.Next() {
		var j staleScan
		var raw []byte
		if err := rows.Scan(&j.id, &j.company, &raw, &j.attempts); err != nil {
			return err
		}
		if json.Unmarshal(raw, &j.p) == nil && j.p.SourceURL != "" && j.p.SourceRevision >= 0 && j.p.SourceRevision < revisions[j.company] {
			stale = append(stale, j)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, j := range stale {
		var raw []byte
		err := tx.QueryRowContext(ctx, "SELECT result_json FROM vacancy_discovery_runs WHERE id=? FOR UPDATE", "go399:"+j.id).Scan(&raw)
		switch err {
		case sql.ErrNoRows:
			if j.attempts != 0 {
				continue
			}
		case nil:
			var c hhListingCursor
			if json.Unmarshal(raw, &c) != nil || c.Version != 1 || c.Operation.Generation != generation || c.Operation.CompanyID != j.company ||
				c.Operation.SourceRevision != j.p.SourceRevision || c.Operation.SourceURL != j.p.SourceURL || c.PreviousOperation != nil ||
				c.Done || c.Page != 0 || c.Offset != 0 || c.PageCount != 0 || c.Candidates != 0 || len(c.CandidateIDs) > 0 ||
				c.Created != 0 || c.Quarantined != 0 || len(c.SearchObservations) != 0 || len(c.SeenPrefixes) != 0 ||
				c.RunID != "" || c.DatasetID != "" || c.Metadata != nil {
				continue
			}
			// Даже без RunID возможен оплаченный запуск с неизвестным результатом.
			key, keyErr := apifyruns.HHOperationIdentity(c.Operation, "listing:go399:"+j.id+":0", c.options())
			if keyErr != nil {
				continue
			}
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apify_runs WHERE generation=? AND operation_key=?)", generation, key).Scan(&exists); err != nil {
				return err
			}
			if exists {
				continue
			}
		default:
			return err
		}
		// Без курсора допускается только нетронутая постановка. С пустым
		// курсором допускаются завершённые ошибки без провайдера и расходов.
		_, err = tx.ExecContext(ctx, `UPDATE scheduler_jobs SET status='cancelled',reason_code='schedule_replaced',completed_at=?,updated_at=?
 WHERE generation=? AND id=? AND status='pending' AND NOT EXISTS(
 SELECT 1 FROM scheduler_attempts WHERE job_id=? AND
 (? OR status<>'failed' OR finished_at IS NULL OR provider IS NOT NULL OR reserved_usd<>0 OR cost_usd IS NULL OR cost_usd<>0 OR COALESCE(credits,0)<>0))`, now, now, generation, j.id, j.id, len(raw) == 0)
		if err != nil {
			return err
		}
	}
	return nil
}
