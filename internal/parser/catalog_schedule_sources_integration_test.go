//go:build mariadb && catalogsources

package parser

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"itmap/internal/apifysettings"
)

func TestMariaDBCatalogScheduleSourcesDisposable(t *testing.T) {
	dsn, expected := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	if dsn == "" || expected == "" {
		t.Fatal("нужна одноразовая MariaDB")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var actual string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&actual); err != nil || actual != expected {
		t.Fatal("не подтверждено одноразовое поколение")
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO app_catalog(id,data_json) VALUES(1,'{"companies":[
		{"name":"CI A","vacancySources":{"getmatch":"https://getmatch.ru/companies/a","hh":"https://hh.ru/employer/45"}},
		{"name":"CI B","vacancySources":{"getmatch":"https://getmatch.ru/companies/b","companySite":"https://example.org/jobs"}},
		{"name":"CI Invalid","vacancySources":{"getmatch":"https://example.org/jobs"}}
	],"agencies":[]}')`)
	exec("INSERT INTO company_identity(id,company_name) VALUES(1,'CI A')")
	exec("INSERT INTO company_crm(company_name) VALUES('CI A')")
	exec("INSERT INTO company_user_state(company_name,user_name,favorite) VALUES('CI A','CI',1)")
	exec(`INSERT INTO vacancy_source_parsing(company_id,source_id,source_url,enabled,auto_enabled,revision,next_run_at)
		VALUES(1,'getmatch','https://getmatch.ru/companies/a',0,0,8,1234)`)
	sync := func(favorites int64, sources ...string) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = syncCatalogScheduleSources(ctx, tx, Settings{SourceIDs: sources, OwnerName: "CI"}, favorites, "getmatch", "hh", "companySite"); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sync(1, "getmatch")
	if count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE source_id='getmatch' AND company_id=1 AND enabled=1 AND auto_enabled=1 AND revision=8 AND next_run_at=1234") != 1 ||
		count("SELECT COUNT(*) FROM vacancy_source_parsing") != 1 {
		t.Fatal("фильтр избранного или существующее расписание нарушены")
	}
	sync(0, "hh", "getmatch")
	sync(0, "hh", "getmatch")
	if count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE source_id='getmatch'") != 2 ||
		count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE source_id='hh'") != 1 ||
		count("SELECT COUNT(*) FROM vacancy_source_parsing") != 3 {
		t.Fatal("ссылки не включены по общим настройкам или созданы лишние источники")
	}
	exec(`UPDATE app_catalog SET data_json=JSON_SET(data_json,'$.companies[0].vacancySources.getmatch','https://getmatch.ru/companies/new-a') WHERE id=1`)
	sync(0, "getmatch")
	if count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE source_id='getmatch' AND company_id=1 AND source_url='https://getmatch.ru/companies/new-a' AND revision=9 AND next_run_at IS NULL") != 1 {
		t.Fatal("замена ссылки не обновила ревизию и расписание")
	}
	exec(`INSERT INTO firecrawl_settings(id,enabled,key_encrypted,favorites_only,scheduler_json) VALUES
		(1,1,'CI_SYNTHETIC',1,'{"enabled":true,"ownerName":"CI","sourceIds":["getmatch"],"intervalDays":1}')`)
	r := RunRepository{DB: db, Generation: expected}
	run, err := r.Begin(ctx, RunOptions{RequestID: "CI_CATALOG_SOURCES"})
	if err != nil || !run.Acquired {
		t.Fatalf("не получена аренда планировщика: %v", err)
	}
	schedule := func() {
		t.Helper()
		if err := r.ScheduleCompanySites(ctx, run.Run.ID, "CI"); err != nil {
			t.Fatal(err)
		}
	}
	schedule()
	if count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='scan_source' AND source_id='getmatch' AND company_id=1") != 1 ||
		count("SELECT COUNT(*) FROM scheduler_jobs") != 1 {
		t.Fatal("режим избранного поставил задания вне избранного")
	}

	exec(`UPDATE firecrawl_settings SET favorites_only=0, scheduler_json=JSON_SET(scheduler_json,'$.sourceIds',JSON_ARRAY('companySite')) WHERE id=1`)
	schedule()
	if count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='scan_source' AND source_id='getmatch'") != 1 ||
		count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='scan_source' AND source_id='companySite'") != 1 {
		t.Fatal("при выключении Getmatch создалось новое задание или остановился включённый источник")
	}

	exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.sourceIds',JSON_ARRAY('companySite','getmatch')) WHERE id=1`)
	schedule()
	schedule()
	if count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='scan_source' AND source_id='getmatch'") != 2 ||
		count("SELECT COUNT(DISTINCT company_id) FROM scheduler_jobs WHERE type='scan_source' AND source_id='getmatch'") != 2 ||
		count("SELECT COUNT(*) FROM scheduler_jobs") != 3 {
		t.Fatal("режим всего каталога не добавил второй источник или создал дубликат")
	}
}

func TestMariaDBHHKeywordScheduleDisposable(t *testing.T) {
	dsn, expected := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	if dsn == "" || expected == "" {
		t.Fatal("requires disposable MariaDB")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var actual string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&actual); err != nil || actual != expected {
		t.Fatal("not the disposable generation")
	}
	t.Run("manual RSS keyword run", func(t *testing.T) {
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`INSERT INTO app_catalog(id,data_json) VALUES(1,'{"companies":[
			{"name":"CI Journalist","vacancySources":{"hh":"https://hh.ru/employer/789"}}
		],"agencies":[]}') ON DUPLICATE KEY UPDATE data_json=VALUES(data_json)`)
		exec("INSERT INTO company_identity(id,company_name) VALUES(782202,'CI Journalist')")
		exec(`INSERT INTO firecrawl_settings(id,favorites_only,scheduler_json) VALUES(1,0,
			'{"enabled":true,"ownerName":"CI","sourceIds":["hh"],"intervalDays":1,
			"hhKeywordSearch":{"root-journalist":{"revision":2,"phrases":["репортёр"]}}}')
			ON DUPLICATE KEY UPDATE scheduler_json=VALUES(scheduler_json), favorites_only=0`)
		exec(`INSERT INTO vacancy_roles(id,name,stable_key,sort_order) VALUES(782202,'CI Journalist','root-journalist',1)`)
		exec(`INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled) VALUES(782202,'CI prompt',1)`)
		exec(`INSERT INTO vacancy_source_parsing(company_id,source_id,source_url,enabled,auto_enabled,revision,next_run_at,config_json)
			VALUES(782202,'hh','https://hh.ru/employer/789',1,1,7,98765,'{"hhTransport":"rss"}')`)
		repo := SettingsRepository{DB: db}
		input := HHKeywordRunInput{Generation: expected, RequestID: "948d8966-c538-450b-8eda-d9c76f30159a", CompanyID: 782202, Direction: "root-journalist", Revision: 2}
		first, err := repo.QueueHHKeywordRun(ctx, input)
		if err != nil || first.JobID == "" {
			t.Fatal("queue manual RSS", err)
		}
		if again, err := repo.QueueHHKeywordRun(ctx, input); err != nil || again != first {
			t.Fatal("replay changed job", err)
		}
		input.RequestID = "9c2a36f4-faf4-4fdc-bde3-a24bda9079a4"
		if _, err := repo.QueueHHKeywordRun(ctx, input); !errors.Is(err, ErrRunBusy) {
			t.Fatal("active scan was duplicated", err)
		}
		input.Revision = 1
		if _, err := repo.QueueHHKeywordRun(ctx, input); !errors.Is(err, ErrSettingsChanged) {
			t.Fatal("outdated phrases were queued", err)
		}
		var payload []byte
		var next int64
		if err := db.QueryRowContext(ctx, "SELECT payload FROM scheduler_jobs WHERE id=?", first.JobID).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		job := Job{Payload: payload}
		p := hhScanPayload(job)
		if p.Manual == nil || !*p.Manual || p.Keyword == nil || p.Keyword.Direction != input.Direction ||
			validateHHKeywordSource(job, "https://hh.ru/employer/789", 7) != nil {
			t.Fatal("invalid manual search payload")
		}
		if err := db.QueryRowContext(ctx, "SELECT next_run_at FROM vacancy_source_parsing WHERE company_id=782202 AND source_id='hh'").Scan(&next); err != nil || next != 98765 {
			t.Fatal("role scan schedule changed", next, err)
		}
	})
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	start := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduler_attempts(id,job_id,run_id,type,started_at,status)
		VALUES('ci-keyword-attempt','ci-role-job','ci-run','scan_source',?,'running')`, start); err != nil {
		t.Fatal(err)
	}
	company := int64(782201)
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduler_jobs
		(id,generation,dedupe_key,type,company_id,source_id,status,priority,run_after,created_at,updated_at)
		VALUES('ci-role-job',?,'ci-role','scan_source',?,'hh','running',80,?,?,?)`, expected, company, start, start, start); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "ci-role-job", Generation: expected, CompanyID: &company,
		Payload: []byte(`{"manual":false,"hhTransport":"rss"}`)}
	cursor := hhListingCursor{Profile: "rss", ProfessionalRoles: []string{"73"}, Operation: apifysettings.OperationVersion{
		SourceURL: "https://hh.ru/employer/456", SourceRevision: 7,
	}}
	row := settingsRow{raw: []byte(`{"hhKeywordSearch":{"root-it-manager":{"revision":2,"phrases":["AI","LLM"]},"root-journalist":{"revision":3,"phrases":["редактор"]}}}`)}
	for _, offset := range []int64{0, 100000} {
		if err := scheduleHHKeywords(ctx, tx, job, cursor, row, 80, start+3600000+offset); err != nil {
			t.Fatal(err)
		}
	}
	for _, spec := range []struct {
		direction string
		revision  int64
		delay     time.Duration
	}{{"root-it-manager", 2, 6 * time.Hour}, {"root-journalist", 3, 7 * time.Hour}} {
		direction, revision := spec.direction, spec.revision
		var created, due int64
		var count int
		var raw string
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(MIN(run_after),0),COALESCE(MIN(created_at),0),COALESCE(MIN(payload),'{}')
			FROM scheduler_jobs WHERE company_id=? AND generation=? AND status='pending'
				AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.hhKeyword.direction'))=?`, company, expected, direction).Scan(&count, &due, &created, &raw); err != nil {
			t.Fatal(err)
		}
		payload := hhScanPayload(Job{Payload: []byte(raw)})
		if count != 1 || due != start+spec.delay.Milliseconds() || created != start+3600000 ||
			payload.Transport != "rss" || payload.SourceRevision != 7 || payload.Keyword == nil ||
			payload.Keyword.Direction != direction || payload.Keyword.Revision != revision || !payload.Keyword.valid() {
			t.Fatalf("invalid delayed keyword job: count=%d due=%d payload=%+v", count, due, payload)
		}
	}
}
