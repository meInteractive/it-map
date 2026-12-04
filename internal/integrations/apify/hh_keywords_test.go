package apify

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestHHKeywordInputReplacesRoleAndTextFilters(t *testing.T) {
	source := "https://hh.ru/search/vacancy?employer_id=3529&area=2&professional_role=73&search_field=name&text=old"
	input, err := HHInput(source, HHOptions{KeywordPhrases: []string{"AI", "продукт"}, MoscowFilter: true})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(input.StartURL)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if q.Get("area") != "1" || q.Get("employer_id") != "3529" || q.Has("professional_role") || q.Has("search_field") ||
		q.Get("text") != `NAME:("AI" OR "продукт") OR DESCRIPTION:("AI" OR "продукт")` {
		t.Fatalf("unexpected query %s", parsed.RawQuery)
	}
	if _, err := HHInput(source, HHOptions{KeywordPhrases: []string{"AI"}, ProfessionalRoles: []string{"73"}}); err == nil {
		t.Fatal("keyword and role filters must not be combined")
	}
	query, ok := HHKeywordText([]string{`a" OR b`})
	if !ok || !strings.Contains(query, `"a\" OR b"`) {
		t.Fatal("quotes inside a phrase must be escaped")
	}
}

func TestHHKeywordQueryUsesAllThirtyPhrases(t *testing.T) {
	phrases := make([]string, HHKeywordLimit)
	for i := range phrases {
		phrases[i] = fmt.Sprintf("Фраза %02d", i)
	}
	query, ok := HHKeywordText(phrases)
	if !ok {
		t.Fatal("thirty phrases rejected")
	}
	for _, phrase := range phrases {
		if strings.Count(query, `"`+phrase+`"`) != 2 {
			t.Fatalf("phrase missing from title or description: %s", phrase)
		}
	}
	if _, ok := HHKeywordText(append(phrases, "лишняя")); ok {
		t.Fatal("31 phrases accepted")
	}
}
