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
)

func TestUserDirectoryDisposable(t *testing.T) {
	dsn := os.Getenv("ITMAP_DIRECTORY_TEST_DSN")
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
	for _, file := range []string{"2026-12-02-user-directory.sql", "2026-12-03-retire-telegram-login.sql", "2026-12-04-user-password-audit.sql"} {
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
	if err := directory.SetPassword(ctx, "Demo", "new-user", "synthetic replacement"); !errors.Is(err, ErrUserForbidden) {
		t.Fatalf("non-admin password change: %v", err)
	}
	if err := directory.SetPassword(ctx, "Eugene", "new-user", "short"); !errors.Is(err, ErrUserInput) {
		t.Fatalf("short password accepted: %v", err)
	}
	if err := directory.SetPassword(ctx, "Eugene", "New-User", "synthetic replacement"); err != nil {
		t.Fatal(err)
	}
	if _, ok := manager.AuthenticateContext(ctx, "new-user", "synthetic initial"); ok {
		t.Fatal("old password still accepted")
	}
	if _, ok := manager.AuthenticateContext(ctx, "new-user", "synthetic replacement"); !ok {
		t.Fatal("new password rejected")
	}
	if err := directory.SetPassword(ctx, "Eugene", "eugene", "synthetic administrator"); err != nil {
		t.Fatal("admin cannot set own password:", err)
	}
	if user, ok := manager.AuthenticateContext(ctx, "eugene", "synthetic administrator"); !ok || !user.IsAdmin {
		t.Fatal("administrator access lost")
	}
	passwordCookie, err := manager.Issue(user, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	users, err := directory.List(ctx, "Eugene")
	if err != nil || len(users) != 3 {
		t.Fatal("administrator could not list active users", err)
	}
	if err = directory.Delete(ctx, "Eugene", "New-User"); err != nil {
		t.Fatal(err)
	}
	if _, ok = manager.VerifyContext(ctx, passwordCookie, time.Now()); ok {
		t.Fatal("deleted user retained access")
	}
	if err := directory.SetPassword(ctx, "Eugene", "New-User", "synthetic replacement"); !errors.Is(err, ErrUserMissing) {
		t.Fatalf("inactive account password changed: %v", err)
	}
	if _, ok = manager.AuthenticateContext(ctx, "new-user", "synthetic replacement"); ok {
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
