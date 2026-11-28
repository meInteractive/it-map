package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
)

type ManualDetailStore interface {
	DetailGeneration(context.Context) (string, error)
	ReadDetails(context.Context) (parser.ManualDetailDashboard, error)
	ReadDetail(context.Context, int64) (parser.ManualDetailView, error)
	ReadDetailBatch(context.Context, string) (parser.ManualDetailBatch, error)
	SubmitDetails(context.Context, string, parser.ManualDetailInput) (parser.ClassificationJobSubmission, error)
	ResumeDetails(context.Context, string, string) error
}

func manualDetailHandler(manager *auth.Manager, store ManualDetailStore, action string) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		w.Header().Set("Cache-Control", "private, no-store")
		if !user.IsAdmin || (r.Method == http.MethodPost && !writeSameOrigin(r)) {
			jsonReply(w, 403, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if store == nil {
			jsonReply(w, 503, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		var value any
		var err error
		status := http.StatusOK
		id := r.PathValue("id")
		switch action {
		case "dashboard":
			value, err = store.ReadDetails(ctx)
		case "candidate":
			number, parseErr := strconv.ParseInt(id, 10, 64)
			if parseErr != nil || number < 1 || number > 9007199254740991 {
				err = parser.ErrJobInput
			} else {
				value, err = store.ReadDetail(ctx, number)
			}
		case "batch":
			if !schedulerCycleUUID.MatchString(id) {
				err = parser.ErrJobInput
			} else {
				value, err = store.ReadDetailBatch(ctx, id)
			}
		case "submit", "resume":
			status = http.StatusAccepted
			value, err = submitManualDetail(w, r.WithContext(ctx), store, action, id)
		}
		var invalid *parser.SettingsError
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			schedulerInputTooLarge(w)
		case errors.Is(err, parser.ErrJobInput):
			jsonReply(w, 400, map[string]string{"error": "Проверьте параметры обработки и подтверждение повторной загрузки."})
		case errors.Is(err, parser.ErrDetailMissing):
			jsonReply(w, 404, map[string]string{"error": "Кандидат или пакет не найден."})
		case errors.Is(err, parser.ErrSettingsGeneration):
			jsonReply(w, 409, map[string]string{"error": "Данные восстановлены. Обновите страницу.", "code": "restored"})
		case errors.Is(err, parser.ErrClassificationResumeBlocked):
			jsonReply(w, 409, map[string]string{"error": "В пакете нет заданий, доступных для безопасного повтора."})
		case errors.Is(err, parser.ErrCandidateChanged):
			jsonReply(w, 409, map[string]string{"error": "Параметры изменились. Обновите страницу."})
		case errors.As(err, &invalid):
			jsonReply(w, 409, map[string]string{"error": invalid.Message})
		case err != nil:
			jsonReply(w, 503, map[string]string{"error": "Не удалось обработать запрос к полным текстам."})
		default:
			jsonReply(w, status, value)
		}
	})
}

func submitManualDetail(w http.ResponseWriter, r *http.Request, store ManualDetailStore, action, id string) (any, error) {
	generation, err := store.DetailGeneration(r.Context())
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	decoder.DisallowUnknownFields()
	input := parser.ManualDetailInput{Limit: 20, Action: "pipeline"}
	if action == "submit" {
		err = decoder.Decode(&input)
	} else {
		var body map[string]json.RawMessage
		err = decoder.Decode(&body)
		if err == nil && (body == nil || len(body) != 0 || !schedulerCycleUUID.MatchString(id)) {
			err = parser.ErrJobInput
		}
	}
	if err == nil && decoder.Decode(new(any)) != io.EOF {
		err = parser.ErrJobInput
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, parser.ErrJobInput
	}
	if action == "submit" {
		return store.SubmitDetails(r.Context(), generation, input)
	}
	return map[string]string{"execution": "worker"}, store.ResumeDetails(r.Context(), generation, id)
}
