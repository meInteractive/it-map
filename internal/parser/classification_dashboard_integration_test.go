//go:build mariadb && classificationdashboard

package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"itmap/internal/aiproviders"

	_ "github.com/go-sql-driver/mysql"
)

func TestMariaDBClassificationDashboardDisposable(t *testing.T) {
	dsn, expected := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	if dsn == "" || expected == "" {
		t.Fatal("нужна одноразовая MariaDB с идентификатором поколения")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var generation string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&generation); err != nil || generation != expected {
		t.Fatal("одноразовое поколение не подтверждено")
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const prompt = "Синтетический промт"
	titleHash := stageHash("Синтетическая вакансия")
	exec("INSERT INTO vacancy_roles(id,stable_key,name) VALUES(1,'synthetic','Направление'),(2,'blank','Пустое')")
	exec("INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled) VALUES(1,?,1),(2,?,1)", prompt, "\u00A0\n\t")
	for id := 1; id <= 3; id++ {
		exec(`INSERT INTO vacancy_candidates(id,creation_token,title_raw,title_hash,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at)
			VALUES(?,UUID(),'Синтетическая вакансия',?,'manual','2026-01-01','2026-01-01','2026-01-01','2026-01-01')`, id, titleHash)
	}
	exec(`INSERT INTO vacancy_classification_attempts(id,candidate_id,title_raw,title_hash,title_revision,model_key,model_id,requested_roles_json,errors_json,outcome,classified_at,duration_ms)
		VALUES('fail',2,'Синтетическая вакансия',?,1,?,NULL,'[]',?,'error','2026-01-01',5),
		('success',3,'Синтетическая вакансия',?,1,?,?,'[]','[]','complete','2026-01-01',5)`,
		titleHash, aiproviders.JEVModelID, `[{"roleId":1,"promptVersion":"`+stageHash(prompt)+`"}]`, titleHash, aiproviders.JEVModelID, aiproviders.JEVModelID)
	exec(`INSERT INTO vacancy_classifications(candidate_id,attempt_id,root_role_id,root_role_name,decision,model_key,model_id,prompt_version,prompt_revision,title_hash,title_revision,classified_at)
		VALUES(3,'success',1,'Направление','match',?,?,?,0,?,1,'2026-01-01')`, aiproviders.JEVModelID, aiproviders.JEVModelID, stageHash(prompt), titleHash)
	const currentID, oldID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	exec(`INSERT INTO vacancy_classification_jobs(id,generation,request_key,state,items_json,created_at,updated_at)
		VALUES(?,?,'current','running',?,1,2),(?,'00000000-0000-0000-0000-000000000000','old','completed','[]',1,2)`,
		currentID, generation, `[{"id":3,"outcome":"complete","status":"accepted","log":[{"costUsd":0.01},{"reused":true},{}]}]`, oldID)
	repo := ClassificationDashboardRepository{DB: db}
	dashboard, err := repo.ReadClassificationDashboard(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stats := dashboard.Statistics
	if stats.ActiveRoles != 1 || stats.Total != 3 || stats.Pending != 2 || stats.Accepted != 1 || stats.Errors != 1 {
		t.Fatalf("неверные счётчики: %+v", stats)
	}
	if len(dashboard.Jobs) != 1 {
		t.Fatalf("неверные пакеты: %+v", dashboard.Jobs)
	}
	job := dashboard.Jobs[0]
	if job.State != "paused" || job.Accepted != 1 || job.CostUSD != 0.01 || job.Requests != 2 || job.Reused != 1 || job.UnknownCostRequests != 1 {
		t.Fatalf("неверный результат пакета: %+v", job)
	}
	if _, err := repo.ReadClassificationBatch(ctx, oldID); !errors.Is(err, ErrClassificationJobMissing) {
		t.Fatalf("пакет из прежнего поколения доступен: %v", err)
	}
	exec(`INSERT INTO company_identity(id,company_name) VALUES(1,'Синтетическая компания')`)
	exec(`UPDATE vacancy_candidates SET company_id=1,source_id='companySite'`)
	exec(`INSERT INTO firecrawl_settings(id,favorites_only,scheduler_json) VALUES(1,0,'{"enabled":true,"ownerName":"Eugene","sourceIds":["companySite"],"dayBudgetUsd":1,"monthBudgetUsd":2}')`)
	const intentID = "33333333-3333-4333-8333-333333333333"
	candidateID := int64(3)
	input := ClassificationJobInput{RequestID: intentID, CandidateID: &candidateID, Limit: 5, Force: true}
	if _, err := repo.SubmitClassification(ctx, generation, input); !errors.Is(err, ErrJobInput) {
		t.Fatalf("принудительный запрос без подтверждения принят: %v", err)
	}
	input.Confirmed = true
	if _, err := repo.SubmitClassification(ctx, "00000000-0000-0000-0000-000000000000", input); !errors.Is(err, ErrSettingsGeneration) {
		t.Fatalf("принято действие после смены поколения: %v", err)
	}
	submission, err := repo.SubmitClassification(ctx, generation, input)
	if err != nil || submission.Queued != 1 || len(submission.JobIDs) != 1 {
		t.Fatalf("ошибка постановки: %+v %v", submission, err)
	}
	replay, err := repo.SubmitClassification(ctx, generation, input)
	if err != nil || len(replay.JobIDs) != 1 || replay.JobIDs[0] != submission.JobIDs[0] {
		t.Fatalf("повтор запроса создал новый пакет: %+v %v", replay, err)
	}
	batchID := submission.JobIDs[0]
	queued, err := repo.ReadClassificationBatch(ctx, batchID)
	if err != nil || queued.State != "queued" || queued.Selected != 1 || queued.Reason != "" {
		t.Fatalf("неверное состояние очереди: %+v %v", queued, err)
	}
	queuedJob, err := scanJob(db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", queued.Items[0].schedulerJobID))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := (TitleStageStore{Owner: "Eugene"}).Prepare(ctx, tx, queuedJob)
	tx.Rollback()
	if err != nil || plan.Cached != nil || len(plan.TitleRoles) != 1 {
		t.Fatalf("принудительный пересчёт переиспользовал старое решение: %+v %v", plan, err)
	}
	exec("UPDATE scheduler_jobs SET status='failed',reason_code='money_uncertain' WHERE id=?", queuedJob.ID)
	if err := repo.ResumeClassification(ctx, generation, batchID); !errors.Is(err, ErrClassificationResumeBlocked) {
		t.Fatalf("разрешён повтор неизвестного результата: %v", err)
	}
	exec("UPDATE scheduler_jobs SET reason_code='invalid_output' WHERE id=?", queuedJob.ID)
	paused, err := repo.ReadClassificationBatch(ctx, batchID)
	if err != nil || !paused.CanResume || paused.State != "paused" {
		t.Fatalf("безопасный повтор не отображается: %+v %v", paused, err)
	}
	if err := repo.ResumeClassification(ctx, generation, batchID); err != nil {
		t.Fatalf("безопасное возобновление не удалось: %v", err)
	}
	exec("UPDATE scheduler_jobs SET status='completed' WHERE id=?", queuedJob.ID)
	done, err := repo.ReadClassificationBatch(ctx, batchID)
	if err != nil || done.State != "completed" || done.Accepted != 1 {
		t.Fatalf("неверный результат завершённого задания: %+v %v", done, err)
	}

	t.Run("manual-details", func(t *testing.T) {
		const vacancyURL = "https://careers.example.org/jobs/synthetic"
		exec("UPDATE vacancy_candidates SET vacancy_url=? WHERE id=?", vacancyURL, candidateID)
		exec("INSERT INTO vacancy_source_parsing(company_id,source_id,source_url,enabled) VALUES(1,'companySite','https://careers.example.org/jobs',1)")
		details := ManualDetailRepository{DB: db}
		dashboard, err := details.ReadDetails(ctx)
		if err != nil || dashboard.Statistics["pendingFetch"] != 1 || len(dashboard.Candidates) != 1 {
			t.Fatalf("неверное состояние полных текстов: %+v %v", dashboard, err)
		}
		view, err := details.ReadDetail(ctx, candidateID)
		if err != nil || !view.Eligible || view.RawStatus != "missing" {
			t.Fatalf("неверная карточка: %+v %v", view, err)
		}
		input := ManualDetailInput{RequestID: "44444444-4444-4444-8444-444444444444", CandidateID: &candidateID, Limit: 1, Action: "refresh"}
		if _, err = details.SubmitDetails(ctx, generation, input); !errors.Is(err, ErrJobInput) {
			t.Fatalf("повторная платная загрузка без подтверждения: %v", err)
		}
		input.Action = "pipeline"
		queued, err := details.SubmitDetails(ctx, generation, input)
		if err != nil || queued.Queued != 1 || len(queued.JobIDs) != 1 {
			t.Fatalf("обработка текста не поставлена в очередь: %+v %v", queued, err)
		}
		batch, err := details.ReadDetailBatch(ctx, queued.JobIDs[0])
		if err != nil || batch.Selected != 1 || batch.State != "queued" {
			t.Fatalf("неверный пакет: %+v %v", batch, err)
		}
		first, err := scanJob(db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", batch.Items[0].JobID))
		if err != nil || first.Type != "fetch_full_text" {
			t.Fatalf("ожидалась загрузка: %+v %v", first, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		handoff := CandidateHandoff{Planner: SQLCandidateHandoffPlanner{Owner: "Eugene"}}
		err = handoff.Enqueue(ctx, tx, first)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		exec("UPDATE scheduler_jobs SET status='completed' WHERE id=?", first.ID)
		second, err := scanJob(db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", batch.Items[0].NextID))
		if err != nil || second.Type != "extract_vacancy" {
			t.Fatalf("ожидалось структурирование: %+v %v", second, err)
		}
		tx, err = db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = handoff.Enqueue(ctx, tx, second)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		var jobs int
		err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_jobs WHERE JSON_UNQUOTE(JSON_EXTRACT(payload,'$.detailBatchId'))=?`, batch.ID).Scan(&jobs)
		if err != nil || jobs != 2 {
			t.Fatalf("ручная обработка продолжилась за границу структурирования: %d %v", jobs, err)
		}
		exec("UPDATE scheduler_jobs SET status='failed',reason_code='invalid_output' WHERE id=?", second.ID)
		batch, err = details.ReadDetailBatch(ctx, batch.ID)
		if err != nil || !batch.CanResume || batch.State != "paused" {
			t.Fatalf("повтор не отображается: %+v %v", batch, err)
		}
		if err := details.ResumeDetails(ctx, generation, batch.ID); err != nil {
			t.Fatal(err)
		}
		exec("UPDATE scheduler_jobs SET status='completed' WHERE id=?", second.ID)
		batch, err = details.ReadDetailBatch(ctx, batch.ID)
		if err != nil || batch.State != "completed" || batch.Completed != 1 {
			t.Fatalf("неверное завершение: %+v %v", batch, err)
		}
	})

	t.Run("manual-import", func(t *testing.T) {
		const url = "https://careers.example.org/jobs/synthetic"
		const title = "Синтетическая вакансия"
		const body = "Описание тестовой вакансии. Команда проектирует и поддерживает сервисы, проверяет результаты и улучшает производительность."
		const stamp = "2026-01-01T00:00:00.000Z"
		exec("UPDATE vacancy_candidates SET canonical_url=?,source_url='https://careers.example.org/jobs' WHERE id=?", url, candidateID)
		exec("INSERT INTO vacancy_roles(id,stable_key,name,parent_id) VALUES(3,'synthetic-leaf','Конечная роль',1)")
		exec("INSERT INTO app_catalog(id,data_json) VALUES(1,?)", `{"companies":[{"name":"Синтетическая компания","jobs":[]}],"agencies":[]}`)
		exec(`INSERT INTO vacancy_raw_snapshots(id,candidate_id,source_url,final_url,markdown_raw,content_hash,fetched_at,firecrawl_mode,content_status,diagnostics,created_at)
			VALUES('synthetic-snapshot',?,?,?,?,?,?,'free','valid','{}',?)`, candidateID, url, url, body, stageHash(body), stamp, stamp)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		config, err := readExtractionSettings(ctx, tx, extractionSnapshot{}, false)
		tx.Rollback()
		if err != nil {
			t.Fatal(err)
		}
		extraction := map[string]any{"title": title, "description_md": body}
		for _, field := range []string{"employer_name", "location", "work_format", "employment_type", "level", "salary_from", "salary_to", "salary_currency", "salary_period", "salary_tax_type", "responsibilities", "requirements", "conditions", "published_at", "language"} {
			extraction[field] = nil
		}
		extraction["level"] = "Middle"
		raw, err := json.Marshal(extraction)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO vacancy_extractions(id,candidate_id,snapshot_id,provider,model_id,config_hash,prompt_version,schema_version,extracted_data,processed_at,duration_ms,status)
			VALUES('synthetic-extract',?,'synthetic-snapshot',?,'synthetic',?,?,?, ?,?,1,'success')`,
			candidateID, config.Config.Provider, config.ConfigHash, config.PromptHash, ExtractionSchemaVersion, string(raw), stamp)
		repo := ManualImportRepository{DB: db}
		const requestID = "55555555-5555-4555-8555-555555555555"
		input := ManualImportPreviewInput{CandidateIDs: []int64{candidateID}, RequestID: requestID}
		missing, err := repo.Preview(ctx, generation, input)
		if err != nil || missing.Plans[0].Code != "roles_pending" {
			t.Fatalf("не показано отсутствие ролей: %+v %v", missing, err)
		}
		queued, err := repo.QueueRoles(ctx, generation, candidateID)
		if err != nil || queued.Queued != 1 {
			t.Fatalf("роли не поставлены в очередь: %+v %v", queued, err)
		}
		tx, err = db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		settings, err := readManualDetailSettings(ctx, tx)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		p, err := readManualImportCandidate(ctx, tx, generation, candidateID, settings)
		tx.Rollback()
		if err != nil {
			t.Fatal(err)
		}
		l := p.snapshot
		exec(`INSERT INTO vacancy_role_results(id,candidate_id,snapshot_id,input_hash,tree_hash,prompt_version,config_hash,model_id,provider,role_ids,status,processed_at,duration_ms)
			VALUES('synthetic-roles',?,'synthetic-snapshot',?,?,?,?,'synthetic',?,'[3]','success',?,1)`,
			candidateID, l.InputHash, l.TreeHash, l.PromptHash, l.ConfigHash, l.Config.Provider, stamp)
		exec("INSERT INTO company_crm(company_name) VALUES('Синтетическая компания')")
		exec(`INSERT INTO company_vacancies(id,company_name,entity_type,url,title,description_md)
			VALUES(41,'Синтетическая компания','company','https://other.example.org/jobs/1',?,'Ручное описание')`, title)
		duplicates, err := repo.Preview(ctx, generation, input)
		if err != nil || duplicates.Plans[0].Status != "possible_duplicate" || duplicates.Plans[0].PossibleDuplicates[0].ID != 41 {
			t.Fatalf("дубль не показан: %+v %v", duplicates, err)
		}
		target := int64(41)
		input.Resolutions = map[string]ImportResolution{"3": {ExistingVacancyID: &target}}
		preview, err := repo.Preview(ctx, generation, input)
		if err != nil || preview.Plans[0].Status != "update" {
			t.Fatalf("предпросмотр: %+v %v", preview, err)
		}
		if _, err := repo.Run(ctx, generation, preview.Batch.ID); !errors.Is(err, ErrManualImportConfirmation) {
			t.Fatalf("запуск без подтверждения: %v", err)
		}
		exec("UPDATE company_vacancies SET description_md='Изменено после просмотра' WHERE id=41")
		stale, err := repo.Confirm(ctx, generation, preview.Batch.ID)
		if err != nil || stale.Completed != 0 || stale.State != "completed" {
			t.Fatalf("устаревший план выполнен: %+v %v", stale, err)
		}
		preview, err = repo.Preview(ctx, generation, input)
		if err != nil {
			t.Fatal(err)
		}
		done, err := repo.Confirm(ctx, generation, preview.Batch.ID)
		if err != nil || done.Completed != 1 {
			t.Fatalf("импорт не выполнен: %+v %v", done, err)
		}
		replayed, err := repo.Confirm(ctx, generation, preview.Batch.ID)
		if err != nil || replayed.Completed != 1 {
			t.Fatalf("повтор подтверждения: %+v %v", replayed, err)
		}
		var description string
		var linked int64
		if err := db.QueryRowContext(ctx, "SELECT description_md FROM company_vacancies WHERE id=41").Scan(&description); err != nil || description != "Изменено после просмотра" {
			t.Fatalf("ручное описание изменилось: %q %v", description, err)
		}
		if err := db.QueryRowContext(ctx, "SELECT main_vacancy_id FROM vacancy_candidates WHERE id=?", candidateID).Scan(&linked); err != nil || linked != 41 {
			t.Fatalf("нет связи с карточкой: %d %v", linked, err)
		}
		history, err := (CandidateImportReader{DB: db}).ImportHistory(ctx, candidateID)
		if err != nil || len(history) != 2 || history[0].BatchID == nil || *history[0].BatchID != preview.Batch.ID {
			t.Fatalf("неверная история: %+v %v", history, err)
		}
		const otherURL = "https://careers.example.org/jobs/another"
		exec(`INSERT INTO vacancy_candidates(id,creation_token,company_id,title_raw,title_hash,acquisition_method,source_id,source_url,vacancy_url,canonical_url,first_seen_at,last_seen_at,created_at,updated_at)
			SELECT 4,UUID(),company_id,title_raw,title_hash,acquisition_method,source_id,source_url,?,?,first_seen_at,last_seen_at,created_at,updated_at FROM vacancy_candidates WHERE id=3`, otherURL, otherURL)
		exec(`INSERT INTO vacancy_classification_attempts(id,candidate_id,title_raw,title_hash,title_revision,model_key,model_id,requested_roles_json,errors_json,outcome,classified_at,duration_ms)
			SELECT 'second-attempt',4,title_raw,title_hash,title_revision,model_key,model_id,requested_roles_json,errors_json,outcome,classified_at,duration_ms FROM vacancy_classification_attempts WHERE id='success'`)
		exec(`INSERT INTO vacancy_classifications(candidate_id,attempt_id,root_role_id,root_role_name,decision,model_key,model_id,prompt_version,prompt_revision,title_hash,title_revision,classified_at)
			SELECT 4,'second-attempt',root_role_id,root_role_name,decision,model_key,model_id,prompt_version,prompt_revision,title_hash,title_revision,classified_at FROM vacancy_classifications WHERE candidate_id=3`)
		exec(`INSERT INTO vacancy_raw_snapshots(id,candidate_id,source_url,final_url,markdown_raw,content_hash,fetched_at,firecrawl_mode,content_status,diagnostics,created_at)
			SELECT 'second-snapshot',4,?,?,markdown_raw,content_hash,fetched_at,firecrawl_mode,content_status,diagnostics,created_at FROM vacancy_raw_snapshots WHERE id='synthetic-snapshot'`, otherURL, otherURL)
		exec(`INSERT INTO vacancy_extractions(id,candidate_id,snapshot_id,provider,model_id,config_hash,prompt_version,schema_version,extracted_data,processed_at,duration_ms,status)
			SELECT 'second-extract',4,'second-snapshot',provider,model_id,config_hash,prompt_version,schema_version,extracted_data,processed_at,duration_ms,status FROM vacancy_extractions WHERE id='synthetic-extract'`)
		tx, err = db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, err = readManualImportCandidate(ctx, tx, generation, 4, settings)
		tx.Rollback()
		if err != nil {
			t.Fatal(err)
		}
		l = p.snapshot
		exec(`INSERT INTO vacancy_role_results(id,candidate_id,snapshot_id,input_hash,tree_hash,prompt_version,config_hash,model_id,provider,role_ids,status,processed_at,duration_ms)
			VALUES('second-roles',4,'second-snapshot',?,?,?,?,'synthetic',?,'[3]','success',?,1)`, l.InputHash, l.TreeHash, l.PromptHash, l.ConfigHash, l.Config.Provider, stamp)
		create, err := repo.Preview(ctx, generation, ManualImportPreviewInput{CandidateIDs: []int64{4},
			RequestID: "66666666-6666-4666-8666-666666666666", Resolutions: map[string]ImportResolution{"4": {CreateNew: true}}})
		if err != nil || create.Plans[0].Status != "create" {
			t.Fatalf("не удалось подтвердить отдельную публикацию: %+v %v", create, err)
		}
		done, err = repo.Confirm(ctx, generation, create.Batch.ID)
		if err != nil || done.Completed != 1 {
			t.Fatalf("отдельная вакансия не создана: %+v %v", done, err)
		}
		if err := db.QueryRowContext(ctx, "SELECT main_vacancy_id FROM vacancy_candidates WHERE id=4").Scan(&linked); err != nil || linked == 41 {
			t.Fatalf("не создана новая карточка: %d %v", linked, err)
		}

	})

}
