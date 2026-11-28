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

type ClassificationJobWriter interface {
	ClassificationGeneration(context.Context) (string, error)
	SubmitClassification(context.Context, string, parser.ClassificationJobInput) (parser.ClassificationJobSubmission, error)
	ResumeClassification(context.Context, string, string) error
}

func classificationJobWriteHandler(manager *auth.Manager, store ClassificationJobWriter, resume bool) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		if !user.IsAdmin || !writeSameOrigin(r) {
			jsonReply(w, 403, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if store == nil {
			jsonReply(w, 503, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		generation, err := store.ClassificationGeneration(ctx)
		if err != nil {
			jsonReply(w, 503, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		var input parser.ClassificationJobInput
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
		dec.DisallowUnknownFields()
		if resume {
			var body map[string]json.RawMessage
			err = dec.Decode(&body)
			if err == nil && (body == nil || len(body) != 0) {
				err = parser.ErrJobInput
			}
		} else {
			input.Limit = 50
			err = dec.Decode(&input)
		}
		if err == nil {
			if extra := dec.Decode(new(any)); extra != io.EOF {
				err = extra
				if err == nil {
					err = parser.ErrJobInput
				}
			}
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				schedulerInputTooLarge(w)
			} else {
				jsonReply(w, 400, map[string]string{"error": "Некорректные параметры пакета классификации."})
			}
			return
		}
		var result any
		if resume {
			err = store.ResumeClassification(ctx, generation, r.PathValue("id"))
			result = map[string]string{"execution": "worker"}
		} else {
			result, err = store.SubmitClassification(ctx, generation, input)
		}
		var inputError *parser.SettingsError
		switch {
		case errors.Is(err, parser.ErrJobInput):
			jsonReply(w, 400, map[string]string{"error": "Проверьте фильтры пакета и подтверждение принудительного пересчёта."})
		case errors.As(err, &inputError):
			jsonReply(w, 409, map[string]string{"error": inputError.Message})
		case errors.Is(err, parser.ErrClassificationJobMissing):
			jsonReply(w, 404, map[string]string{"error": "Пакет не найден в текущем поколении базы."})
		case errors.Is(err, parser.ErrClassificationResumeBlocked):
			jsonReply(w, 409, map[string]string{"error": "Нет завершившихся ошибкой заданий, которые можно безопасно повторить."})
		case errors.Is(err, parser.ErrSettingsGeneration):
			jsonReply(w, 409, map[string]string{"error": "Данные восстановлены. Обновите страницу.", "code": "restored"})
		case errors.Is(err, parser.ErrCandidateChanged):
			jsonReply(w, 409, map[string]string{"error": "Параметры запроса изменились. Обновите страницу."})
		case err != nil:
			jsonReply(w, 503, map[string]string{"error": "Не удалось поставить классификацию в очередь."})
		default:
			jsonReply(w, 202, result)
		}
	})
}
