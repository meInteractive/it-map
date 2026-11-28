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

type parserImportReadProbe struct{ id int64 }

func (p *parserImportReadProbe) ImportDashboard(context.Context) (parser.CandidateImportDashboard, error) {
	return parser.CandidateImportDashboard{Candidates: []parser.CandidateImportListItem{}, Batches: []parser.CandidateImportBatch{}, BatchLimit: 20}, nil
}

func (p *parserImportReadProbe) ImportHistory(_ context.Context, id int64) ([]parser.CandidateImportOperation, error) {
	p.id = id
	return []parser.CandidateImportOperation{{Action: "create", VacancyID: &id}}, nil
}

func TestParserImportReadRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("k", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &parserImportReadProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ParserImportRead: probe})
	for _, tc := range []struct {
		user, path, expected string
		status               int
	}{
		{"", "", "", 401},
		{"demo", "/history/13", "", 403},
		{"eugene", "", `"batchLimit":20`, 200},
		{"eugene", "/history/9007199254740992", "", 400},
		{"eugene", "/history/17", `"vacancy_id":17`, 200},
	} {
		req := httptest.NewRequest("GET", "/api/vacancy-import"+tc.path, nil)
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
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.expected) {
			t.Fatalf("%s: HTTP %d, тело %s", tc.path, w.Code, w.Body.String())
		}
	}
	if probe.id != 17 {
		t.Fatalf("история прочитана для ID %d", probe.id)
	}
}
