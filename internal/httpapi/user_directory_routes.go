package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/telegramlogin"
)

type userDirectory interface {
	List(context.Context, string) ([]auth.DirectoryUser, error)
	Create(context.Context, string, string, string, string) error
	Delete(context.Context, string, string) error
	ManagePhone(context.Context, string, string, []byte, string) error
}

type telegramPhoneKeys interface {
	PhoneKey(string) []byte
}

type directoryInput struct {
	Login      string `json:"login"`
	Role       string `json:"role"`
	Password   string `json:"password"`
	Phone      string `json:"phone"`
	ResetPhone bool   `json:"resetPhone"`
}

func userDirectoryHandler(manager *auth.Manager, directory userDirectory, telegram telegramLoginService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user, signedIn := sessionFromRequest(manager, r)
		if !signedIn {
			directoryError(w, http.StatusUnauthorized, "Требуется войти в систему.")
			return
		}
		if !user.IsAdmin {
			directoryError(w, http.StatusForbidden, "Доступно только администратору.")
			return
		}
		if directory == nil {
			directoryError(w, http.StatusNotFound, "Реестр пользователей не включён.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		keys, canPropose := telegram.(telegramPhoneKeys)
		if r.Method == http.MethodGet {
			users, err := directory.List(ctx, user.Name)
			if err != nil {
				replyDirectoryError(w, err)
				return
			}
			jsonReply(w, http.StatusOK, map[string]any{"users": users, "phoneChanges": canPropose})
			return
		}
		if r.Method != http.MethodPost && r.Method != http.MethodDelete && r.Method != http.MethodPut {
			w.Header().Set("Allow", "GET, POST, PUT, DELETE")
			directoryError(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
			return
		}
		if !writeSameOrigin(r) {
			directoryError(w, http.StatusForbidden, "Недопустимый источник запроса.")
			return
		}
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var input directoryInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err != nil || contentType != "application/json" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
			replyDirectoryError(w, auth.ErrUserInput)
			return
		}
		if input.Login == "" {
			replyDirectoryError(w, auth.ErrUserInput)
			return
		}
		switch r.Method {
		case http.MethodPost:
			err = directory.Create(ctx, user.Name, input.Login, input.Role, input.Password)
		case http.MethodDelete:
			err = directory.Delete(ctx, user.Name, input.Login)
		case http.MethodPut:
			if input.ResetPhone && input.Phone == "" {
				err = directory.ManagePhone(ctx, user.Name, input.Login, nil, "")
			} else if input.ResetPhone || !canPropose {
				err = auth.ErrUserInput
			} else {
				phone := telegramlogin.NormalizePhone(input.Phone)
				if phone == "" {
					err = auth.ErrUserInput
				} else {
					err = directory.ManagePhone(ctx, user.Name, input.Login, keys.PhoneKey(phone), phone[len(phone)-4:])
				}
			}
		}
		if err != nil {
			replyDirectoryError(w, err)
			return
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		jsonReply(w, status, map[string]bool{"ok": true})
	}
}

func replyDirectoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUserInput):
		directoryError(w, http.StatusBadRequest, "Проверьте логин, роль, пароль или номер телефона.")
	case errors.Is(err, auth.ErrUserConflict):
		directoryError(w, http.StatusConflict, "Этот логин или номер уже используется.")
	case errors.Is(err, auth.ErrLastAdmin):
		directoryError(w, http.StatusConflict, "Нельзя удалить последнего администратора.")
	case errors.Is(err, auth.ErrUserForbidden):
		directoryError(w, http.StatusForbidden, "Доступно только администратору.")
	case errors.Is(err, auth.ErrUserMissing):
		directoryError(w, http.StatusNotFound, "Активный пользователь не найден.")
	default:
		directoryError(w, http.StatusServiceUnavailable, "Не удалось обновить реестр пользователей.")
	}
}

func directoryError(w http.ResponseWriter, status int, message string) {
	jsonReply(w, status, map[string]string{"error": message})
}
