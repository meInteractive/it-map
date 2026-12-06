package hhapplication

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"itmap/internal/coverletters"
	"itmap/internal/integrations/hhpublic"
)

var ErrLetterChanged = errors.New("approved HH cover letter unavailable or changed")

type QueueItem struct {
	ID          string    `json:"id"`
	VacancyID   int64     `json:"vacancyId"`
	HHVacancyID string    `json:"hhVacancyId"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Enqueue records an explicit approval of the exact saved letter. Delivery
// remains unavailable until the user's HH account is bound to the queue.
func (r Repository) Enqueue(ctx context.Context, user string, vacancyID int64, resumeID int, approvedLetter string) (QueueItem, error) {
	if r.DB == nil || user == "" {
		return QueueItem{}, errors.New("HH queue storage unavailable")
	}

	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return QueueItem{}, err
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return QueueItem{}, err
	}
	defer tx.Rollback()
	var link string
	err = tx.QueryRowContext(ctx, "SELECT url FROM company_vacancies WHERE id=? AND archived=0 FOR UPDATE", vacancyID).Scan(&link)
	if errors.Is(err, sql.ErrNoRows) {
		return QueueItem{}, ErrVacancy
	}
	if err != nil {
		return QueueItem{}, err
	}
	_, hhID, valid := hhpublic.CanonicalURL(link)
	if !valid {
		return QueueItem{}, ErrVacancy
	}
	input, err := coverletters.ReadInTransaction(ctx, tx, user, vacancyID, resumeID)
	if errors.Is(err, coverletters.ErrMissing) {
		return QueueItem{}, ErrVacancy
	}
	if err != nil {
		return QueueItem{}, err
	}
	letter, exists := input.Effective()
	if !exists || strings.TrimSpace(letter.CoverLetterMD) == "" || letter.CoverLetterMD != approvedLetter {
		return QueueItem{}, ErrLetterChanged
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO hh_application_queue
		(id,user_name,hh_vacancy_id,vacancy_id,resume_selection,resume_revision,input_hash,letter_markdown)
		VALUES(?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE id=id`,
		hex.EncodeToString(random[:]), user, hhID, vacancyID, resumeID, input.ResumeRevision, input.Hash(), approvedLetter)
	if err != nil {
		return QueueItem{}, err
	}
	var item QueueItem
	err = tx.QueryRowContext(ctx, `SELECT id,vacancy_id,hh_vacancy_id,status,created_at
		FROM hh_application_queue WHERE user_name=? AND hh_vacancy_id=?`, user, hhID).
		Scan(&item.ID, &item.VacancyID, &item.HHVacancyID, &item.Status, &item.CreatedAt)
	if err != nil {
		return QueueItem{}, err
	}
	return item, tx.Commit()
}
