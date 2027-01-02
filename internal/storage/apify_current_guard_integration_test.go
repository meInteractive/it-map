//go:build mariadb && schedulerwrites

package storage

import (
	"context"
	"errors"
	"os"
	"testing"

	"itmap/internal/apifyruns"
	"itmap/internal/integrations/apify"
)

func TestMariaDBApifyCurrentUnknownGuardDisposable(t *testing.T) {
	for _, tc := range []struct {
		name, state, run, dataset, account string
		charge                             any
	}{
		{"starting", "starting", "", "", "CIHistory", nil},
		{"uncertain", "uncertain", "", "", "CIHistory", nil},
		{"whitespace", "uncertain", "   ", "", "CIHistory", nil},
		{"tab", "uncertain", "\t", "", "CIHistory", nil},
		{"invalid_id", "uncertain", "bad-run", "", "CIHistory", nil},
		{"contradictory", "failed", "", "", "CIHistory", 0.1},
		{"running_known", "running", "CIRunOther", "CIData", "CIHistory", nil},
		{"terminal_no_cost", "succeeded", "CIRunOther", "CIData", "CIHistory", nil},
		{"terminal_insufficient_reserve", "succeeded", "CIRunOther", "CIData", "CIHistory", nil},
		{"running_with_cost", "running", "CIRunOther", "CIData", "CIHistory", 0.1},
		{"terminal_bad_dataset", "succeeded", "CIRunOther", "bad-data", "CIHistory", 0.1},
		{"terminal_missing_dataset", "succeeded", "CIRunOther", "", "CIHistory", 0.1},
		{"terminal_bad_account", "succeeded", "CIRunOther", "CIData", "bad-account", 0.1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := openApifyRuntimeFixture(t)
			p := &runtimeProvider{}
			service := runtimeService(f, p)
			options := apify.HHOptions{}
			if _, err := service.Execute(f.ctx, f.v, "CI known current", options); err != nil {
				t.Fatal("cannot seed known run", err)
			}
			_, err := f.db.ExecContext(f.ctx, `INSERT INTO apify_runs(id,generation,operation_key,profile,account_id,key_hash,period_start,period_end,reserved_usd,charged_usd,state,run_id,dataset_id,created_at,updated_at) VALUES('CI_current_unknown',?,'CI_unknown','free',?,'CIhash','CIstart','CIend',0.25,?,?,?,?,1,1)`, f.v.Generation, tc.account, tc.charge, tc.state, tc.run, tc.dataset)
			if err != nil {
				t.Fatal("cannot seed current unknown", err)
			}
			if tc.name == "terminal_insufficient_reserve" {
				if _, err = f.db.ExecContext(f.ctx, "UPDATE apify_runs SET reserved_usd=0.01 WHERE id='CI_current_unknown'"); err != nil {
					t.Fatal(err)
				}
			}

			known, err := service.Execute(f.ctx, f.v, "CI known current", options)
			if err != nil || known.State != "succeeded" || p.starts.Load() != 1 || p.runs.Load() != 1 {
				t.Fatal("known run did not reconcile", err)
			}
			if tc.name == "terminal_no_cost" {
				if _, err = service.Execute(f.ctx, f.v, "CI different job", options); err != nil || p.starts.Load() != 2 {
					t.Fatal("terminal operation with reserve blocked a different job", err)
				}
				var unchanged int
				if err = f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM apify_runs WHERE id='CI_current_unknown' AND charged_usd IS NULL AND reserved_usd=0.25").Scan(&unchanged); err != nil || unchanged != 1 {
					t.Fatal("new operation modified unresolved cost or reserve", err)
				}
				return
			}

			if _, err = service.Execute(f.ctx, f.v, "CI different job", options); !errors.Is(err, apifyruns.ErrCurrentUnresolved) || p.starts.Load() != 1 {
				t.Fatal("old unknown allowed new POST", err)
			}
			var count int
			if err = f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM apify_runs").Scan(&count); err != nil || count != 2 {
				t.Fatal("blocked reserve changed ledger", err)
			}
			// Подтверждённый исход моделируется только в одноразовой CI БД.
			if _, err = f.db.ExecContext(f.ctx, "UPDATE apify_runs SET state='succeeded',run_id='CIResolved',dataset_id='CIData',account_id='CIHistory',charged_usd=0.1 WHERE id='CI_current_unknown'"); err != nil {
				t.Fatal(err)
			}
			if _, err = service.Execute(f.ctx, f.v, "CI different job", options); err != nil || p.starts.Load() != 2 {
				t.Fatal("resolved operation still blocked new POST", err)
			}
		})
	}
	t.Run("disposition_keeps_actor_fence", func(t *testing.T) {
		f := openApifyRuntimeFixture(t)
		migration, err := os.ReadFile("../../db/migrations/2027-01-02-apify-recovery-dispositions.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.db.ExecContext(f.ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := f.db.ExecContext(f.ctx, "DROP TABLE apify_recovery_dispositions"); err != nil {
				t.Error(err)
			}
		}()
		p := &runtimeProvider{start: func(context.Context) (apify.ActorRun, error) {
			return apify.ActorRun{}, &apify.Error{Code: "apify_network", Status: 503}
		}}
		service := runtimeService(f, p)
		const key = "CI disposition lost POST"
		row, err := service.Execute(f.ctx, f.v, key, apify.HHOptions{})
		if !errors.Is(err, apifyruns.ErrUncertain) || p.starts.Load() != 1 {
			t.Fatal("lost POST simulation failed", err)
		}
		if _, err = f.db.ExecContext(f.ctx, "UPDATE apify_runs SET created_at=1,updated_at=1 WHERE id=?", row.ID); err != nil {
			t.Fatal(err)
		}
		if err = apifyruns.RecordRecoveryDisposition(f.ctx, f.db, f.v.Generation, row.ID, "abandon", "CI-APPROVAL"); err != nil {
			t.Fatal(err)
		}
		if _, err = service.Execute(f.ctx, f.v, key, apify.HHOptions{}); !errors.Is(err, apifyruns.ErrUncertain) {
			t.Fatal("same operation lost its fence", err)
		}
		if _, err = service.Execute(f.ctx, f.v, "CI different job", apify.HHOptions{}); !errors.Is(err, apifyruns.ErrCurrentUnresolved) {
			t.Fatal("disposition changed Actor admission", err)
		}
		if p.starts.Load() != 1 || p.runs.Load() != 0 {
			t.Fatal("disposition allowed provider requests")
		}
	})
}
