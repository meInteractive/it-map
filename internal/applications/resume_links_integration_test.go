//go:build mariadb && resumelinks

package applications

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"itmap/internal/hhapplication"
	"itmap/internal/profiles"
)

func TestResumeLinksDisposable(t *testing.T) {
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
	exec(`INSERT INTO app_catalog(id,data_json) VALUES(1,'{"companies":[{"name":"Example"}],"agencies":[]}')`)
	exec("INSERT INTO company_crm(company_name) VALUES('Example')")
	exec(`INSERT INTO company_vacancies(id,company_name,url,title) VALUES(1,'Example','https://example.invalid/1','A'),(2,'Example','https://example.invalid/2','B')`)
	exec(`INSERT INTO user_profiles(user_name,resume_md) VALUES('resumes:Demo','{"primary":1,"names":["A","B","C"]}')`)
	resumes := profiles.Repository{DB: db}
	list, err := resumes.ReadResumes(ctx, "Demo")
	if err != nil || list.Items[0].Emoji != "🔵" || list.Items[1].Emoji != "🟢" {
		t.Fatal("значки старых резюме", err)
	}
	list.Items[1].Emoji = "🚀"
	saved, err := resumes.SaveResumes(ctx, "Demo", list)
	if err != nil || saved.Items[1].Emoji != "🚀" {
		t.Fatal("сохранение значка", err)
	}
	for _, bad := range []string{"🔵", "два", "🚀🚀"} {
		saved.Items[1].Emoji = bad
		if _, err = resumes.SaveResumes(ctx, "Demo", saved); !errors.Is(err, profiles.ErrResumeSelection) {
			t.Fatal("недопустимый значок", bad, err)
		}
	}
	saved.Items[1].Emoji = ""
	if saved, err = resumes.SaveResumes(ctx, "Demo", saved); err != nil || saved.Items[1].Emoji != "🚀" {
		t.Fatal("старый клиент", err)
	}
	repo := Repository{DB: db, CreationSecret: []byte(strings.Repeat("x", 64))}
	token, err := repo.CreationContext(ctx, "Demo")
	if err != nil {
		t.Fatal(err)
	}
	makeInput := func(slot, key int, vacancy int64) CreateInput {
		return CreateInput{CompanyName: "Example", VacancyID: &vacancy, ResumeID: &slot, CreationContext: token, Status: "Откликнулся", ApplicationSources: []string{"hh"}, IdempotencyKey: fmt.Sprintf("00000000-0000-4000-8000-%012d", key)}
	}
	exec("UPDATE company_vacancies SET url='https://hh.ru/vacancy/912345' WHERE id=1")
	hh := hhapplication.Repository{DB: db}
	cmd1, err := hh.PrepareForResume(ctx, "Demo", 1, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := hh.Claim(ctx, "Demo", cmd1.ID, "912345"); err != nil {
		t.Fatal(err)
	}
	again, err := hh.PrepareForResume(ctx, "Demo", 1, "", 1)
	if err != nil || again.ID != cmd1.ID || again.Status != "started" {
		t.Fatal("повтор команды", again, err)
	}
	var first int64
	for slot := 1; slot <= 3; slot++ {
		in := makeInput(slot, slot, 1)
		result, err := repo.CreateWithReceipt(ctx, "Demo", in)
		if err != nil {
			t.Fatal(err)
		}
		if slot == 1 {
			first = result.CreatedApplicationID
			recorded, err := hh.PrepareForResume(ctx, "Demo", 1, "", 1)
			if err != nil || recorded.Status != "already_recorded" {
				t.Fatal("нет защиты по CRM", err)
			}
			cmd2, err := hh.PrepareForResume(ctx, "Demo", 1, "", 2)
			if err != nil || cmd2.ID == cmd1.ID {
				t.Fatal("второе резюме заблокировано", err)
			}
			if err := hh.Claim(ctx, "Demo", cmd2.ID, "912345"); err != nil {
				t.Fatal(err)
			}
			cmd3, err := hh.PrepareForResume(ctx, "Demo", 1, "", 3)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := hh.Claim(ctx, "Demo", cmd3.ID, "912345"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
					t.Error("не проверена запись CRM перед выполнением", err)
				}
			}()
		}
		if _, err = repo.CreateWithReceipt(ctx, "Demo", makeInput(slot, slot+10, 1)); !errors.Is(err, ErrDuplicateVacancy) {
			t.Fatalf("дубль %d: %v", slot, err)
		}
	}
	legacy := VacancyApplyInput{CompanyName: "Example", CreationContext: token, IdempotencyKey: makeInput(1, 22, 1).IdempotencyKey}
	if _, err := repo.ApplyToVacancy(ctx, "Demo", 1, legacy); !errors.Is(err, ErrAmbiguousVacancyLink) {
		t.Fatal("требуется явное резюме", err)
	}
	for _, key := range []int{20, 20, 21} {
		in := makeInput(1, key, 1)
		res, err := repo.ApplyToVacancy(ctx, "Demo", 1, VacancyApplyInput{CompanyName: "Example", ResumeID: in.ResumeID, CreationContext: token, IdempotencyKey: in.IdempotencyKey})
		if err != nil || res.CreatedApplicationID != first || res.Vacancy.ApplicationID == nil || *res.Vacancy.ApplicationID != first {
			t.Fatalf("неверный быстрый отклик: %v", err)
		}
	}
	rows, err := repo.List(ctx, "Demo", "Example", nil)
	if err != nil || len(rows) != 3 {
		t.Fatalf("записей %d: %v", len(rows), err)
	}
	for _, r := range rows {
		if r.Resume == nil {
			t.Fatal("нет резюме")
		}
		if _, err = repo.Update(ctx, "Demo", r.ID, UpdateInput{Revision: r.Revision, VacancyID: r.VacancyID, Status: r.Status, Comment: "updated", ApplicationSources: r.ApplicationSources}); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, 2)
	for _, k := range []int{30, 31} {
		go func() { _, e := repo.CreateWithReceipt(ctx, "Demo", makeInput(2, k, 2)); results <- e }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrDuplicateVacancy) || b == nil && errors.Is(a, ErrDuplicateVacancy)) {
		t.Fatalf("гонка: %v, %v", a, b)
	}
	legacy.IdempotencyKey = makeInput(1, 32, 2).IdempotencyKey
	if _, err := repo.ApplyToVacancy(ctx, "Demo", 2, legacy); err != nil {
		t.Fatal("старый клиент должен получить единственный отклик", err)
	}
}
