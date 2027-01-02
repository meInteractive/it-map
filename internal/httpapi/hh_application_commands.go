package httpapi

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"itmap/internal/auth"
	"itmap/internal/hhapplication"
	"itmap/internal/profiles"
)

func hhApplicationCommandHandler(manager *auth.Manager, db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		fail := func(status int, message string) {
			jsonReply(w, status, map[string]string{"error": message})
		}
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			fail(401, "Требуется авторизация.")
			return
		}
		if !writeSameOrigin(r) {
			fail(403, "Недопустимый источник запроса.")
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || id < 1 || id > 9007199254740991 || mediaErr != nil || mediaType != "application/json" {
			fail(400, "Некорректная команда отклика.")
			return
		}
		var input struct {
			ResumeID  *int   `json:"resumeId"`
			Confirmed bool   `json:"confirmed"`
			RetryID   string `json:"retryCommandId"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.Confirmed {
			fail(400, "Подтвердите конкретный отклик.")
			return
		}
		if input.RetryID != "" && !hhTraceCommandID.MatchString(input.RetryID) {
			fail(400, "Некорректная команда повтора.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		slot := 1
		if input.ResumeID != nil {
			slot = *input.ResumeID
		}
		command, err := (hhapplication.Repository{DB: db}).PrepareForResume(ctx, user.Name, id, input.RetryID, slot)
		switch {
		case errors.Is(err, profiles.ErrResumeSelection):
			fail(400, "Выберите своё резюме.")
		case errors.Is(err, hhapplication.ErrVacancy):
			slog.InfoContext(ctx, "hh application prepare", "vacancy_id", id, "result", "vacancy_unavailable")
			fail(404, "Доступная вакансия HH не найдена.")
		case err != nil:
			slog.WarnContext(ctx, "hh application prepare", "vacancy_id", id, "result", "storage_error")
			fail(503, "Не удалось сохранить команду отклика.")
		default:
			jsonReply(w, 200, command)
		}
	}
}

func hhApplicationActionHandler(manager *auth.Manager, db *sql.DB, recordResult bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		fail := func(status int, message string) {
			jsonReply(w, status, map[string]string{"error": message})
		}
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			fail(401, "Требуется авторизация.")
			return
		}
		if !writeSameOrigin(r) {
			fail(403, "Недопустимый источник запроса.")
			return
		}
		id := r.PathValue("commandID")
		hhID := r.URL.Query().Get("hhVacancyId")
		remoteID, remoteErr := strconv.ParseUint(hhID, 10, 64)
		if remoteErr != nil || len(hhID) > 12 || remoteID == 0 || strconv.FormatUint(remoteID, 10) != hhID {
			fail(400, "Некорректная вакансия HH.")
			return
		}
		if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
			fail(400, "Некорректная команда отклика.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		repo := hhapplication.Repository{DB: db}
		var err error
		if recordResult {
			result := r.URL.Query().Get("result")
			if result != "clicked" && result != "blocked" && result != "vacancy_unavailable" {
				fail(400, "Некорректный результат действия на HH.")
				return
			}
			err = repo.RecordBrowserResult(ctx, user.Name, id, hhID, result)
		} else {
			err = repo.Claim(ctx, user.Name, id, hhID)
		}
		switch {
		case errors.Is(err, hhapplication.ErrClaimUnavailable):
			fail(409, "Команда уже использована или недоступна. Проверьте состояние отклика.")
		case err != nil:
			fail(503, "Не удалось начать отклик.")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}
