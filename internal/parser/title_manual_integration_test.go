//go:build mariadb && manualtitle

package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"itmap/internal/aiproviders"

	_ "github.com/go-sql-driver/mysql"
)

type syntheticTitleClassifier struct {
	t     *testing.T
	calls int
}

func (s *syntheticTitleClassifier) ClassifyTitles(ctx context.Context, title string, roles []aiproviders.TitleRole, billing aiproviders.Billing, check func(context.Context) error) (aiproviders.TitleResult, error) {
	s.t.Helper()
	if title != "Синтетическая вакансия" || len(roles) != 1 || roles[0].Markdown != "Синтетический промт" {
		s.t.Fatalf("неверный запрос к модели: %q %+v", title, roles)
	}
	_, err := billing.Run(ctx, json.RawMessage(`{"model":"synthetic"}`), func(ctx context.Context) (json.RawMessage, error) {
		s.calls++
		return nil, check(ctx)
	})
	match, cost := "match", 0.0125
	return aiproviders.TitleResult{Model: "synthetic", CostUSD: &cost, Results: []aiproviders.TitleDecision{
		{RoleID: roles[0].RoleID, Name: roles[0].Name, PromptRevision: roles[0].Revision, Decision: &match},
	}}, err
}

func TestMariaDBManualTitleDisposable(t *testing.T) {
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
	probe := &syntheticTitleClassifier{t: t}
	service := ManualTitleService{DB: db, Classifier: probe}
	const title = "Синтетическая вакансия"
	empty, err := service.TestTitle(ctx, title)
	if err != nil || empty.Status != "no_active_roles" || probe.calls != 0 {
		t.Fatalf("неверный результат без активных ролей: %+v, %v", empty, err)
	}
	row, err := db.ExecContext(ctx, "INSERT INTO vacancy_roles(stable_key,name) VALUES('synthetic-title','Синтетическая роль')")
	if err != nil {
		t.Fatal(err)
	}
	id, err := row.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled,revision) VALUES(?,'Синтетический промт',1,2)", id); err != nil {
		t.Fatal(err)
	}
	result, err := service.TestTitle(ctx, title)
	if err != nil || result.Status != "complete" || result.Accepted == nil || !*result.Accepted ||
		result.CostRUB == nil || *result.CostRUB != 1.0625 || probe.calls != 1 {
		t.Fatalf("неверный результат проверки: %+v, %v", result, err)
	}
	var recorded int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM openrouter_ai_logs WHERE task='manual_title' AND success=1 AND actual_model='synthetic'").Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("неверная запись попытки: %d, %v", recorded, err)
	}
}
