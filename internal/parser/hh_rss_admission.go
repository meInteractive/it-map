package parser

import (
	"context"
	"database/sql"
	"time"
)

const (
	hhRSSRequestInterval = 10 * time.Second
	hhRSSRequestTimeout  = 15 * time.Second
	hhRSSRequestRecovery = 45 * time.Second
	hhRSSRequestLeaseKey = "hh-rss:request"
)

type hhRSSWait struct {
	delay time.Duration
}

func (e *hhRSSWait) Error() string { return "HH RSS request slot is unavailable" }

// Один слот на БД для всех компаний, направлений и процессов. Смена поколения
// не сбрасывает паузу после запроса, который уже мог уйти в сеть.
func acquireHHRSSRequest(ctx context.Context, tx *sql.Tx, generation string) (string, error) {
	token, err := stageToken()
	if err != nil {
		return "", err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return "", &hhRSSWait{delay: hhRSSRequestRecovery}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO vacancy_detail_leases (lease_key,generation,owner_token,expires_at)
		VALUES(?,?,?,?) ON DUPLICATE KEY UPDATE
		owner_token=IF(expires_at<=?,VALUES(owner_token),owner_token),
		generation=IF(owner_token=VALUES(owner_token),VALUES(generation),generation),
		expires_at=IF(owner_token=VALUES(owner_token),VALUES(expires_at),expires_at)`,
		hhRSSRequestLeaseKey, generation, token, now+hhRSSRequestRecovery.Milliseconds(), now)
	if err != nil {
		return "", &hhRSSWait{delay: hhRSSRequestRecovery}
	}
	var actual string
	var expires int64
	if err := tx.QueryRowContext(ctx, "SELECT owner_token,expires_at FROM vacancy_detail_leases WHERE lease_key=? FOR UPDATE",
		hhRSSRequestLeaseKey).Scan(&actual, &expires); err != nil {
		return "", &hhRSSWait{delay: hhRSSRequestRecovery}
	}
	if actual != token {
		delay := time.Duration(expires-now) * time.Millisecond
		return "", &hhRSSWait{delay: min(delay, hhRSSRequestInterval)}
	}
	return token, nil
}

func releaseHHRSSRequest(ctx context.Context, db *sql.DB, token string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// При сбое записи действует ранее сохранённый консервативный срок.
	_, _ = db.ExecContext(cleanup, `UPDATE vacancy_detail_leases
		SET expires_at=CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED)+?
		WHERE lease_key=? AND owner_token=?`, hhRSSRequestInterval.Milliseconds()+1, hhRSSRequestLeaseKey, token)
}
