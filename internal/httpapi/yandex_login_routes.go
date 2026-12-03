package httpapi

import (
	"crypto/subtle"
	"html/template"
	"net/http"
	"strings"
	"time"

	"itmap/internal/auth"
	"itmap/internal/yandexlogin"
)

const yandexPath = "/api/session/yandex"
const yandexCookie = "__Host-itmap_yandex_state"

func yandexLoginHandler(manager *auth.Manager, service *yandexlogin.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		ctx := r.Context()
		user, signedIn := sessionFromRequest(manager, r)
		login := strings.ToLower(user.Name)
		if r.Method == http.MethodGet {
			linked := false
			if service != nil && signedIn {
				var err error
				linked, err = service.Linked(ctx, login)
				if err != nil {
					yandexError(w, http.StatusServiceUnavailable, "Настройки Яндекс ID временно недоступны.")
					return
				}
			}
			jsonReply(w, http.StatusOK, map[string]bool{"enabled": service != nil, "linked": linked})
			return
		}
		if service == nil {
			yandexError(w, http.StatusServiceUnavailable, "Вход через Яндекс ID выключен.")
			return
		}
		if !writeSameOrigin(r) {
			yandexError(w, http.StatusForbidden, "Недопустимый источник запроса.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			yandexError(w, http.StatusBadRequest, "Некорректные данные.")
			return
		}
		action := r.PostForm.Get("action")
		var session string
		switch action {
		case "bind", "unlink":
			if !signedIn {
				yandexError(w, http.StatusUnauthorized, "Требуется войти в систему.")
				return
			}
			if _, ok := manager.AuthenticateContext(ctx, login, r.PostForm.Get("password")); !ok {
				yandexError(w, http.StatusForbidden, "Пароль не подошёл.")
				return
			}
			if action == "unlink" {
				if err := service.Unlink(ctx, login); err != nil {
					yandexError(w, http.StatusServiceUnavailable, "Не удалось отвязать Яндекс ID.")
					return
				}
				jsonReply(w, http.StatusOK, map[string]bool{"ok": true})
				return
			}
			linked, err := service.Linked(ctx, login)
			if err != nil {
				yandexError(w, http.StatusServiceUnavailable, "Настройки Яндекс ID временно недоступны.")
				return
			}
			if linked {
				yandexError(w, http.StatusConflict, "Сначала отвяжите текущий Яндекс ID.")
				return
			}
			cookie, _ := r.Cookie(auth.CookieName)
			session = cookie.Value
		case "login":
			login = ""
		default:
			yandexError(w, http.StatusBadRequest, "Неизвестное действие.")
			return
		}
		state := yandexlogin.Token()
		destination, err := service.Begin(ctx, state, login, session)
		if err != nil {
			yandexError(w, http.StatusServiceUnavailable, "Не удалось начать вход через Яндекс ID.")
			return
		}
		setYandexCookie(w, state, int(yandexlogin.AttemptTTL.Seconds()))
		jsonReply(w, http.StatusOK, map[string]string{"url": destination})
	}
}

func setYandexCookie(w http.ResponseWriter, state string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: yandexCookie, Value: state, Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}

// An OAuth navigation from Yandex has no Strict session cookie. Serve a minimal
// same-origin form first so the POST can prove the original IT Map session.
var yandexContinue = template.Must(template.New("continue").Parse(`<!doctype html>
<html lang="ru"><meta charset="utf-8"><title>Вход через Яндекс ID</title>
<form method="post" action="/api/session/yandex/callback">
<input type="hidden" name="state" value="{{.State}}">
<input type="hidden" name="code" value="{{.Code}}">
<button type="submit">Продолжить в IT Map</button>
</form>
<script nonce="{{.Nonce}}">document.forms[0].submit();</script>
</html>`))

func yandexCallbackHandler(manager *auth.Manager, service *yandexlogin.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		fail := func() {
			path := "/"
			if _, signedIn := sessionFromRequest(manager, r); signedIn {
				path = "/settings"
			}
			http.Redirect(w, r, path+"?yandex=failed", http.StatusSeeOther)
		}
		if service == nil {
			fail()
			return
		}
		var state, code string
		if r.Method == http.MethodGet {
			state, code = r.URL.Query().Get("state"), r.URL.Query().Get("code")
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if !writeSameOrigin(r) || r.ParseForm() != nil {
				fail()
				return
			}
			state, code = r.PostForm.Get("state"), r.PostForm.Get("code")
		}
		cookie, err := r.Cookie(yandexCookie)
		if err != nil || len(state) != 43 || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 ||
			code == "" || len(code) > 1024 {
			fail()
			return
		}
		if r.Method == http.MethodGet {
			nonce := yandexlogin.Token()
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// A same-origin form POST needs an Origin header. Keep the query,
			// which contains the OAuth code, out of the referrer.
			w.Header().Set("Referrer-Policy", "strict-origin")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
			_ = yandexContinue.Execute(w, struct{ State, Code, Nonce string }{state, code, nonce})
			return
		}
		setYandexCookie(w, "", -1)
		var login, session string
		if user, ok := sessionFromRequest(manager, r); ok {
			cookie, _ := r.Cookie(auth.CookieName)
			login, session = strings.ToLower(user.Name), cookie.Value
		}
		now := time.Now()
		token, err := service.Complete(r.Context(), state, code, login, session, now, auth.SessionTTL)
		if err != nil {
			fail()
			return
		}
		if token == "" {
			http.Redirect(w, r, "/settings", http.StatusSeeOther)
			return
		}
		if _, ok := manager.VerifyContext(r.Context(), token, now); !ok {
			_ = service.Revoke(r.Context(), token)
			fail()
			return
		}
		http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: token, Path: "/", HttpOnly: true,
			Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: int(auth.SessionTTL.Seconds())})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

func yandexError(w http.ResponseWriter, status int, message string) {
	jsonReply(w, status, map[string]string{"error": message})
}
