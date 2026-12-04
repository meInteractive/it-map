package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrHHSearchStatistics = errors.New("HH search statistics unavailable")

type hhSearchMethodStats struct {
	Runs      int64 `json:"runs"`
	Found     int64 `json:"found"`
	Published int64 `json:"published"`
}

type hhSearchStatistics struct {
	Roles    hhSearchMethodStats `json:"roles"`
	Keywords hhSearchMethodStats `json:"keywords"`
	Unknown  hhSearchMethodStats `json:"unknown"`
	Overlap  int64               `json:"overlap"`
}

// Даты обнаружения берутся из наблюдений, а даты первых публикаций — из
// успешных операций создания. Повторный импорт и связывание старой карточки
// не дают новой публикации.
const hhSearchStatisticsSQL = `
WITH runs AS (
	SELECT created_at, result_json,
		CASE JSON_UNQUOTE(JSON_EXTRACT(result_json,'$.SearchMode'))
			WHEN 'roles' THEN 'roles' WHEN 'keywords' THEN 'keywords' ELSE 'unknown' END AS mode
	FROM vacancy_discovery_runs
	WHERE source_id='hh' AND id LIKE 'go399:%' AND created_at < ?
), observations AS (
	SELECT r.mode, o.hh_id, o.candidate_id, o.observed_at, o.first_seen
	FROM runs r JOIN JSON_TABLE(r.result_json, '$.SearchObservations[*]' COLUMNS (
		hh_id VARCHAR(24) PATH '$.HHID', candidate_id BIGINT PATH '$.CandidateID',
		observed_at BIGINT PATH '$.ObservedAt', first_seen TINYINT PATH '$.First' DEFAULT '0' ON EMPTY
	)) o
), found AS (
	SELECT hh_id, MAX(mode='roles') AS by_roles, MAX(mode='keywords') AS by_keywords,
		MAX(mode='unknown') AS unknown_mode
	FROM observations WHERE observed_at >= ? AND observed_at < ? GROUP BY hh_id
), publications AS (
	SELECT p.candidate_id
	FROM vacancy_import_operations p JOIN vacancy_candidates c ON c.id=p.candidate_id AND c.source_id='hh'
	WHERE p.status='success' AND p.action='create' AND p.processed_at >= ? AND p.processed_at < ?
), origins AS (
	SELECT o.candidate_id, CASE WHEN COUNT(DISTINCT o.mode)=1 THEN MIN(o.mode) ELSE 'unknown' END AS mode
	FROM observations o JOIN publications p ON p.candidate_id=o.candidate_id
	WHERE o.first_seen=1 GROUP BY o.candidate_id
), attributed AS (
	SELECT COALESCE(o.mode,'unknown') AS mode
	FROM publications p LEFT JOIN origins o ON o.candidate_id=p.candidate_id
)
SELECT
	(SELECT COUNT(*) FROM runs WHERE created_at >= ? AND mode='roles'),
	(SELECT COUNT(*) FROM runs WHERE created_at >= ? AND mode='keywords'),
	(SELECT COUNT(*) FROM runs WHERE created_at >= ? AND mode='unknown'),
	COALESCE(SUM(by_roles),0), COALESCE(SUM(by_keywords),0), COALESCE(SUM(unknown_mode),0),
	COALESCE(SUM(by_roles AND by_keywords),0),
	(SELECT COUNT(*) FROM attributed WHERE mode='roles'),
	(SELECT COUNT(*) FROM attributed WHERE mode='keywords'),
	(SELECT COUNT(*) FROM attributed WHERE mode='unknown')
FROM found`

func (r HHScanScheduleRepository) ReadHHSearchStatistics(ctx context.Context, days int) (json.RawMessage, error) {
	if r.DB == nil || days != 1 && days != 7 && days != 30 {
		return nil, ErrHHSearchStatistics
	}
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now().UTC()
	}
	to := now.Truncate(time.Second)
	from := to.AddDate(0, 0, -days)
	// В журнале импорта RFC3339 без фиксированной дробной части.
	const second = "2006-01-02T15:04:05"
	var out hhSearchStatistics
	err := r.DB.QueryRowContext(ctx, hhSearchStatisticsSQL, to.UnixMilli(),
		from.UnixMilli(), to.UnixMilli(), from.Format(second), to.Format(second),
		from.UnixMilli(), from.UnixMilli(), from.UnixMilli()).Scan(
		&out.Roles.Runs, &out.Keywords.Runs, &out.Unknown.Runs,
		&out.Roles.Found, &out.Keywords.Found, &out.Unknown.Found, &out.Overlap,
		&out.Roles.Published, &out.Keywords.Published, &out.Unknown.Published,
	)
	if err != nil {
		return nil, ErrHHSearchStatistics
	}
	return json.Marshal(out)
}

type hhKeywordScheduleSummary struct {
	Pending int64  `json:"pending"`
	Running int64  `json:"running"`
	NextAt  *int64 `json:"nextAt"`
}

func readHHKeywordSchedule(ctx context.Context, tx *sql.Tx, generation string) (hhKeywordScheduleSummary, error) {
	var summary hhKeywordScheduleSummary
	var next sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status='pending'),0), COALESCE(SUM(status='running'),0),
		MIN(CASE WHEN status='pending' THEN run_after END)
		FROM scheduler_jobs WHERE generation=? AND source_id='hh' AND type='scan_source'
		AND status IN ('pending','running') AND JSON_TYPE(JSON_EXTRACT(payload,'$.hhKeyword'))='OBJECT'`, generation).
		Scan(&summary.Pending, &summary.Running, &next)
	if next.Valid {
		summary.NextAt = &next.Int64
	}
	return summary, err
}
