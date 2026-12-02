package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"itmap/internal/auth"
)

type telegramLoginProbe struct {
	begins  int
	browser string
}

func (p *telegramLoginProbe) Mask(_ context.Context, login string) (string, error) {
	return login + "-mask", nil
}

func (p *telegramLoginProbe) Begin(_ context.Context, _, _, browser, _ string, _ bool) (string, error) {
	p.begins++
	p.browser = browser
	return strings.Repeat("x", 43), nil
}

func (p *telegramLoginProbe) Verify(_ context.Context, _, browser, _, _ string, _ bool, ttl time.Duration) (string, error) {
	if browser != p.browser || ttl != 30*24*time.Hour {
		panic("wrong session boundary")
	}
	return "tg." + strings.Repeat("y", 43), nil
}

func (p *telegramLoginProbe) Unlink(context.Context, string) error { return nil }

func TestTelegramLoginHTTP(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("s", 32), map[string]string{"eugene": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := new(telegramLoginProbe)
	handler := telegramLoginHandler(manager, probe)
	call := func(body, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "https://itmap.test/api/session/telegram", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	if w := call(`{"action":"start","identifier":"eugene"}`, "https://evil.test", nil); w.Code != 403 || probe.begins != 0 {
		t.Fatal("cross-origin send allowed")
	}
	if w := call(`{"action":"bind","phone":"+12025550123","consent":true}`, "https://itmap.test", nil); w.Code != 401 || probe.begins != 0 {
		t.Fatal("anonymous binding allowed")
	}
	w := call(`{"action":"start","identifier":"eugene"}`, "https://itmap.test", nil)
	cookies := w.Result().Cookies()
	if w.Code != 202 || len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Name != telegramBrowserCookie {
		t.Fatal("missing protected attempt cookie")
	}
	verify := `{"action":"verify","attempt":"` + strings.Repeat("x", 43) + `","code":"123456"}`
	if w := call(verify, "https://itmap.test", nil); w.Code != 400 {
		t.Fatal("verification accepted without attempt cookie")
	}
	w = call(verify, "https://itmap.test", cookies[0])
	cookies = w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 || cookies[0].Name != auth.CookieName || cookies[0].MaxAge != 30*24*60*60 ||
		!cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Domain != "" {
		t.Fatal("wrong session cookie policy")
	}
}
