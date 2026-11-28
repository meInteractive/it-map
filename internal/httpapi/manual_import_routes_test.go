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

type manualImportProbe struct {
	ManualImportStore
	previewed, confirmed int
}

func (*manualImportProbe) Generation(context.Context) (string, error) {
	return "synthetic-generation", nil
}
func (p *manualImportProbe) Preview(_ context.Context, generation string, input parser.ManualImportPreviewInput) (parser.ManualImportPreview, error) {
	if generation != "synthetic-generation" || len(input.CandidateIDs) != 1 || input.CandidateIDs[0] != 12 {
		return parser.ManualImportPreview{}, parser.ErrJobInput
	}
	p.previewed++
	return parser.ManualImportPreview{Summary: map[string]int{"possible_duplicate": 1}}, nil
}
func (p *manualImportProbe) Confirm(_ context.Context, generation, id string) (parser.CandidateImportBatch, error) {
	if generation != "synthetic-generation" || id != "11111111-1111-4111-8111-111111111111" {
		return parser.CandidateImportBatch{}, parser.ErrJobInput
	}
	p.confirmed++
	return parser.CandidateImportBatch{State: "completed"}, nil
}

func TestManualImportRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("a", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &manualImportProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, ManualImports: probe})
	const confirm = "/batches/11111111-1111-4111-8111-111111111111/confirm"
	for _, tc := range []struct {
		suffix, user, origin, body, reply string
		status                            int
	}{
		{"/preview", "", "", "{}", "", 401},
		{"/preview", "demo", "", "{}", "", 403},
		{confirm, "eugene", "https://other.test", `{"confirmed":true}`, "", 403},
		{"/preview", "eugene", "", `{"candidateIds":[12],"unknown":true}`, "", 400},
		{"/preview", "eugene", "", `{"candidateIds":[12]}`, `"possible_duplicate":1`, 200},
		{confirm, "eugene", "", `{"confirmed":false}`, "", 409},
		{confirm, "eugene", "", `{"confirmed":true}`, `"state":"completed"`, 202},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://itmap.test/api/vacancy-import"+tc.suffix, strings.NewReader(tc.body))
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
			t.Fatalf("%s: HTTP %d вместо %d: %s", tc.suffix, w.Code, tc.status, w.Body.String())
		}
	}
	if probe.previewed != 1 || probe.confirmed != 1 {
		t.Fatalf("неверные вызовы записи: %+v", probe)
	}
}
