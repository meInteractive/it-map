package auth

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"itmap/internal/telegramlogin"
)

type directoryGateway struct{ sent chan string }

func (g directoryGateway) Send(_ context.Context, phone string) (string, error) {
	g.sent <- phone
	return "synthetic-directory-attempt", nil
}

func (g directoryGateway) Verify(_ context.Context, id, code string) (bool, error) {
	return id == "synthetic-directory-attempt" && code == "123456", nil
}

func TestUserDirectoryDisposable(t *testing.T) {
	dsn := os.Getenv("ITMAP_TELEGRAM_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable MariaDB")
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil || config.User != "itmap_ci" || config.Passwd != "ci_only_disposable_writer" ||
		config.DBName != "itmap_ci" || config.Net != "tcp" || !strings.HasPrefix(config.Addr, "127.0.0.1:") {
		t.Fatal("expected disposable CI DSN")
	}
	config.MultiStatements = true
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	for _, file := range []string{"2026-12-02-telegram-login.sql", "2026-12-02-user-directory.sql"} {
		migration, err := os.ReadFile("../../db/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	legacy := map[string]string{"eugene": "synthetic legacy", "demo": "synthetic demo"}
	secret := strings.Repeat("x", 32)
	manager, err := NewManager(secret, legacy)
	if err != nil {
		t.Fatal(err)
	}
	legacyCookie, err := manager.Issue(legacyUsers["eugene"], time.Now())
	if err != nil {
		t.Fatal(err)
	}
	directory, err := manager.EnableDirectory(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if user, ok := manager.VerifyContext(ctx, legacyCookie, time.Now()); !ok || user.Name != "Eugene" || !user.CanManageUsers {
		t.Fatal("legacy administrator session lost during migration")
	}
	if _, ok := manager.AuthenticateContext(ctx, "demo", legacy["demo"]); !ok {
		t.Fatal("legacy password did not migrate")
	}
	if _, err := directory.List(ctx, "Demo"); !errors.Is(err, ErrUserForbidden) {
		t.Fatalf("non-admin read: %v", err)
	}
	if err = directory.Delete(ctx, "Eugene", "eugene"); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("last admin not protected: %v", err)
	}
	if err = directory.Create(ctx, "Demo", "new-user", "user", "synthetic initial"); !errors.Is(err, ErrUserForbidden) {
		t.Fatalf("non-admin write: %v", err)
	}
	if err = directory.Create(ctx, "Eugene", "New-User", "user", "synthetic initial"); err != nil {
		t.Fatal(err)
	}
	user, ok := manager.AuthenticateContext(ctx, "new-user", "synthetic initial")
	if !ok || user.Name != "new-user" || user.IsAdmin {
		t.Fatal("new account could not sign in")
	}
	passwordCookie, err := manager.Issue(user, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	gateway := directoryGateway{sent: make(chan string, 2)}
	telegram, err := telegramlogin.New(db, gateway, strings.Repeat("12", 32), 10)
	if err != nil {
		t.Fatal(err)
	}
	telegram.UseDirectory()
	manager.SetExternalSessions("tg.", telegram)
	phone := "+12025550129"
	if err = directory.ManagePhone(ctx, "Eugene", "new-user", telegram.PhoneKey(phone), "0129"); err != nil {
		t.Fatal(err)
	}
	if err = directory.ManagePhone(ctx, "Eugene", "demo", telegram.PhoneKey(phone), "0129"); !errors.Is(err, ErrUserConflict) {
		t.Fatalf("duplicate proposal accepted: %v", err)
	}
	browser := telegramlogin.Token()
	if _, err = telegram.Begin(ctx, "new-user", "+12025550128", browser, "test", true); !errors.Is(err, telegramlogin.ErrCode) {
		t.Fatal("mismatched proposed phone accepted", err)
	}
	start := func(bind bool) string {
		t.Helper()
		id, e := telegram.Begin(ctx, "new-user", phone, browser, "test", bind)
		if e != nil {
			t.Fatal(e)
		}
		select {
		case got := <-gateway.sent:
			if got != phone {
				t.Fatal("incorrect phone")
			}
		case <-ctx.Done():
			t.Fatal("missing send")
		}
		for {
			var ready bool
			if e = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM telegram_login_attempts WHERE login='new-user' AND request_id IS NOT NULL AND spent=FALSE)").Scan(&ready); e != nil {
				t.Fatal(e)
			}
			if ready {
				return id
			}
			select {
			case <-time.After(5 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal("missing Gateway receipt")
			}
		}
	}
	id := start(true)
	if _, err = telegram.Verify(ctx, id, browser, "123456", "new-user", true, SessionTTL); err != nil {
		t.Fatal(err)
	}
	users, err := directory.List(ctx, "Eugene")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, account := range users {
		if account.Login == "new-user" {
			found = account.Phone == "•••• 0129" && account.PendingPhone == ""
		}
	}
	if !found {
		t.Fatal("confirmed phone or proposal state missing")
	}
	if _, err = db.ExecContext(ctx, "UPDATE telegram_login_attempts SET created_at=created_at-61 WHERE login='new-user'"); err != nil {
		t.Fatal(err)
	}
	id = start(false)
	telegramCookie, err := telegram.Verify(ctx, id, browser, "123456", "", false, SessionTTL)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok = manager.VerifyContext(ctx, telegramCookie, time.Now()); !ok {
		t.Fatal("new user's Telegram session rejected")
	}
	if err = directory.Delete(ctx, "Eugene", "New-User"); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range []string{passwordCookie, telegramCookie} {
		if _, ok = manager.VerifyContext(ctx, cookie, time.Now()); ok {
			t.Fatal("deleted user retained access")
		}
	}
	if _, ok = manager.AuthenticateContext(ctx, "new-user", "synthetic initial"); ok {
		t.Fatal("deleted user signed in")
	}
	if err = directory.Create(ctx, "Eugene", "new-user", "user", "different synthetic"); !errors.Is(err, ErrUserConflict) {
		t.Fatal("deleted login reused", err)
	}
	var audit int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_user_audit WHERE target='new-user'").Scan(&audit); err != nil || audit != 3 {
		t.Fatalf("audit count: %d, %v", audit, err)
	}
}
