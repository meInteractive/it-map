package apifyruns

import (
	"context"
	"database/sql"
)

// Диагностика учитывает все незакрытые операции, включая те, по которым
// осталась только сверка стоимости.
const invalidIdentityPredicate = "(BINARY run_id NOT REGEXP BINARY '^[A-Za-z0-9]+$' OR BINARY dataset_id NOT REGEXP BINARY '^[A-Za-z0-9]+$' OR BINARY account_id NOT REGEXP BINARY '^[A-Za-z0-9]+$' OR id='')"
const unresolvedEvidencePredicate = "(charged_usd IS NULL OR state IN ('starting','running','uncertain') OR " + invalidIdentityPredicate + ")"
const currentUnresolvedPredicate = "generation=? AND " + unresolvedEvidencePredicate
const historicalUnresolvedPredicate = "generation<>? AND (" + unresolvedEvidencePredicate + " OR BINARY generation NOT REGEXP BINARY '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$')"

// Подтверждённый terminal с валидными идентификаторами и полным резервом
// может ждать расчёта стоимости, пока бюджет допускает независимый запуск.
const currentBlockingPredicate = "generation=? AND (" + invalidIdentityPredicate + " OR state IN ('starting','running','uncertain') OR (charged_usd IS NULL AND (state NOT IN ('succeeded','failed') OR reserved_usd<? OR period_start='' OR period_end='')))"

// CountCurrentUnresolvedTx requires the caller to hold the generation lock.
// The count describes saved ledger entries and does not establish completeness.
func CountCurrentUnresolvedTx(ctx context.Context, tx *sql.Tx, generation string) (int, error) {
	if ctx == nil || tx == nil || generation == "" {
		return 0, ErrStorage
	}
	var count int
	query := `SELECT COUNT(*) FROM apify_runs WHERE ` + currentUnresolvedPredicate + `
 AND NOT ((` + dispositionEligible + `) AND COALESCE((
     SELECT d.action FROM apify_recovery_dispositions d
     WHERE BINARY d.operation_id=BINARY apify_runs.id AND BINARY d.generation=BINARY apify_runs.generation
       AND BINARY d.operation_key=BINARY apify_runs.operation_key AND d.operation_updated_at=apify_runs.updated_at
     ORDER BY d.event_id DESC LIMIT 1
 ), '')='abandon')`
	err := tx.QueryRowContext(ctx, query, generation).Scan(&count)
	if dispositionTableMissing(err) {
		// До отдельной миграции действует прежняя проверка.
		err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM apify_runs WHERE "+currentUnresolvedPredicate, generation).Scan(&count)
	}
	if err != nil {
		return 0, ErrStorage
	}
	return count, nil
}
