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

type directoryProbe struct{ operation, actor, target, password string }

func (p *directoryProbe) List(_ context.Context, actor string) ([]auth.DirectoryUser, error) {
	p.actor, p.operation = actor, "list"
	return []auth.DirectoryUser{{Login: "demo"}}, nil
}

func (p *directoryProbe) Create(_ context.Context, actor, target, role, password string) error {
	p.actor, p.target, p.operation = actor, target, "create"
	return nil
}

func (p *directoryProbe) Delete(_ context.Context, actor, target string) error {
	p.actor, p.target, p.operation = actor, target, "delete"
	return nil
}

func (p *directoryProbe) SetPassword(_ context.Context, actor, target, password string) error {
	p.actor, p.target, p.password, p.operation = actor, target, password, "password_set"
	return nil
}

func TestUserDirectoryRoutesRequireAdmin(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("s", 32), map[string]string{"eugene": "synthetic", "demo": "demo synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := new(directoryProbe)
	handler := userDirectoryHandler(manager, probe)
	request := func(method, login, origin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://itmap.test/api/session/users", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if login != "" {
			password := "synthetic"
			if login == "demo" {
				password = "demo synthetic"
			}
			user, ok := manager.Authenticate(login, password)
			if !ok {
				t.Fatal("fixture authentication")
			}
			session, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			if got := request(method, "", "https://itmap.test", "{}"); got.Code != 401 {
				t.Fatalf("anonymous %d", got.Code)
			}
			if got := request(method, "demo", "https://itmap.test", "{}"); got.Code != 403 {
				t.Fatalf("regular account %d", got.Code)
			}
		})
	}
	if got := request("DELETE", "eugene", "https://elsewhere.test", `{"login":"demo"}`); got.Code != 403 || probe.operation != "" {
		t.Fatal("cross-origin delete reached directory")
	}
	if got := request("PATCH", "eugene", "https://elsewhere.test", `{"login":"demo","password":"synthetic password"}`); got.Code != 403 || probe.operation != "" {
		t.Fatal("cross-origin password change reached directory")
	}
	if got := request("PATCH", "eugene", "https://itmap.test", `{"login":"demo","password":"synthetic password","role":"admin"}`); got.Code != 400 || probe.operation != "" {
		t.Fatal("password change accepted a role")
	}
	if got := request("PATCH", "eugene", "https://itmap.test", `{"login":"demo","password":"synthetic password"}`); got.Code != 200 ||
		probe.operation != "password_set" || probe.actor != "Eugene" || probe.target != "demo" || probe.password != "synthetic password" ||
		strings.Contains(got.Body.String(), "synthetic password") {
		t.Fatal("password change contract")
	}

	if got := request("GET", "eugene", "https://itmap.test", ""); got.Code != 200 ||
		!strings.Contains(got.Body.String(), `"login":"demo"`) || got.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("administrator list unavailable")
	}
	if got := request("DELETE", "eugene", "https://itmap.test", `{"login":"demo"}`); got.Code != 200 || probe.operation != "delete" ||
		probe.actor != "Eugene" || probe.target != "demo" {
		t.Fatal("delete did not reach authorized directory")
	}
}
