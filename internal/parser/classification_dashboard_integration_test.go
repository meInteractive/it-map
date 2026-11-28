//go:build mariadb && classificationdashboard

package parser

import (
	"context"
	"database/sql"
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
}
