//go:build mariadb && schedulerwrites && schedulerbilling

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"itmap/internal/integrations/apify"
	"itmap/internal/parser"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type hhScanProvider struct {
	mu               sync.Mutex
	starts           int
	accounts         int
	afterAccount     func()
	rows             [][]json.RawMessage
	afterRead        func()
	modified         bool
	pollSuccess      bool
	startPending     bool
	exhaustedAccount bool
	requireMoscow    bool
}

func (p *hhScanProvider) Account(ctx context.Context) (apify.BillingAccount, error) {
	p.mu.Lock()
	p.accounts++
	hook := p.afterAccount
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	account, err := (&runtimeProvider{}).Account(ctx)
	if p.exhaustedAccount {
		account.AccountID = "CIExhausted"
		account.ProviderUsedUSD = account.ProviderLimitUSD
	}
	return account, err
}
func (p *hhScanProvider) Start(_ context.Context, source string, o apify.HHOptions) (apify.ActorRun, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if source != "https://hh.ru/employer/456" {
		return apify.ActorRun{}, fmt.Errorf("wrong source")
	}
	if p.requireMoscow {
		input, err := apify.HHInput(source, o)
		if err != nil {
			return apify.ActorRun{}, err
		}
		u, err := url.Parse(input.StartURL)
		if err != nil || !o.MoscowFilter || !o.DateFilterApplied || o.DateFrom == nil || o.DateTo == nil || u.Query().Get("date_from") != *o.DateFrom || u.Query().Get("date_to") != *o.DateTo || u.Query().Get("area") != "1" || u.Query().Get("employer_id") != "456" || u.Query().Has("text") || !reflect.DeepEqual(u.Query()["professional_role"], []string{"36", "107"}) {
			return apify.ActorRun{}, fmt.Errorf("Moscow scope missing")
		}
	}
	p.starts++
	run := hhScanRun(o.Page)
	if p.startPending {
		run.Status = "RUNNING"
		run.Raw = json.RawMessage(fmt.Sprintf(`{"id":%q,"defaultDatasetId":%q,"status":"RUNNING","userId":"CIRuntime","usageTotalUsd":0.02}`, run.ID, run.DefaultDatasetID))
	}
	return run, nil
}
func (p *hhScanProvider) Run(context.Context, string) (apify.ActorRun, error) {
	if p.pollSuccess {
		return hhScanRun(0), nil
	}
	return apify.ActorRun{}, fmt.Errorf("terminal run should not need poll")
}
func hhScanRun(page int64) apify.ActorRun {
	id := fmt.Sprintf("HHRun%d", page)
	data := fmt.Sprintf("HHData%d", page)
	return apify.ActorRun{ID: id, DefaultDatasetID: data, Status: "SUCCEEDED", Raw: json.RawMessage(fmt.Sprintf(`{"id":%q,"defaultDatasetId":%q,"status":"SUCCEEDED","userId":"CIRuntime","usageTotalUsd":0.02}`, id, data))}
}
func (p *hhScanProvider) DatasetInfo(_ context.Context, id string) (apify.DatasetMetadata, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var page int
	if _, e := fmt.Sscanf(id, "HHData%d", &page); e != nil || page >= len(p.rows) {
		return apify.DatasetMetadata{}, fmt.Errorf("unknown dataset")
	}
	modified := "2020-01-01T00:00:00Z"
	if p.modified {
		modified = "2020-01-02T00:00:00Z"
	}
	return apify.DatasetMetadata{ItemCount: int64(len(p.rows[page])), ModifiedAt: modified}, nil
}
func (p *hhScanProvider) DatasetItems(_ context.Context, id string, offset int64, clean bool) ([]json.RawMessage, error) {
	p.mu.Lock()
	var page int
	if _, err := fmt.Sscanf(id, "HHData%d", &page); err != nil || page >= len(p.rows) || clean {
		p.mu.Unlock()
		return nil, fmt.Errorf("unknown raw dataset")
	}
	end := offset + 10
	if end > int64(len(p.rows[page])) {
		end = int64(len(p.rows[page]))
	}
	if offset > end {
		p.mu.Unlock()
		return nil, fmt.Errorf("bad offset")
	}
	items := append([]json.RawMessage(nil), p.rows[page][offset:end]...)
	hook := p.afterRead
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	return items, nil
}
func hhScanItem(id int, title string) json.RawMessage {
	posted := time.Now().In(time.FixedZone("MSK", 3*60*60)).AddDate(0, 0, -1).Format(time.RFC3339)
	return json.RawMessage(fmt.Sprintf(`{"title":%q,"url":"https://hh.ru/vacancy/%d?utm_source=ci","vacancy_id":%d,"employer_id":456,"location":"Москва","date_posted":%q}`, title, id, id, posted))
}
func hhScanFixture(t *testing.T, p *hhScanProvider) (apifyRuntimeFixture, *schedulerFixture, *parser.JobLease, parser.HHListingExecutor) {
	return hhScanFixtureForTransport(t, p, false, false)
}

func hhScanFixtureForTransport(t *testing.T, p *hhScanProvider, rss, keywords bool) (apifyRuntimeFixture, *schedulerFixture, *parser.JobLease, parser.HHListingExecutor) {
	t.Helper()
	f := openApifyRuntimeFixture(t)
	s := billingFixture(t)
	s.exec(`UPDATE firecrawl_settings SET favorites_only=0,scheduler_json='{"enabled":true,"sourceIds":["hh"],"ownerName":"CI_OWNER","dayBudgetUsd":5,"monthBudgetUsd":5,"hhProfessionalRoles":{"991303":{"revision":1,"roleIds":["36","107"]}}}' WHERE id=1`)
	s.exec(`INSERT INTO vacancy_roles(id,name,stable_key,sort_order) VALUES(991303,'CI HH Root','root-it-manager',1)`)
	s.exec(`INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled) VALUES(991303,'CI HH classification',1)`)
	t.Cleanup(func() {
		for _, q := range []string{"DELETE FROM scheduler_jobs", "DELETE FROM vacancy_detail_leases WHERE lease_key='hh-rss:request'", "DELETE FROM parser_candidate_intakes WHERE candidate_token IN (SELECT creation_token FROM vacancy_candidates WHERE company_id=991302)", "DELETE FROM vacancy_candidates WHERE company_id=991302", "DELETE FROM vacancy_roles WHERE id=991303", "DELETE FROM vacancy_discovery_runs WHERE company_id=991302"} {
			if _, e := s.db.ExecContext(context.Background(), q); e != nil {
				t.Error("HH cleanup", e)
			}
		}
	})
	run := s.begin("CI HH scan")
	payload := `{"companyId":999,"sourceUrl":"https://ci.invalid"}`
	if rss {
		saved, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{
			SourceURL: "https://hh.ru/employer/456", Enabled: true, Revision: 1, Config: json.RawMessage(`{"hhTransport":"rss"}`),
		})
		if err != nil || !saved.UsesRSS() {
			t.Fatal("could not select RSS", err)
		}
		payload = `{"hhTransport":"rss","sourceRevision":2,"sourceUrl":"https://hh.ru/employer/456"}`
	}
	if keywords {
		s.exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.hhKeywordSearch',JSON_EXTRACT('{"root-it-manager":{"revision":1,"phrases":["AI"]}}','$')) WHERE id=1`)
		payload = `{"manual":false,"hhTransport":"rss","sourceRevision":2,"sourceUrl":"https://hh.ru/employer/456","hhKeyword":{"direction":"root-it-manager","revision":1,"phrases":["AI"]}}`
	}
	s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,source_id,payload,priority,run_after,created_at,updated_at) VALUES('CI_HH_SCAN',?,'CI_HH_SCAN','scan_source',991302,'hh',?,90,0,0,0)`, s.repo.Generation, payload)
	lease := schedulerRequireLease(t, s, run, "CI_HH_SCAN")
	runtime := apifyruns.Service{Repository: f.repo, NewClient: func(string) (apifyruns.Provider, error) { return p, nil }}
	return f, s, lease, parser.HHListingExecutor{Settings: apifysettings.NewRepository(s.db, "CI_SECRET"), Runtime: runtime, Owner: "CI_OWNER"}
}

type hhRSSRoundTrip func(*http.Request) (*http.Response, error)

func (f hhRSSRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMariaDBHHListingDisposable(t *testing.T) {
	t.Run("RSS uses the three day window and skips Apify", func(t *testing.T) {
		provider := &hhScanProvider{}
		f, s, lease, listing := hhScanFixtureForTransport(t, provider, true, false)
		now := time.Now()
		calls := 0
		listing.RSSClient = &http.Client{Transport: hhRSSRoundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return nil, errors.New("CI simulated temporary RSS error")
			}
			q := req.URL.Query()
			if req.Method != "GET" || req.URL.Host != "hh.ru" || req.URL.Path != "/search/vacancy/rss" ||
				q.Get("employer_id") != "456" || q.Get("area") != "1" || q.Get("search_period") != "3" ||
				q.Get("limit") != "200" || !reflect.DeepEqual(q["professional_role"], []string{"36", "107"}) {
				t.Fatal("unexpected RSS request", req.URL)
			}
			item := func(id int, published string) string {
				return fmt.Sprintf("<item><title>CI role</title><link>https://hh.ru/vacancy/%d</link><pubDate>%s</pubDate></item>", id, published)
			}
			feed := "<rss><channel>" + item(31415, now.Add(-time.Hour).Format(time.RFC3339Nano)) +
				item(31416, now.Add(-4*24*time.Hour).Format(time.RFC3339Nano)) +
				item(31417, "invalid") + item(31415, now.Add(-time.Hour).Format(time.RFC3339Nano)) + "</channel></rss>"
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(feed))}, nil
		})}
		if _, err := listing.Execute(f.ctx, lease); err == nil {
			t.Fatal("expected initial RSS failure")
		}
		s.exec("UPDATE vacancy_detail_leases SET expires_at=1 WHERE lease_key='hh-rss:request'")
		first, err := listing.Execute(f.ctx, lease)
		if err != nil || !first.Done || first.Created != 1 || first.Candidates != 1 || first.OutsideDateWindow != 1 || first.Quarantined != 1 {
			t.Fatalf("RSS scan result %+v: %v", first, err)
		}
		if _, err := listing.Execute(f.ctx, lease); err != nil || calls != 2 || provider.starts != 0 || provider.accounts != 0 {
			t.Fatal("saved RSS scan repeated network work or called Apify", err)
		}
		if s.count("SELECT COUNT(*) FROM parser_candidate_intakes WHERE parser='http' AND source_id='hh'") != 1 ||
			s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'") != 1 {
			t.Fatal("expected one HTTP intake and one downstream job")
		}
	})
	t.Run("RSS keywords use their own query and retain discovery mode", func(t *testing.T) {
		provider := &hhScanProvider{}
		f, s, lease, listing := hhScanFixtureForTransport(t, provider, true, true)
		listing.RSSClient = &http.Client{Transport: hhRSSRoundTrip(func(req *http.Request) (*http.Response, error) {
			q := req.URL.Query()
			if q.Has("professional_role") || q.Get("text") != `NAME:("AI") OR DESCRIPTION:("AI")` || q.Get("search_period") != "3" {
				t.Fatal("unexpected keyword query", q)
			}
			feed := fmt.Sprintf("<rss><channel><item><title>CI role</title><link>https://hh.ru/vacancy/31419</link><pubDate>%s</pubDate></item></channel></rss>", time.Now().Add(-time.Hour).Format(time.RFC3339))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(feed))}, nil
		})}
		first, err := listing.Execute(f.ctx, lease)
		if err != nil || !first.Done || first.Created != 1 || provider.starts != 0 {
			t.Fatalf("RSS keyword scan result %+v: %v", first, err)
		}
		if s.count(`SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'
			AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.hhDiscoveryMode'))='keywords'
			AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.hhDiscoveryDirection'))='root-it-manager'`) != 1 {
			t.Fatal("discovery provenance missing from handoff")
		}
		now := time.Now().UTC()
		var candidate int64
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM vacancy_candidates WHERE company_id=991302 AND external_job_id='31419'").Scan(&candidate); err != nil {
			t.Fatal(err)
		}
		// Вторая выдача повторно находит опубликованную по фразам вакансию.
		roleObservation := fmt.Sprintf(`{"SearchMode":"roles","SearchObservations":[{"HHID":"31419","CandidateID":%d,"ObservedAt":%d},{"HHID":"31419","CandidateID":%d,"ObservedAt":%d}]}`, candidate, now.UnixMilli(), candidate, now.UnixMilli())
		s.exec(`INSERT INTO vacancy_discovery_runs(id,user_name,generation,company_id,source_id,source_url,source_revision,settings_revision,result_json,created_at,expires_at)
			VALUES('go399:CI_HH_SECOND','CI_OWNER',?,991302,'hh','https://hh.ru/employer/456',2,1,?,?,?)`, s.repo.Generation, roleObservation, now.UnixMilli(), now.Add(time.Hour).UnixMilli())
		// Старый кандидат без подтверждённого способа поиска.
		s.exec(`INSERT INTO vacancy_candidates(id,creation_token,company_id,title_raw,title_hash,source_id,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at)
			VALUES(991348,'CI old candidate',991302,'CI old title',REPEAT('0',64),'hh','site',?,?,?,?)`, now.Format(time.RFC3339), now.Format(time.RFC3339), now.Format(time.RFC3339), now.Format(time.RFC3339))
		s.exec("INSERT INTO company_crm(company_name) VALUES('CI GO484')")
		t.Cleanup(func() { s.exec("DELETE FROM company_crm WHERE company_name='CI GO484'") })
		s.exec("INSERT INTO company_vacancies(id,company_name,url,title) VALUES(991346,'CI GO484','https://hh.ru/vacancy/31419','CI new'),(991347,'CI GO484','https://hh.ru/vacancy/31418','CI old')")
		s.exec(`INSERT INTO vacancy_import_operations(id,candidate_id,vacancy_id,action,status,processed_at,changes_json)
			VALUES('CI go484 publish',?,991346,'create','success',?,'{}'),('CI go484 update',?,991346,'update','success',?,'{}'),
			  ('CI go484 historical',991348,991347,'create','success',?,'{}')`, candidate, now.Format(time.RFC3339Nano), candidate, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
		t.Cleanup(func() {
			s.exec("DELETE FROM vacancy_import_operations WHERE id LIKE 'CI go484 %'")
		})
		repo := parser.HHScanScheduleRepository{DB: s.db, Now: func() time.Time { return now.Add(time.Minute) }}
		report, err := repo.ReadHHSearchStatistics(s.ctx, 1)
		want := `{"roles":{"runs":1,"found":1,"published":0},"keywords":{"runs":1,"found":1,"published":1},"unknown":{"runs":0,"found":0,"published":1},"overlap":1}`
		if err != nil || string(report) != want {
			t.Fatalf("HH search statistics = %s, error %v, want %s", report, err, want)
		}

	})
	t.Run("RSS cooldown is shared and counts a failed request", func(t *testing.T) {
		provider := &hhScanProvider{}
		f, s, lease, listing := hhScanFixtureForTransport(t, provider, true, false)
		calls := 0
		var responseAt int64
		listing.RSSClient = &http.Client{Transport: hhRSSRoundTrip(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				other := listing
				_, err := other.Execute(f.ctx, lease)
				if err == nil || !strings.Contains(err.Error(), "RSS request slot") {
					t.Fatalf("concurrent request was not deferred: %v", err)
				}
			}
			if err := s.db.QueryRowContext(s.ctx, "SELECT CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED)").Scan(&responseAt); err != nil {
				t.Fatal(err)
			}
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		if _, err := listing.Execute(f.ctx, lease); err == nil {
			t.Fatal("expected a failed HTTP request")
		}
		var next int64
		if err := s.db.QueryRowContext(s.ctx, "SELECT expires_at FROM vacancy_detail_leases WHERE lease_key='hh-rss:request'").Scan(&next); err != nil {
			t.Fatal(err)
		}
		if next < responseAt+10000 {
			t.Fatalf("cooldown %d ms, want at least 10000", next-responseAt)
		}
		restarted := listing
		if _, err := restarted.Execute(f.ctx, lease); err == nil || !strings.Contains(err.Error(), "RSS request slot") || calls != 1 {
			t.Fatalf("immediate retry reached HTTP: %d calls, error %v", calls, err)
		}
		s.exec("UPDATE vacancy_detail_leases SET expires_at=1 WHERE lease_key='hh-rss:request'")
		if _, err := restarted.Execute(f.ctx, lease); err == nil || calls != 2 {
			t.Fatalf("request after cooldown was not sent: %d calls, error %v", calls, err)
		}
	})
	t.Run("missing or unmapped roles never start an Actor", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(123, "CI_TITLE")}}}
		f, s, lease, listing := hhScanFixture(t, p)
		s.exec("UPDATE vacancy_role_classification SET parsing_enabled=0 WHERE role_id=991303")
		if _, err := listing.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHRoleFilter) || p.starts != 0 || p.accounts != 0 {
			t.Fatal("missing role admitted", err, p.starts, p.accounts)
		}
		s.exec("UPDATE vacancy_role_classification SET parsing_enabled=1 WHERE role_id=991303")
		s.exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_REMOVE(scheduler_json,'$.hhProfessionalRoles') WHERE id=1`)
		if _, err := listing.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHRoleFilter) || p.starts != 0 || p.accounts != 0 {
			t.Fatal("unknown role admitted", err, p.starts, p.accounts)
		}
		if s.count("SELECT COUNT(*) FROM apify_runs") != 0 {
			t.Fatal("rejected scope reserved an Actor")
		}
	})
	t.Run("role change during account check denies Actor", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(123, "CI_TITLE")}}}
		f, s, lease, listing := hhScanFixture(t, p)
		changed := false
		p.afterAccount = func() {
			s.exec("UPDATE vacancy_role_classification SET parsing_enabled=0 WHERE role_id=991303")
			changed = true
		}
		if _, err := listing.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHRoleFilter) || !changed || p.starts != 0 {
			t.Fatal("changed roles admitted", err, changed, p.starts)
		}
		if s.count("SELECT COUNT(*) FROM apify_runs") != 0 {
			t.Fatal("changed scope reserved an Actor")
		}
	})
	t.Run("non-Moscow and unknown locations never reach classification", func(t *testing.T) {
		moscow := json.RawMessage(strings.Replace(string(hhScanItem(123, "CI Moscow")), `"location":"Москва"`, `"location":"Москве"`, 1))
		other := json.RawMessage(strings.Replace(string(hhScanItem(124, "CI SPB")), `"location":"Москва"`, `"location":"Санкт-Петербург"`, 1))
		unknown := json.RawMessage(strings.Replace(string(hhScanItem(125, "CI unknown")), `,"location":"Москва"`, ``, 1))
		p := &hhScanProvider{requireMoscow: true, rows: [][]json.RawMessage{{moscow, other, unknown}}}
		f, s, lease, e := hhScanFixture(t, p)
		progress, err := e.Execute(f.ctx, lease)
		if err != nil || progress.Candidates != 1 || progress.OutsideMoscow != 1 || progress.Quarantined != 1 || s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'") != 1 {
			t.Fatal("location guard", progress, err)
		}
	})
	t.Run("legacy actor continues but a new unfiltered actor is forbidden", func(t *testing.T) {
		items := make([]json.RawMessage, 11)
		for i := range items {
			items[i] = hhScanItem(123+i, "CI_TITLE")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{items}}
		f, s, lease, listing := hhScanFixture(t, p)
		first, err := listing.Execute(f.ctx, lease)
		if err != nil || first.Done || p.starts != 1 {
			t.Fatal("initial scope", first, err)
		}
		var raw []byte
		if err = s.db.QueryRowContext(f.ctx, "SELECT result_json FROM vacancy_discovery_runs WHERE id='go399:CI_HH_SCAN'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var cursor struct {
			Operation                    apifysettings.OperationVersion
			Page                         int64
			TitleQuery, DateFrom, DateTo *string
			ProfessionalRoles            []string
			DateFilterApplied            bool
		}
		if json.Unmarshal(raw, &cursor) != nil {
			t.Fatal("cursor")
		}
		s.exec(`UPDATE vacancy_discovery_runs SET result_json=JSON_REMOVE(result_json,'$.MoscowFilter') WHERE id='go399:CI_HH_SCAN'`)
		if _, err = listing.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHListingChanged) || p.starts != 1 {
			t.Fatal("unfiltered Actor was not blocked", err, p.starts)
		}
		runtime := listing.Runtime.(apifyruns.Service)
		order := "publication_time"
		opts := apify.HHOptions{Page: cursor.Page, OrderBy: &order, TitleQuery: cursor.TitleQuery, ProfessionalRoles: cursor.ProfessionalRoles, DateFrom: cursor.DateFrom, DateTo: cursor.DateTo, DateFilterApplied: cursor.DateFilterApplied}
		if _, err = runtime.Execute(f.ctx, cursor.Operation, fmt.Sprintf("listing:go399:CI_HH_SCAN:%d", cursor.Page), opts); err != nil || p.starts != 2 {
			t.Fatal("seed existing legacy actor", err, p.starts)
		}
		next, err := listing.Execute(f.ctx, lease)
		if err != nil || !next.Done || p.starts != 2 {
			t.Fatal("legacy dataset not continued", next, err, p.starts)
		}
	})
	t.Run("paid title-filter actor is read using its original input", func(t *testing.T) {
		items := make([]json.RawMessage, 11)
		for i := range items {
			items[i] = hhScanItem(9000+i, "CI old paid")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{items}}
		f, s, lease, listing := hhScanFixture(t, p)
		if _, err := listing.Execute(f.ctx, lease); err != nil || p.starts != 1 {
			t.Fatal("initial setup", err)
		}
		var raw []byte
		if err := s.db.QueryRowContext(f.ctx, "SELECT result_json FROM vacancy_discovery_runs WHERE id='go399:CI_HH_SCAN'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var cursor struct {
			Operation         apifysettings.OperationVersion
			Page              int64
			DateFrom, DateTo  *string
			DateFilterApplied bool
		}
		if json.Unmarshal(raw, &cursor) != nil {
			t.Fatal("cursor")
		}
		query, order := "NAME:(manager*)", "publication_time"
		opts := apify.HHOptions{Page: cursor.Page, OrderBy: &order, TitleQuery: &query, DateFrom: cursor.DateFrom, DateTo: cursor.DateTo, DateFilterApplied: cursor.DateFilterApplied, MoscowFilter: true}
		runtime := listing.Runtime.(apifyruns.Service)
		if _, err := runtime.Execute(f.ctx, cursor.Operation, fmt.Sprintf("listing:go399:CI_HH_SCAN:%d", cursor.Page), opts); err != nil || p.starts != 2 {
			t.Fatal("seed old paid actor", err)
		}
		s.exec(`UPDATE vacancy_discovery_runs SET result_json=JSON_SET(JSON_REMOVE(result_json,'$.ProfessionalRoles'),'$.TitleQuery',?) WHERE id='go399:CI_HH_SCAN'`, query)
		last, err := listing.Execute(f.ctx, lease)
		if err != nil || !last.Done || last.Offset != 11 || p.starts != 2 {
			t.Fatal("old dataset was not resumed without new Actor", last, err, p.starts)
		}
	})
	t.Run("filters expired vacancies and keeps unknown dates", func(t *testing.T) {
		moscow := time.FixedZone("MSK", 3*60*60)
		old := time.Now().In(moscow).AddDate(0, 0, -8).Format(time.RFC3339)
		today := time.Now().In(moscow).Format(time.RFC3339)
		outside := json.RawMessage(fmt.Sprintf(`{"title":"CI old","url":"https://hh.ru/vacancy/124","vacancy_id":124,"employer_id":456,"location":"Москве","date_posted":%q}`, old))
		missing := json.RawMessage(`{"title":"CI undated","url":"https://hh.ru/vacancy/125","vacancy_id":125,"employer_id":456,"location":"Москва"}`)
		current := json.RawMessage(fmt.Sprintf(`{"title":"CI today","url":"https://hh.ru/vacancy/126","vacancy_id":126,"employer_id":456,"location":"Москва","date_posted":%q}`, today))
		malformed := json.RawMessage(`{"title":"CI malformed date","url":"https://hh.ru/vacancy/127","vacancy_id":127,"employer_id":456,"location":"Москва","date_posted":"not-a-date"}`)
		expired := json.RawMessage(fmt.Sprintf(`{"title":"CI expired","url":"https://hh.ru/vacancy/128","vacancy_id":128,"employer_id":456,"location":"Москва","date_posted":%q}`, time.Now().Add(-15*24*time.Hour).Format(time.RFC3339)))
		p := &hhScanProvider{requireMoscow: true, rows: [][]json.RawMessage{{hhScanItem(123, "CI recent"), outside, missing, current, malformed, expired}}}
		f, s, lease, e := hhScanFixture(t, p)
		progress, err := e.Execute(f.ctx, lease)
		if err != nil || !progress.Done || progress.Candidates != 5 || progress.Created != 5 || progress.Quarantined != 0 || progress.OutsideDateWindow != 3 || progress.ExpiredPublications != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 5 || s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'") != 5 || p.starts != 1 {
			t.Fatal("Actor results were filtered by publication date or Actor was repeated", progress, err)
		}
		if s.count("SELECT COUNT(*) FROM vacancy_discovery_runs WHERE company_id=991302 AND JSON_EXTRACT(result_json,'$.LineageVersion')=1 AND JSON_LENGTH(JSON_EXTRACT(result_json,'$.CandidateIDs'))=5 AND JSON_EXTRACT(result_json,'$.OutsideDateWindow')=3 AND JSON_EXTRACT(result_json,'$.ExpiredPublications')=1") != 1 {
			t.Fatal("accepted records or date diagnostics were not saved in cursor")
		}
		if s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title' AND JSON_TYPE(JSON_EXTRACT(payload,'$.hhPublishedAtMs'))='INTEGER'") != 3 {
			t.Fatal("trusted dates were not persisted or unknown dates were promoted")
		}
		// Моделируем истечение срока только в одноразовой MariaDB.
		s.exec(`UPDATE scheduler_jobs SET payload=JSON_SET(payload,'$.hhPublishedAtMs',1)
			WHERE type='classify_title' AND candidate_id=(SELECT id FROM vacancy_candidates WHERE external_job_id='123')`)
		var runID string
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&runID); err != nil {
			t.Fatal(err)
		}
		// Отдельно моделируем подтверждённую стоимость и потерянный ответ.
		s.exec(`UPDATE scheduler_jobs SET attempts=1, priority=0, payload=JSON_SET(payload,'$.hhPublishedAtMs',1)
			WHERE type='classify_title' AND candidate_id IN (SELECT id FROM vacancy_candidates WHERE external_job_id IN ('124','125'))`)
		s.exec(`INSERT INTO scheduler_attempts(id,job_id,run_id,type,started_at,finished_at,status,provider,reserved_usd,cost_usd)
			SELECT CONCAT('CI_expiry_',c.external_job_id),j.id,?,j.type,1,2,'failed','synthetic',0.25,
				CASE WHEN c.external_job_id='124' THEN 0.08 ELSE NULL END
			FROM scheduler_jobs j JOIN vacancy_candidates c ON c.id=j.candidate_id
			WHERE j.type='classify_title' AND c.external_job_id IN ('124','125')`, runID)

		source := "hh"
		next, err := s.repo.ClaimJob(s.ctx, runID, parser.ClaimOptions{
			Types: []string{"classify_title"}, SourceID: &source, VerifiedHHOnly: true, WorkerPipelineFairness: true,
		})
		if err != nil || next == nil ||
			s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE status='cancelled' AND reason_code='hh_publication_expired' AND attempts=0") != 1 {
			t.Fatal("expired job was not retired before the next fresh claim", err)
		}
		if s.count(`SELECT COUNT(*) FROM scheduler_jobs j JOIN scheduler_attempts a ON a.job_id=j.id
			WHERE a.id='CI_expiry_124' AND a.cost_usd=0.08 AND j.status='cancelled' AND j.reason_code='hh_publication_expired'`) != 1 ||
			s.count(`SELECT COUNT(*) FROM scheduler_jobs j JOIN scheduler_attempts a ON a.job_id=j.id
			WHERE a.id='CI_expiry_125' AND a.cost_usd IS NULL AND a.reserved_usd=0.25 AND j.status='pending'`) != 1 {
			t.Fatal("expiry did not distinguish settled and unresolved attempts")
		}

	})
	t.Run("raw pagination quarantine duplicate URL title revision and restart", func(t *testing.T) {
		rows := []json.RawMessage{}
		for i := 0; i < 8; i++ {
			rows = append(rows, hhScanItem(100+i, "CI title"))
		}
		rows = append(rows, hhScanItem(100, "CI title"), json.RawMessage(`{}`), hhScanItem(100, "CI changed title"))
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, e := hhScanFixture(t, p)
		first, err := e.Execute(f.ctx, lease)
		if err != nil || first.Offset != 10 || first.Done || first.Quarantined != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 8 {
			t.Fatal("first slice not persisted", first, err)
		}
		resumed := e
		last, err := resumed.Execute(f.ctx, lease)
		if err != nil || !last.Done || last.Offset != 11 || last.PartialCode != "apify_partial_data" || p.starts != 1 {
			t.Fatal("restart failed", last, err)
		}
		if s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302 AND vacancy_url='https://hh.ru/vacancy/100' AND title_raw='CI changed title' AND title_revision=2") != 1 || s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'") != 9 || s.count("SELECT COUNT(*) FROM parser_candidate_intakes WHERE parser='apify'") != 8 {
			t.Fatal("candidate/classification/provenance mismatch")
		}
		if s.count("SELECT COUNT(*) FROM vacancy_discovery_runs WHERE company_id=991302 AND JSON_LENGTH(JSON_EXTRACT(result_json,'$.CandidateIDs'))=8") != 1 {
			t.Fatal("duplicate candidate changed scan lineage")
		}
		if _, err = resumed.Execute(f.ctx, lease); err != nil || p.starts != 1 {
			t.Fatal("completed scan replay started Actor", err)
		}
	})
	t.Run("HH identity quarantine distinguishes conflicts without changing candidates", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{
			hhScanItem(8801, "CI pair conflict"),
			hhScanItem(8802, "CI owner conflict"),
			hhScanItem(8803, "CI external ID conflict"),
		}}}
		f, s, lease, executor := hhScanFixture(t, p)
		s.exec("INSERT INTO company_identity(id,company_name) VALUES(991304,'CI Other HH Owner')")
		t.Cleanup(func() {
			s.exec("DELETE FROM vacancy_candidate_identities WHERE candidate_id IN (992101,992102)")
			s.exec("DELETE FROM vacancy_candidates WHERE id IN (992101,992102)")
			s.exec("DELETE FROM company_identity WHERE id=991304")
		})
		s.exec(`INSERT INTO vacancy_candidates(id,creation_token,company_id,title_raw,title_hash,source_namespace,external_job_id,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at)
			VALUES(992101,'CI_HH_QUARANTINE_1',991302,'CI unchanged',?,'company:991302:hh:https://hh.ru','8800','site','CI','CI','CI','CI'),
			      (992102,'CI_HH_QUARANTINE_2',991304,'CI unchanged',?,'company:991304:hh:https://hh.ru','8802','site','CI','CI','CI','CI')`, strings.Repeat("a", 64), strings.Repeat("b", 64))
		s.exec("INSERT INTO vacancy_candidate_identities(identity_key,candidate_id) VALUES(?,992101),(?,992102),(?,992102),(?,992101)",
			"external:"+testStageHash(`["company:991302:hh:https://hh.ru","8801"]`),
			"url:"+testStageHash("https://hh.ru/vacancy/8801"),
			"url:"+testStageHash("https://hh.ru/vacancy/8802"),
			"url:"+testStageHash("https://hh.ru/vacancy/8803"))
		progress, err := executor.Execute(f.ctx, lease)
		if err != nil || !progress.Done || progress.Quarantined != 3 || progress.Created != 0 {
			t.Fatal("expected three quarantined records", progress, err)
		}
		var raw []byte
		if err := s.db.QueryRowContext(s.ctx, "SELECT result_json FROM vacancy_discovery_runs WHERE id='go399:CI_HH_SCAN'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var cursor struct{ Quarantine []struct{ Code string } }
		if err := json.Unmarshal(raw, &cursor); err != nil || len(cursor.Quarantine) != 3 {
			t.Fatal("quarantine reasons not saved")
		}
		for i, code := range []string{"identity_key_mismatch", "identity_owner_mismatch", "identity_external_id_mismatch"} {
			if cursor.Quarantine[i].Code != code {
				t.Errorf("quarantine entry %d: got %q, want %q", i, cursor.Quarantine[i].Code, code)
			}
		}
		if s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE id IN (992101,992102) AND title_raw='CI unchanged' AND title_revision=1") != 2 ||
			s.count("SELECT COUNT(*) FROM vacancy_candidate_identities WHERE candidate_id IN (992101,992102)") != 4 ||
			s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE candidate_id IN (992101,992102)") != 0 {
			t.Fatal("quarantine changed candidate links or enqueued stage work")
		}
	})
	t.Run("two HH pages preserve exact page and run identity", func(t *testing.T) {
		first := []json.RawMessage{}
		for i := 0; i < 100; i++ {
			first = append(first, hhScanItem(1000+i, "CI HH title"))
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{first, {hhScanItem(2000, "CI HH final")}}}
		f, s, lease, e := hhScanFixture(t, p)
		var progress parser.HHListingProgress
		for i := 0; i < 12; i++ {
			var err error
			progress, err = e.Execute(f.ctx, lease)
			if err != nil {
				t.Fatal("page slice", i, err)
			}
		}
		if !progress.Done || progress.Page != 1 || p.starts != 2 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 101 {
			t.Fatal("HH pagination lost data or restarted", progress, p.starts)
		}
	})
}

type hhLateFailurePlanner struct{ seen bool }

func (p *hhLateFailurePlanner) Next(ctx context.Context, tx *sql.Tx, j parser.Job) (*parser.CandidateStagePlan, error) {
	var n int
	if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302").Scan(&n) == nil && n > 0 {
		p.seen = true
	}
	return nil, errors.New("CI late handoff failure")
}
func TestMariaDBHHListingRecoveryDisposable(t *testing.T) {
	t.Run("rotate token after budget rejection before reservation", func(t *testing.T) {
		p := &hhScanProvider{exhaustedAccount: true, rows: [][]json.RawMessage{{hhScanItem(8400, "CI token rotation")}}}
		f, s, lease, executor := hhScanFixture(t, p)
		if _, err := executor.Execute(f.ctx, lease); !errors.Is(err, apifyruns.ErrBudget) || p.starts != 0 {
			t.Fatal("expected budget refusal before launch", err, p.starts)
		}
		if s.count("SELECT COUNT(*) FROM apify_runs") != 0 {
			t.Fatal("budget refusal unexpectedly reserved an operation")
		}
		p.exhaustedAccount = false
		if _, err := f.repo.Settings.SaveKey(f.ctx, f.v.Generation, apifysettings.KeyInput{
			Profile: "free", APIKey: "apify_api_" + strings.Repeat("s", 16), Revision: f.v.SettingsRevision,
		}); err != nil {
			t.Fatal(err)
		}
		result, err := executor.Execute(f.ctx, lease)
		if err != nil || !result.Done || p.starts != 1 || p.accounts != 2 {
			t.Fatal("unreserved cursor did not proceed after token rotation", result, err, p.starts, p.accounts)
		}
		if s.count("SELECT COUNT(*) FROM apify_runs WHERE account_id='CIRuntime'") != 1 {
			t.Fatal("new operation did not use the new account")
		}
	})
	t.Run("rotate token with reserved operation and missing cursor run ID", func(t *testing.T) {
		p := &hhScanProvider{startPending: true}
		f, s, lease, executor := hhScanFixture(t, p)
		if result, err := executor.Execute(f.ctx, lease); err != nil || result.Done || p.starts != 1 {
			t.Fatal("expected running Actor", result, err, p.starts)
		}
		// Курсор может отстать от денежного журнала при потере ответа или сбое записи.
		s.exec(`UPDATE vacancy_discovery_runs SET result_json=JSON_SET(result_json,'$.RunID','','$.DatasetID','') WHERE id='go399:CI_HH_SCAN'`)
		if _, err := f.repo.Settings.SaveKey(f.ctx, f.v.Generation, apifysettings.KeyInput{
			Profile: "free", APIKey: "apify_api_" + strings.Repeat("s", 16), Revision: f.v.SettingsRevision,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := executor.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHListingChanged) || p.starts != 1 || p.accounts != 1 {
			t.Fatal("reserved cursor advanced after token rotation", err, p.starts, p.accounts)
		}
	})

	t.Run("manual control resumes one saved job and replays its receipt", func(t *testing.T) {
		rows := make([]json.RawMessage, 11)
		for i := range rows {
			rows[i] = hhScanItem(8400+i, "CI manual resume")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, oldLease, executor := hhScanFixture(t, p)
		var oldRun string
		if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&oldRun); err != nil {
			t.Fatal(err)
		}
		if err := oldLease.Finish(s.ctx, parser.FinishOptions{Status: "pending", Deferred: true}); err != nil {
			t.Fatal(err)
		}
		if err := s.repo.Finish(s.ctx, oldRun, "completed"); err != nil {
			t.Fatal(err)
		}
		const jobID = "12345678-1234-4234-8234-123456789abd"
		s.exec("UPDATE scheduler_jobs SET id=? WHERE id='CI_HH_SCAN'", jobID)
		firstRun := s.begin("CI resume first")
		lease := schedulerRequireLease(t, s, firstRun, jobID)
		first, err := executor.Execute(f.ctx, lease)
		if err != nil || first.Offset != 10 {
			t.Fatal("first slice", first, err)
		}
		if err = lease.Finish(s.ctx, parser.FinishOptions{Status: "pending", Deferred: true}); err != nil {
			t.Fatal(err)
		}
		s.finish(firstRun)
		paused, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: f.v.SourceRevision})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: true, Revision: paused.Revision}); err != nil {
			t.Fatal(err)
		}
		control := parser.NewCycleControlWithFactory(s.db, func(r parser.RunRepository) (parser.Worker, error) {
			return parser.Worker{Runs: r, Settings: executor.Settings, ListingRuntime: executor.Runtime}, nil
		})
		resume, err := control.PrepareResume(s.ctx)
		if err != nil {
			t.Fatal(err)
		}
		const requestID = "12345678-1234-4234-8234-123456789abc"
		if _, err = resume(s.ctx, requestID, jobID); err != nil || p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 11 || s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title' AND status='pending'") != 11 {
			t.Fatal("manual resume", err)
		}
		replayed, err := resume(s.ctx, requestID, jobID)
		if err != nil || !strings.Contains(string(replayed), `"reused":true`) || p.starts != 1 {
			t.Fatal("resume receipt replay", err)
		}
	})
	t.Run("explicit resume rejects rotated token without changing cursor", func(t *testing.T) {
		rows := make([]json.RawMessage, 11)
		for i := range rows {
			rows[i] = hhScanItem(8300+i, "CI rotated token")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, executor := hhScanFixture(t, p)
		if _, err := executor.Execute(f.ctx, lease); err != nil {
			t.Fatal("first slice", err)
		}
		view, err := f.repo.Settings.Read(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.repo.Settings.SaveKey(f.ctx, f.v.Generation, apifysettings.KeyInput{Profile: "free", APIKey: "apify_api_" + strings.Repeat("s", 16), Revision: view.Revision}); err != nil {
			t.Fatal("rotate token", err)
		}
		executor.ResumePrevious = true
		if _, err = executor.Execute(f.ctx, lease); !errors.Is(err, apifyruns.ErrDatasetChanged) || p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 10 || s.count("SELECT COUNT(*) FROM vacancy_discovery_runs WHERE company_id=991302 AND settings_revision=2") != 1 {
			t.Fatal("rotated token admitted or cursor changed", err)
		}
	})
	t.Run("explicit resume rejects changed search without another Actor", func(t *testing.T) {
		rows := make([]json.RawMessage, 11)
		for i := range rows {
			rows[i] = hhScanItem(8200+i, "CI changed search")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, executor := hhScanFixture(t, p)
		if _, err := executor.Execute(f.ctx, lease); err != nil {
			t.Fatal("first slice", err)
		}
		paused, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: f.v.SourceRevision})
		if err != nil {
			t.Fatal("pause source", err)
		}
		if _, err = f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: true, Revision: paused.Revision}); err != nil {
			t.Fatal("enable source", err)
		}
		s.exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.hhProfessionalRoles.991303.roleIds',JSON_ARRAY('73')) WHERE id=1`)
		executor.ResumePrevious = true
		if _, err = executor.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHListingChanged) || p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 10 {
			t.Fatal("changed search admitted", err)
		}
	})
	t.Run("explicit resume reads terminal dataset after source pause", func(t *testing.T) {
		rows := make([]json.RawMessage, 11)
		for i := range rows {
			rows[i] = hhScanItem(8100+i, "CI resume")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, executor := hhScanFixture(t, p)
		first, err := executor.Execute(f.ctx, lease)
		if err != nil || first.Offset != 10 || p.starts != 1 {
			t.Fatal("first slice", first, err)
		}
		paused, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: f.v.SourceRevision})
		if err != nil {
			t.Fatal("pause source", err)
		}
		if _, err = f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: true, Revision: paused.Revision}); err != nil {
			t.Fatal("enable source", err)
		}
		executor.ResumePrevious = true
		last, err := executor.Execute(f.ctx, lease)
		if err != nil || !last.Done || last.Offset != 11 || p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 11 || s.count("SELECT COUNT(*) FROM apify_runs") != 1 {
			t.Fatal("resume failed or created a new Actor", last, err)
		}
	})
	t.Run("previous terminal dataset needs current authorization and same token", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(7999, "CI prior dataset")}}}
		f := openApifyRuntimeFixture(t)
		service := apifyruns.Service{Repository: f.repo, NewClient: func(string) (apifyruns.Provider, error) { return p, nil }}
		original, err := service.Execute(f.ctx, f.v, "CI previous", apify.HHOptions{})
		if err != nil || original.State != "succeeded" || original.ChargedUSD == nil {
			t.Fatal("terminal operation", err)
		}
		paused, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: f.v.SourceRevision})
		if err != nil {
			t.Fatal("pause", err)
		}
		active, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: true, Revision: paused.Revision})
		if err != nil {
			t.Fatal("resume", err)
		}
		current := f.v
		current.SourceRevision = active.Revision
		slice, err := service.ReadPreviousDataset(f.ctx, f.v, current, "CI previous", apify.HHOptions{}, 0, original.RunID, original.DatasetID)
		if err != nil || len(slice.Items) != 1 || p.starts != 1 {
			t.Fatal("previous dataset not reused", err)
		}
		if _, err = service.ReadPreviousDataset(f.ctx, f.v, current, "CI previous", apify.HHOptions{}, 0, "wrong", original.DatasetID); !errors.Is(err, apifyruns.ErrDatasetChanged) || p.starts != 1 {
			t.Fatal("mismatched run admitted", err)
		}
		view, err := f.repo.Settings.Read(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		updated, err := f.repo.Settings.SaveKey(f.ctx, f.v.Generation, apifysettings.KeyInput{Profile: "free", APIKey: "apify_api_" + strings.Repeat("s", 16), Revision: view.Revision})
		if err != nil {
			t.Fatal("rotate token", err)
		}
		current.SettingsRevision = updated.Revision
		if _, err = service.ReadPreviousDataset(f.ctx, f.v, current, "CI previous", apify.HHOptions{}, 0, original.RunID, original.DatasetID); !errors.Is(err, apifysettings.ErrChanged) || p.starts != 1 {
			t.Fatal("rotated token admitted", err)
		}
	})
	t.Run("source pause fences the old cursor without another Actor", func(t *testing.T) {
		rows := make([]json.RawMessage, 11)
		for i := range rows {
			rows[i] = hhScanItem(8000+i, "CI pause")
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, e := hhScanFixture(t, p)
		first, err := e.Execute(f.ctx, lease)
		if err != nil || first.Offset != 10 || p.starts != 1 {
			t.Fatal("first slice", first, err)
		}
		paused, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: f.v.SourceRevision})
		if err != nil {
			t.Fatal("pause source", err)
		}
		if _, err = f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: true, Revision: paused.Revision}); err != nil {
			t.Fatal("re-enable source", err)
		}
		if _, err = e.Execute(f.ctx, lease); !errors.Is(err, parser.ErrHHListingChanged) {
			t.Fatal("stale cursor should be fenced", err)
		}
		if p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 10 || s.count("SELECT COUNT(*) FROM apify_runs") != 1 {
			t.Fatal("pause changed saved data or started another Actor")
		}
	})
	t.Run("empty stable dataset completes", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{}}}
		f, _, lease, e := hhScanFixture(t, p)
		progress, err := e.Execute(f.ctx, lease)
		if err != nil || !progress.Done || progress.Created != 0 || p.starts != 1 {
			t.Fatal("empty dataset", progress, err)
		}
	})
	t.Run("concurrent slices cannot duplicate or regress cursor", func(t *testing.T) {
		rows := []json.RawMessage{}
		for i := 0; i < 11; i++ {
			rows = append(rows, hhScanItem(3000+i, "CI race"))
		}
		p := &hhScanProvider{rows: [][]json.RawMessage{rows}}
		f, s, lease, e := hhScanFixture(t, p)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := e.Execute(f.ctx, lease); err != nil && !errors.Is(err, apifyruns.ErrUncertain) {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		progress, err := e.Execute(f.ctx, lease)
		if err != nil || !progress.Done || progress.Offset != 11 || p.starts != 1 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 11 {
			t.Fatal("concurrent cursor/replay", progress, err)
		}
	})
	t.Run("late SQL rollback retains Actor identity for retry", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(4000, "CI rollback")}}}
		f, s, lease, e := hhScanFixture(t, p)
		fail := &hhLateFailurePlanner{}
		e.Handoff = &parser.CandidateHandoff{Planner: fail}
		if _, err := e.Execute(f.ctx, lease); err == nil || !fail.seen || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 0 || s.count("SELECT COUNT(*) FROM parser_candidate_intakes WHERE parser='apify'") != 0 {
			t.Fatal("late handoff failure did not roll back", err)
		}
		if s.count("SELECT COUNT(*) FROM vacancy_discovery_runs WHERE company_id=991302 AND JSON_EXTRACT(result_json,'$.CandidateIDs') IS NOT NULL") != 0 {
			t.Fatal("rolled back candidate survived in scan lineage")
		}
		e.Handoff = nil
		progress, err := e.Execute(f.ctx, lease)
		if err != nil || !progress.Done || progress.Created != 1 || p.starts != 1 {
			t.Fatal("rollback retry started second Actor", progress, err)
		}
	})
	for _, kind := range []string{"dataset", "source", "favorites"} {
		t.Run("late "+kind+" rejects entire slice", func(t *testing.T) {
			p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(5000, "CI stale")}}}
			f, s, lease, e := hhScanFixture(t, p)
			p.afterRead = func() {
				switch kind {
				case "dataset":
					p.mu.Lock()
					p.modified = true
					p.mu.Unlock()
				case "source":
					if _, err := f.repo.Settings.SaveHHSource(f.ctx, f.v.Generation, 991302, apifysettings.HHSourceInput{SourceURL: f.v.SourceURL, Enabled: false, Revision: 1}); err != nil {
						t.Error(err)
					}
				case "favorites":
					s.exec("UPDATE firecrawl_settings SET favorites_only=1 WHERE id=1")
				}
			}
			if _, err := e.Execute(f.ctx, lease); err == nil || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 0 || s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='classify_title'") != 0 {
				t.Fatal("late change accepted", err)
			}
		})
	}
}

func TestMariaDBHHListingAdmissionDisposable(t *testing.T) {
	t.Run("old owner before listing spends nothing", func(t *testing.T) {
		p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(9000, "CI stale listing")}}}
		f, s, lease, e := hhScanFixture(t, p)
		s.exec("UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.ownerName','CI_OTHER') WHERE id=1")
		if _, err := e.Execute(f.ctx, lease); err == nil || p.accounts != 0 || p.starts != 0 || s.count("SELECT COUNT(*) FROM apify_runs") != 0 {
			t.Fatal("stale owner admitted listing", err)
		}
	})
	for _, kind := range []string{"scheduler", "favorites", "owner"} {
		t.Run(kind+" change during account refresh blocks listing", func(t *testing.T) {
			p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(9000, "CI stale listing")}}}
			f, s, lease, e := hhScanFixture(t, p)
			p.afterAccount = func() {
				if kind == "favorites" {
					s.exec("UPDATE firecrawl_settings SET favorites_only=1 WHERE id=1")
				} else if kind == "owner" {
					s.exec("UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.ownerName','CI_OTHER') WHERE id=1")
				} else {
					s.exec(`UPDATE firecrawl_settings SET scheduler_json='{"enabled":false,"sourceIds":["hh"]}' WHERE id=1`)
				}
			}
			if _, err := e.Execute(f.ctx, lease); err == nil || p.accounts != 1 || p.starts != 0 || s.count("SELECT COUNT(*) FROM apify_runs") != 0 || s.count("SELECT COUNT(*) FROM vacancy_candidates WHERE company_id=991302") != 0 {
				t.Fatal("stale listing admitted Actor", err, p.starts, p.accounts)
			}
		})
	}
}

func TestMariaDBHHListingQueueGuardDisposable(t *testing.T) {
	p := &hhScanProvider{rows: [][]json.RawMessage{{hhScanItem(990123, "CI verified")}}}
	f, s, lease, listing := hhScanFixture(t, p)
	progress, err := listing.Execute(f.ctx, lease)
	if err != nil || progress.Candidates != 1 {
		t.Fatal("verified listing", progress, err)
	}
	if err = lease.Finish(f.ctx, parser.FinishOptions{Status: "completed"}); err != nil {
		t.Fatal("finish scan", err)
	}
	var run string
	if err = s.db.QueryRowContext(f.ctx, "SELECT id FROM scheduler_runs WHERE status='running' LIMIT 1").Scan(&run); err != nil {
		t.Fatal("running cycle", err)
	}
	var verified int64
	if err = s.db.QueryRowContext(f.ctx, "SELECT id FROM vacancy_candidates WHERE company_id=991302 LIMIT 1").Scan(&verified); err != nil {
		t.Fatal("verified candidate", err)
	}
	s.exec(`INSERT INTO vacancy_candidates(id,creation_token,company_id,title_raw,title_hash,vacancy_url,source_id,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at) VALUES(991399,'CI_OLD_HH',991302,'CI old title',?,'https://hh.ru/vacancy/990124','hh','site','2026-01-01','2026-01-01','2026-01-01','2026-01-01')`, strings.Repeat("a", 64))
	s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,candidate_id,source_id,payload,priority,run_after,created_at,updated_at) VALUES('CI_OLD_HH_JOB',?,'CI_OLD_HH_JOB','classify_title',991302,991399,'hh','{}',100,0,0,0)`, s.repo.Generation)
	claimed, err := s.repo.ClaimJob(f.ctx, run, parser.ClaimOptions{Types: []string{"classify_title"}, VerifiedHHOnly: true})
	if err != nil || claimed == nil || claimed.Job().CandidateID == nil || *claimed.Job().CandidateID != verified {
		t.Fatal("verified job not selected over old job", err)
	}
	if err = claimed.Finish(f.ctx, parser.FinishOptions{Status: "completed"}); err != nil {
		t.Fatal("finish candidate", err)
	}
	if s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE id='CI_OLD_HH_JOB' AND status='pending'") != 1 {
		t.Fatal("old job changed")
	}
	s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,source_id,payload,priority,run_after,created_at,updated_at) VALUES('CI_OLD_SCAN',?,'CI_OLD_SCAN','scan_source',991302,'hh','{}',100,0,0,0)`, s.repo.Generation)
	s.exec(`INSERT INTO vacancy_discovery_runs(id,user_name,generation,company_id,source_id,source_url,source_revision,settings_revision,result_json,created_at,expires_at) VALUES('go399:CI_OLD_SCAN','CI_OWNER',?,991302,'hh',?,?,?, '{"Version":1}',0,0)`, s.repo.Generation, f.v.SourceURL, f.v.SourceRevision, f.v.SettingsRevision)
	claimed, err = s.repo.ClaimJob(f.ctx, run, parser.ClaimOptions{Types: []string{"scan_source"}, VerifiedHHOnly: true})
	if err != nil || claimed != nil {
		t.Fatal("old scan admitted to global cycle", err)
	}
	s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,candidate_id,source_id,payload,priority,run_after,created_at,updated_at) VALUES('CI_VERIFIED_AGAIN',?,'CI_VERIFIED_AGAIN','classify_title',991302,?,'hh','{}',100,0,0,0)`, s.repo.Generation, verified)
	s.exec("UPDATE vacancy_source_parsing SET revision=revision+1 WHERE company_id=991302 AND source_id='hh'")
	claimed, err = s.repo.ClaimJob(f.ctx, run, parser.ClaimOptions{Types: []string{"classify_title"}, VerifiedHHOnly: true})
	if err != nil || claimed != nil {
		t.Fatal("changed source admitted", err)
	}
}
