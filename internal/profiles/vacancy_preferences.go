package profiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"itmap/internal/dbretry"
)

const VacancyPreferenceLimit = 10000

type VacancyPreferences struct {
	Markdown  string  `json:"markdown"`
	Revision  int64   `json:"revision"`
	UpdatedAt *string `json:"updatedAt"`
	MaxLength int     `json:"maxLength"`
}

type VacancyPreferenceInput struct {
	Markdown string
	Revision int64
}

func ParseVacancyPreferenceInput(raw []byte) (VacancyPreferenceInput, error) {
	var fields map[string]json.RawMessage
	var text *string
	var revision *int64
	if !utf8.Valid(raw) || json.Unmarshal(raw, &fields) != nil || len(fields) != 2 ||
		json.Unmarshal(fields["markdown"], &text) != nil || text == nil ||
		json.Unmarshal(fields["revision"], &revision) != nil || revision == nil {
		return VacancyPreferenceInput{}, invalid(400, "Некорректный текст или версия пожеланий.")
	}
	input := VacancyPreferenceInput{Markdown: *text, Revision: *revision}
	if !validPreferenceInput(input) {
		return VacancyPreferenceInput{}, invalid(400, "Некорректный текст или версия пожеланий.")
	}
	return input, nil
}

func validPreferenceInput(input VacancyPreferenceInput) bool {
	return input.Revision >= 0 && input.Revision < 9007199254740991 && utf8.ValidString(input.Markdown) &&
		utf8.RuneCountInString(input.Markdown) <= VacancyPreferenceLimit && !strings.ContainsRune(input.Markdown, 0)
}

// The prefix cannot collide with a login and is preserved by v39, like portfolio.
func vacancyPreferencesKey(user string) string { return "vacancy-preferences:" + user }

func preferencesView(row Resume) VacancyPreferences {
	return VacancyPreferences{Markdown: row.ResumeMD, Revision: row.Revision, UpdatedAt: row.UpdatedAt, MaxLength: VacancyPreferenceLimit}
}

func (r Repository) VacancyPreferences(ctx context.Context, user string) (VacancyPreferences, error) {
	if user == "" {
		return VacancyPreferences{}, ErrUnavailable
	}
	row, err := r.ReadResume(ctx, vacancyPreferencesKey(user))
	return preferencesView(row), err
}

func (r Repository) SaveVacancyPreferences(ctx context.Context, user, generation string, input VacancyPreferenceInput) (VacancyPreferences, error) {
	if r.DB == nil || user == "" || len(generation) != 36 {
		return VacancyPreferences{}, ErrUnavailable
	}
	if !validPreferenceInput(input) {
		return VacancyPreferences{}, invalid(400, "Некорректный текст или версия пожеланий.")
	}
	row, err := dbretry.Run(ctx, func() (Resume, error) {
		return r.saveResumeOnce(ctx, vacancyPreferencesKey(user), TextInput{Text: input.Markdown, Revision: input.Revision}, nil, generation)
	})
	return preferencesView(row), err
}

type VacancyHistory struct {
	Applications []string `json:"applications"`
	Hidden       []string `json:"hidden"`
}

func (r Repository) RecentVacancyHistory(ctx context.Context, user string, exclude int64) (VacancyHistory, error) {
	if r.DB == nil || user == "" {
		return VacancyHistory{}, ErrUnavailable
	}
	return readVacancyHistory(ctx, r.DB, user, exclude)
}

type vacancyHistoryQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type RelevanceSignals struct {
	Preferences string
	Revision    int64
	History     VacancyHistory
}

// ReadRelevanceSignals читает личные данные в той же транзакции, что и снимок оценки.
func ReadRelevanceSignals(ctx context.Context, q interface {
	vacancyHistoryQuery
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, user string, vacancyID int64) (RelevanceSignals, error) {
	var signals RelevanceSignals
	query := "SELECT resume_md,revision FROM user_profiles WHERE user_name=?"
	if _, locked := q.(*sql.Tx); locked {
		query += " FOR UPDATE"
	}
	err := q.QueryRowContext(ctx, query, vacancyPreferencesKey(user)).Scan(&signals.Preferences, &signals.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return RelevanceSignals{}, err
	}
	signals.History, err = readVacancyHistory(ctx, q, user, vacancyID)
	return signals, err
}

func readVacancyHistory(ctx context.Context, q vacancyHistoryQuery, user string, exclude int64) (VacancyHistory, error) {
	history := VacancyHistory{Applications: []string{}, Hidden: []string{}}
	rows, err := q.QueryContext(ctx, `
		WITH hidden AS (
			SELECT vacancy_id,MAX(updated_at) AS recent FROM company_vacancy_user_state
			WHERE user_name=? AND hidden=1 AND vacancy_id<>? GROUP BY vacancy_id
		), examples AS (
			SELECT 0 AS kind,v.id,TRIM(v.title) AS title,MAX(a.created_at) AS recent
			FROM company_applications a JOIN company_vacancies v ON v.id=a.vacancy_id
			LEFT JOIN hidden h ON h.vacancy_id=v.id
			WHERE a.user_name=? AND v.id<>? AND h.vacancy_id IS NULL AND TRIM(v.title)<>''
			GROUP BY v.id,v.title
			UNION ALL
			SELECT 1,v.id,TRIM(v.title),h.recent FROM hidden h JOIN company_vacancies v ON v.id=h.vacancy_id
			WHERE TRIM(v.title)<>''
		), ranked AS (
			SELECT kind,id,title,recent,ROW_NUMBER() OVER(PARTITION BY kind,LOWER(title) ORDER BY recent DESC,id DESC) AS duplicate_rank
			FROM examples
		), limited AS (
			SELECT kind,title,ROW_NUMBER() OVER(PARTITION BY kind ORDER BY recent DESC,id DESC) AS example_rank
			FROM ranked WHERE duplicate_rank=1
		)
		SELECT kind,title FROM limited WHERE example_rank<=10 ORDER BY kind,example_rank`, user, exclude, user, exclude)
	if err != nil {
		return history, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind int
		var title string
		if err = rows.Scan(&kind, &title); err != nil {
			return VacancyHistory{}, err
		}
		if kind == 0 {
			history.Applications = append(history.Applications, title)
		} else {
			history.Hidden = append(history.Hidden, title)
		}
	}
	return history, rows.Err()
}
