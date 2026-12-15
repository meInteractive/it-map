//go:build mariadb && hhquestions

package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/go-sql-driver/mysql"
	"itmap/internal/aiproviders"
	"itmap/internal/profiles"
	"os"
	"strings"
	"testing"
)

type hhDraftFixture struct{ t *testing.T }

func (f hhDraftFixture) DraftHHAnswers(_ context.Context, messages []aiproviders.Message, _ profiles.ModelInput) (aiproviders.AIResult, error) {
	var data struct {
		FAQ, Resume, Portfolio, Preferences, Vacancy string
		Questions                                    []hhModelQuestion
	}
	if json.Unmarshal([]byte(messages[1].Content), &data) != nil || data.Resume != "second" || data.FAQ != "faq" || data.Portfolio != "portfolio" || data.Preferences != "preferences" || data.Vacancy != "CI title\nCI description" || len(data.Questions) != 1 || len(data.Questions[0].Options) != 5 {
		f.t.Fatal("контекст анкеты")
	}
	return aiproviders.AIResult{Model: "ci-model", Message: aiproviders.Message{Content: `[{"index":0,"choice":4}]`}}, nil
}
func TestHHQuestionContextDisposable(t *testing.T) {
	dsn := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.Net != "unix" || !strings.HasPrefix(cfg.DBName, "test_") {
		t.Fatal("нужна одноразовая БД")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, query := range []string{
		`INSERT INTO user_profiles(user_name,resume_md) VALUES('CI','first'),('resume2:CI','second'),('resumes:CI','{"primary":1,"names":["A","B"]}'),('portfolio:CI','portfolio'),('faq:CI','faq'),('vacancy-preferences:CI','preferences')`,
		`INSERT INTO company_crm(company_name) VALUES('CI')`,
		`INSERT INTO company_vacancies(company_name,url,title,description_md) VALUES('CI','https://hh.ru/vacancy/123','CI title','CI description')`,
	} {
		if _, err = db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	options := []string{}
	for _, letter := range []string{"A", "B", "C", "D", "E"} {
		options = append(options, strings.Repeat(letter, 350))
	}
	labels, _ := json.Marshal(options)
	answers, model, err := draftHHAnswers(context.Background(), profiles.Repository{DB: db}, hhDraftFixture{t}, "CI", []string{"Q" + hhOptions + string(labels)}, 2, "123")
	if err != nil || model != "ci-model" || len(answers) != 1 || answers[0].Answer != options[3] {
		t.Fatal("ответ анкеты", err)
	}
}
