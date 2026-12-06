package httpapi

import "testing"

func TestParseHHAnswers(t *testing.T) {
	answers, err := parseHHAnswers(`[{"index":1,"answer":""},{"index":0,"answer":"Готов обсуждать"}]`, 2)
	if err != nil || answers[0].Answer != "Готов обсуждать" || !answers[1].NeedsReview {
		t.Fatalf("unexpected answers: %+v, %v", answers, err)
	}
	for _, invalid := range []string{
		`[{"answer":"no index"},{"index":1}]`,
		`[{"index":0},{"index":0}]`,
		`[{"index":0},{"index":3}]`,
		`[{"index":0}]`,
	} {
		if _, err := parseHHAnswers(invalid, 2); err == nil {
			t.Fatal("accepted inconsistent answers")
		}
	}
}
