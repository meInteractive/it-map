package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"itmap/internal/apifyruns"
)

// Очередь новых HH-сканирований использует общий набор аккаунтов Apify.
// Проверка аккаунта после отказа выполняется одним заданием за интервал.
const hhBudgetProbeMin = 5 * time.Minute
const hhBudgetProbeMax = 2 * time.Hour

func hhBudgetProbeDelay(rejections int) time.Duration {
	delay := hhBudgetProbeMin
	for i := 1; i < rejections && delay < hhBudgetProbeMax; i++ {
		delay = min(delay*2, hhBudgetProbeMax)
	}
	return delay
}

func hhBudgetPaused(ctx context.Context, tx *sql.Tx, generation string, now int64) (bool, error) {
	var revision int64
	var free, starter []byte
	var allowStarter bool
	err := tx.QueryRowContext(ctx, `SELECT revision,free_account_json,starter_account_json,paid_allowed FROM apify_settings WHERE id=1`).Scan(&revision, &free, &starter, &allowStarter)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var count int
	var latest sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),MAX(a.finished_at)
		FROM scheduler_attempts a JOIN scheduler_jobs j ON j.id=a.job_id
		WHERE a.started_at>=? AND j.generation=? AND a.type='scan_source' AND a.source_id='hh'
		AND a.status='pending' AND a.reason_code='budget'
		AND JSON_EXTRACT(a.result_json,'$.hhBudgetRevision')=?
		AND a.finished_at>=COALESCE((SELECT MAX(created_at) FROM apify_runs WHERE generation=? AND operation_key LIKE 'go398:%'),0)`,
		now-(24*time.Hour).Milliseconds(), generation, revision, generation).Scan(&count, &latest)
	if err != nil || !latest.Valid || now >= latest.Int64+hhBudgetProbeDelay(count).Milliseconds() {
		return false, err
	}

	// Ручное обновление статистики даёт возможность сразу проверить бюджет.
	// Обычный probe сохраняет снимок до записи бюджетного отказа.
	for index, raw := range [][]byte{free, starter} {
		if index == 1 && !allowStarter {
			break
		}
		var account struct {
			CheckedAt int64   `json:"checkedAt"`
			PeriodEnd string  `json:"periodEnd"`
			Credits   float64 `json:"planCreditsUsd"`
			Limit     float64 `json:"providerLimitUsd"`
			Used      float64 `json:"providerUsedUsd"`
		}
		if json.Unmarshal(raw, &account) != nil {
			continue
		}
		end, err := time.Parse(time.RFC3339Nano, account.PeriodEnd)
		if err == nil && end.UnixMilli() > latest.Int64 && end.UnixMilli() <= now {
			return false, nil
		}
		if account.CheckedAt <= latest.Int64 {
			continue
		}
		profile := "free"
		if index == 1 {
			profile = "starter"
		}
		budget, err := apifyruns.CalculateBudget(apifyruns.BudgetInput{
			Profile: profile, PlanCreditsUSD: account.Credits, ProviderLimitUSD: account.Limit, ProviderUsedUSD: account.Used,
		})
		if err == nil && budget.RemainingUSD >= budget.MinimumReserveUSD {
			return false, nil
		}
	}
	return true, nil
}
