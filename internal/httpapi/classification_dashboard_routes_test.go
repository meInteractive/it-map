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

type classificationDashboardProbe struct {
	reads int
	id    string
}

func (p *classificationDashboardProbe) ReadClassificationDashboard(context.Context) (parser.ClassificationDashboard, error) {
	p.reads++
	return parser.ClassificationDashboard{Statistics: parser.ClassificationStatistics{Pending: 7}}, nil
}

func (p *classificationDashboardProbe) ReadClassificationBatch(_ context.Context, id string) (parser.ClassificationBatch, error) {
	p.id = id
	return parser.ClassificationBatch{}, parser.ErrClassificationJobMissing
}

func TestClassificationDashboardRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("a", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &classificationDashboardProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ClassificationDashboard: probe})
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		user, suffix, reply string
		status              int
	}{
		{"", "", "", 401},
		{"demo", "", "", 403},
		{"eugene", "", `"pending":7`, 200},
		{"eugene", "/bad", "", 400},
		{"eugene", "/" + id, "", 404},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/classification/jobs"+tc.suffix, nil)
		if tc.user != "" {
			user, _ := manager.Authenticate(tc.user, "synthetic")
			token, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.reply) {
			t.Fatalf("%s: HTTP %d, тело %s", tc.suffix, w.Code, w.Body.String())
		}
	}
	if probe.reads != 1 || probe.id != id {
		t.Fatalf("неверные обращения к хранилищу: %+v", probe)
	}
}
