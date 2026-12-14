package parser

import "testing"

func TestHHResponsePolicy(t *testing.T) {
	for input, want := range map[string]string{"Просмотрен": "Откликнулся", "не просмотрен": "Откликнулся", "Приглашение": "Получил ответ", "Отказ": "Отказ", "Оффер": "Офер", "новое состояние": ""} {
		if hhResponseStatus(input) != want {
			t.Fatal(input)
		}
	}
	for link, want := range map[string]string{"https://spb.hh.ru/employer/42?src=1": "42", "https://hh.ru/search/vacancy?employer_id=42": "42", "https://hh.ru.example/employer/42": "", "https://hh.ru/search/vacancy?employer_id=42&employer_id=43": ""} {
		if hhEmployerID(link) != want {
			t.Fatal(link)
		}
	}
	company := int64(1)
	reject := "reject"
	in := CandidateStageInput{CandidateID: 1, TitleRevision: 1, CompanyID: &company, SourceID: "hh", SourceSelected: true, ScopeAllowed: true, TitleHash: "abc", Roles: []CandidateStageRole{{ID: 1, PromptVersion: "p", ModelKey: "m", Decision: &reject}}, Snapshot: &CandidateStageSnapshot{ID: "text"}, ExtractionConfigHash: "hash", ExtractionPromptVersion: "prompt"}
	if p, e := PlanCandidateStage(in); p != nil || e != nil {
		t.Fatal("обычный отказ", p, e)
	}
	in.Applied = true
	if p, e := PlanCandidateStage(in); e != nil || p == nil || p.Type != "extract_vacancy" {
		t.Fatal("отклик не дошёл до извлечения", p, e)
	}

	in.ExtractionID = "e"
	in.LeafInputHash = "l"
	in.Leaf = &CandidateStageLeaf{ID: "a", InputHash: "l"}
	if p, e := PlanCandidateStage(in); e != nil || p == nil || p.Type != "import_vacancy" {
		t.Fatal("без роли потерян отклик", p, e)
	}
}

func TestHHResponseAgencyIdentity(t *testing.T) {
	data := []byte(`{"companies":[],"agencies":[{"name":"Agency","vacancySources":{"hh":"https://hh.ru/search/vacancy?employer_id=98"}}]}`)
	name, _, kind, err := responseEmployer(data, "98")
	if err != nil || kind != "agency" || name != "Agency" {
		t.Fatal(name, kind, err)
	}
	duplicate := []byte(`{"companies":[{"name":"Other","vacancySources":{"hh":"https://hh.ru/employer/98"}}],"agencies":[{"name":"Agency","vacancySources":{"hh":"https://hh.ru/employer/98"}}]}`)
	if _, _, _, err = responseEmployer(duplicate, "98"); err != ErrImportIdentityConflict {
		t.Fatal(err)
	}
}
