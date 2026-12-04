package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"itmap/internal/auth"
)

type hhSearchStatisticsProbe struct{ days int }

func (p *hhSearchStatisticsProbe) ReadHHSearchStatistics(_ context.Context, days int) (json.RawMessage, error) {
	p.days = days
	return json.RawMessage(`{"overlap":1}`), nil
}

func TestHHSearchStatisticsAdminReadOnly(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("k", 64), map[string]string{"eugene": "ci_pass", "demo": "ci_pass"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, user, query string
		wantCode, wantDays  int
	}{
		{"GET", "", "?days=7", 401, 0},
		{"GET", "demo", "?days=7", 403, 0},
		{"POST", "eugene", "?days=7", 405, 0},
		{"GET", "eugene", "?days=7&days=30", 400, 0},
		{"GET", "eugene", "?days=90", 400, 0},
		{"GET", "eugene", "?days=7", 200, 7},
	} {
		probe := &hhSearchStatisticsProbe{}
		r := httptest.NewRequest(tc.method, "https://example.invalid/api/scheduler/hh-search-statistics"+tc.query, nil)
		if tc.user != "" {
			user, _ := manager.Authenticate(tc.user, "ci_pass")
			token, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		NewHandlerWithOptions(nil, Options{Auth: manager, SchedulerHHSearchStatistics: probe}).ServeHTTP(w, r)
		if w.Code != tc.wantCode || probe.days != tc.wantDays {
			t.Fatalf("%s %s as %s returned %d and read days=%d", tc.method, tc.query, tc.user, w.Code, probe.days)
		}
		if w.Code == 200 && (w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Body.String(), `"overlap":1`)) {
			t.Fatal("invalid success response")
		}
	}
}
