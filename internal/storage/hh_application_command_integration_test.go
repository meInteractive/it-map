//go:build mariadb && hhapplicationcommands

package storage

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"itmap/internal/hhapplication"
)

func TestHHApplicationCommandDisposable(t *testing.T) {
	ctx, db := openDisposableMariaDB(t)
	migration, err := os.ReadFile("../../db/migrations/2026-12-05-hh-application-commands.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	var existing int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='hh_application_commands'").Scan(&existing); err != nil || existing != 0 {
		t.Fatal("command fixture requires an unmigrated disposable database", err)
	}
	exec(string(migration))
	defer exec("DROP TABLE hh_application_commands")
	migration, err = os.ReadFile("../../db/migrations/2026-12-13-hh-command-resumes.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	exec("ALTER TABLE company_applications ADD COLUMN resume_id TINYINT NOT NULL DEFAULT 1")
	defer exec("ALTER TABLE company_applications DROP COLUMN resume_id")
	exec("INSERT INTO company_crm(company_name) VALUES ('CI HH application')")
	exec(`INSERT INTO company_vacancies(id,company_name,url,title,archived) VALUES
		(993301,'CI HH application','https://hh.ru/vacancy/991122','CI one',0),
		(993302,'CI HH application','https://spb.hh.ru/vacancy/991122','CI duplicate',0),
		(993303,'CI HH application','https://hh.ru.example/vacancy/991122','CI foreign',0),
		(993304,'CI HH application','https://hh.ru/vacancy/991123','CI archived',1)`)
	defer exec("DELETE FROM company_crm WHERE company_name='CI HH application'")
	repo := hhapplication.Repository{DB: db}
	type result struct {
		command hhapplication.Command
		error   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, id := range []int64{993301, 993302} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			command, err := repo.Prepare(ctx, "CI applicant A", id)
			results <- result{command, err}
		}()
	}
	wg.Wait()
	a, b := <-results, <-results
	if a.error != nil || b.error != nil || a.command.ID != b.command.ID || a.command.HHVacancyID != "991122" {
		t.Fatalf("dedupe failed: %v %v", a.error, b.error)
	}
	other, err := repo.Prepare(ctx, "CI applicant B", 993301)
	if err != nil || other.ID == a.command.ID || other.Status != "prepared" {
		t.Fatal("accounts shared a command", err)
	}
	if err := repo.Claim(ctx, "CI applicant B", a.command.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("another user could claim the command", err)
	}
	if err := repo.Claim(ctx, "CI applicant A", a.command.ID, "991123"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("different vacancy could claim the command", err)
	}
	claims := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { claims <- repo.Claim(ctx, "CI applicant A", a.command.ID, "991122") }()
	}
	first, second := <-claims, <-claims
	if !((first == nil && errors.Is(second, hhapplication.ErrClaimUnavailable)) ||
		(second == nil && errors.Is(first, hhapplication.ErrClaimUnavailable))) {
		t.Fatal("expected exactly one successful claim", first, second)
	}
	exec("UPDATE hh_application_commands SET expires_at=UTC_TIMESTAMP(3)-INTERVAL 1 MINUTE")
	if err := repo.Claim(ctx, "CI applicant B", other.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("expired command was claimed", err)
	}
	renewed, err := repo.Prepare(ctx, "CI applicant B", 993301)
	if err != nil || renewed.ID == other.ID || renewed.Status != "prepared" {
		t.Fatal("renewal must issue a new command ID", err)
	}
	if err := repo.Claim(ctx, "CI applicant B", other.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("renewal revived an old command ID", err)
	}
	if err := repo.RecordBrowserResult(ctx, "CI applicant B", renewed.ID, "991122", "vacancy_unavailable"); err != nil {
		t.Fatal(err)
	}
	unavailable, err := repo.Prepare(ctx, "CI applicant B", 993301)
	if err != nil || unavailable.ID != renewed.ID || unavailable.Status != "vacancy_unavailable" {
		t.Fatal("expected unavailable command without a claim", unavailable, err)
	}
	if err := repo.Claim(ctx, "CI applicant B", renewed.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("unavailable command could be claimed", err)
	}
	exec("UPDATE hh_application_commands SET expires_at=UTC_TIMESTAMP(3)-INTERVAL 1 MINUTE WHERE user_name='CI applicant B'")
	retry, err := repo.Prepare(ctx, "CI applicant B", 993301)
	if err != nil || retry.Status != "prepared" || retry.ID == renewed.ID {
		t.Fatal("unavailable command could not expire and be renewed", retry, err)
	}
	again, err := repo.Prepare(ctx, "CI applicant A", 993301)
	if err != nil || again.ID != a.command.ID || again.Status != "started" {
		t.Fatal("started command was reopened", err)
	}
	if err := repo.RecordBrowserResult(ctx, "CI applicant B", a.command.ID, "991122", "blocked"); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordBrowserResult(ctx, "CI applicant A", a.command.ID, "991122", "clicked"); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordBrowserResult(ctx, "CI applicant A", a.command.ID, "991122", "blocked"); err != nil {
		t.Fatal(err)
	}
	observed, err := repo.Prepare(ctx, "CI applicant A", 993301)
	if err != nil || observed.Status != "awaiting_hh" {
		t.Fatal("browser click was not recorded once", observed.Status, err)
	}
	repeated, err := repo.PrepareRetry(ctx, "CI applicant A", 993301, observed.ID)
	if err != nil || repeated.Status != "prepared" || repeated.ID == observed.ID {
		t.Fatal("explicit retry did not renew expired command", repeated, err)
	}
	if err := repo.Claim(ctx, "CI applicant A", observed.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("retry authorized previous command", err)
	}
	exec("INSERT INTO company_applications(user_name,company_name,vacancy_id) VALUES('CI applicant A','CI HH application',993301)")
	defer exec("DELETE FROM company_applications WHERE user_name='CI applicant A'")
	if err := repo.Claim(ctx, "CI applicant A", repeated.ID, "991122"); !errors.Is(err, hhapplication.ErrClaimUnavailable) {
		t.Fatal("manual mark after preparation still allowed an automatic claim", err)
	}
	recorded, err := repo.Prepare(ctx, "CI applicant A", 993302)
	if err != nil || recorded.Status != "already_recorded" {
		t.Fatal("linked manual response did not block a new automatic attempt", recorded, err)
	}
	for _, id := range []int64{993303, 993304} {
		if _, err := repo.Prepare(ctx, "CI applicant A", id); !errors.Is(err, hhapplication.ErrVacancy) {
			t.Fatal("invalid vacancy was accepted", err)
		}
	}
	queueMigration, err := os.ReadFile("../../db/migrations/2026-12-06-hh-application-queue.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(queueMigration))
	defer exec("DROP TABLE hh_application_queue")
	exec("UPDATE company_vacancies SET cover_letter_md='CI letter' WHERE id IN (993301,993302)")
	if _, err := repo.Enqueue(ctx, "CI applicant A", 993301, 1, "old letter"); !errors.Is(err, hhapplication.ErrLetterChanged) {
		t.Fatal("stale letter accepted", err)
	}
	queued, err := repo.Enqueue(ctx, "CI applicant A", 993301, 1, "CI letter")
	if err != nil || queued.Status != "waiting_browser" || queued.HHVacancyID != "991122" {
		t.Fatal("queue item not stored", queued, err)
	}
	duplicate, err := repo.Enqueue(ctx, "CI applicant A", 993302, 1, "CI letter")
	if err != nil || duplicate.ID != queued.ID {
		t.Fatal("duplicate external vacancy created a second queue item", duplicate, err)
	}

	now := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	schedule, err := repo.QueueSchedule(ctx, "CI applicant A", now)
	if err != nil || !schedule.Provisional || len(schedule.Slots) != 1 ||
		schedule.Slots[0].ID != queued.ID || !schedule.Slots[0].EarliestAt.Equal(now) {
		t.Fatal("schedule did not reflect waiting queue", schedule, err)
	}
	schedule, err = repo.QueueSchedule(ctx, "CI applicant B", now)
	if err != nil || len(schedule.Slots) != 0 {
		t.Fatal("schedule exposed another user's queue", schedule, err)
	}

}
