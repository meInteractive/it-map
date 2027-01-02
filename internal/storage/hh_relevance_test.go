//go:build mariadb && schedulerwrites && schedulerbilling

package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"itmap/internal/auth"
	"itmap/internal/httpapi"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"itmap/internal/aiproviders"
	"itmap/internal/parser"
	"itmap/internal/profiles"
)

type relevanceRunner struct {
	calls          int
	after          func()
	failure        error
	checkState     func(any)
	skipFinalCheck bool
}

func (r *relevanceRunner) Automatic(ctx context.Context, req aiproviders.GenerationRequest, cfg profiles.ModelInput, bill aiproviders.Billing) (aiproviders.AIResult, error) {
	if req.Task != "relevance" || cfg.Provider != "openrouter" || cfg.OpenRouterModel != "jev" || req.MaxTokens != 4096 {
		return aiproviders.AIResult{}, errors.New("CI wrong relevance request")
	}
	if r.checkState != nil {
		r.checkState(req.State)
	}
	if req.CheckActive != nil {
		if err := req.CheckActive(ctx); err != nil {
			return aiproviders.AIResult{}, err
		}
	}
	meta := json.RawMessage(`{"provider":"openrouter","model":"typesafe/jev-1.13","contextLength":100,"pricing":{"prompt":"0.00001","completion":"0"},"payload":{"questions":{"q":{}}}}`)
	_, err := bill.Run(ctx, meta, func(context.Context) (json.RawMessage, error) {
		r.calls++
		if r.after != nil {
			r.after()
		}
		if r.failure != nil {
			return nil, r.failure
		}
		return json.RawMessage(`{"model":"typesafe/jev-1.13","usage":{"cost":0.001}}`), nil
	})
	if err != nil {
		return aiproviders.AIResult{}, err
	}
	if !r.skipFinalCheck && req.CheckActive != nil {
		if err = req.CheckActive(ctx); err != nil {
			return aiproviders.AIResult{}, err
		}
	}
	content := `{"relevance":67}`
	if formula := req.RelevanceFormula; formula != nil {
		factors := aiproviders.RelevanceFactors{ResumeFit: 80, PreferenceMatch: 1, AppliedSimilarity: .9, HiddenSimilarity: .57}
		result := factors.Apply(formula.Rules)
		content = fmt.Sprintf(`{"relevance":%d}`, *result.Score)
	}
	if req.ValidateContent != nil {
		if err = req.ValidateContent(content); err != nil {
			return aiproviders.AIResult{}, err
		}
	}
	return aiproviders.AIResult{Model: aiproviders.JEVModelID, Message: aiproviders.Message{Content: content}, Usage: json.RawMessage(`{"cost":0.001}`)}, nil
}

func hhRelevanceFixture(t *testing.T, setup ...func(*schedulerFixture)) (*schedulerFixture, *parser.JobLease, int64, int64) {
	t.Helper()
	s, importLease, candidate, importer := hhImportFixture(t)
	for _, q := range []string{"SELECT COUNT(*) FROM user_profiles WHERE user_name='CI_OWNER'", "SELECT COUNT(*) FROM system_prompts WHERE kind='relevance'", "SELECT COUNT(*) FROM prompt_model_settings WHERE kind='relevance'", "SELECT COUNT(*) FROM openrouter_settings"} {
		if s.count(q) != 0 {
			t.Fatal("relevance namespace not empty")
		}
	}
	s.exec("INSERT INTO user_profiles(user_name,resume_md,revision) VALUES('CI_OWNER','CI synthetic resume',1)")
	s.exec("INSERT INTO system_prompts(kind,markdown,revision) VALUES('relevance','CI relevance prompt',1)")
	s.exec("INSERT INTO prompt_model_settings(kind,provider,openai_model,openrouter_model,reasoning_effort,revision) VALUES('relevance','openrouter','','jev','medium',1)")
	s.exec("INSERT INTO openrouter_settings(id,revision) VALUES(1,1)")
	t.Cleanup(func() {
		for _, q := range []string{"DELETE FROM user_profiles WHERE user_name='CI_OWNER' OR user_name REGEXP '^vacancy-scores:[0-9]+:CI_OWNER$'", "DELETE FROM system_prompts WHERE kind='relevance'", "DELETE FROM prompt_model_settings WHERE kind='relevance'", "DELETE FROM openrouter_settings WHERE id=1"} {
			if _, err := s.db.ExecContext(context.Background(), q); err != nil {
				t.Error("relevance cleanup", err)
			}
		}
	})
	for _, prepare := range setup {
		prepare(s)
	}
	imported, err := importer.Execute(s.ctx, importLease)
	if err != nil {
		t.Fatal("import before relevance", err)
	}
	if err = importLease.Finish(s.ctx, parser.FinishOptions{Status: "completed"}); err != nil {
		t.Fatal("finish import", err)
	}
	var id, run string
	if err = s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_jobs WHERE candidate_id=? AND type='score_relevance'", candidate).Scan(&id); err != nil {
		t.Fatal("missing relevance job", err)
	}
	if err = s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
		t.Fatal(err)
	}
	lease, err := s.repo.ClaimJob(s.ctx, run, parser.ClaimOptions{JobID: &id})
	if err != nil || lease == nil {
		t.Fatal("claim relevance", err)
	}
	return s, lease, candidate, imported.VacancyID
}

type relevanceFactorRunner struct {
	checkInput func(aiproviders.RelevanceFactorInput)
}

func (r relevanceFactorRunner) EvaluateRelevanceFactors(ctx context.Context, input aiproviders.RelevanceFactorInput, b aiproviders.Billing, check func(context.Context) error) (aiproviders.RelevanceFactors, error) {
	r.checkInput(input)
	if err := check(ctx); err != nil {
		return aiproviders.RelevanceFactors{}, err
	}
	_, err := b.Run(ctx, json.RawMessage(`{"model":"typesafe/jev-1.13"}`), func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})
	return aiproviders.RelevanceFactors{ResumeFit: 80, PreferenceMatch: 1, Model: aiproviders.JEVModelID}, err
}

func TestMariaDBHHRelevanceDisposable(t *testing.T) {
	for _, manual := range []bool{false, true} {
		name := "automatic"
		if manual {
			name = "manual"
		}
		t.Run(name+" saves new formula score", func(t *testing.T) {
			s, lease, _, vacancy := hhRelevanceFixture(t, func(s *schedulerFixture) {
				s.exec("UPDATE system_prompts SET markdown='CI vacancyPreferencesMd prompt' WHERE kind='relevance'")
				s.exec("INSERT INTO user_profiles(user_name,resume_md,revision) VALUES('config:vacancy-relevance','{\"resumeWeight\":70,\"softPenalty\":5,\"skillPenalty\":8}',1)")
				t.Cleanup(func() {
					s.exec("DELETE FROM user_profiles WHERE user_name='config:vacancy-relevance'")
					s.exec("DELETE FROM openrouter_ai_logs WHERE task='manual_relevance'")
				})
			})
			runner := &relevanceRunner{}
			var err error
			if manual {
				_, err = (parser.ManualRelevanceService{DB: s.db, Generator: runner}).Recalculate(s.ctx, "CI_OWNER", vacancy)
			} else {
				_, err = (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
			}
			if err != nil || runner.calls != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=86", vacancy) != 1 {
				t.Fatal("не сохранён результат новой формулы", err)
			}
		})
	}
	t.Run("admin factor preview preserves saved relevance", func(t *testing.T) {
		s, _, _, vacancy := hhRelevanceFixture(t)
		s.exec("UPDATE system_prompts SET markdown='CI vacancyPreferencesMd prompt' WHERE kind='relevance'")
		s.exec("INSERT INTO user_profiles(user_name,resume_md,revision) VALUES('Eugene','CI synthetic resume',1),('vacancy-preferences:Eugene','CI AI product goal',1)")
		s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance) VALUES('Eugene',?,42)", vacancy)
		t.Cleanup(func() {
			s.exec("DELETE FROM company_vacancy_user_state WHERE user_name='Eugene' AND vacancy_id=?", vacancy)
			s.exec("DELETE FROM user_profiles WHERE user_name IN ('Eugene','vacancy-preferences:Eugene') OR user_name REGEXP '^vacancy-scores:[0-9]+:Eugene$'")
			s.exec("DELETE FROM openrouter_ai_logs WHERE task='manual_relevance_preview'")
			s.exec("DELETE FROM user_profiles WHERE user_name='config:vacancy-relevance'")
		})
		calls := 0
		factors := relevanceFactorRunner{checkInput: func(input aiproviders.RelevanceFactorInput) {
			calls++
			if input.Resume != "CI synthetic resume" || input.Preferences != "CI AI product goal" {
				t.Fatal("персональные данные для предпросмотра не совпадают")
			}
		}}
		manager, err := auth.NewManager("CI_SYNTHETIC_RELEVANCE_PREVIEW_SECRET", map[string]string{"eugene": "CI_admin_password", "demo": "CI_demo_password"})
		if err != nil {
			t.Fatal(err)
		}
		handler := httpapi.NewHandlerWithOptions(nil, httpapi.Options{Auth: manager, ProfileSettings: profiles.Repository{DB: s.db}, VacancyRelevance: parser.ManualRelevanceService{DB: s.db, Factors: factors}})
		call := func(login, password, method, path, body string) *httptest.ResponseRecorder {
			t.Helper()
			user, ok := manager.Authenticate(login, password)
			if !ok {
				t.Fatal("не удалось войти в синтетическую учётную запись")
			}
			token, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			return res
		}
		previewPath := fmt.Sprintf("/api/vacancies/%d/relevance?mode=preview", vacancy)
		const rulesPath = "/api/profile/prompts/relevance-weights"
		if res := call("demo", "CI_demo_password", http.MethodGet, rulesPath, ""); res.Code != http.StatusForbidden {
			t.Fatalf("настройки доступны без прав: %d", res.Code)
		}
		if res := call("demo", "CI_demo_password", http.MethodPost, previewPath, ""); res.Code != http.StatusForbidden || calls != 0 {
			t.Fatalf("пробный расчёт доступен без прав администратора: %d", res.Code)
		}
		admin := func(method, path, body string) *httptest.ResponseRecorder {
			return call("eugene", "CI_admin_password", method, path, body)
		}
		var rules profiles.RelevanceRules
		initial := admin(http.MethodGet, rulesPath, "")
		if initial.Code != http.StatusOK || json.Unmarshal(initial.Body.Bytes(), &rules) != nil || rules.ResumeWeight != 80 || rules.SoftPenalty != 15 || rules.SkillPenalty != 20 || rules.HardPenalty != 20 || rules.Revision != 0 {
			t.Fatalf("некорректные настройки по умолчанию: %d %s", initial.Code, initial.Body.String())
		}
		if invalid := admin(http.MethodPut, rulesPath, `{"resumeWeight":70,"softPenalty":21,"skillPenalty":8,"revision":0}`); invalid.Code != http.StatusBadRequest {
			t.Fatalf("принят штраф вне диапазона: %d", invalid.Code)
		}
		const settings = `{"resumeWeight":70,"softPenalty":5,"skillPenalty":8,"hardPenalty":7,"revision":0}`
		saved := admin(http.MethodPut, rulesPath, settings)
		if saved.Code != http.StatusOK || json.Unmarshal(saved.Body.Bytes(), &rules) != nil || rules.ResumeWeight != 70 || rules.SoftPenalty != 5 || rules.SkillPenalty != 8 || rules.HardPenalty != 7 || rules.Revision != 1 {
			t.Fatalf("настройки не сохранены: %d %s", saved.Code, saved.Body.String())
		}
		if stale := admin(http.MethodPut, rulesPath, settings); stale.Code != http.StatusConflict {
			t.Fatalf("перезапись устаревшей версии: %d", stale.Code)
		}
		oldClient := admin(http.MethodPut, rulesPath, `{"resumeWeight":70,"softPenalty":5,"skillPenalty":8,"revision":1}`)
		if oldClient.Code != http.StatusOK || json.Unmarshal(oldClient.Body.Bytes(), &rules) != nil || rules.HardPenalty != 7 || rules.Revision != 2 {
			t.Fatalf("старый клиент изменил отдельный штраф: %d %s", oldClient.Code, oldClient.Body.String())
		}
		res := admin(http.MethodPost, previewPath, "")
		var body parser.ManualRelevancePreview
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &body) != nil ||
			body.VacancyID != vacancy || body.Score == nil || *body.Score != 86 || body.Base != 56 || body.Preference != 30 || calls != 1 {
			t.Fatalf("пробный расчёт не вернул вклад факторов: %d %s", res.Code, res.Body.String())
		}
		if s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='Eugene' AND vacancy_id=? AND relevance=42", vacancy) != 1 ||
			s.count("SELECT COUNT(*) FROM openrouter_ai_logs WHERE task='manual_relevance_preview' AND success=1") != 1 {
			t.Fatal("нарушена сохранённая оценка или не записана квитанция")
		}
	})

	for _, manual := range []bool{false, true} {
		name := "automatic"
		if manual {
			name = "manual"
		}
		t.Run(name+" personal input rejects an outdated response", func(t *testing.T) {
			s, lease, _, vacancy := hhRelevanceFixture(t, func(s *schedulerFixture) {
				s.exec("UPDATE system_prompts SET markdown='CI vacancyPreferencesMd prompt' WHERE kind='relevance'")
				s.exec("INSERT INTO user_profiles(user_name,resume_md,revision) VALUES('vacancy-preferences:CI_OWNER','CI career goals',1),('vacancy-preferences:CI_OTHER','CI other goals',1)")
				t.Cleanup(func() {
					s.exec("DELETE FROM company_vacancy_user_state WHERE vacancy_id=991399")
					s.exec("DELETE FROM company_vacancies WHERE id=991399")
					s.exec("DELETE FROM company_crm WHERE company_name='CI GO435 History'")
					s.exec("DELETE FROM user_profiles WHERE user_name IN ('vacancy-preferences:CI_OWNER','vacancy-preferences:CI_OTHER')")
					s.exec("DELETE FROM openrouter_ai_logs WHERE task='manual_relevance'")
				})
				s.exec("INSERT INTO company_crm(company_name) VALUES('CI GO435 History')")
				s.exec("INSERT INTO company_vacancies(id,company_name,url,title,description_md) VALUES(991399,'CI GO435 History','https://example.test/relevance-history','CI hidden title','CI private description')")
				s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,hidden) VALUES('CI_OWNER',991399,1)")
			})
			runner := &relevanceRunner{
				skipFinalCheck: true,
				checkState: func(raw any) {
					state, ok := raw.(map[string]any)
					if !ok || state["vacancyPreferencesMd"] != "CI career goals" ||
						!reflect.DeepEqual(state["recentAppliedVacancyTitles"], []string{}) ||
						!reflect.DeepEqual(state["recentHiddenVacancyTitles"], []string{"CI hidden title"}) {
						t.Fatal("incorrect personal relevance input")
					}
				},
				after: func() {
					if manual {
						s.exec("UPDATE user_profiles SET revision=revision+1 WHERE user_name='vacancy-preferences:CI_OWNER'")
					} else {
						s.exec("UPDATE company_vacancy_user_state SET hidden=0 WHERE user_name='CI_OWNER' AND vacancy_id=991399")
					}
				},
			}
			var err error
			if manual {
				_, err = (parser.ManualRelevanceService{DB: s.db, Generator: runner}).Recalculate(s.ctx, "CI_OWNER", vacancy)
			} else {
				_, err = (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
			}
			if !errors.Is(err, parser.ErrRelevanceChanged) || runner.calls != 1 ||
				s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance IS NOT NULL", vacancy) != 0 {
				t.Fatal("personal relevance snapshot was not checked", err)
			}
		})
	}

	t.Run("manual button refreshes only the signed-in user's score", func(t *testing.T) {
		s, _, _, vacancy := hhRelevanceFixture(t)
		s.exec("INSERT INTO user_profiles(user_name,resume_md,revision) VALUES('Demo','CI manual resume',1)")
		t.Cleanup(func() {
			s.exec("DELETE FROM user_profiles WHERE user_name IN ('Demo',CONCAT('vacancy-scores:',?,':Demo'))", vacancy)
			s.exec("DELETE FROM openrouter_ai_logs WHERE task='manual_relevance'")
		})
		s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance) VALUES('Demo',?,12),('CI_OWNER',?,85)", vacancy, vacancy)
		runner := &relevanceRunner{}
		manager, err := auth.NewManager("CI_SYNTHETIC_MANUAL_RELEVANCE_SECRET", map[string]string{"demo": "CI_password", "eugene": "CI_admin_password"})
		if err != nil {
			t.Fatal(err)
		}
		user, ok := manager.Authenticate("demo", "CI_password")
		if !ok || user.Name != "Demo" {
			t.Fatalf("unexpected test user: %s", user.Name)
		}
		token, err := manager.Issue(user, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		handler := httpapi.NewHandlerWithOptions(nil, httpapi.Options{Auth: manager, VacancyRelevance: parser.ManualRelevanceService{DB: s.db, Generator: runner}})
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/vacancies/%d/relevance", vacancy), nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var body parser.ManualRelevanceResult
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &body) != nil || body.VacancyID != vacancy || body.Relevance != 67 || runner.calls != 1 {
			t.Fatalf("manual route status=%d response=%s calls=%d", res.Code, res.Body.String(), runner.calls)
		}
		if s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE vacancy_id=? AND ((user_name='Demo' AND relevance=67) OR (user_name='CI_OWNER' AND relevance=85))", vacancy) != 2 {
			t.Fatal("manual calculation changed another user's score")
		}
		if s.count("SELECT COUNT(*) FROM openrouter_ai_logs WHERE task='manual_relevance' AND success=1") != 1 {
			t.Fatal("manual request did not save its provider receipt")
		}
	})

	t.Run("score is personal and import schedules it", func(t *testing.T) {
		s, lease, candidate, vacancy := hhRelevanceFixture(t)
		s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance) VALUES('CI_OTHER',?,14)", vacancy)
		runner := &relevanceRunner{}
		out, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
		if err != nil || runner.calls != 1 || out.Reused || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=67", vacancy) != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OTHER' AND vacancy_id=? AND relevance=14", vacancy) != 1 {
			t.Fatal("score isolation", err)
		}
		if s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE candidate_id=? AND type='score_relevance' AND payload LIKE '%CI synthetic resume%'", candidate) != 0 {
			t.Fatal("resume leaked to job")
		}
		id := lease.Job().ID
		s.exec("UPDATE vacancy_roles SET name='CI renamed leaf' WHERE id=991304")
		s.exec("UPDATE scheduler_jobs SET status='pending',locked_by='',locked_until=0,run_after=0 WHERE id=?", id)
		var run string
		if err = s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
			t.Fatal(err)
		}
		retry, err := s.repo.ClaimJob(s.ctx, run, parser.ClaimOptions{JobID: &id})
		if err != nil || retry == nil {
			t.Fatal("cached retry claim", err)
		}
		if _, err = (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, retry); err == nil || runner.calls != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=67", vacancy) != 1 {
			t.Fatal("stale role receipt reused", err)
		}
	})
	t.Run("saved zero is reused without provider", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance) VALUES('CI_OWNER',?,0)", vacancy)
		runner := &relevanceRunner{}
		out, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
		if err != nil || !out.Reused || runner.calls != 0 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=0", vacancy) != 1 {
			t.Fatal("cached zero", err)
		}
	})
	t.Run("changed prompt does not reuse an old job", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		s.exec("INSERT INTO company_vacancy_user_state(user_name,vacancy_id,relevance) VALUES('CI_OWNER',?,0)", vacancy)
		s.exec("UPDATE system_prompts SET markdown='CI changed prompt',revision=revision+1 WHERE kind='relevance'")
		runner := &relevanceRunner{}
		if _, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease); err == nil || runner.calls != 0 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=0", vacancy) != 1 {
			t.Fatal("stale prompt cache accepted", err)
		}
	})
	t.Run("stale model blocks before paid work", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		s.exec("UPDATE prompt_model_settings SET revision=revision+1 WHERE kind='relevance'")
		runner := &relevanceRunner{}
		_, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
		if err == nil || runner.calls != 0 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance IS NOT NULL", vacancy) != 0 {
			t.Fatal("stale model admitted", err)
		}
	})
	for name, mutation := range map[string]string{
		"role":   "UPDATE vacancy_roles SET name='CI changed leaf' WHERE id=991304",
		"prompt": "UPDATE system_prompts SET markdown='CI changed prompt',revision=revision+1 WHERE kind='relevance'",
		"model":  "UPDATE prompt_model_settings SET revision=revision+1 WHERE kind='relevance'",
		"resume": "UPDATE user_profiles SET resume_md='CI changed resume',revision=revision+1 WHERE user_name='CI_OWNER'",
		"key":    "UPDATE openrouter_settings SET revision=revision+1 WHERE id=1",
		"owner":  "UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.ownerName','CI_OTHER') WHERE id=1",
		"level":  "UPDATE company_vacancies SET level='Head' WHERE company_name='CI Apify Runtime'",
	} {
		t.Run("changed "+name+" during provider work blocks save", func(t *testing.T) {
			s, lease, _, vacancy := hhRelevanceFixture(t)
			runner := &relevanceRunner{after: func() { s.exec(mutation) }}
			_, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
			if err == nil || runner.calls != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance IS NOT NULL", vacancy) != 0 || s.count("SELECT COUNT(*) FROM company_vacancies WHERE id=?", vacancy) != 1 {
				t.Fatal("stale relevance saved or vacancy lost", err)
			}
		})
	}
	t.Run("budget refusal spends nothing", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		s.exec("UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.dayBudgetUsd',0,'$.monthBudgetUsd',0) WHERE id=1")
		runner := &relevanceRunner{}
		_, err := (parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}).Execute(s.ctx, lease)
		if !errors.Is(err, parser.ErrBudgetLimit) || runner.calls != 0 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance IS NOT NULL", vacancy) != 0 {
			t.Fatal("budget refusal", err)
		}
	})
	t.Run("unknown outcome forbids second paid call", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		runner := &relevanceRunner{failure: errors.New("CI uncertain outcome")}
		dispatcher := parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}
		if _, err := dispatcher.Execute(s.ctx, lease); err == nil || runner.calls != 1 {
			t.Fatal("unknown outcome not recorded", err)
		}
		id := lease.Job().ID
		s.exec("UPDATE scheduler_jobs SET status='pending',locked_by='',locked_until=0,run_after=0 WHERE id=?", id)
		var run string
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
			t.Fatal(err)
		}
		retry, err := s.repo.ClaimJob(s.ctx, run, parser.ClaimOptions{JobID: &id})
		if err != nil || retry == nil {
			t.Fatal("retry claim", err)
		}
		if _, err = dispatcher.Execute(s.ctx, retry); !errors.Is(err, parser.ErrMoneyUncertain) || runner.calls != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance IS NOT NULL", vacancy) != 0 {
			t.Fatal("unknown paid retry", err)
		}
	})
	t.Run("uncertain other job blocks until reconciled", func(t *testing.T) {
		s, lease, candidate, vacancy := hhRelevanceFixture(t)
		s.exec("INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,candidate_id,source_id,status,priority,run_after,created_at,updated_at) VALUES('CI_PREVIOUS_SCORE',?,'CI_PREVIOUS_DEDUPE','score_relevance',991302,?,'hh','failed',0,0,0,0)", s.repo.Generation, candidate)
		s.exec("INSERT INTO scheduler_attempts(id,job_id,run_id,type,started_at,status,reserved_usd,cost_usd) VALUES('CI_PREVIOUS_ATTEMPT','CI_PREVIOUS_SCORE','CI_OLD_RUN','score_relevance',0,'failed',0.001,NULL)")
		runner := &relevanceRunner{}
		dispatcher := parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}
		if _, err := dispatcher.Execute(s.ctx, lease); !errors.Is(err, parser.ErrMoneyUncertain) || runner.calls != 0 {
			t.Fatal("different uncertain job admitted", err)
		}
		s.exec("UPDATE scheduler_attempts SET cost_usd=0.001 WHERE id='CI_PREVIOUS_ATTEMPT'")
		id := lease.Job().ID
		s.exec("UPDATE scheduler_jobs SET status='pending',locked_by='',locked_until=0,run_after=0 WHERE id=?", id)
		var run string
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
			t.Fatal(err)
		}
		retry, err := s.repo.ClaimJob(s.ctx, run, parser.ClaimOptions{JobID: &id})
		if err != nil || retry == nil {
			t.Fatal("reconciled retry claim", err)
		}
		if _, err = dispatcher.Execute(s.ctx, retry); err != nil || runner.calls != 1 || s.count("SELECT COUNT(*) FROM company_vacancy_user_state WHERE user_name='CI_OWNER' AND vacancy_id=? AND relevance=67", vacancy) != 1 {
			t.Fatal("reconciled retry", err)
		}
	})
	t.Run("uncertain receipt survives job replacement", func(t *testing.T) {
		s, lease, _, vacancy := hhRelevanceFixture(t)
		runner := &relevanceRunner{failure: errors.New("CI uncertain outcome")}
		dispatcher := parser.AIStageDispatcher{Owner: "CI_OWNER", Generator: runner}
		if _, err := dispatcher.Execute(s.ctx, lease); err == nil || runner.calls != 1 {
			t.Fatal("unknown outcome", err)
		}
		oldID := lease.Job().ID
		if s.count("SELECT COUNT(*) FROM scheduler_attempts WHERE job_id=? AND cost_usd IS NULL AND reserved_usd>0 AND JSON_EXTRACT(result_json,'$.relevanceVacancyId')=? AND result_json NOT LIKE '%CI synthetic resume%'", oldID, vacancy) != 1 {
			t.Fatal("durable relevance scope missing")
		}
		s.exec("UPDATE scheduler_jobs SET id='CI_REPLACED_SCORE',status='pending',locked_by='',locked_until=0,run_after=0 WHERE id=?", oldID)
		var run string
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
			t.Fatal(err)
		}
		id := "CI_REPLACED_SCORE"
		retry, err := s.repo.ClaimJob(s.ctx, run, parser.ClaimOptions{JobID: &id})
		if err != nil || retry == nil {
			t.Fatal("replacement claim", err)
		}
		if _, err = dispatcher.Execute(s.ctx, retry); !errors.Is(err, parser.ErrMoneyUncertain) || runner.calls != 1 {
			t.Fatal("replacement bypassed unknown outcome", err)
		}
	})
}
