package apifyruns

import (
	"context"
	"database/sql"
	"errors"
	"regexp"

	mysql "github.com/go-sql-driver/mysql"
)

var ErrRecoveryDisposition = errors.New("решение о восстановлении Apify не применимо")
var dispositionReferencePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)

// Для решения о выпуске допускается только старая операция GO-398,
// остановившаяся до сохранения идентификаторов провайдера.
const dispositionEligible = `state='uncertain' AND error_code='apify_uncertain'
 AND charged_usd IS NULL AND reserved_usd>0 AND run_id='' AND dataset_id=''
 AND BINARY id REGEXP BINARY '^[0-9a-f]{32}$'
 AND BINARY operation_key REGEXP BINARY '^go398:[0-9a-f]{64}$'
 AND created_at>0 AND updated_at>=created_at
 AND updated_at <= CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED)-86400000`

// RecordRecoveryDisposition добавляет одно событие, не изменяя денежный журнал.
func RecordRecoveryDisposition(ctx context.Context, db *sql.DB, generation, id, action, reference string) error {
	if ctx == nil || db == nil || !jobGenerationPattern.MatchString(generation) || !recoveryID.MatchString(id) ||
		!dispositionReferencePattern.MatchString(reference) || (action != "abandon" && action != "reopen") {
		return ErrRecoveryDisposition
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1 FOR UPDATE").Scan(&current); err != nil {
		return err
	}
	if current != generation {
		return ErrRecoveryDisposition
	}
	var key string
	var updatedAt int64
	err = tx.QueryRowContext(ctx, "SELECT operation_key,updated_at FROM apify_runs WHERE id=? AND generation=? AND "+dispositionEligible+" FOR UPDATE", id, generation).Scan(&key, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRecoveryDisposition
	}
	if err != nil {
		return err
	}
	var prior string
	err = tx.QueryRowContext(ctx, `SELECT action FROM apify_recovery_dispositions
 WHERE operation_id=? AND generation=? AND operation_key=? AND operation_updated_at=?
 ORDER BY event_id DESC LIMIT 1`, id, generation, key, updatedAt).Scan(&prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if (prior == "abandon") == (action == "abandon") {
		return ErrRecoveryDisposition
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO apify_recovery_dispositions
 (operation_id,generation,operation_key,operation_updated_at,action,reference,operator,recorded_at)
 VALUES (?,?,?,?,?,?,USER(),UTC_TIMESTAMP(3))`, id, generation, key, updatedAt, action, reference)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return ErrRecoveryCommitUnknown
	}
	return nil
}

func dispositionTableMissing(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1146
}

// RecoveryDispositionEvidenceTx фиксирует журнал решений для сверки до и после паузы.
func RecoveryDispositionEvidenceTx(ctx context.Context, tx *sql.Tx, generation string) ([]string, error) {
	const limit = 1024
	rows, err := tx.QueryContext(ctx, `SELECT SHA2(JSON_ARRAY(event_id,operation_id,generation,operation_key,
 operation_updated_at,action,reference,operator,recorded_at),256)
 FROM apify_recovery_dispositions WHERE generation=? ORDER BY event_id LIMIT 1025`, generation)
	if dispositionTableMissing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var evidence []string
	for rows.Next() {
		var digest string
		if err := rows.Scan(&digest); err != nil {
			return nil, err
		}
		if len(evidence) == limit || len(digest) != 64 {
			return nil, ErrStorage
		}
		evidence = append(evidence, digest)
	}
	return evidence, rows.Err()
}
