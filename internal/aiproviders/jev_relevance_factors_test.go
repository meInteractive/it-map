package aiproviders

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestJEVRelevanceFactors(t *testing.T) {
	s, calls := jevStageService(json.RawMessage(`{"model":"typesafe/jev-1.13","answers":{
		"resume_fit":{"type":"score","score":7.2},
		"missing_required_skill":{"type":"choice","choice":"no"},
		"preference_match":{"type":"score","score":2},
		"soft_exclusion":{"type":"score","score":0},
		"confirmed_exclusion":{"type":"choice","choice":"no"},
		"applied_similarity":{"type":"score","score":1},
		"hidden_similarity":{"type":"score","score":0}
	}}`), 262144)
	input := RelevanceFactorInput{
		Resume: "Синтетическое резюме руководителя AI-продукта", VacancyTitle: "Product Owner",
		Vacancy:       "Внедрять LLM, организовать проверку гипотез и руководить разработкой.",
		Preferences:   "Внедрять ИИ. Исключаю регулярное личное написание production-кода.",
		RecentApplied: []string{"Владелец AI-продукта"}, RecentHidden: []string{"Backend-разработчик"},
	}
	got, err := s.EvaluateRelevanceFactors(context.Background(), input, &billingProbe{}, nil)
	if err != nil || len(*calls) != 1 || got.ResumeFit != 80 || got.PreferenceMatch != 1 ||
		got.SoftExclusion != 0 || got.MissingRequiredSkill || got.ConfirmedExclusion ||
		got.AppliedSimilarity != 0.5 || got.HiddenSimilarity != 0 {
		t.Fatalf("раздельные факторы: %+v, ошибка: %v", got, err)
	}
	var request struct {
		State     RelevanceFactorInput
		Questions map[string]struct{ Instructions string }
	}
	if err = json.Unmarshal((*calls)[0], &request); err != nil || len(request.Questions) != 7 ||
		len(request.State.RecentApplied) != 1 || !strings.Contains(request.Questions["resume_fit"].Instructions, "Игнорируй пожелания") {
		t.Fatal("некорректный контракт запроса", err)
	}
}

func TestJEVRelevanceFactorsEmptyHistoryAndInvalidAnswers(t *testing.T) {
	input := RelevanceFactorInput{Resume: "Резюме", VacancyTitle: "Роль", Vacancy: "Описание"}
	for _, tc := range []struct {
		name, score, choice string
		valid               bool
	}{
		{"нейтральные пустые сигналы", `{"type":"score","score":0}`, `{"type":"choice","choice":"yes"}`, true},
		{"балл вне шкалы", `{"type":"score","score":10}`, `{"type":"choice","choice":"no"}`, false},
		{"нет балла", `{"type":"score"}`, `{"type":"choice","choice":"no"}`, false},
		{"неизвестное решение", `{"type":"score","score":4}`, `{"type":"choice","choice":"maybe"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := json.RawMessage(`{"model":"typesafe/jev-1.13","answers":{"resume_fit":` + tc.score + `,"missing_required_skill":` + tc.choice + `}}`)
			s, calls := jevStageService(response, 262144)
			result, err := s.EvaluateRelevanceFactors(context.Background(), input, &billingProbe{}, nil)
			if tc.valid {
				if err != nil || !result.MissingRequiredSkill || result.PreferenceMatch != 0 || result.SoftExclusion != 0 ||
					result.AppliedSimilarity != 0 || result.HiddenSimilarity != 0 || result.ConfirmedExclusion {
					t.Fatalf("пустые входы изменили результат: %+v, ошибка: %v", result, err)
				}
			} else {
				var failure *ServiceError
				if !errors.As(err, &failure) || failure.Code != "invalid_output" {
					t.Fatalf("некорректный ответ принят: %v", err)
				}
			}
			if len(*calls) != 1 || strings.Contains(string((*calls)[0]), `"hidden_similarity"`) ||
				strings.Contains(string((*calls)[0]), `"preference_match"`) {
				t.Fatal("пустые сигналы попали в вопросы")
			}
		})
	}
}
