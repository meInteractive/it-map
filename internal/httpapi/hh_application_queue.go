package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"itmap/internal/auth"
	"itmap/internal/coverletters"
	"itmap/internal/hhapplication"
	"itmap/internal/profiles"
)

func hhApplicationQueueHandler(manager *auth.Manager, db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		fail := func(status int, message string) {
			jsonReply(w, status, map[string]string{"error": message})
		}
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			fail(http.StatusUnauthorized, "Требуется авторизация.")
			return
		}
		if !writeSameOrigin(r) {
			fail(http.StatusForbidden, "Недопустимый источник запроса.")
			return
		}

		vacancy, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		media, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || vacancy < 1 || vacancy > 9007199254740991 || mediaErr != nil || media != "application/json" {
			fail(http.StatusBadRequest, "Некорректное задание очереди HH.")
			return
		}
		var input struct {
			Confirmed      bool   `json:"confirmed"`
			ResumeID       int    `json:"resumeId"`
			LetterMarkdown string `json:"letterMarkdown"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12*coverletters.MaxBody+1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.Confirmed ||
			input.ResumeID < 1 || input.ResumeID > 3 || strings.TrimSpace(input.LetterMarkdown) == "" ||
			utf8.RuneCountInString(input.LetterMarkdown) > coverletters.MaxBody {
			fail(http.StatusBadRequest, "Подтвердите конкретное резюме и готовое письмо.")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		item, err := (hhapplication.Repository{DB: db}).Enqueue(ctx, user.Name, vacancy, input.ResumeID, input.LetterMarkdown)
		switch {
		case errors.Is(err, hhapplication.ErrVacancy):
			fail(http.StatusNotFound, "Доступная вакансия HH не найдена.")
		case errors.Is(err, hhapplication.ErrLetterChanged), errors.Is(err, profiles.ErrResumeSelection):
			fail(http.StatusConflict, "Письмо или резюме изменилось. Обновите карточку и подтвердите заново.")
		case err != nil:
			fail(http.StatusServiceUnavailable, "Не удалось сохранить отклик в очереди HH.")
		default:
			jsonReply(w, http.StatusOK, item)
		}
	}
}

func hhApplicationQueueScheduleHandler(manager *auth.Manager, db *sql.DB) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			jsonReply(w, http.StatusUnauthorized, map[string]string{"error": "Требуется авторизация."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		schedule, err := (hhapplication.Repository{DB: db}).QueueSchedule(ctx, user.Name, time.Now())
		if err != nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить план отправки HH."})
			return
		}
		jsonReply(w, http.StatusOK, schedule)
	})
}
