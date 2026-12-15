package vacancies

import (
	"database/sql"
	"itmap/internal/profiles"
	"testing"
)

func TestBestResume(t *testing.T) {
	items := []profiles.NamedResume{{ID: 1, Markdown: "one", Emoji: "🔵"}, {ID: 2, Markdown: "two", Emoji: "🟢"}, {ID: 3, Markdown: "third", Emoji: "🚀"}}
	raw := `{"created":"CI","scores":[{"value":0},{"value":88},{"value":88}]}`
	for _, test := range []struct {
		changed int
		want    int
		score   int64
	}{{0, 2, 88}, {2, 3, 88}, {3, 1, 0}, {1, 0, 0}} {
		if test.changed != 0 {
			items[test.changed-1].Version++
		}
		s := VacancyState{Vacancy: Vacancy{CreatedAt: "CI"}, RelevanceSQL: sql.NullInt64{Valid: true, Int64: 88}}
		s.applyScores(raw, items)
		v := s.project()
		if test.want == 0 {
			if v.Relevance != nil || v.RelevanceResume != nil {
				t.Fatal("устаревшие оценки")
			}
			continue
		}
		if v.Relevance == nil || *v.Relevance != test.score || v.RelevanceResume == nil || v.RelevanceResume.ID != test.want || v.RelevanceResume.Emoji != items[test.want-1].Emoji {
			t.Fatal(test)
		}
	}
}
