package yandexlogin

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestAuthorizationURL(t *testing.T) {
	oauth, err := NewOAuth("app", "secret", "https://dev.example.org"+CallbackPath)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(oauth.Authorize("state", "verifier"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "oauth.yandex.ru" || q.Get("client_id") != "app" ||
		q.Get("scope") != "login:info" || q.Get("state") != "state" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
		strings.Contains(u.String(), "secret") || strings.Contains(u.String(), "verifier") {
		t.Fatal("invalid OAuth authorization parameters")
	}
}

type testProvider struct{}

func (testProvider) Authorize(string, string) string { return "https://oauth.yandex.ru/authorize" }

func (testProvider) Subject(_ context.Context, code, verifier string) (string, error) {
	if code != "test-code" || len(verifier) != 43 {
		return "", ErrLogin
	}
	return "test-subject", nil
}

func TestYandexLoginDisposable(t *testing.T) {
	dsn := os.Getenv("ITMAP_YANDEX_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable MariaDB")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.User != "itmap_ci" || cfg.Passwd != "ci_only_disposable_writer" ||
		cfg.DBName != "itmap_ci" || cfg.Net != "tcp" || !strings.HasPrefix(cfg.Addr, "127.0.0.1:") {
		t.Fatal("expected disposable CI DSN")
	}
	cfg.MultiStatements = true
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	migration, err := os.ReadFile("../../db/migrations/2026-12-03-yandex-login.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: db, Provider: testProvider{}}
	start := func(login, session string) string {
		t.Helper()
		state := Token()
		if _, err := service.Begin(ctx, state, login, session); err != nil {
			t.Fatal(err)
		}
		return state
	}
	now := time.Now()
	ttl := 30 * 24 * time.Hour
	complete := func(state, login, session string) (string, error) {
		return service.Complete(ctx, state, "test-code", login, session, now, ttl)
	}
	if _, err := complete(start("", ""), "", ""); err == nil {
		t.Fatal("unlinked Yandex account signed in")
	}
	state := start("eugene", "local-session")
	if _, err := complete(state, "eugene", "other-session"); err == nil {
		t.Fatal("another local session completed the binding")
	}
	if token, err := complete(state, "eugene", "local-session"); err != nil || token != "" {
		t.Fatal("binding failed", err)
	}
	if _, err := complete(state, "eugene", "local-session"); err == nil {
		t.Fatal("state was reused")
	}
	if _, err := complete(start("demo", "demo-session"), "demo", "demo-session"); err == nil {
		t.Fatal("linked Yandex account was attached to a second profile")
	}
	token, err := complete(start("", ""), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if login, ok := service.Session(ctx, token, now.Add(ttl-time.Minute)); !ok || login != "eugene" {
		t.Fatal("session for linked account was not issued")
	}
	if _, ok := service.Session(ctx, token, now.Add(ttl)); ok {
		t.Fatal("expired session accepted")
	}
	if err := service.Unlink(ctx, "eugene"); err != nil {
		t.Fatal(err)
	}
	if _, ok := service.Session(ctx, token, now); ok {
		t.Fatal("unlink did not revoke external session")
	}
}
