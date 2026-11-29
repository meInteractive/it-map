//go:build mariadb && schedulerwrites && schedulerbilling

package storage

import (
	"context"
	"encoding/json"
	"testing"

	"itmap/internal/apifysettings"
	"itmap/internal/parser"
)

func TestMariaDBSchedulerSourcesDisposable(t *testing.T) {
	for _, tc := range []struct {
		name        string
		favorites   bool
		addFavorite bool
		shortened   bool
		known       bool
		partial     bool
		want        int
	}{{"eligible source", false, false, false, false, false, 1}, {"catalog source without settings", false, false, false, false, false, 1}, {"outside favorites", true, false, false, false, false, 0}, {"new favorite", true, true, false, false, false, 1}, {"shortened interval", false, false, true, false, false, 1}, {"known failed scan", false, false, false, true, false, 0}, {"partial source", false, false, false, false, true, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			items := []json.RawMessage{}
			if tc.partial {
				items = append(items, json.RawMessage(`{}`))
			}
			provider := &hhScanProvider{rows: [][]json.RawMessage{items}}
			_, s, lease, listing := hhScanFixture(t, provider)
			var run string
			if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&run); err != nil {
				t.Fatal(err)
			}
			if err := lease.Finish(s.ctx, parser.FinishOptions{Status: "cancelled"}); err != nil {
				t.Fatal(err)
			}
			if err := s.repo.Finish(s.ctx, run, "completed"); err != nil {
				t.Fatal(err)
			}
			s.exec("DELETE FROM scheduler_jobs WHERE id='CI_HH_SCAN'")
			if tc.name == "catalog source without settings" {
				s.exec("DELETE FROM vacancy_source_parsing WHERE company_id=991302 AND source_id='hh'")
			}
			if tc.known {
				s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,source_id,payload,status,priority,run_after,created_at,updated_at) VALUES('CI_KNOWN_SCAN',?,?,'scan_source',991302,'hh','{}','failed',20,0,0,0)`, s.repo.Generation, testStageHash("scan:991302:hh:1:0:0"))
			}
			if tc.favorites {
				s.exec("UPDATE firecrawl_settings SET favorites_only=1 WHERE id=1")
			}
			if tc.shortened {
				s.exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.intervalDays',1) WHERE id=1`)
				s.exec(`UPDATE vacancy_source_parsing SET interval_days=7,last_success_at='2000-01-01T00:00:00.000Z',next_run_at=CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED)+432000000 WHERE company_id=991302 AND source_id='hh'`)
			}
			w := parser.Worker{Runs: s.repo, Settings: apifysettings.NewRepository(s.db, "CI_SECRET"), ListingRuntime: listing.Runtime, ScheduleSources: true}
			if tc.addFavorite {
				before, err := w.Cycle(s.ctx, parser.WorkerOptions{Run: parser.RunOptions{RequestID: "CI_BEFORE_FAVORITE"}, MaxJobs: 20})
				if err != nil || before.Processed != 0 || provider.starts != 0 {
					t.Fatal("source was in scope before adding to favorites", before, err)
				}
				s.exec("INSERT INTO company_crm(company_name) VALUES('CI Apify Runtime')")
				t.Cleanup(func() {
					if _, err := s.db.ExecContext(context.Background(), "DELETE FROM company_crm WHERE company_name='CI Apify Runtime'"); err != nil {
						t.Error("favorite CRM fixture cleanup", err)
					}
				})
				s.exec("INSERT INTO company_user_state(user_name,company_name,favorite) VALUES('CI_OWNER','CI Apify Runtime',1)")
			}

			first, err := w.Cycle(s.ctx, parser.WorkerOptions{Run: parser.RunOptions{RequestID: "CI_SOURCE_TICK_1"}, MaxJobs: 20})
			if err != nil || first.Processed != tc.want || provider.starts != tc.want {
				t.Fatal("first source tick", first, provider.starts, err)
			}
			if s.count("SELECT COUNT(*) FROM scheduler_runs WHERE id=? AND processed=? AND succeeded=?", first.Run.ID, tc.want, tc.want) != 1 {
				t.Fatal("cycle counters missing")
			}
			if tc.want == 1 {
				result := "success"
				if tc.partial {
					result = "partial"
				}
				if s.count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE company_id=991302 AND source_id='hh' AND next_run_at>CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED) AND last_result=? AND auto_enabled=1", result) != 1 {
					t.Fatal("next source run not recorded")
				}
				if tc.partial && s.count("SELECT COUNT(*) FROM vacancy_source_parsing WHERE company_id=991302 AND source_id='hh' AND last_error<>'' AND last_success_at IS NULL") != 1 {
					t.Fatal("partial source diagnostic missing")
				}
			}
			second, err := w.Cycle(s.ctx, parser.WorkerOptions{Run: parser.RunOptions{RequestID: "CI_SOURCE_TICK_2"}, MaxJobs: 20})
			if err != nil || second.Processed != 0 || provider.starts != tc.want {
				t.Fatal("source duplicate", second, provider.starts, err)
			}
		})
	}
}

func TestMariaDBSchedulerStopDisposable(t *testing.T) {
	provider := &hhScanProvider{rows: [][]json.RawMessage{{}}}
	_, s, lease, listing := hhScanFixture(t, provider)
	var oldRun string
	if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&oldRun); err != nil {
		t.Fatal(err)
	}
	if err := lease.Finish(s.ctx, parser.FinishOptions{Status: "pending", Deferred: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.Finish(s.ctx, oldRun, "completed"); err != nil {
		t.Fatal(err)
	}
	provider.afterAccount = func() {
		s.exec(`UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.enabled',false) WHERE id=1`)
	}
	w := parser.Worker{Runs: s.repo, Settings: apifysettings.NewRepository(s.db, "CI_SECRET"), ListingRuntime: listing.Runtime, ScheduleSources: true, ContinueOnStageFailure: true}
	result, err := w.Cycle(s.ctx, parser.WorkerOptions{Run: parser.RunOptions{RequestID: "CI_STOP_DURING_ACCOUNT"}, MaxJobs: 20})
	if err != nil || result.Run.Status != "partial" || provider.starts != 0 || s.count("SELECT COUNT(*) FROM apify_runs") != 0 {
		t.Fatal("disabled scheduler started actor", err, provider.starts)
	}
}

func TestMariaDBSchedulerOtherPendingDoesNotBlockNewHHSource(t *testing.T) {
	p := &hhScanProvider{rows: [][]json.RawMessage{{}}}
	_, s, lease, listing := hhScanFixture(t, p)
	var previous string
	if err := s.db.QueryRowContext(s.ctx, "SELECT id FROM scheduler_runs WHERE status='running'").Scan(&previous); err != nil {
		t.Fatal(err)
	}
	if err := lease.Finish(s.ctx, parser.FinishOptions{Status: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.Finish(s.ctx, previous, "completed"); err != nil {
		t.Fatal(err)
	}
	s.exec("DELETE FROM scheduler_jobs WHERE id='CI_HH_SCAN'")
	// Раньше любой due pending с source_id='hh' останавливал scheduleHH
	// для всех компаний, даже если этот тип не относится к сканированию.
	s.exec(`INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,source_id,payload,status,priority,run_after,created_at,updated_at)
		VALUES('CI_OTHER_PENDING',?,'CI_OTHER_PENDING','classify_title',991302,'hh','{}','pending',60,0,0,0)`, s.repo.Generation)
	w := parser.Worker{
		Runs: s.repo, Settings: apifysettings.NewRepository(s.db, "CI_SECRET"),
		ListingRuntime: listing.Runtime, ScheduleSources: true, VerifiedHHOnly: true,
	}
	result, err := w.Cycle(s.ctx, parser.WorkerOptions{
		Run: parser.RunOptions{RequestID: "CI_GO430_OTHER_PENDING"}, QueueProfile: "launch", MaxJobs: 10,
	})
	if err != nil || result.Processed != 1 || p.starts != 1 ||
		s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE type='scan_source' AND status='completed'") != 1 ||
		s.count("SELECT COUNT(*) FROM scheduler_jobs WHERE id='CI_OTHER_PENDING' AND status='pending'") != 1 {
		t.Fatal("unrelated pending job blocked safe new HH source", result, err, p.starts)
	}
}
