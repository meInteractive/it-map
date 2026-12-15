package profiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Как и привязки откликов, метаданные оценок входят в резервную копию профилей.
// Номер слота и версия текста не меняются при выборе эмодзи.
type VacancyScores struct {
	Created string          `json:"created"`
	Scores  [3]*ResumeScore `json:"scores"`
}
type ResumeScore struct {
	Version int64 `json:"version"`
	Value   int   `json:"value"`
}

func (s VacancyScores) For(r NamedResume) *ResumeScore {
	if r.ID < 1 || r.ID > len(s.Scores) || strings.TrimSpace(r.Markdown) == "" {
		return nil
	}
	v := s.Scores[r.ID-1]
	if v == nil || v.Version != r.Version || v.Value < 0 || v.Value > 100 {
		return nil
	}
	return v
}
func (s VacancyScores) Best(items []NamedResume) (int, int) {
	id, best := 0, -1
	for _, r := range items {
		if v := s.For(r); v != nil && v.Value > best {
			id, best = r.ID, v.Value
		}
	}
	return id, best
}

func ReadVacancyScores(ctx context.Context, tx *sql.Tx, user string, id int64, created string) (VacancyScores, error) {
	var raw string
	var s VacancyScores
	err := tx.QueryRowContext(ctx, "SELECT resume_md FROM user_profiles WHERE user_name=? FOR UPDATE", fmt.Sprintf("vacancy-scores:%d:%s", id, user)).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}
	if err == nil && json.Unmarshal([]byte(raw), &s) != nil {
		return s, ErrUnavailable
	}
	if s.Created != created {
		s = VacancyScores{Created: created}
	}
	return s, nil
}

type RelevanceResume struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

// Сериализуем обновления одной вакансии. Старые клиенты читают общий максимум.
func SaveResumeScore(ctx context.Context, tx *sql.Tx, user string, id int64, r NamedResume, value int) (int, *RelevanceResume, error) {
	var created string
	if err := tx.QueryRowContext(ctx, "SELECT created_at FROM company_vacancies WHERE id=? FOR UPDATE", id).Scan(&created); err != nil {
		return 0, nil, err
	}
	list, err := ReadResumeCollection(ctx, tx, user)
	if err != nil || r.ID < 1 || r.ID > len(list.Items) || list.Items[r.ID-1].Version != r.Version || list.Items[r.ID-1].Markdown != r.Markdown || strings.TrimSpace(r.Markdown) == "" || value < 0 || value > 100 {
		return 0, nil, ErrResumeSelection
	}
	s, err := ReadVacancyScores(ctx, tx, user, id, created)
	if err != nil {
		return 0, nil, err
	}
	var current [3]*ResumeScore
	for _, item := range list.Items {
		current[item.ID-1] = s.For(item)
	}
	s.Scores = current
	s.Scores[r.ID-1] = &ResumeScore{r.Version, value}
	winner, best := s.Best(list.Items)
	item := list.Items[winner-1]
	raw, err := json.Marshal(s)
	if err != nil {
		return 0, nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO user_profiles(user_name,resume_md,revision) VALUES(?,?,1)
 ON DUPLICATE KEY UPDATE resume_md=VALUES(resume_md),revision=revision+1,updated_at=CURRENT_TIMESTAMP`, fmt.Sprintf("vacancy-scores:%d:%s", id, user), string(raw))
	if err != nil {
		return 0, nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance,updated_at)
 VALUES(?,?,?,CURRENT_TIMESTAMP) ON DUPLICATE KEY UPDATE relevance=VALUES(relevance),updated_at=VALUES(updated_at)`, user, id, best)
	return best, &RelevanceResume{ID: item.ID, Name: item.Name, Emoji: item.Emoji}, err
}
