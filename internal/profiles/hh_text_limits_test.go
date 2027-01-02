package profiles

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLongProfileTextLimits(t *testing.T) {
	tests := []struct {
		name  string
		limit int
		parse func([]byte, int64) (TextInput, error)
	}{
		{"cover letter prompt", 30000, func(body []byte, length int64) (TextInput, error) {
			return ParsePrompt("cover_letter", body, length)
		}},
		{"HH questions prompt", 20000, func(body []byte, length int64) (TextInput, error) {
			return ParsePrompt(HHQuestionsKind, body, length)
		}},
		{"FAQ", 40000, ParseFAQ},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			escaped := strings.Repeat(`\ud83d\ude00`, tc.limit)
			body := []byte(`{"markdown":"` + escaped + `","revision":0}`)
			input, err := tc.parse(body, int64(len(body)))
			if err != nil || utf8.RuneCountInString(input.Text) != tc.limit {
				t.Fatalf("parse at limit: %v (%d characters)", err, utf8.RuneCountInString(input.Text))
			}
			body = []byte(`{"markdown":"` + escaped + `x","revision":0}`)
			if _, err := tc.parse(body, int64(len(body))); err == nil {
				t.Fatal("accepted text beyond the character limit")
			}
		})
	}
}
