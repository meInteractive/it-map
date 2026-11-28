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

type classificationWriteProbe struct {
	submitted int
	resumed   bool
}

func (*classificationWriteProbe) ClassificationGeneration(context.Context) (string, error) {
	return "synthetic-generation", nil
}
func (p *classificationWriteProbe) SubmitClassification(_ context.Context, generation string, input parser.ClassificationJobInput) (parser.ClassificationJobSubmission, error) {
	if generation != "synthetic-generation" || input.Limit != 50 || !input.Force || !input.Confirmed {
		return parser.ClassificationJobSubmission{}, parser.ErrJobInput
	}
	p.submitted++
	return parser.ClassificationJobSubmission{Queued: 1}, nil
}
func (p *classificationWriteProbe) ResumeClassification(_ context.Context, generation, id string) error {
	if generation != "synthetic-generation" || id != "11111111-1111-4111-8111-111111111111" {
		return parser.ErrJobInput
	}
	p.resumed = true
	return parser.ErrClassificationResumeBlocked
}

func TestClassificationJobWriteRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("a", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &classificationWriteProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ClassificationJobs: probe})
	const payload = `{"force":true,"confirmed":true,"requestId":"11111111-1111-4111-8111-111111111111"}`
	for _, tc := range []struct {
		user, path, origin, body string
		status                   int
	}{
		{"", "", "", payload, 401},
		{"demo", "", "", payload, 403},
		{"eugene", "", "https://other.test", payload, 403},
		{"eugene", "", "", `{"force":true,"extra":true}`, 400},
		{"eugene", "", "", payload, 202},
		{"eugene", "/11111111-1111-4111-8111-111111111111/resume", "", "{}", 409},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://itmap.test/api/classification/jobs"+tc.path, strings.NewReader(tc.body))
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
		if w.Code != tc.status {
			t.Fatalf("HTTP %d вместо %d: %s", w.Code, tc.status, w.Body.String())
		}
	}
	if probe.submitted != 1 || !probe.resumed {
		t.Fatalf("неверные действия: %+v", probe)
	}
}
