package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"itmap/internal/auth"
	"itmap/internal/profiles"
)

type directionProbe map[string]string

func (p directionProbe) VacancyDirection(_ context.Context, user string) (string, error) {
	if value, ok := p[user]; ok {
		return value, nil
	}
	return profiles.DefaultVacancyDirection, nil
}

func (p directionProbe) SaveVacancyDirection(_ context.Context, user, value string) error {
	p[user] = value
	return nil
}

func TestVacancyDirectionUsesSignedUser(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("x", 32), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := directionProbe{}
	handler := vacancyDirectionHandler(manager, probe)
	call := func(method, name, origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://itmap.test/api/profile/vacancy-direction", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		if name != "" {
			user, ok := manager.Authenticate(name, "synthetic")
			if !ok {
				t.Fatal("fixture login")
			}
			token, err := manager.Issue(user, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	const same = "https://itmap.test"
	const valid = `{"direction":"root-journalist"}`
	for _, tc := range []struct {
		method, user, origin, body string
		status                     int
		want                       string
	}{
		{"GET", "", same, "", 401, ""},
		{"GET", "demo", same, "", 200, profiles.DefaultVacancyDirection},
		{"PUT", "demo", "https://elsewhere.test", valid, 403, ""},
		{"PUT", "demo", same, `{"direction":"unlisted"}`, 400, ""},
		{"PUT", "demo", same, `{"direction":"root-journalist","user":"Eugene"}`, 400, ""},
		{"PUT", "demo", same, valid, 200, "root-journalist"},
		{"GET", "eugene", same, "", 200, profiles.DefaultVacancyDirection},
		{"GET", "demo", same, "", 200, "root-journalist"},
		{"PUT", "eugene", same, valid, 200, "root-journalist"},
	} {
		w := call(tc.method, tc.user, tc.origin, tc.body)
		if w.Code != tc.status || tc.want != "" && !strings.Contains(w.Body.String(), fmt.Sprintf(`"direction":%q`, tc.want)) {
			t.Fatalf("%s %s: %d %s", tc.method, tc.user, w.Code, w.Body.String())
		}
	}
}
