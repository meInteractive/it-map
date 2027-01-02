//go:build mariadb

package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"itmap/internal/profiles"
)

func TestVacancyPreferencesDisposable(t *testing.T) {
	ctx, db := openDisposableMariaDB(t)
	repo := profiles.Repository{DB: db}
	gen := os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, query := range []string{
			"DELETE FROM company_applications WHERE user_name IN ('CIAuditA','CIAuditB')",
			"DELETE FROM company_vacancy_user_state WHERE user_name IN ('CIAuditA','CIAuditB')",
			"DELETE FROM company_vacancies WHERE id BETWEEN 992001 AND 992015",
			"DELETE FROM company_crm WHERE company_name LIKE 'CI GO120 %'",
			"DELETE FROM user_profiles WHERE user_name IN ('vacancy-preferences:CIAuditA','vacancy-direction:CIAuditA','CIAuditA')",
		} {
			if _, err := db.ExecContext(context.Background(), query); err != nil {
				t.Error(err)
			}
		}
	})
	if direction, err := repo.VacancyDirection(ctx, "CIAuditA"); err != nil || direction != profiles.DefaultVacancyDirection {
		t.Fatal("default direction", direction, err)
	}
	if err := repo.SaveVacancyDirection(ctx, "CIAuditA", "root-journalist"); err != nil {
		t.Fatal(err)
	}
	if direction, err := repo.VacancyDirection(ctx, "CIAuditA"); err != nil || direction != "root-journalist" {
		t.Fatal("saved direction", direction, err)
	}
	if direction, err := repo.VacancyDirection(ctx, "CIAuditB"); err != nil || direction != profiles.DefaultVacancyDirection {
		t.Fatal("direction leaked between accounts", direction, err)
	}
	if err := repo.SaveVacancyDirection(ctx, "CIAuditA", profiles.DefaultVacancyDirection); err != nil {
		t.Fatal("could not update a saved direction", err)
	}
	value := strings.Repeat("🧑", 10000)
	saved, err := repo.SaveVacancyPreferences(ctx, "CIAuditA", gen, profiles.VacancyPreferenceInput{Markdown: value})
	if err != nil || saved.Revision != 1 || saved.Markdown != value {
		t.Fatal("preferences save", err)
	}
	if _, err = repo.SaveVacancyPreferences(ctx, "CIAuditA", gen, profiles.VacancyPreferenceInput{}); !errors.Is(err, profiles.ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	if _, err = repo.SaveVacancyPreferences(ctx, "CIAuditA", gen, profiles.VacancyPreferenceInput{Markdown: value + "x", Revision: 1}); profiles.ErrorStatus(err) != 400 {
		t.Fatal("limit was not enforced", err)
	}
	if row, err := repo.VacancyPreferences(ctx, "CIAuditB"); err != nil || row.Markdown != "" {
		t.Fatal("preferences mixed between candidates", err)
	}
	if row, err := repo.ReadResume(ctx, "CIAuditA"); err != nil || row.ResumeMD != "" {
		t.Fatal("preferences changed the resume", err)
	}
	for i := 1; i <= 15; i++ {
		title := fmt.Sprintf("CI example %02d", i)
		if i == 13 {
			title = "CI example 12"
		}
		id := 992000 + i
		company := fmt.Sprintf("CI GO120 %d", i)
		exec("INSERT INTO company_crm(company_name) VALUES(?)", company)
		exec("INSERT INTO company_vacancies(id,company_name,url,title) VALUES(?,?,?,?)", id, company, fmt.Sprintf("https://example.test/%d", id), title)
		owner := "CIAuditA"
		if i == 14 {
			owner = "CIAuditB"
		}
		exec("INSERT INTO company_applications(vacancy_id,company_name,user_name,created_at) VALUES(?,?,?,?)", id, company, owner, fmt.Sprintf("2026-01-%02d 00:00:00", i))
	}
	exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,hidden,updated_at) VALUES('CIAuditA',992011,1,'2026-02-01 00:00:00')")
	history, err := repo.RecentVacancyHistory(ctx, "CIAuditA", 992010)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"CI example 15", "CI example 12", "CI example 09", "CI example 08", "CI example 07", "CI example 06", "CI example 05", "CI example 04", "CI example 03", "CI example 02"}
	if !reflect.DeepEqual(history.Applications, expected) || !reflect.DeepEqual(history.Hidden, []string{"CI example 11"}) {
		t.Fatalf("unexpected history: %+v", history)
	}
	other, err := repo.RecentVacancyHistory(ctx, "CIAuditB", 0)
	if err != nil || !reflect.DeepEqual(other.Applications, []string{"CI example 14"}) || len(other.Hidden) != 0 {
		t.Fatal("history crossed account boundary", err)
	}
}
