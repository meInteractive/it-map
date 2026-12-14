package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"itmap/internal/apifysettings"

	"itmap/internal/profiles"
)

// Одна строка истории HH. Номера аккаунтов и переписка не передаются.
type HHResponse struct {
	PublishedAt string `json:"publishedAt,omitempty"`
	ResumeID    int    `json:"resumeId"`
	Vacancy     string `json:"vacancy"`
	Status      string `json:"status"`
	Title       string `json:"title"`
	Employer    string `json:"employer"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

var hhResponseID = regexp.MustCompile("^[1-9][0-9]{0,11}$")

func hhResponseStatus(label string) string {
	switch strings.ToLower(strings.Join(strings.Fields(label), " ")) {
	case "отклик", "откликнулся", "отправлен", "отклик отправлен", "отклик доставлен", "отклик просмотрен", "отклик не просмотрен", "не просмотрен", "не просмотрено", "просмотрен", "просмотрено", "на рассмотрении", "ожидает просмотра", "ожидает ответа":
		return "Откликнулся"
	case "приглашение", "приглашён", "приглашен", "приглашение на собеседование", "приглашение на интервью", "приглашение на вакансию", "получен ответ", "сообщение", "ответ работодателя", "тестовое задание", "предложение пройти тест":
		return "Получил ответ"
	case "собеседование", "интервью", "телефонное интервью", "скрининг":
		return "Скрининг"
	case "отказ", "отказано", "отказ работодателя", "отклонён", "отклонен":
		return "Отказ"
	case "оффер", "офер", "предложение о работе":
		return "Офер"
	case "в резерве", "резерв":
		return "Резерв"
	case "нет ответа", "без ответа":
		return "Нет ответа"
	}
	return ""
}

func hhEmployerID(address string) string { return apifysettings.HHRSSSourceEmployer(address) }

func responseVacancy(ctx context.Context, tx *sql.Tx, number string) (int64, string, error) {
	rows, e := tx.QueryContext(ctx, `SELECT v.id,v.company_name,v.url FROM company_vacancies v WHERE v.url LIKE ?
 UNION ALL SELECT v.id,v.company_name,p.canonical_url FROM vacancy_publication_sources p JOIN company_vacancies v ON p.vacancy_id=v.id WHERE p.canonical_url LIKE ?`, "%/vacancy/"+number+"%", "%/vacancy/"+number+"%")
	if e != nil {
		return 0, "", e
	}
	defer rows.Close()
	var target int64
	var owner string
	for rows.Next() {
		var id int64
		var company, link string
		if e = rows.Scan(&id, &company, &link); e != nil {
			return 0, "", e
		}
		if importHHIdentity(link) != "hh:"+number {
			continue
		}
		if target != 0 && target != id {
			return 0, "", ErrImportIdentityConflict
		}
		target, owner = id, company
	}
	return target, owner, rows.Err()
}

// На каждый отклик своя транзакция. Повтор после разрыва соединения
// не добавляет вторую запись или второе событие с тем же статусом.
func ImportHHResponse(ctx context.Context, db *sql.DB, user string, admin bool, in HHResponse) (string, error) {
	if db == nil || user == "" || in.ResumeID < 1 || in.ResumeID > 3 || !hhResponseID.MatchString(in.Vacancy) {
		return "", ErrJobInput
	}
	status := hhResponseStatus(in.Status)
	if status == "" {
		return "unknownStatus", nil
	}
	tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	resume, e := profiles.ResolveResume(ctx, tx, user, in.ResumeID)
	if e != nil {
		return "", e
	}
	// Блокировка каталога сериализует добавление работодателей и проверку URL.
	var data []byte
	if e = tx.QueryRowContext(ctx, "SELECT data_json FROM app_catalog WHERE id=1 FOR UPDATE").Scan(&data); e != nil {
		return "", e
	}
	id, company, e := responseVacancy(ctx, tx, in.Vacancy)
	if e != nil {
		return "", e
	}
	newVacancy := id == 0
	newCompany := false
	var source, entity string
	if newVacancy {
		if !admin {
			return "adminRequired", nil
		}
		if in.Description == "" {
			return "detail", nil
		}
		in.Title = strings.TrimSpace(in.Title)
		in.Description = strings.TrimSpace(in.Description)
		if !hhResponseID.MatchString(in.Employer) || in.Title == "" || utf8.RuneCountInString(in.Title) > 500 || in.Description == "" || len(in.Description) > 170000 || strings.ContainsRune(in.Description+in.Title, 0) {
			return "", ErrJobInput
		}
		company, source, entity, e = responseEmployer(data, in.Employer)
		if e != nil {
			return "", e
		}
		if company == "" {
			company, source, e = addResponseEmployer(ctx, tx, data, in)
			if e != nil {
				return "", e
			}
			newCompany = true
		}
		if _, e = tx.ExecContext(ctx, "INSERT IGNORE INTO company_crm(company_name) VALUES(?)", company); e != nil {
			return "", e
		}
		// Дата публикации может отсутствовать, например у архивной вакансии.
		var published any
		if day, err := time.Parse(time.DateOnly, in.PublishedAt); err == nil && day.Year() >= 2000 && in.PublishedAt <= time.Now().In(moscow).Format(time.DateOnly) {
			published = in.PublishedAt
		}
		res, e := tx.ExecContext(ctx, `INSERT INTO company_vacancies(company_name,entity_type,url,title,description_md,published_at,loaded_at) VALUES(?,?,?,?,?,?,UTC_DATE())`, company, entity, "https://hh.ru/vacancy/"+in.Vacancy, in.Title, in.Description, published)
		if e != nil {
			return "", e
		}
		id, e = res.LastInsertId()
		if e != nil {
			return "", e
		}
	}
	var locked int64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM company_vacancies WHERE id=? AND company_name=? FOR UPDATE", id, company).Scan(&locked); e != nil {
		return "", e
	}
	var app int64
	var previous string
	e = tx.QueryRowContext(ctx, "SELECT id,status FROM company_applications WHERE user_name=? AND vacancy_id=? AND resume_id=? FOR UPDATE", user, id, in.ResumeID).Scan(&app, &previous)
	result := "updated"
	switch {
	case errors.Is(e, sql.ErrNoRows):
		res, err := tx.ExecContext(ctx, `INSERT INTO company_applications(user_name,company_name,vacancy_id,resume_id,status,application_sources) VALUES(?,?,?,?,?,'["hh"]')`, user, company, id, in.ResumeID, status)
		if err != nil {
			return "", err
		}
		app, e = res.LastInsertId()
		if e != nil {
			return "", e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO user_profiles(user_name,resume_md) SELECT ?,JSON_OBJECT('id',?,'name',?,'applicationCreatedAt',created_at) FROM company_applications WHERE id=? ON DUPLICATE KEY UPDATE resume_md=VALUES(resume_md)`, fmt.Sprintf("application-resume:%d:%s", app, user), resume.ID, resume.Name, app)
		result = "created"
	case e != nil:
		return "", e
	case previous == status:
		return "unchanged", nil
	default:
		_, e = tx.ExecContext(ctx, "UPDATE company_applications SET status=?,updated_at=CURRENT_TIMESTAMP WHERE id=?", status, app)
	}
	if e != nil {
		return "", e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO company_application_status_history(application_id,from_status,to_status) VALUES(?,?,?)", app, previous, status); e != nil {
		return "", e
	}
	if newVacancy {
		if e = queueHHResponse(ctx, tx, company, source, entity, in); e != nil {
			return "", e
		}
		result = "vacancy"
		if newCompany {
			result = "company"
		}
	}
	return result, tx.Commit()
}

func queueHHResponse(ctx context.Context, tx *sql.Tx, company, source, entity string, in HHResponse) error {
	hh := "hh"
	job := Job{SourceID: &hh, Type: "scan_source", Payload: json.RawMessage("{}")}
	var id int64
	table, col := "company_identity", "company_name"
	job.CompanyID = &id
	if entity == "agency" {
		table, col = "agency_identity", "agency_name"
		job.CompanyID = nil
		job.AgencyID = &id
	}
	if _, e := tx.ExecContext(ctx, "INSERT IGNORE INTO "+table+"("+col+") VALUES(?)", company); e != nil {
		return e
	}
	if e := tx.QueryRowContext(ctx, "SELECT id FROM "+table+" WHERE "+col+"=?", company).Scan(&id); e != nil {
		return e
	}
	if e := tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&job.Generation); e != nil {
		return e
	}
	link := "https://hh.ru/vacancy/" + in.Vacancy
	candidate, _, imported, e := saveHHListingCandidate(ctx, tx, job, company, source, hhListingVacancy{Title: in.Title, URL: link, ExternalID: in.Vacancy}, "http")
	if e != nil {
		return e
	}
	if imported {
		return ErrImportIdentityConflict
	}
	job.CandidateID = &candidate
	token, e := stageToken()
	if e != nil {
		return e
	}
	stamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if e = insertFullTextSnapshot(ctx, tx, token, candidate, link, link, in.Description, stageHash(in.Description), stamp, "free", nil, []byte(`{"valid":true,"errors":[],"provider":"hh_response"}`)); e != nil {
		return e
	}
	row, e := readSettingsRow(ctx, tx, true)
	if e != nil {
		return e
	}
	view, e := settingsView(ctx, tx, row)
	if e != nil {
		return e
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil || !settings.Enabled {
		return ErrSettingsChanged
	}
	planner := SQLCandidateHandoffPlanner{Owner: settings.OwnerName}
	return (&CandidateHandoff{Planner: responsePlanner{planner}}).Enqueue(ctx, tx, job)
}

// Исключение только для сохранённого отклика и его собственного снимка.
// Браузер не может задать флаг обхода фильтров через payload задания.
func hasHHResponse(ctx context.Context, tx *sql.Tx, j Job) (bool, error) {
	if j.SourceID == nil || *j.SourceID != "hh" || j.CandidateID == nil {
		return false, nil
	}
	var applied bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM vacancy_candidates c
 JOIN vacancy_raw_snapshots s ON s.candidate_id=c.id AND s.source_url=c.vacancy_url
 JOIN company_vacancies v ON v.url=c.vacancy_url AND v.company_name=c.company_name_raw
 JOIN company_applications a ON a.vacancy_id=v.id
 WHERE c.id=? AND JSON_VALUE(s.diagnostics,'$.provider')='hh_response')`, *j.CandidateID).Scan(&applied)
	return applied, err
}

// Успешный импорт новой карточки должен оставить задание для воркера.
type responsePlanner struct{ SQLCandidateHandoffPlanner }

func (p responsePlanner) Next(ctx context.Context, tx *sql.Tx, job Job) (*CandidateStagePlan, error) {
	plan, e := p.SQLCandidateHandoffPlanner.Next(ctx, tx, job)
	if e == nil && plan == nil {
		return nil, ErrSettingsChanged
	}
	return plan, e
}
