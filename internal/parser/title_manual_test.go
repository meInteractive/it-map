package parser

import (
	"testing"

	"itmap/internal/aiproviders"
)

func TestManualTitleDecisionStates(t *testing.T) {
	roles := []aiproviders.TitleRole{{RoleID: 1, Name: "Первая", Markdown: "A"}, {RoleID: 2, Name: "Вторая", Markdown: "B"}}
	match, reject := "match", "reject"
	for _, tc := range []struct {
		name, status  string
		first, second *string
		accepted      *bool
	}{
		{"reject", "complete", &reject, &reject, new(bool)},
		{"match", "incomplete", &match, nil, func() *bool { v := true; return &v }()},
		{"incomplete", "incomplete", &reject, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var result ManualTitleResult
			decisions := []aiproviders.TitleDecision{{RoleID: 1, Decision: tc.first}}
			if tc.second != nil {
				decisions = append(decisions, aiproviders.TitleDecision{RoleID: 2, Decision: tc.second})
			}
			result.applyTitleDecisions(roles, decisions, nil)
			if result.Status != tc.status || (result.Accepted == nil) != (tc.accepted == nil) ||
				(result.Accepted != nil && *result.Accepted != *tc.accepted) {
				t.Fatalf("неверный итог проверки: %+v", result)
			}
			if len(result.Results) != 2 || result.Results[0].PromptVersion != stageHash("A") ||
				(result.Results[1].Error != nil) != (tc.second == nil) {
				t.Fatalf("неверные решения по ролям: %+v", result.Results)
			}
		})
	}
}
