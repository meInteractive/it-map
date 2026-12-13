package hhapplication

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"itmap/internal/integrations/hhpublic"
	"itmap/internal/profiles"
)

var ErrVacancy = errors.New("active HH vacancy unavailable")

var ErrClaimUnavailable = errors.New("HH command unavailable for claim")

type Repository struct{ DB *sql.DB }

type Command struct {
	ID          string    `json:"id"`
	VacancyID   int64     `json:"vacancyId"`
	HHVacancyID string    `json:"hhVacancyId"`
	Status      string    `json:"status"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func (r Repository) Prepare(ctx context.Context, user string, vacancy int64) (Command, error) {
	return r.PrepareRetry(ctx, user, vacancy, "")
}

// PrepareRetry заменяет только указанную истёкшую попытку.
func (r Repository) PrepareRetry(ctx context.Context, user string, vacancy int64, retryID string) (Command, error) {
	return r.PrepareForResume(ctx, user, vacancy, retryID, 1)
}

// PrepareForResume ограничивает повторы в рамках выбранного резюме.
// Аккаунт на сайте выбирает пользователь в текущем браузере.
func (r Repository) PrepareForResume(ctx context.Context, user string, vacancy int64, retryID string, slot int) (Command, error) {
	if r.DB == nil || user == "" {
		return Command{}, errors.New("HH command storage unavailable")
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Command{}, err
	}
	defer tx.Rollback()
	var link string
	err = tx.QueryRowContext(ctx, "SELECT url FROM company_vacancies WHERE id=? AND archived=0 FOR UPDATE", vacancy).Scan(&link)
	if errors.Is(err, sql.ErrNoRows) {
		return Command{}, ErrVacancy
	}
	if err != nil {
		return Command{}, err
	}
	_, hhID, valid := hhpublic.CanonicalURL(link)
	if !valid {
		return Command{}, ErrVacancy
	}
	if slot < 1 || slot > 3 {
		return Command{}, profiles.ErrResumeSelection
	}
	if slot > 1 {
		if _, err = profiles.ResolveResume(ctx, tx, user, slot); err != nil {
			return Command{}, err
		}
	}
	var recorded bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM company_applications a
		WHERE a.user_name=? AND a.resume_id=? AND (a.vacancy_id=? OR a.vacancy_id=(
			SELECT c.vacancy_id FROM hh_application_commands c WHERE c.user_name=? AND c.hh_vacancy_id=? AND c.resume_id=?
		)))`, user, slot, vacancy, user, hhID, slot).Scan(&recorded)
	if err != nil {
		return Command{}, err
	}
	if recorded {
		return Command{VacancyID: vacancy, HHVacancyID: hhID, Status: "already_recorded"}, nil
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return Command{}, err
	}
	if retryID == "" {
		// Повтор из другой вкладки возвращает ту же команду. Только
		// неподхваченное подтверждение можно обновить после истечения срока.
		_, err = tx.ExecContext(ctx, `INSERT INTO hh_application_commands
			(id,user_name,vacancy_id,hh_vacancy_id,resume_id,confirmed_at,expires_at)
			VALUES(?,?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3)+INTERVAL 10 MINUTE)
			ON DUPLICATE KEY UPDATE
			id=IF(status IN ('prepared','vacancy_unavailable') AND expires_at<=UTC_TIMESTAMP(3),VALUES(id),id),
			confirmed_at=IF(status IN ('prepared','vacancy_unavailable') AND expires_at<=UTC_TIMESTAMP(3),VALUES(confirmed_at),confirmed_at),
			expires_at=IF(status IN ('prepared','vacancy_unavailable') AND expires_at<=UTC_TIMESTAMP(3),VALUES(expires_at),expires_at),
			status=IF(status='vacancy_unavailable' AND id=VALUES(id),'prepared',status)`,
			hex.EncodeToString(random[:]), user, vacancy, hhID, slot)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE hh_application_commands
			SET id=?, vacancy_id=?, status='prepared', confirmed_at=UTC_TIMESTAMP(3),
				expires_at=UTC_TIMESTAMP(3)+INTERVAL 10 MINUTE
			WHERE id=? AND user_name=? AND hh_vacancy_id=? AND resume_id=? AND expires_at<=UTC_TIMESTAMP(3)
				AND status IN ('awaiting_hh','action_blocked','started')`,
			hex.EncodeToString(random[:]), vacancy, retryID, user, hhID, slot)
	}
	if err != nil {
		return Command{}, err
	}
	var command Command
	err = tx.QueryRowContext(ctx, `SELECT id,vacancy_id,hh_vacancy_id,status,expires_at
		FROM hh_application_commands WHERE user_name=? AND hh_vacancy_id=? AND resume_id=?`, user, hhID, slot).
		Scan(&command.ID, &command.VacancyID, &command.HHVacancyID, &command.Status, &command.ExpiresAt)
	if err != nil {
		return Command{}, err
	}
	return command, tx.Commit()
}

// Claim reserves the operation before any browser action. A lost response
// must leave it started so a retry cannot authorize a second submission.
func (r Repository) Claim(ctx context.Context, user, id, hhVacancyID string) error {
	if r.DB == nil || user == "" {
		return errors.New("HH command storage unavailable")
	}
	result, err := r.DB.ExecContext(ctx, `UPDATE hh_application_commands c
		SET status='started'
		WHERE id=? AND user_name=? AND hh_vacancy_id=? AND status='prepared' AND expires_at>UTC_TIMESTAMP(3)
			AND NOT EXISTS (SELECT 1 FROM company_applications a WHERE a.user_name=c.user_name AND a.vacancy_id=c.vacancy_id AND a.resume_id=c.resume_id)`, id, user, hhVacancyID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrClaimUnavailable
	}
	return nil
}

// RecordBrowserResult records only a local action. It does not attest delivery
// or create an application in CRM.
func (r Repository) RecordBrowserResult(ctx context.Context, user, id, hhVacancyID, result string) error {
	var status string
	previous := "started"
	switch result {
	case "clicked":
		status = "awaiting_hh"
	case "blocked":
		status = "action_blocked"
	case "vacancy_unavailable":
		status, previous = "vacancy_unavailable", "prepared"
	default:
		return ErrClaimUnavailable
	}
	if r.DB == nil || user == "" {
		return errors.New("HH command storage unavailable")
	}
	_, err := r.DB.ExecContext(ctx, `UPDATE hh_application_commands SET status=?
		WHERE id=? AND user_name=? AND hh_vacancy_id=? AND status=? AND (?<>'prepared' OR expires_at>UTC_TIMESTAMP(3))`, status, id, user, hhVacancyID, previous, previous)
	return err
}
