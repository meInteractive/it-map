//go:build mariadb && schedulerwrites

package storage

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"itmap/internal/integrations/apify"
)

func TestMariaDBApifyRotationDisposable(t *testing.T) {
	f := openApifyRuntimeFixture(t)
	migration, err := os.ReadFile("../../db/migrations/2026-12-02-apify-key-rotation.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range strings.Split(string(migration), ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err = f.db.ExecContext(f.ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), "DELETE FROM apify_account_usage WHERE account_id IN ('CISameAccount','CIUnused','CIUnusedTwo')"); err != nil {
			t.Error("account fixture cleanup")
		}
		if _, err := f.db.ExecContext(context.Background(), "DROP TABLE apify_rotation_keys,apify_rotation_legacy"); err != nil {
			t.Error("rotation fixture cleanup")
		}
	})
	key := func(letter string) string { return "apify_api_" + strings.Repeat(letter, 16) }
	for i, letter := range []string{"s", "t", "u", "v"} {
		view, err := f.repo.Settings.SaveRotationKey(f.ctx, f.v.Generation, apifysettings.RotationInput{
			Slot: i + 1, Name: "CI reserve " + letter, RotationDay: 31, APIKey: key(letter), Revision: f.v.SettingsRevision,
		})
		if err != nil || view.Used != i+2 {
			t.Fatalf("save rotation key: %v", err)
		}
		f.v.SettingsRevision = view.Revision
	}
	if _, err := f.repo.Settings.SaveRotationKey(f.ctx, f.v.Generation, apifysettings.RotationInput{
		Slot: 5, Name: "CI overflow", RotationDay: 1, APIKey: key("w"), Revision: f.v.SettingsRevision,
	}); !errors.Is(err, apifysettings.ErrInput) {
		t.Fatal("sixth key accepted", err)
	}
	if _, err := f.repo.Settings.SaveRotationKey(f.ctx, f.v.Generation, apifysettings.RotationInput{
		Slot: 0, Name: "CI primary", RotationDay: 28, Revision: f.v.SettingsRevision,
	}); err != nil {
		t.Fatal("legacy metadata", err)
	}
	f.v.SettingsRevision++
	now := time.Now().UTC()
	used := 5 - (apifyruns.RunCapUSD+apifyruns.ReadReserveUSD)/2
	providers := map[string]*runtimeProvider{}
	reads := map[string]int{}
	makeProvider := func(letter, account string, spent float64) {
		providers[key(letter)] = &runtimeProvider{account: func(context.Context) (apify.BillingAccount, error) {
			reads[letter]++
			return apify.BillingAccount{AccountID: account, PlanCreditsUSD: 5, ProviderLimitUSD: 5, ProviderUsedUSD: spent,
				PeriodStart: now.Add(-time.Hour).Format(time.RFC3339), PeriodEnd: now.Add(time.Hour).Format(time.RFC3339), CheckedAt: time.Now().UnixMilli()}, nil
		}}
	}
	makeProvider("r", "CISameAccount", used)
	// Второй токен того же аккаунта отдаёт заниженный расход. Общий ledger
	// аккаунта обязан оставить остаток ниже порога.
	makeProvider("s", "CISameAccount", 0)
	makeProvider("t", "CIRuntime", 0)
	makeProvider("u", "CIUnused", 0)
	makeProvider("v", "CIUnusedTwo", 0)
	s := apifyruns.Service{Repository: f.repo, NewClient: func(token string) (apifyruns.Provider, error) {
		p := providers[token]
		if p == nil {
			return nil, errors.New("unexpected synthetic credential")
		}
		return p, nil
	}}
	options := apify.HHOptions{}
	first, err := s.Execute(f.ctx, f.v, "CI rotation first", options)
	if err != nil || first.RunID == "" {
		t.Fatal("rotation did not start", err)
	}
	if reads["r"] != 1 || reads["s"] != 1 || reads["t"] != 1 || reads["u"] != 0 ||
		providers[key("r")].starts.Load() != 0 || providers[key("s")].starts.Load() != 0 || providers[key("t")].starts.Load() != 1 {
		t.Fatal("only a freshly checked affordable account may start")
	}
	view, err := f.repo.Settings.Rotation(f.ctx)
	if err != nil || view.PrimaryBlockedUntil <= now.UnixMilli() || view.Keys[0].BlockedUntil <= now.UnixMilli() {
		t.Fatal("depleted primary and alternate must wait before recheck", err)
	}
	if view.Keys[1].UsageStatus != "active" || view.Keys[0].UsageStatus != "" || view.Legacy[0].UsageStatus != "" {
		t.Fatal("only the key bound to the active launch should be marked as in use")
	}
	settled, err := s.Reconcile(f.ctx, f.v, "CI rotation first", options)
	if err != nil || settled.ChargedUSD == nil || providers[key("t")].runs.Load() != 1 || providers[key("r")].runs.Load() != 0 {
		t.Fatal("reconciliation must use the exact credential stored in the ledger", err)
	}
	view, err = f.repo.Settings.Rotation(f.ctx)
	if err != nil || view.Keys[1].UsageStatus != "last" {
		t.Fatal("settled launch must mark the last used key", err)
	}
	if _, err := f.repo.Settings.SaveRotationKey(f.ctx, f.v.Generation, apifysettings.RotationInput{
		Slot: 2, Name: "CI unsafe replacement", RotationDay: 31, APIKey: key("w"), Revision: f.v.SettingsRevision,
	}); !errors.Is(err, apifysettings.ErrKeyInUse) {
		t.Fatal("credential required for reconcile replaced", err)
	}
	providers[key("t")].start = func(context.Context) (apify.ActorRun, error) {
		return apify.ActorRun{}, errors.New("synthetic transport timeout")
	}
	if _, err := s.Execute(f.ctx, f.v, "CI rotation unknown", options); !errors.Is(err, apifyruns.ErrUncertain) {
		t.Fatal("unknown POST must stop rotation", err)
	}
	if reads["r"] != 1 || reads["s"] != 1 || reads["t"] != 2 || reads["u"] != 0 || providers[key("t")].starts.Load() != 2 {
		t.Fatal("blocked keys consulted or POST retried after uncertain result")
	}
}
