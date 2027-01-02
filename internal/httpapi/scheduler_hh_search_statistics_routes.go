package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"itmap/internal/auth"
)

type SchedulerHHSearchStatisticsReader interface {
	ReadHHSearchStatistics(context.Context, int) (json.RawMessage, error)
}

func SchedulerHHSearchStatisticsHandler(manager *auth.Manager, reader SchedulerHHSearchStatisticsReader) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		if !user.IsAdmin {
			jsonReply(w, http.StatusForbidden, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if r.Method != http.MethodGet {
			if !writeSameOrigin(r) {
				jsonReply(w, http.StatusForbidden, map[string]string{"error": "Недопустимый источник запроса."})
				return
			}
			w.Header().Set("Allow", http.MethodGet)
			jsonReply(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
			return
		}
		values := r.URL.Query()
		days, err := strconv.Atoi(values.Get("days"))
		if err != nil || len(values) != 1 || len(values["days"]) != 1 || days != 1 && days != 7 && days != 30 {
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": "Выберите период в 1, 7 или 30 дней."})
			return
		}
		if reader == nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Хранилище не подключено."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		body, err := reader.ReadHHSearchStatistics(ctx, days)
		if err != nil {
			jsonReply(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось получить статистику поиска HH."})
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		jsonReply(w, http.StatusOK, body)
	})
}
