//go:build mariadb && catalogsources

package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"itmap/internal/apifyruns"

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
		exec("UPDATE scheduler_jobs SET status='completed' WHERE id=?", first.JobID)
		raw := []byte(`{"hhKeywordSearch":{"root-journalist":{"revision":2,"phrases":["репортёр"]}},
			"hhProfessionalRoles":{"782202":{"revision":1,"roleIds":["156"]}}}`)
		start := time.Date(2026, time.December, 10, 8, 0, 0, 0, moscow).UnixMilli()
		// Старый ручной поиск занимает тот же уникальный слот, что и поиск по ролям.
		for _, tc := range []struct {
			name, status string
			revision     int
			replace      bool
		}{
			{"old manual with failed attempt", "pending", 6, true},
			{"current", "pending", 7, false},
			{"running", "running", 6, false},
			{"reserved", "pending", 6, false},
			{"unknown payment", "pending", 6, false},
			{"progress", "pending", 6, false},
			{"untouched", "pending", 0, true},
			{"keyword", "pending", 6, true},
			{"saved run", "pending", 6, false},
			{"missing revision", "pending", 6, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				write := func(q string, args ...any) {
					t.Helper()
					if _, err := tx.ExecContext(ctx, q, args...); err != nil {
						t.Fatal(err)
					}
				}
				const id = "45b1d297-3ff9-49fe-a413-85ace3ac22f5"
				const url = "https://hh.ru/employer/789"
				write(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,source_id,status,payload,priority,run_after,created_at,updated_at)
				VALUES(?,?,'old','scan_source',782202,'hh',?,JSON_OBJECT('manual',true,'sourceRevision',?,'sourceUrl',?),20,1,1,1)`, id, expected, tc.status, tc.revision, url)
				if tc.name == "keyword" {
					write(`UPDATE scheduler_jobs SET payload=JSON_SET(payload,'$.manual',false,'$.hhDirection','root-journalist','$.hhKeyword',JSON_OBJECT('direction','root-journalist','revision',2,'phrases',JSON_ARRAY('репортёр'))) WHERE id=?`, id)
				}
				if tc.name == "missing revision" {
					write(`UPDATE scheduler_jobs SET payload=JSON_REMOVE(payload,'$.sourceRevision') WHERE id=?`, id)
				}
				if tc.name != "untouched" && tc.name != "keyword" && tc.name != "missing revision" {
					var c hhListingCursor
					c.Version = 1
					if tc.name == "saved run" {
						c.RunID = "saved"
					}
					c.Operation.Generation = expected
					c.Operation.CompanyID = 782202
					c.Operation.SourceRevision = int64(tc.revision)
					c.Operation.SourceURL = url
					if tc.name == "progress" {
						c.Offset = 1
					}
					data, err := json.Marshal(c)
					if err != nil {
						t.Fatal(err)
					}
					write(`INSERT INTO vacancy_discovery_runs(id,user_name,generation,company_id,source_id,source_url,source_revision,settings_revision,result_json,created_at,expires_at)
					VALUES(?, 'CI',?,782202,'hh',?,?,1,?,1,2)`, "go399:"+id, expected, url, tc.revision, string(data))
					write(`INSERT INTO scheduler_attempts(id,job_id,run_id,type,started_at,finished_at,status,cost_usd)
					VALUES('old-attempt',?,'test','scan_source',1,2,'failed',0)`, id)
					if tc.name == "reserved" {
						write("UPDATE scheduler_attempts SET reserved_usd=1 WHERE job_id=?", id)
					}
					if tc.name == "unknown payment" {
						key, err := apifyruns.HHOperationIdentity(c.Operation, "listing:go399:"+id+":0", c.options())
						if err != nil {
							t.Fatal(err)
						}
						write(`INSERT INTO apify_runs(id,generation,operation_key,profile,account_id,key_hash,period_start,period_end,reserved_usd,state,created_at,updated_at)
						VALUES('old-operation',?,?,'free','CI','CI','CI','CI',1,'uncertain',1,1)`, expected, key)
					}
				}
				settings := DefaultSettings()
				settings.OwnerName, settings.SourceIDs = "CI", []string{"hh"}
				for range 2 {
					if err := queueHHStreams(ctx, tx, expected, settings, settingsRow{raw: raw}, start); err != nil {
						t.Fatal(err)
					}
				}
				kind := "NULL"
				if tc.name == "keyword" {
					kind = "OBJECT"
				}
				var state, reason string
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT status,reason_code FROM scheduler_jobs WHERE id=?", id).Scan(&state, &reason); err != nil {
					t.Fatal(err)
				}
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduler_jobs WHERE company_id=782202 AND status='pending'
				AND JSON_VALUE(payload,'$.hhDirection')='root-journalist' AND JSON_TYPE(JSON_EXTRACT(payload,'$.hhKeyword'))=?
				AND JSON_VALUE(payload,'$.sourceRevision')=7`, kind).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if tc.replace && (state != "cancelled" || reason != "schedule_replaced" || n != 1) || !tc.replace && (state != tc.status || n != 0) {
					t.Fatalf("status=%s reason=%s new=%d", state, reason, n)
				}
			})
		}
		for _, step := range []struct{ hours, roles, keywords int }{{0, 1, 1}, {0, 1, 1}, {11, 2, 1}, {14, 2, 2}, {30, 3, 3}, {30, 3, 3}} {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tx.Rollback() })
			at := start + (time.Duration(step.hours) * time.Hour).Milliseconds()
			settings := DefaultSettings()
			settings.OwnerName, settings.SourceIDs = "CI", []string{"hh"}
			if err := queueHHStreams(ctx, tx, expected, settings, settingsRow{raw: raw}, at); err != nil {
				t.Fatal(err)
			}
			var roles, keywords int
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(JSON_TYPE(JSON_EXTRACT(payload,'$.hhKeyword'))='NULL'),0),
				COALESCE(SUM(JSON_TYPE(JSON_EXTRACT(payload,'$.hhKeyword'))='OBJECT'),0) FROM scheduler_jobs
				WHERE company_id=782202 AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.hhDirection'))='root-journalist'`).Scan(&roles, &keywords); err != nil || roles != step.roles || keywords != step.keywords {
				t.Fatalf("hour %d: roles=%d keywords=%d err=%v", step.hours, roles, keywords, err)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE scheduler_jobs SET status='completed',updated_at=? WHERE company_id=782202 AND status='pending'", at); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
		}

	})
}
