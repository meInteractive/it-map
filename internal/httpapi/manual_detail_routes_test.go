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

type detailRouteProbe struct {
	ManualDetailStore
	reads     int
	submitted int
}

func (s *detailRouteProbe) DetailGeneration(context.Context) (string, error) {
	return "synthetic-generation", nil
}
func (s *detailRouteProbe) ReadDetail(_ context.Context, id int64) (parser.ManualDetailView, error) {
	s.reads++
	return parser.ManualDetailView{Candidate: parser.ManualDetailCandidate{ID: id}}, nil
}
func (s *detailRouteProbe) SubmitDetails(_ context.Context, generation string, input parser.ManualDetailInput) (parser.ClassificationJobSubmission, error) {
	s.submitted++
	if generation != "synthetic-generation" || input.Limit != 20 || input.Action != "pipeline" {
		return parser.ClassificationJobSubmission{}, parser.ErrJobInput
	}
	return parser.ClassificationJobSubmission{Queued: 1}, nil
}

func TestManualDetailRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("a", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &detailRouteProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ManualDetails: probe})
	for _, tc := range []struct {
		method, suffix, user, origin, body, reply string
		status                                    int
	}{
		{"GET", "/1", "", "", "", "", 401},
		{"GET", "/1", "demo", "", "", "", 403},
		{"GET", "/bad", "eugene", "", "", "", 400},
		{"GET", "/1", "eugene", "", "", `"id":1`, 200},
		{"POST", "/jobs", "eugene", "https://other.test", "{}", "", 403},
		{"POST", "/jobs", "eugene", "", `{"invalid":1}`, "", 400},
		{"POST", "/jobs", "eugene", "", `{"requestId":"11111111-1111-4111-8111-111111111111"}`, `"queued":1`, 202},
	} {
		req := httptest.NewRequest(tc.method, "https://itmap.test/api/vacancy-details"+tc.suffix, strings.NewReader(tc.body))
		req.Header.Set("Origin", tc.origin)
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
			t.Fatalf("%s %s: HTTP %d вместо %d: %s", tc.method, tc.suffix, w.Code, tc.status, w.Body.String())
		}
	}
	if probe.reads != 1 || probe.submitted != 1 {
		t.Fatalf("неверные обращения к хранилищу: %+v", probe)
	}
}
