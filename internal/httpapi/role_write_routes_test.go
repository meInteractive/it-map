package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"itmap/internal/auth"
	"itmap/internal/roles"
)

type roleWriteProbe struct {
	patches []roles.Patch
	deleted []int64
}

func (p *roleWriteProbe) Create(_ context.Context, patch roles.Patch) (roles.Catalog, error) {
	p.patches = append(p.patches, patch)
	return roles.Build(nil)
}

func (p *roleWriteProbe) Update(_ context.Context, id int64, patch roles.Patch) (roles.Catalog, error) {
	if id != 3 {
		return roles.Catalog{}, roles.ErrRoleMissing
	}
	p.patches = append(p.patches, patch)
	return roles.Build(nil)
}

func (p *roleWriteProbe) Delete(_ context.Context, id int64) (roles.Catalog, error) {
	p.deleted = append(p.deleted, id)
	return roles.Build(nil)
}

func TestRoleWriteRoutes(t *testing.T) {
	manager, err := auth.NewManager(strings.Repeat("k", 64), map[string]string{"eugene": "synthetic", "demo": "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &roleWriteProbe{}
	handler := NewHandlerWithOptions(nil, Options{Auth: manager, RoleWrites: probe})
	for _, tc := range []struct {
		method, id, user, origin, body string
		status                         int
	}{
		{"POST", "", "", "", `{"name":"Новая"}`, 401},
		{"POST", "", "demo", "", `{"name":"Новая"}`, 403},
		{"PUT", "/3", "eugene", "https://other.test", `{"sortOrder":10}`, 403},
		{"POST", "", "eugene", "", `{"name":"Новая","parentId":7}`, 201},
		{"PUT", "/3", "eugene", "", `{"name":"Переименована","sortOrder":12,"parentId":null}`, 200},
		{"PUT", "/3", "eugene", "", `{"sortOrder":null}`, 400},
		{"PUT", "/6", "eugene", "", `{"sortOrder":5}`, 404},
		{"DELETE", "/3", "eugene", "", "", 200},
	} {
		req := httptest.NewRequest(tc.method, "https://itmap.test/api/vacancy-roles"+tc.id, strings.NewReader(tc.body))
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
			t.Fatalf("%s %s %s: HTTP %d вместо %d", tc.method, tc.id, tc.user, w.Code, tc.status)
		}
	}
	if len(probe.patches) != 2 || probe.patches[0].ParentID == nil || *probe.patches[0].ParentID != 7 ||
		!probe.patches[1].ParentSet || probe.patches[1].ParentID != nil || probe.patches[1].SortOrder == nil || *probe.patches[1].SortOrder != 12 ||
		len(probe.deleted) != 1 || probe.deleted[0] != 3 {
		t.Fatalf("неверные вызовы записи: %+v", probe)
	}
}
