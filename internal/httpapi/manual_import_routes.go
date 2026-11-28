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

type ManualImportStore interface {
	Generation(context.Context) (string, error)
	Preview(context.Context, string, parser.ManualImportPreviewInput) (parser.ManualImportPreview, error)
	ReadBatch(context.Context, string, string) (parser.CandidateImportBatch, error)
	Confirm(context.Context, string, string) (parser.CandidateImportBatch, error)
	Run(context.Context, string, string) (parser.CandidateImportBatch, error)
	QueueRoles(context.Context, string, int64) (parser.ClassificationJobSubmission, error)
}

func manualImportHandler(manager *auth.Manager, store ManualImportStore, action string) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		w.Header().Set("Cache-Control", "private, no-store")
		if !user.IsAdmin || r.Method == http.MethodPost && !writeSameOrigin(r) {
			jsonReply(w, 403, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if store == nil {
			jsonReply(w, 503, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
		defer cancel()
		generation, err := store.Generation(ctx)
		if err != nil {
			jsonReply(w, 503, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		value, status, err := handleManualImport(w, r.WithContext(ctx), store, generation, action)
		var large *http.MaxBytesError
		switch {
		case errors.As(err, &large):
			schedulerInputTooLarge(w)
		case errors.Is(err, parser.ErrJobInput):
			jsonReply(w, 400, map[string]string{"error": "Некорректные параметры ручного импорта."})
		case errors.Is(err, parser.ErrManualImportMissing):
			jsonReply(w, 404, map[string]string{"error": "Пакет не найден в текущем поколении базы."})
		case errors.Is(err, parser.ErrManualImportConfirmation):
			jsonReply(w, 409, map[string]string{"error": "Сначала подтвердите актуальный предпросмотр."})
		case errors.Is(err, parser.ErrSettingsGeneration):
			jsonReply(w, 409, map[string]string{"error": "Данные восстановлены. Повторите предпросмотр.", "code": "restored"})
		case errors.Is(err, parser.ErrDetailBusy):
			jsonReply(w, 409, map[string]string{"error": "Обработка уже идёт либо предыдущий запрос требует проверки."})
		case errors.Is(err, parser.ErrCandidateChanged), errors.Is(err, parser.ErrExtractionMissing), errors.Is(err, parser.ErrSnapshotMissing):
			jsonReply(w, 409, map[string]string{"error": "Кандидат или результат обработки изменился. Обновите данные."})
		case err != nil:
			jsonReply(w, 503, map[string]string{"error": "Не удалось обработать пакет ручного импорта."})
		default:
			jsonReply(w, status, value)
		}
	})
}

func decodeManualImportBody(w http.ResponseWriter, r *http.Request, target any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	err := dec.Decode(target)
	if err == nil {
		err = dec.Decode(new(any))
		if err == io.EOF {
			return nil
		}
	}
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return err
	}
	return parser.ErrJobInput
}

func handleManualImport(w http.ResponseWriter, r *http.Request, store ManualImportStore, generation, action string) (any, int, error) {
	ctx := r.Context()
	id := r.PathValue("id")
	if action == "preview" {
		var input parser.ManualImportPreviewInput
		if err := decodeManualImportBody(w, r, &input); err != nil {
			return nil, 0, err
		}
		out, err := store.Preview(ctx, generation, input)
		return out, 200, err
	}
	if action == "roles" {
		number, err := strconv.ParseInt(id, 10, 64)
		if err != nil || number < 1 || number > 9007199254740991 {
			return nil, 0, parser.ErrJobInput
		}
		if err := emptyManualImportBody(w, r); err != nil {
			return nil, 0, err
		}
		out, err := store.QueueRoles(ctx, generation, number)
		return out, 202, err
	}
	if !schedulerCycleUUID.MatchString(id) {
		return nil, 0, parser.ErrJobInput
	}
	switch action {
	case "batch":
		out, err := store.ReadBatch(ctx, generation, id)
		return out, 200, err
	case "confirm":
		var request struct {
			Confirmed bool `json:"confirmed"`
		}
		if err := decodeManualImportBody(w, r, &request); err != nil {
			return nil, 0, err
		}
		if !request.Confirmed {
			return nil, 0, parser.ErrManualImportConfirmation
		}
		out, err := store.Confirm(ctx, generation, id)
		return map[string]any{"batch": out, "execution": "manual_resume"}, 202, err
	default:
		if err := emptyManualImportBody(w, r); err != nil {
			return nil, 0, err
		}
		out, err := store.Run(ctx, generation, id)
		return out, 200, err
	}
}

func emptyManualImportBody(w http.ResponseWriter, r *http.Request) error {
	var body map[string]json.RawMessage
	if err := decodeManualImportBody(w, r, &body); err != nil {
		return err
	}
	if body == nil || len(body) != 0 {
		return parser.ErrJobInput
	}
	return nil
}
