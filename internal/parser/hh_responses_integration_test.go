//go:build mariadb && hhresponses

package parser

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestHHResponsesDisposable(t *testing.T) {
	dsn, gen := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	cfg, parseErr := mysql.ParseDSN(dsn)
	if parseErr != nil || cfg.Net != "unix" || !strings.HasPrefix(cfg.DBName, "test_") || gen == "" {
		t.Fatal("требуется одноразовая БД")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var actual string
	if err = db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&actual); err != nil || actual != gen {
		t.Fatal("неверное поколение")
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO app_catalog(id,data_json) VALUES(1,'{"companies":[{"name":"Demo","vacancySources":{"hh":"https://hh.ru/employer/45"}}],"agencies":[]}')`)
	exec(`INSERT INTO user_profiles(user_name,resume_md) VALUES('resumes:Alex','{"primary":1,"names":["A","B"]}')`)
	exec(`INSERT INTO firecrawl_settings(id,favorites_only,scheduler_json) VALUES(1,1,'{"enabled":true,"ownerName":"Alex","sourceIds":["hh"],"intervalDays":1}')`)
	exec("INSERT INTO vacancy_roles(id,name,stable_key) VALUES(1,'IT Manager','root-it')")
	exec("INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled) VALUES(1,'CI prompt',1)")
	row := HHResponse{Vacancy: "12345", ResumeID: 2, Status: "Просмотрен", Title: "Менеджер", Employer: "45", Name: "Demo"}
	check := func(expected string, admin bool) {
		t.Helper()
		result, e := ImportHHResponse(ctx, db, "Alex", admin, row)
		if e != nil || result != expected {
			t.Fatalf("%s: %q %v", expected, result, e)
		}
	}
	check("adminRequired", false)
	check("detail", true)
	row.Description = strings.Repeat("Работа в команде. ", 30)
	check("vacancy", true)
	check("unchanged", false)
	row.Status = "Приглашение"
	check("updated", false)
	check("unchanged", true)
	row.Status = "Неизвестный статус"
	check("unknownStatus", true)
	row.ResumeID = 1
	row.Status = "Отказ"
	check("created", false)
	var n int
	for q, want := range map[string]int{"SELECT COUNT(*) FROM company_applications": 2, "SELECT COUNT(*) FROM company_application_status_history": 3, "SELECT COUNT(*) FROM company_applications WHERE resume_id=2 AND status='Получил ответ'": 1, "SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'": 1} {
		if err = db.QueryRowContext(ctx, q).Scan(&n); err != nil || n != want {
			t.Fatal(q, n, err)
		}
	}
	// Имитация привязки штатным импортом. Фильтр избранного не должен
	// откатить обработку отклика на последнем шаге.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var candidate, company, vacancy int64
	err = tx.QueryRowContext(ctx, "SELECT c.id,c.company_id,v.id FROM vacancy_candidates c JOIN company_vacancies v ON v.url=c.vacancy_url WHERE c.external_job_id='12345'").Scan(&candidate, &company, &vacancy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE vacancy_candidates SET main_vacancy_id=? WHERE id=?", vacancy, candidate); err != nil {
		t.Fatal(err)
	}
	source := "hh"
	job := Job{Generation: gen, CompanyID: &company, CandidateID: &candidate, SourceID: &source}
	if x, e := readRelevanceSnapshot(ctx, tx, job, "Alex"); e != nil || x.VacancyID != vacancy {
		t.Fatal("снимок релевантности", e)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE vacancy_raw_snapshots SET diagnostics='{}' WHERE candidate_id=?", candidate); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO vacancy_source_parsing(company_id,source_id,source_url,enabled,auto_enabled,revision,next_run_at) VALUES(?,'hh','https://hh.ru/employer/45',1,1,1,1234)", company); err != nil {
		t.Fatal(err)
	}
	if _, e := readRelevanceSnapshot(ctx, tx, job, "Alex"); !errors.Is(e, ErrCandidateChanged) {
		t.Fatal("нарушен фильтр избранного", e)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	row.Vacancy = "98765"
	row.Employer = "69"
	row.Name = "New"
	check("adminRequired", false)
	check("company", true)
	check("unchanged", true)
	row.Vacancy = "98766"
	row.Name = "Новое название на HH"
	check("vacancy", true)
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM company_identity WHERE company_name='New'":                                                  1,
		"SELECT COUNT(*) FROM company_applications WHERE company_name='New'":                                              2,
		"SELECT COUNT(*) FROM company_vacancies WHERE company_name='New'":                                                 2,
		"SELECT COUNT(*) FROM vacancy_candidates WHERE company_name_raw='New' AND source_url='https://hh.ru/employer/69'": 2,
		"SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'":                                                 3,
	} {
		if err = db.QueryRowContext(ctx, q).Scan(&n); err != nil || n != want {
			t.Fatal(q, n, err)
		}
	}
	// Проверяем вход последней стадии до выполнения внешних моделей.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var link string
	if err = tx.QueryRowContext(ctx, `SELECT c.id,c.company_id,v.id,v.url FROM vacancy_candidates c JOIN company_vacancies v ON v.url=c.vacancy_url WHERE c.external_job_id='98765'`).Scan(&candidate, &company, &vacancy, &link); err != nil {
		t.Fatal(err)
	}
	job = Job{CompanyID: &company, CandidateID: &candidate, SourceID: &source}
	if url, e := importSourceURL(ctx, tx, job, Settings{}); e != nil || url != "https://hh.ru/employer/69" {
		t.Fatal("источник импорта", url, e)
	}
	if target, _, e := readImportTarget(ctx, tx, candidate, link, true); e != nil || target != vacancy {
		t.Fatal("повторная карточка", target, e)
	}
	if snap, e := ReadRawSnapshot(ctx, tx, candidate, link, source); e != nil || snap.Markdown != strings.TrimSpace(row.Description) {
		t.Fatal("снимок", e)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	row.Vacancy = "98767"
	row.Employer = "70"
	row.Name = " NEW "
	if _, err = ImportHHResponse(ctx, db, "Alex", true, row); err != ErrImportIdentityConflict {
		t.Fatal("совпадение названия", err)
	}
	exec(`UPDATE app_catalog SET data_json=JSON_SET(data_json,'$.agencies',JSON_ARRAY(JSON_OBJECT('name','Agency','vacancySources',JSON_OBJECT('hh','https://hh.ru/employer/78'))))`)
	row.Vacancy, row.Employer, row.Name, row.Status = "98768", "78", "Other", "Отказ"
	check("vacancy", true)
	check("unchanged", true)
	var aid, cid int64
	if err = db.QueryRowContext(ctx, `SELECT i.id,c.id FROM agency_identity i JOIN vacancy_candidates c ON c.agency_id=i.id JOIN scheduler_jobs j ON j.candidate_id=c.id AND j.agency_id=i.id JOIN company_vacancies v ON v.url=c.vacancy_url AND v.company_name=i.agency_name JOIN company_applications a ON a.vacancy_id=v.id WHERE i.agency_name='Agency' AND c.company_id IS NULL AND j.company_id IS NULL AND v.entity_type='agency' AND a.status='Отказ' AND NOT EXISTS(SELECT 1 FROM company_identity WHERE company_name IN ('Agency','Other'))`).Scan(&aid, &cid); err != nil {
		t.Fatal(err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	verified, _, err := readVerifiedHHLineage(ctx, tx, gen)
	if err != nil || !verified[hhCandidateKey{-aid, cid}] {
		t.Fatal("происхождение отклика", err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	row.Vacancy, row.Employer = "98769", "70"
	row.Name = "Rollback"
	exec("UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.enabled',false)")
	if _, err = ImportHHResponse(ctx, db, "Alex", true, row); err == nil {
		t.Fatal("не сработал откат")
	}
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM app_catalog WHERE data_json LIKE '%Rollback%'").Scan(&n); err != nil || n != 0 {
		t.Fatal("осталась компания", n, err)
	}

}
