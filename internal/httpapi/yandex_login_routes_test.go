package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"itmap/internal/yandexlogin"
)

func TestYandexCallbackRequiresBrowserState(t *testing.T) {
	handler := yandexCallbackHandler(nil, &yandexlogin.Service{})
	state := strings.Repeat("a", 43)
	path := yandexlogin.CallbackPath + "?state=" + state + "&code=test-code"
	req := httptest.NewRequest(http.MethodGet, path, nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatal("callback without browser state accepted")
	}

	req = httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: yandexCookie, Value: state})
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Header().Get("Referrer-Policy") != "strict-origin" ||
		!strings.Contains(res.Body.String(), `method="post"`) ||
		!strings.Contains(res.Body.String(), `value="test-code"`) ||
		!strings.Contains(res.Header().Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal("expected same-origin continuation document")
	}

	req = httptest.NewRequest(http.MethodPost, yandexlogin.CallbackPath, nil)
	req.Header.Set("Origin", "https://other.example")
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatal("cross-origin completion accepted")
	}
}
