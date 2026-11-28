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

type manualTitleProbe struct{ titles []string }

func (p *manualTitleProbe) TestTitle(_ context.Context, title string) (parser.ManualTitleResult, error) {
	p.titles = append(p.titles, title)
	return parser.ManualTitleResult{Title: title, Status: "no_active_roles"}, nil
}

func TestManualTitleRoute(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("k", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &manualTitleProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ManualTitleTest: probe})
	for _, tc := range []struct {
		method, user, origin, body string
		status                     int
	}{
		{"POST", "", "", `{"title":"Вакансия"}`, 401},
		{"POST", "demo", "", `{"title":"Вакансия"}`, 403},
		{"POST", "eugene", "https://other.test", `{"title":"Вакансия"}`, 403},
		{"GET", "eugene", "", "", 405},
		{"POST", "eugene", "", `{"title":" "}`, 400},
		{"POST", "eugene", "", `{"title":"Вакансия","extra":true}`, 400},
		{"POST", "eugene", "", `{"title":" Вакансия "}`, 200},
	} {
		req := httptest.NewRequest(tc.method, "https://itmap.test/api/classification/test", strings.NewReader(tc.body))
		if tc.user != "" {
			user, _ := manager.Authenticate(tc.user, "synthetic")
			token, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		}
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s %s %s: HTTP %d вместо %d", tc.method, tc.user, tc.body, w.Code, tc.status)
		}
	}
	if len(probe.titles) != 1 || probe.titles[0] != "Вакансия" {
		t.Fatalf("полученные заголовки: %v", probe.titles)
	}
}
