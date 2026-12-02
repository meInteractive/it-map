package telegramlogin

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

type fakeGateway struct {
	sent chan string
}

func (f fakeGateway) Send(_ context.Context, phone string) (string, error) {
	f.sent <- phone
	return "gateway-attempt", nil
}

func (f fakeGateway) Verify(_ context.Context, id, code string) (bool, error) {
	return id == "gateway-attempt" && code == "123456", nil
}

func TestTelegramLoginDisposable(t *testing.T) {
	dsn := os.Getenv("ITMAP_TELEGRAM_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable MariaDB")
	}
	c, err := mysql.ParseDSN(dsn)
	if err != nil || c.User != "itmap_ci" || c.Passwd != "ci_only_disposable_writer" ||
		c.DBName != "itmap_ci" || c.Net != "tcp" || !strings.HasPrefix(c.Addr, "127.0.0.1:") {
		t.Fatal("expected disposable CI DSN")
	}
	c.MultiStatements = true
	db, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	migration, err := os.ReadFile("../../db/migrations/2026-12-02-telegram-login.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	fake := fakeGateway{sent: make(chan string, 8)}
	s, err := New(db, fake, strings.Repeat("12", 32), 6)
	if err != nil {
		t.Fatal(err)
	}
	phone := "+12025550123"
	browser := Token()
	start := func(login, number string, bind bool) string {
		t.Helper()
		id, err := s.Begin(ctx, login, number, browser, "test-peer", bind)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-fake.sent:
			if got != phone {
				t.Fatal("wrong delivery destination")
			}
		case <-ctx.Done():
			t.Fatal("no delivery")
		}
		for {
			var ready bool
			err := db.QueryRowContext(ctx, "SELECT request_id IS NOT NULL FROM telegram_login_attempts WHERE id=?", s.hash("attempt", id)).Scan(&ready)
			if err != nil {
				t.Fatal(err)
			}
			if ready {
				break
			}
			select {
			case <-time.After(5 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal("no Gateway receipt")
			}
		}
		return id
	}
	age := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, "UPDATE telegram_login_attempts SET created_at=created_at-61"); err != nil {
			t.Fatal(err)
		}
	}
	bind := start("eugene", phone, true)
	if _, err := s.Verify(ctx, bind, Token(), "123456", "eugene", true, time.Hour); !errors.Is(err, ErrCode) {
		t.Fatalf("foreign browser: %v", err)
	}
	if _, err := s.Verify(ctx, bind, browser, "123456", "eugene", true, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify(ctx, bind, browser, "123456", "eugene", true, time.Hour); !errors.Is(err, ErrCode) {
		t.Fatal("bind replay")
	}
	if mask, err := s.Mask(ctx, "eugene"); err != nil || mask != "•••• 0123" {
		t.Fatalf("missing mask: %v", err)
	}
	if _, err := s.Begin(ctx, "demo", phone, browser, "test-peer", true); !errors.Is(err, ErrPhone) {
		t.Fatal("duplicate phone link")
	}

	age()
	id := start("eugene", "", false)
	age()
	idByPhone := start("", phone, false)
	if _, err := s.Verify(ctx, id, browser, "123456", "", false, time.Hour); !errors.Is(err, ErrCode) {
		t.Fatal("superseded code accepted")
	}
	tokens := make(chan string, 2)
	var group sync.WaitGroup
	for i := 0; i < 2; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			token, _ := s.Verify(ctx, idByPhone, browser, "123456", "", false, 30*24*time.Hour)
			tokens <- token
		}()
	}
	group.Wait()
	close(tokens)
	var verified string
	for token := range tokens {
		if token != "" {
			if verified != "" {
				t.Fatal("two sessions issued for one challenge")
			}
			verified = token
		}
	}
	now := time.Now()
	if login, ok := s.Session(ctx, verified, now); !ok || login != "eugene" {
		t.Fatal("session missing")
	}
	if _, ok := s.Session(ctx, verified, now.Add(30*24*time.Hour)); ok {
		t.Fatal("expired session accepted")
	}
	if err := s.Unlink(ctx, "eugene"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Session(ctx, verified, now); ok {
		t.Fatal("unlinked session accepted")
	}
}

func TestNormalizePhone(t *testing.T) {
	for _, raw := range []string{"eugene", "2025550123", "+01234567890", "+12025550123x2"} {
		if NormalizePhone(raw) != "" {
			t.Fatalf("accepted invalid phone %q", raw)
		}
	}
	if NormalizePhone("+1 (202) 555-0123") != "+12025550123" {
		t.Fatal("phone was not normalized")
	}
}
