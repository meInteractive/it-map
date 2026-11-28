package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"itmap/internal/aiproviders"
	"itmap/internal/auth"
	"itmap/internal/parser"
)

type ManualTitleTester interface {
	TestTitle(context.Context, string) (parser.ManualTitleResult, error)
}

func manualTitleTestHandler(manager *auth.Manager, tester ManualTitleTester) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		if !user.IsAdmin || !writeSameOrigin(r) {
			jsonReply(w, http.StatusForbidden, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			jsonReply(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
			return
		}
		if tester == nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Хранилище пока не подключено."})
			return
		}
		var body map[string]string
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
		err := decoder.Decode(&body)
		if err == nil {
			if tail := decoder.Decode(new(any)); tail != io.EOF {
				err = tail
				if err == nil {
					err = parser.ErrJobInput
				}
			}
		}
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			schedulerInputTooLarge(w)
			return
		}
		title, validation := parser.ValidateManualTitle(body["title"])
		if err != nil || validation != nil || len(body) != 1 {
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": "Укажите название вакансии, не более 500 символов."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		result, err := tester.TestTitle(ctx, title)
		switch {
		case errors.Is(err, aiproviders.ErrGeneration):
			jsonReply(w, http.StatusConflict, map[string]string{"error": "Данные восстановлены. Повторите проверку.", "code": "restored"})
		case err != nil:
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось проверить название вакансии."})
		default:
			jsonReply(w, http.StatusOK, result)
		}
	})
}
