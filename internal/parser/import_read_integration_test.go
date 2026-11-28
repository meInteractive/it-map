//go:build mariadb && candidateimportread

package parser

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestMariaDBCandidateImportHistoryDisposable(t *testing.T) {
	dsn, expected := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	if dsn == "" || expected == "" {
		t.Fatal("нужна одноразовая MariaDB с идентификатором поколения")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var generation string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&generation); err != nil || generation != expected {
		t.Fatal("одноразовое поколение не подтверждено")
	}
	stamp := "2026-01-01T00:00:00Z"
	row, err := db.ExecContext(ctx, `INSERT INTO vacancy_candidates(creation_token,title_raw,title_hash,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at)
		VALUES('synthetic','Синтетическая вакансия',?,'manual',?,?,?,?)`, stageHash("Синтетическая вакансия"), stamp, stamp, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
	id, err := row.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO vacancy_raw_snapshots(id,candidate_id,source_url,final_url,content_hash,fetched_at,firecrawl_mode,content_status,diagnostics,created_at)
		VALUES('synthetic',?,'https://example.test/1','https://example.test/1',?,?,'free','valid','{}',?)`, id, stageHash("synthetic"), stamp, stamp)
	exec(`INSERT INTO vacancy_import_batches(id,generation,request_key,items_json,state,created_at)
		VALUES('current',?,'request-current','[{"id":1,"outcome":"complete"}]','running',?),
		('previous','00000000-0000-0000-0000-000000000000','request-old','[]','completed',?)`, generation, stamp, stamp)
	exec(`INSERT INTO vacancy_import_operations(id,candidate_id,action,status,processed_at,changes_json)
		VALUES('operation',?,'create','success',?,'{}')`, id, stamp)
	reader := CandidateImportReader{DB: db}
	dashboard, err := reader.ImportDashboard(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(dashboard.Candidates) != 1 || dashboard.Candidates[0].ID != id ||
		len(dashboard.Batches) != 1 || dashboard.Batches[0].State != "paused" || dashboard.Batches[0].Completed != 1 {
		t.Fatalf("неверный список кандидатов или пакетов: %+v", dashboard)
	}
	history, err := reader.ImportHistory(ctx, id)
	if err != nil || len(history) != 1 || history[0].ID != "operation" || history[0].VacancyID != nil {
		t.Fatalf("неверная история кандидата: %+v, %v", history, err)
	}
}
