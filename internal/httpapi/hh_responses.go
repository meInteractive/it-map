package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
	"itmap/internal/profiles"
)

func hhResponseHandler(manager *auth.Manager, db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		fail := func(code int, message string) { jsonReply(w, code, map[string]string{"error": message}) }
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			fail(401, "Требуется вход.")
			return
		}
		if !writeSameOrigin(r) {
			fail(403, "Недопустимый источник запроса.")
			return
		}
		var input parser.HHResponse
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		dec.DisallowUnknownFields()
		if media != "application/json" || dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			fail(400, "Некорректный отклик HH.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		result, err := parser.ImportHHResponse(ctx, db, user.Name, user.IsAdmin, input)
		switch {
		case errors.Is(err, parser.ErrJobInput), errors.Is(err, profiles.ErrResumeSelection):
			fail(400, "Проверьте резюме и данные отклика.")
		case errors.Is(err, parser.ErrImportIdentityConflict):
			fail(409, "Неоднозначное соответствие вакансии или работодателя.")
		case err != nil:
			fail(503, "Не удалось сохранить отклик или запустить обработку вакансии.")
		default:
			jsonReply(w, 200, map[string]string{"result": result})
		}
	}
}
