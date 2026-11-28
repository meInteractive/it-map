package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
)

type ClassificationDashboardReader interface {
	ReadClassificationDashboard(context.Context) (parser.ClassificationDashboard, error)
	ReadClassificationBatch(context.Context, string) (parser.ClassificationBatch, error)
}

func classificationDashboardHandler(manager *auth.Manager, store ClassificationDashboardReader, batch bool) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		w.Header().Set("Cache-Control", "private, no-store")
		if !user.IsAdmin {
			jsonReply(w, http.StatusForbidden, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if store == nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		failure := map[string]string{"error": "Не удалось загрузить данные классификации."}
		if !batch {
			dashboard, err := store.ReadClassificationDashboard(ctx)
			if err != nil {
				jsonReply(w, http.StatusServiceUnavailable, failure)
				return
			}
			jsonReply(w, http.StatusOK, dashboard)
			return
		}
		id := r.PathValue("id")
		if !schedulerCycleUUID.MatchString(id) {
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": "Некорректный ID пакета."})
			return
		}
		job, err := store.ReadClassificationBatch(ctx, id)
		switch {
		case errors.Is(err, parser.ErrClassificationJobMissing):
			jsonReply(w, http.StatusNotFound, map[string]string{"error": "Пакет не найден в текущем поколении базы."})
		case err != nil:
			jsonReply(w, http.StatusServiceUnavailable, failure)
		default:
			jsonReply(w, http.StatusOK, job)
		}
	})
}
