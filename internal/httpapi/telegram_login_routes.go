package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"itmap/internal/auth"
	"itmap/internal/telegramlogin"
)

const telegramBrowserCookie = "itmap_telegram_attempt"

type telegramLoginService interface {
	Mask(context.Context, string) (string, error)
	Begin(context.Context, string, string, string, string, bool) (string, error)
	Verify(context.Context, string, string, string, string, bool, time.Duration) (string, error)
	Unlink(context.Context, string) error
}

type telegramLoginInput struct {
	Action     string `json:"action"`
	Identifier string `json:"identifier"`
	Phone      string `json:"phone"`
	Consent    bool   `json:"consent"`
	Password   string `json:"password"`
	Attempt    string `json:"attempt"`
	Code       string `json:"code"`
}

func telegramLoginHandler(manager *auth.Manager, service telegramLoginService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		ctx := r.Context()
		user, signedIn := sessionFromRequest(manager, r)
		login := strings.ToLower(user.Name)
		if r.Method == http.MethodGet {
			var phone, pending string
			if service != nil && signedIn {
				var err error
				phone, err = service.Mask(ctx, login)
				if err != nil {
					telegramLoginError(w, http.StatusServiceUnavailable, "Вход через Telegram временно недоступен.")
					return
				}
			}
			if reader, ok := service.(interface {
				PendingMask(context.Context, string) (string, error)
			}); ok && signedIn {
				var err error
				pending, err = reader.PendingMask(ctx, login)
				if err != nil {
					telegramLoginError(w, http.StatusServiceUnavailable, "Вход через Telegram временно недоступен.")
					return
				}
			}
			jsonReply(w, http.StatusOK, map[string]any{"enabled": service != nil, "phone": phone, "pendingPhone": pending})
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			telegramLoginError(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
			return
		}
		if service == nil {
			telegramLoginError(w, http.StatusServiceUnavailable, "Вход через Telegram выключен.")
			return
		}
		if !writeSameOrigin(r) {
			telegramLoginError(w, http.StatusForbidden, "Недопустимый источник запроса.")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var input telegramLoginInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err != nil || mediaType != "application/json" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			telegramLoginError(w, http.StatusBadRequest, "Некорректные данные.")
			return
		}
		bind := input.Action == "bind" || input.Action == "confirm"
		if (bind || input.Action == "unlink") && !signedIn {
			telegramLoginError(w, http.StatusUnauthorized, "Требуется войти в систему.")
			return
		}
		if input.Action == "bind" || input.Action == "unlink" {
			if _, ok := manager.AuthenticateContext(ctx, login, input.Password); !ok {
				telegramLoginError(w, http.StatusForbidden, "Пароль не подошёл.")
				return
			}
		}
		var browser string
		if cookie, err := r.Cookie(telegramBrowserCookie); err == nil && len(cookie.Value) == 43 {
			browser = cookie.Value
		}
		if browser == "" && (input.Action == "start" || input.Action == "bind") {
			browser = telegramlogin.Token()
			http.SetCookie(w, &http.Cookie{Name: telegramBrowserCookie, Value: browser, Path: "/api/session/telegram",
				MaxAge: 900, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		if bind {
			cookie, _ := r.Cookie(auth.CookieName)
			browser += ":" + cookie.Value
		}

		switch input.Action {
		case "start", "bind":
			phone := telegramlogin.NormalizePhone(input.Phone)
			if bind && (phone == "" || !input.Consent) {
				telegramLoginError(w, http.StatusBadRequest, "Укажите номер с кодом страны и подтвердите согласие.")
				return
			}
			if !bind {
				phone = telegramlogin.NormalizePhone(input.Identifier)
				login = strings.ToLower(strings.TrimSpace(input.Identifier))
				if len(login) > 32 {
					login = ""
				}
			}
			peer, _, _ := net.SplitHostPort(r.RemoteAddr)
			attempt, err := service.Begin(ctx, login, phone, browser, peer, bind)
			if bind && errors.Is(err, telegramlogin.ErrCode) {
				telegramLoginError(w, http.StatusBadRequest, "Введите номер, назначенный администратором, или обратитесь к нему.")
				return
			}
			if err != nil && !errors.Is(err, telegramlogin.ErrPhone) && bind {
				telegramLoginError(w, http.StatusServiceUnavailable, "Не удалось начать привязку. Попробуйте позже.")
				return
			}
			jsonReply(w, http.StatusAccepted, map[string]string{"attempt": attempt})
		case "verify", "confirm":
			if browser == "" || len(input.Attempt) != 43 {
				telegramLoginError(w, http.StatusBadRequest, "Код неверный или истёк.")
				return
			}
			token, err := service.Verify(ctx, input.Attempt, browser, input.Code, login, bind, auth.SessionTTL)
			if err != nil {
				telegramLoginError(w, http.StatusBadRequest, "Код неверный или истёк.")
				return
			}
			if !bind {
				http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: token, Path: "/",
					MaxAge: int(auth.SessionTTL.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			}
			jsonReply(w, http.StatusOK, map[string]bool{"ok": true})
		case "unlink":
			if err := service.Unlink(ctx, login); err != nil {
				telegramLoginError(w, http.StatusServiceUnavailable, "Не удалось отвязать номер. Попробуйте позже.")
				return
			}
			jsonReply(w, http.StatusOK, map[string]bool{"ok": true})
		default:
			telegramLoginError(w, http.StatusBadRequest, "Неизвестное действие.")
		}
	}
}

func telegramLoginError(w http.ResponseWriter, status int, message string) {
	jsonReply(w, status, map[string]string{"error": message})
}
