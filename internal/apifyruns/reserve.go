package apifyruns

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"

	"itmap/internal/apifysettings"
)

var ErrStorage = errors.New("журнал Apify недоступен")
var ErrBusy = errors.New("другой запуск Apify ещё выполняется")

// ErrCooldown откладывает новый Actor после завершения предыдущего.
var ErrCooldown = errors.New("интервал между платными запусками ещё не истёк")

// CooldownError хранит только ограниченную задержку; новых расходов он не подтверждает.
type CooldownError struct{ RetryAfter time.Duration }

func (e *CooldownError) Error() string { return ErrCooldown.Error() }
func (e *CooldownError) Unwrap() error { return ErrCooldown }

// ActorCooldown задаёт минимальный интервал между платными запусками.
const ActorCooldown = time.Minute

// retryAfterCooldown использует значения часов БД. Будущие timestamps и
// погрешность часов приводят к дополнительной проверке, а не раннему POST.
func retryAfterCooldown(last, now int64) time.Duration {
	if last > now {
		return ActorCooldown
	}
	threshold := now - ActorCooldown.Milliseconds()
	if last <= threshold {
		return 0
	}
	return time.Duration(last-threshold) * time.Millisecond
}

var ErrBudget = errors.New("недостаточно подтверждённого бюджета Apify")

// Отказ до резерва при недостаточном остатке после учёта журнала.
var errRotateBudget = fmt.Errorf("остаток ниже суммы резерва: %w", ErrBudget)

// ErrHistoricalUnresolved запрещает новый POST, пока старое поколение содержит
// неопределённый платный исход; это не означает отсутствия других расходов.
var ErrHistoricalUnresolved = errors.New("есть незавершённые платные операции предыдущего поколения")

// ErrCurrentUnresolved означает, что текущий ledger содержит неопределённый запуск.
var ErrCurrentUnresolved = errors.New("есть незавершённая платная операция текущего поколения")

type Repository struct {
	DB                     *sql.DB
	Settings               apifysettings.Repository
	TrustFreeProviderLimit bool
	EnforceActorCooldown   bool
}
type Reservation struct {
	ID        string
	State     string
	RunID     string
	DatasetID string
	Existing  bool
}
type account struct {
	ID        string  `json:"accountId"`
	Price     float64 `json:"planPriceUsd"`
	Credits   float64 `json:"planCreditsUsd"`
	Limit     float64 `json:"providerLimitUsd"`
	Used      float64 `json:"providerUsedUsd"`
	Start     string  `json:"periodStart"`
	End       string  `json:"periodEnd"`
	CheckedAt int64   `json:"checkedAt"`
}

var accountID = regexp.MustCompile(`^[A-Za-z0-9]+$`)

func parseAccount(raw []byte, profile string, now time.Time) (account, error) {
	var a account
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return a, ErrBudget
	}
	for _, k := range []string{"accountId", "planPriceUsd", "planCreditsUsd", "providerLimitUsd", "providerUsedUsd", "periodStart", "periodEnd"} {
		if len(fields[k]) == 0 || string(fields[k]) == "null" {
			return a, ErrBudget
		}
	}
	if json.Unmarshal(raw, &a) != nil || !accountID.MatchString(a.ID) {
		return account{}, ErrBudget
	}
	start, e := time.Parse(time.RFC3339Nano, a.Start)
	if e != nil {
		return account{}, ErrBudget
	}
	end, e := time.Parse(time.RFC3339Nano, a.End)
	if e != nil || now.Before(start) || !now.Before(end) {
		return account{}, ErrBudget
	}
	if a.Price < 0 || profile == "free" && a.Price != 0 || profile == "starter" && (a.Price < 19 || a.Credits < 19) {
		return account{}, ErrBudget
	}
	if _, e = CalculateBudget(BudgetInput{Profile: profile, PlanCreditsUSD: a.Credits, ProviderLimitUSD: a.Limit, ProviderUsedUSD: a.Used}); e != nil {
		return account{}, ErrBudget
	}
	return a, nil
}

// Reserve не выполняет сеть. Все операции используют один порядок блокировок:
// поколение, настройки Apify, затем чтение источника и денежного журнала.
func (r Repository) Reserve(ctx context.Context, v apifysettings.OperationVersion, operationKey string) (Reservation, error) {
	if r.DB == nil || r.Settings.DB != r.DB || operationKey == "" || len(operationKey) > 1024 {
		return Reservation{}, ErrStorage
	}
	tx, e := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return Reservation{}, ErrStorage
	}
	defer tx.Rollback()
	var generation string
	if tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1 FOR UPDATE").Scan(&generation) != nil {
		return Reservation{}, ErrStorage
	}
	if generation != v.Generation {
		return Reservation{}, apifysettings.ErrGeneration
	}
	var revision int64
	if tx.QueryRowContext(ctx, "SELECT revision FROM apify_settings WHERE id=1 FOR UPDATE").Scan(&revision) != nil {
		return Reservation{}, ErrStorage
	}
	if revision != v.SettingsRevision {
		return Reservation{}, apifysettings.ErrChanged
	}
	token, e := r.Settings.ResolveOperationTx(ctx, tx, v)
	if e != nil {
		return Reservation{}, e
	}
	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])
	var out Reservation
	var previousHash, profile string
	e = tx.QueryRowContext(ctx, "SELECT id,state,run_id,dataset_id,key_hash,profile FROM apify_runs WHERE generation=? AND operation_key=?", generation, operationKey).Scan(&out.ID, &out.State, &out.RunID, &out.DatasetID, &previousHash, &profile)
	if e == nil {
		if (hash != previousHash && !v.RotationEnabled) || profile != v.Profile {
			return Reservation{}, apifysettings.ErrChanged
		}
		out.Existing = true
		if tx.Commit() != nil {
			return Reservation{}, ErrStorage
		}
		return out, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return Reservation{}, ErrStorage
	}
	// Restore меняет generation, но существующий денежный ledger может остаться.
	// Пока есть неопределённые старые операции, новый ключ не доказывает, что
	// этот же платный запрос не был отправлен до смены поколения. Проверка и
	// резерв проходят под одной блокировкой generation; текущую операцию выше
	// по-прежнему можно обнаружить и обработать без нового POST.
	var unresolved int
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apify_runs WHERE "+historicalUnresolvedPredicate+")", generation).Scan(&unresolved) != nil {
		return Reservation{}, ErrStorage
	}
	if unresolved != 0 {
		return Reservation{}, ErrHistoricalUnresolved
	}
	now := time.Now()
	var busy int
	if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM apify_runs WHERE state IN ('starting','running','uncertain') AND created_at>?", now.UnixMilli()-300000).Scan(&busy) != nil {
		return Reservation{}, ErrStorage
	}
	if busy > 0 {
		return Reservation{}, ErrBusy
	}
	// Ключ привязан к job; новый job может получить иной ключ для того же
	// источника. Пока в текущем поколении есть незавершённый запуск или
	// некорректные идентификаторы, новый POST может повторить прежнюю операцию.
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apify_runs WHERE "+currentBlockingPredicate+")", generation, RunCapUSD).Scan(&unresolved) != nil {
		return Reservation{}, ErrStorage
	}
	if unresolved != 0 {
		return Reservation{}, ErrCurrentUnresolved
	}
	// Для worker cooldown отсчитывается от последней сохранённой terminal
	// записи во всех поколениях. Она появляется после POST и после подтверждения
	// стоимости, поэтому интервал консервативнее отсчёта от начала Actor.
	// Generation lock сериализует проверку с резервированием и record.
	if r.EnforceActorCooldown {
		var last sql.NullInt64
		var databaseNow int64
		if tx.QueryRowContext(ctx, "SELECT MAX(updated_at),CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED) FROM apify_runs WHERE state IN ('succeeded','failed')").Scan(&last, &databaseNow) != nil {
			return Reservation{}, ErrStorage
		}
		if last.Valid {
			if delay := retryAfterCooldown(last.Int64, databaseNow); delay > 0 {
				return Reservation{}, &CooldownError{RetryAfter: delay}
			}
		}
	}
	var raw []byte
	query, args := accountSnapshot(v)
	if tx.QueryRowContext(ctx, query, args...).Scan(&raw) != nil {
		return Reservation{}, ErrStorage
	}
	a, e := parseAccount(raw, v.Profile, now)
	if e != nil {
		return Reservation{}, e
	}
	in := BudgetInput{Profile: v.Profile, PlanCreditsUSD: a.Credits, ProviderLimitUSD: a.Limit, ProviderUsedUSD: a.Used}
	usageID, _ := json.Marshal([]string{a.ID, a.Start, a.End})
	e = tx.QueryRowContext(ctx, "SELECT provider_used_usd FROM apify_account_usage WHERE id=?", string(usageID)).Scan(&in.HighWaterUSD)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return Reservation{}, ErrStorage
	}
	if tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(charged_usd),0),COALESCE(SUM(CASE WHEN charged_usd IS NULL THEN reserved_usd ELSE 0 END),0),COUNT(*),COALESCE(SUM(CASE WHEN charged_usd IS NULL THEN 1 ELSE 0 END),0) FROM apify_runs WHERE account_id=? AND period_start=? AND period_end=?", a.ID, a.Start, a.End).Scan(&in.ConfirmedUSD, &in.UnknownReserveUSD, &in.Runs, &in.UnknownRuns) != nil {
		return Reservation{}, ErrStorage
	}
	budget, e := CalculateBudget(in)
	if e != nil {
		return Reservation{}, e
	}
	if budget.RemainingUSD+1e-9 < budget.MinimumReserveUSD {
		if v.RotationEnabled {
			return Reservation{}, errRotateBudget
		}
		if !r.TrustFreeProviderLimit {
			return Reservation{}, ErrBudget
		}
		var settled int64
		if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM apify_runs WHERE account_id=? AND period_start=? AND period_end=? AND state IN ('succeeded','failed') AND charged_usd IS NOT NULL", a.ID, a.Start, a.End).Scan(&settled) != nil {
			return Reservation{}, ErrStorage
		}
		if !hardLimitAdmission(in, a, now, settled) {
			return Reservation{}, ErrBudget
		}
	}
	var id [16]byte
	if _, e = rand.Read(id[:]); e != nil {
		return Reservation{}, ErrStorage
	}
	out = Reservation{ID: hex.EncodeToString(id[:]), State: "starting"}
	_, e = tx.ExecContext(ctx, "INSERT INTO apify_runs(id,generation,operation_key,profile,account_id,key_hash,period_start,period_end,reserved_usd,state,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,'starting',?,?)", out.ID, generation, operationKey, v.Profile, a.ID, hash, a.Start, a.End, RunCapUSD, now.UnixMilli(), now.UnixMilli())
	if e != nil {
		return Reservation{}, ErrStorage
	}
	if tx.Commit() != nil {
		return Reservation{}, ErrStorage
	}
	return out, nil
}

// hardLimitAdmission is an opt-in fallback. The provider's documented hard cap,
// not a guess that old reads are billed, is the final account-level boundary.
func hardLimitAdmission(in BudgetInput, a account, now time.Time, settled int64) bool {
	if in.Profile != "free" || a.Price != 0 || a.Limit <= 0 || a.Limit > 5 || a.Limit > a.Credits || a.CheckedAt <= 0 || now.UnixMilli()-a.CheckedAt < 0 || now.UnixMilli()-a.CheckedAt > 30000 || in.UnknownRuns != 0 || in.UnknownReserveUSD != 0 || settled != in.Runs {
		return false
	}
	used := math.Max(in.ProviderUsedUSD, math.Max(in.HighWaterUSD, in.ConfirmedUSD))
	return used+RunCapUSD+ReadReserveUSD <= a.Limit+1e-9
}
