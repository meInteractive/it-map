package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
)

func hhKeywordSettingsHandler(manager *auth.Manager, store parser.SettingsRepository) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		if !user.IsAdmin {
			hhKeywordError(w, 403, "Доступно только администратору.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		switch r.Method {
		case http.MethodGet:
			result, err := store.ReadHHKeywords(ctx)
			if err != nil {
				hhKeywordError(w, 503, "Настройки ключевых фраз HH недоступны.")
				return
			}
			jsonReply(w, 200, result)
		case http.MethodPut:
			if !writeSameOrigin(r) {
				hhKeywordError(w, 403, "Недопустимый источник запроса.")
				return
			}
			var input struct {
				Generation string   `json:"generation"`
				Direction  string   `json:"direction"`
				Revision   *int64   `json:"revision"`
				Phrases    []string `json:"phrases"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 160*1024))
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Revision == nil {
				hhKeywordError(w, 400, "Некорректный запрос.")
				return
			}
			result, err := store.SaveHHKeywords(ctx, input.Generation, input.Direction, *input.Revision, input.Phrases)
			switch {
			case err == nil:
				jsonReply(w, 200, result)
			case errors.Is(err, parser.ErrSettingsInput):
				hhKeywordError(w, 400, "Укажите до 30 разных фраз длиной до 120 символов.")
			case errors.Is(err, parser.ErrSettingsChanged), errors.Is(err, parser.ErrSettingsGeneration):
				hhKeywordError(w, 409, "Настройки изменились. Обновите страницу.")
			default:
				hhKeywordError(w, 503, "Не удалось сохранить ключевые фразы HH.")
			}
		case http.MethodPost:
			queueHHKeywordSearch(w, r, ctx, store)
		default:
			w.Header().Set("Allow", "GET, PUT, POST")
			hhKeywordError(w, 405, "Метод не поддерживается.")
		}
	})
}

func hhKeywordError(w http.ResponseWriter, status int, message string) {
	jsonReply(w, status, map[string]string{"error": message})
}

func queueHHKeywordSearch(w http.ResponseWriter, r *http.Request, ctx context.Context, store parser.SettingsRepository) {
	if !writeSameOrigin(r) {
		hhKeywordError(w, 403, "Недопустимый источник запроса.")
		return
	}
	var input parser.HHKeywordRunInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		hhKeywordError(w, 400, "Некорректный запрос.")
		return
	}
	result, err := store.QueueHHKeywordRun(ctx, input)
	switch {
	case err == nil:
		jsonReply(w, http.StatusAccepted, result)
	case errors.Is(err, parser.ErrSettingsInput):
		hhKeywordError(w, 400, "Выберите направление и компанию.")
	case errors.Is(err, parser.ErrRunBusy):
		hhKeywordError(w, 409, "У компании уже есть задание HH. Дождитесь его завершения.")
	case errors.Is(err, parser.ErrHHRoleFilter):
		hhKeywordError(w, 409, "Включите сбор для этого направления.")
	case errors.Is(err, parser.ErrHHListingChanged):
		hhKeywordError(w, 409, "Компания должна входить в область сбора HH и использовать RSS.")
	case errors.Is(err, parser.ErrRunGeneration), errors.Is(err, parser.ErrSettingsChanged):
		hhKeywordError(w, 409, "Проверьте, что парсер HH включён, а ключевые фразы сохранены.")
	default:
		hhKeywordError(w, 503, "Не удалось поставить поиск по фразам в очередь.")
	}
}
