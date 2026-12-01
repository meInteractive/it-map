//go:build mariadb && catalogsources

package parser

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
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
