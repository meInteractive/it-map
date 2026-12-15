//go:build mariadb && hhresponses

package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"itmap/internal/aiproviders"
	"itmap/internal/profiles"
	"itmap/internal/vacancies"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"itmap/internal/apifysettings"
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
		if e != nil || result.Result != expected {
			t.Fatalf("%s: %q %v", expected, result.Result, e)
		}
	}
	check("adminRequired", false)
	check("detail", true)
	row.Description = strings.Repeat("Работа в команде. ", 30)
	row.PublishedAt = "2025-12-07"
	check("vacancy", true)
	row.PublishedAt = ""
	var dated bool
	if err = db.QueryRowContext(ctx, "SELECT published_at='2025-12-07' AND loaded_at=UTC_DATE() FROM company_vacancies WHERE url='https://hh.ru/vacancy/12345'").Scan(&dated); err != nil || !dated {
		t.Fatal("дата публикации HH", err)
	}
	check("unchanged", false)
	syncDate := func(in HHResponse, admin bool, want string, need bool) {
		t.Helper()
		got, err := ImportHHResponse(ctx, db, "Alex", admin, in)
		if err != nil || got.Result != want || got.NeedDate != need {
			t.Fatal(got, err)
		}
	}
	syncDate(row, true, "unchanged", false)
	exec("UPDATE company_vacancies SET published_at=NULL WHERE id>0")
	syncDate(row, true, "unchanged", true)
	syncDate(row, false, "unchanged", false)
	date := HHResponse{ResumeID: 2, Vacancy: row.Vacancy, DateOnly: true, PublishedAt: "2025-12-07"}
	if _, err = ImportHHResponse(ctx, db, "Alex", false, date); err != ErrJobInput {
		t.Fatal("права", err)
	}
	date.PublishedAt = "2025-02-30"
	if _, err = ImportHHResponse(ctx, db, "Alex", true, date); err != ErrJobInput {
		t.Fatal("дата", err)
	}
	date.PublishedAt = "2025-12-07"
	row.Status = "Приглашение"
	syncDate(row, true, "updated", true)
	syncDate(date, true, "dated", false)
	date.PublishedAt = "2025-12-08"
	syncDate(date, true, "unchanged", false)
	syncDate(row, true, "unchanged", false)
	if err = db.QueryRowContext(ctx, "SELECT published_at='2025-12-07' AND loaded_at=UTC_DATE() FROM company_vacancies WHERE url='https://hh.ru/vacancy/12345'").Scan(&dated); err != nil || !dated {
		t.Fatal("дозагрузка даты", err)
	}
	check("unchanged", true)
	row.Status = "Неизвестный статус"
	check("unknownStatus", true)
	row.ResumeID = 1
	row.Status = "Отказ"
	check("created", false)
	var n int
	for q, want := range map[string]int{"SELECT COUNT(*) FROM company_applications": 2, "SELECT COUNT(*) FROM company_application_status_history": 3, "SELECT COUNT(*) FROM company_applications WHERE resume_id=2 AND status='Получил ответ'": 1, "SELECT COUNT(*) FROM scheduler_jobs WHERE type='extract_vacancy'": 1} {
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
	var placeholder string
	if err = tx.QueryRowContext(ctx, "SELECT description_md FROM company_vacancies WHERE id=?", vacancy).Scan(&placeholder); err != nil || placeholder != "" {
		t.Fatal("сырой текст в карточке", err)
	}
	hhSource := "hh"
	responseJob := Job{Type: "extract_vacancy", Generation: gen, CandidateID: &candidate, CompanyID: &company, SourceID: &hhSource}
	x, err := (ExtractionStageStore{Owner: "Alex"}).read(ctx, tx, responseJob)
	if err != nil || !x.Title.Applied || x.Prompt == "" {
		t.Fatal("структурирование отклика", err)
	}
	formatted := "## Обязанности\n" + strings.Repeat("Разработка и тестирование. ", 15)
	if err = publishHHResponseDescription(ctx, tx, x, formatted); err != nil {
		t.Fatal(err)
	}
	if err = publishHHResponseDescription(ctx, tx, x, "повтор"); err != nil {
		t.Fatal(err)
	}
	if target, e := readImportContentTarget(ctx, tx, "Demo", "https://career.example.org/job/1", row.Title, formatted); e != nil || target != vacancy {
		t.Fatal("публикация после HH", target, e)
	}
	if target, e := readImportContentTarget(ctx, tx, "Demo", "https://hh.ru/vacancy/66688", row.Title, row.Description); e != nil || target != 0 {
		t.Fatal("разные ID HH", target, e)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE vacancy_candidates SET main_vacancy_id=? WHERE id=?", vacancy, candidate); err != nil {
		t.Fatal(err)
	}
	source := "hh"
	job := Job{Generation: gen, CompanyID: &company, CandidateID: &candidate, SourceID: &source}
	if x, e := readRelevanceSnapshot(ctx, tx, job, "Alex"); e != nil || x.VacancyID != vacancy {
		t.Fatal("снимок релевантности", e)
	}
	for _, query := range []string{
		`INSERT INTO vacancy_roles(id,name,stable_key,parent_id) VALUES(2,'Role','leaf',1)`,
		`INSERT INTO user_profiles(user_name,resume_md) VALUES('Alex','one'),('resume2:Alex','two'),('resume3:Alex','two')`,
		`UPDATE user_profiles SET resume_md='{"primary":2,"names":["A","B","C"]}' WHERE user_name='resumes:Alex'`,
		`INSERT INTO system_prompts(kind,markdown) VALUES('relevance','CI')`,
		`INSERT INTO prompt_model_settings(kind,provider,openrouter_model,reasoning_effort) VALUES('relevance','openrouter','jev','auto')`,
	} {
		if _, e := tx.ExecContext(ctx, query); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := tx.ExecContext(ctx, "INSERT INTO vacancy_role_assignments VALUES(?,2)", vacancy); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := enqueueVacancyRelevance(ctx, tx, job, "Alex"); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := tx.QueryContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE type='score_relevance'")
	if e != nil {
		t.Fatal(e)
	}
	var jobs []Job
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			t.Fatal(e)
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if len(jobs) != 3 {
		t.Fatal("ожидалось три независимых задания", len(jobs))
	}
	store := RelevanceStageStore{Owner: "Alex"}
	for _, j := range jobs {
		plan, e := store.Prepare(ctx, tx, j)
		if e != nil || plan.Cached != nil {
			t.Fatal("подготовка", e)
		}
		item := plan.provenance.(relevanceSnapshot).Item
		if plan.Request.State.(map[string]any)["resumeMd"] != item.Markdown {
			t.Fatal("резюме")
		}
		if e := store.Revalidate(ctx, tx, j, plan); e != nil {
			t.Fatal(e)
		}
		var out AIStageOutput
		out.Generation.Model = "CI"
		out.Generation.Message.Content = []string{"0", "91", "62"}[item.ID-1]
		if e := store.Save(ctx, tx, j, plan, out); e != nil {
			t.Fatal(e)
		}
	}
	var best int
	if e := tx.QueryRowContext(ctx, "SELECT relevance FROM company_vacancy_user_state WHERE vacancy_id=? AND user_name='Alex'", vacancy).Scan(&best); e != nil || best != 91 {
		t.Fatal("максимум", best, e)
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
		"SELECT COUNT(*) FROM scheduler_jobs WHERE type='extract_vacancy'":                                                3,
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
	exec("UPDATE vacancy_roles SET stable_key='root-it-manager' WHERE id=1")
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	scope := Settings{Priorities: map[string]int64{"scan_source": 20}, OwnerName: "Alex", SourceIDs: []string{"hh"}, Enabled: true}
	saved := settingsRow{raw: []byte(`{"hhProfessionalRoles":{"1":{"revision":1,"roleIds":["107"]}},"hhKeywordSearch":{"root-it-manager":{"revision":1,"phrases":["менеджер"]}}}`)}
	now := time.Now().UnixMilli()
	for _, step := range []struct {
		enabled  bool
		favorite int
		want     int
	}{{false, 1, 0}, {true, 1, 0}, {true, 1, 2}, {true, 1, 2}} {
		if step.want > 0 {
			if _, err = tx.ExecContext(ctx, "INSERT IGNORE INTO company_user_state(user_name,company_name,favorite) VALUES('Alex','Agency',1)"); err != nil {
				t.Fatal(err)
			}
		}
		scope.AgenciesEnabled = step.enabled
		saved.favorite = int64(step.favorite)
		if err = queueHHStreams(ctx, tx, gen, scope, saved, now); err != nil {
			t.Fatal("расписание", err)
		}
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_jobs WHERE agency_id=? AND company_id IS NULL AND type='scan_source' AND JSON_VALUE(payload,'$.hhTransport')='rss'`, aid).Scan(&n); err != nil || n != step.want {
			t.Fatal("потоки RSS", n, err)
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE firecrawl_settings SET scheduler_json=JSON_MERGE_PATCH(scheduler_json,?, '{"agenciesEnabled":true}')`, string(saved.raw)); err != nil {
		t.Fatal(err)
	}
	scan, err := scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE agency_id=? AND type='scan_source' AND JSON_VALUE(payload,'$.hhKeyword.direction') IS NULL", aid))
	if err != nil {
		t.Fatal(err)
	}
	src, err := agencySource(ctx, tx, scan)
	if err != nil || !src.UsesRSS() {
		t.Fatal("транспорт", err)
	}
	op := apifysettings.OperationVersion{Generation: gen, CompanyID: -aid, SourceURL: src.URL, SourceRevision: src.Revision}
	executor := HHListingExecutor{Owner: "Alex"}
	if _, _, _, err = executor.hhScope(ctx, tx, scan, op); err == nil {
		t.Fatal("разрешён Apify")
	}
	name, hash, roles, err := executor.hhRSSScope(ctx, tx, scan, op)
	if err != nil || name != "Agency" || len(roles) != 1 {
		t.Fatal("проверка RSS", name, roles, err)
	}
	found, _, _, err := saveHHListingCandidate(ctx, tx, scan, name, src.URL, hhListingVacancy{Title: "PM", URL: "https://hh.ru/vacancy/99891", ExternalID: "99891"}, "http")
	if err != nil {
		t.Fatal(err)
	}
	from, to := hhKeywordWindow(time.Now())
	cur := hhListingCursor{Version: 1, Revision: 1, LineageVersion: 1, Profile: "rss", Operation: op, SchedulerHash: hash, ProfessionalRoles: roles, VacancyAgeDays: hhRSSAgeDays, MoscowFilter: true, DateFilterApplied: true, DateFrom: from, DateTo: to, CandidateIDs: []int64{found}, Done: true}
	cur.setSearchMode()
	if err = persistHHListingCursor(ctx, tx, "go399:"+scan.ID, "Alex", scan, cur, true); err != nil {
		t.Fatal(err)
	}
	if err = completeScheduledHH(ctx, tx, scan, "Alex", ""); err != nil {
		t.Fatal("завершение", err)
	}
	verified, _, err = readVerifiedHHLineage(ctx, tx, gen)
	if err != nil || !verified[hhCandidateKey{-aid, found}] || verified[hhCandidateKey{aid, found}] {
		t.Fatal("проверка владельца", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE vacancy_source_parsing SET config_json='{}' WHERE agency_id=?", aid); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = executor.hhRSSScope(ctx, tx, scan, op); err == nil {
		t.Fatal("смена транспорта во время запроса")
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

	exec("INSERT INTO user_profiles(user_name,resume_md) VALUES('Alex','one'),('resume2:Alex','two')")
	exec("INSERT INTO system_prompts(kind,markdown) VALUES('relevance','CI')")
	exec("INSERT INTO prompt_model_settings(kind,provider,openrouter_model,reasoning_effort) VALUES('relevance','openrouter','jev','auto')")
	if _, err = db.ExecContext(ctx, "UPDATE company_vacancies SET description_md='CI text' WHERE id=?", vacancy); err != nil {
		t.Fatal(err)
	}
	service := ManualRelevanceService{DB: db, Generator: resumeFixture{}}
	result, err := service.Recalculate(ctx, "Alex", vacancy)
	if err != nil || result.Relevance != 88 || result.RelevanceResume == nil || result.RelevanceResume.ID != 2 {
		t.Fatal(result, err)
	}
	list, err := (vacancies.Repository{DB: db}).List(ctx, "Alex", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range list.Vacancies {
		if v.ID == vacancy {
			if v.Relevance == nil || *v.Relevance != 88 || v.RelevanceResume == nil || v.RelevanceResume.Emoji != "🟢" {
				t.Fatal("максимум и эмодзи")
			}
			return
		}
	}
	t.Fatal("нет вакансии в списке")
}

type resumeFixture struct{}

func (resumeFixture) Automatic(ctx context.Context, r aiproviders.GenerationRequest, _ profiles.ModelInput, b aiproviders.Billing) (aiproviders.AIResult, error) {
	var result aiproviders.AIResult
	_, err := b.Run(ctx, json.RawMessage(`{"model":"CI","free":true}`), func(context.Context) (json.RawMessage, error) { return nil, nil })
	result.Model = "CI"
	result.Message.Content = map[string]string{"one": "31", "two": "88"}[r.State.(map[string]any)["resumeMd"].(string)]
	return result, err
}
