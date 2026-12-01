package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
)

type unavailableJobActions struct{}

func (unavailableJobActions) PrepareJobAction(context.Context) (func(context.Context, string, string) error, error) {
	return nil, parser.ErrSettingsStorage
}

func TestAdminWriteRoutesRejectUnauthorizedRequests(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("s", 64), map[string]string{
		"eugene": "synthetic", "nastya": "synthetic", "demo": "synthetic",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	issue := func(login string, at time.Time) string {
		t.Helper()
		user, ok := manager.Authenticate(login, "synthetic")
		if !ok {
			t.Fatalf("synthetic login %s unavailable", login)
		}
		token, err := manager.Issue(user, at)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	admin := issue("eugene", now)
	const origin = "https://itmap.example"
	requests := []struct {
		name, token, origin, fetchSite string
		want                           int
	}{
		{name: "anonymous", origin: origin, want: http.StatusUnauthorized},
		{name: "expired", token: issue("eugene", now.Add(-auth.SessionTTL-time.Minute)), origin: origin, want: http.StatusUnauthorized},
		{name: "nastya", token: issue("nastya", now), origin: origin, want: http.StatusForbidden},
		{name: "demo", token: issue("demo", now), origin: origin, want: http.StatusForbidden},
		{name: "wrong_origin", token: admin, origin: "https://other.example", want: http.StatusForbidden},
		{name: "same_site_other_origin", token: admin, fetchSite: "same-site", want: http.StatusForbidden},
		{name: "same_origin_admin", token: admin, origin: origin, fetchSite: "same-origin", want: http.StatusServiceUnavailable},
	}
	const batch = "00000000-0000-4000-8000-000000000001"
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/backup"},
		{http.MethodPost, "/api/backup/validate"},
		{http.MethodPost, "/api/companies/import"},
		{http.MethodPost, "/api/companies/recalculate-rating"},
		{http.MethodPost, "/api/vacancies/import"},
		{http.MethodPost, "/api/vacancy-roles"},
		{http.MethodPut, "/api/vacancy-roles/1"},
		{http.MethodDelete, "/api/vacancy-roles/1"},
		{http.MethodPost, "/api/classification/test"},
		{http.MethodPost, "/api/classification/jobs"},
		{http.MethodPost, "/api/classification/jobs/" + batch + "/resume"},
		{http.MethodPost, "/api/vacancy-details/jobs"},
		{http.MethodPost, "/api/vacancy-details/jobs/" + batch + "/run"},
		{http.MethodPost, "/api/vacancy-details/jobs/" + batch + "/resume"},
		{http.MethodPost, "/api/vacancy-import/preview"},
		{http.MethodPost, "/api/vacancy-import/roles/1"},
		{http.MethodPost, "/api/vacancy-import/batches/" + batch + "/confirm"},
		{http.MethodPost, "/api/vacancy-import/batches/" + batch + "/run"},
		{http.MethodPost, "/api/scheduler/jobs/" + batch + "/retry"},
		{http.MethodPost, "/api/scheduler/jobs/" + batch + "/cancel"},
	}
	// Синтетический сервер оставляет хранилища недоступными. Контрольный
	// запрос администратора должен дойти до обработчика записи.
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, SchedulerJobActions: unavailableJobActions{}})
	for _, route := range routes {
		t.Run(route.method+route.path, func(t *testing.T) {
			for _, test := range requests {
				t.Run(test.name, func(t *testing.T) {
					req := httptest.NewRequest(route.method, origin+route.path, strings.NewReader("{}"))
					req.Header.Set("Content-Type", "application/json")
					if test.token != "" {
						req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: test.token})
					}
					if test.origin != "" {
						req.Header.Set("Origin", test.origin)
					}
					if test.fetchSite != "" {
						req.Header.Set("Sec-Fetch-Site", test.fetchSite)
					}
					res := httptest.NewRecorder()
					handler.ServeHTTP(res, req)
					want := test.want
					if want == http.StatusServiceUnavailable && strings.HasPrefix(route.path, "/api/scheduler/jobs/") {
						want = http.StatusInternalServerError
					}
					if res.Code != want || strings.Contains(res.Body.String(), "backend_not_migrated") {
						t.Fatalf("status = %d, want %d from registered route; response = %q", res.Code, want, res.Body.String())
					}
				})
			}
		})
	}
}
