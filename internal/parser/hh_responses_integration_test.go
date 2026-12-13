//go:build mariadb && hhresponses

package parser

import (
	"context"
	"database/sql"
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
	row.Vacancy = "98765"
	row.Employer = "69"
	row.Name = "New"
	check("unknownCompany", true)
}
