package parser

import (
	"strings"
	"testing"
)

func TestImportCrossSourceExactContent(t *testing.T) {
	body := strings.Repeat("CI описание обязанностей и требований. ", 12)
	if !importSameContent("https://career.example.org/job/1", "CI title", body, "https://hh.ru/vacancy/123", "CI title", body) {
		t.Fatal("exact cross-source content missed")
	}
	if importSameContent("https://career.example.org/job/1", "CI title", body, "https://hh.ru/vacancy/123", "other title", body) {
		t.Fatal("different title matched")
	}
	if importSameContent("https://career.example.org/job/1", "CI title", "short", "https://hh.ru/vacancy/123", "CI title", "short") {
		t.Fatal("short content matched")
	}
}

func TestImportCrossSourceReverse(t *testing.T) {
	const site = "https://career.example.org/jobs/42"
	const title = "CI title"
	body := strings.Repeat("CI описание обязанностей и требований. ", 12)
	for _, first := range []string{"https://hh.ru/vacancy/123", "https://getmatch.ru/vacancies/345"} {
		if !importSameContent(first, title, body, site, title, body) {
			t.Fatal("не найден второй источник", first)
		}
	}
	if importSameContent(site, title, body, site+"1", title, body) {
		t.Fatal("разные вакансии одной площадки")
	}
	if importSameContent("https://getmatch.ru/vacancies/345", title, body, site, title, body+"другая роль") {
		t.Fatal("совпало только название")
	}
}
