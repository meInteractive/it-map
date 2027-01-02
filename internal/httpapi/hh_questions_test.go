package httpapi

import "testing"

func TestParseHHAnswers(t *testing.T) {
	answers, err := resolveHHAnswers(`[{"index":1,"answer":""},{"index":0,"answer":"Готов обсуждать"}]`, make([]hhModelQuestion, 2))
	if err != nil || answers[0].Answer != "Готов обсуждать" || !answers[1].NeedsReview {
		t.Fatalf("unexpected answers: %+v, %v", answers, err)
	}
	for _, invalid := range []string{
		`[{"answer":"no index"},{"index":1}]`,
		`[{"index":0},{"index":0}]`,
		`[{"index":0},{"index":3}]`,
		`[{"index":0}]`,
	} {
		if rows, err := resolveHHAnswers(invalid, make([]hhModelQuestion, 2)); err == nil && (!rows[0].NeedsReview || !rows[1].NeedsReview) {
			t.Fatal("accepted inconsistent answers")
		}
	}
}

func TestHHNumberedChoices(t *testing.T) {
	questions := hhModelQuestions([]string{"Q" + hhOptions + `["First","Second"]`, "Text", "Q" + hhOptions + `["A","B"]`})
	if len(questions[0].Options) != 2 || questions[0].Options[1].Number != 2 {
		t.Fatal(questions)
	}
	answers, err := resolveHHAnswers(`[{"index":0,"choice":2},{"index":1,"answer":"abc"},{"index":2,"choice":3}]`, questions)
	if err != nil || answers[0].Answer != "Second" || answers[1].Answer != "abc" || !answers[2].NeedsReview {
		t.Fatal(answers, err)
	}
	answers, err = resolveHHAnswers(`[{"index":1,"answer":"abc"},{"index":2,"choice":1,"needsReview":true}]`, questions)
	if err != nil || !answers[0].NeedsReview || answers[1].Answer != "abc" || !answers[2].NeedsReview {
		t.Fatal(answers, err)
	}
}
