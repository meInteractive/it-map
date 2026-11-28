package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"itmap/internal/auth"
	"itmap/internal/parser"
)

type ParserImportReadStore interface {
	ImportDashboard(context.Context) (parser.CandidateImportDashboard, error)
	ImportHistory(context.Context, int64) ([]parser.CandidateImportOperation, error)
}

func parserImportReadHandler(manager *auth.Manager, store ParserImportReadStore, history bool) http.HandlerFunc {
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
		const message = "Не удалось загрузить данные импорта."
		if !history {
			result, err := store.ImportDashboard(ctx)
			if err != nil {
				jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": message})
				return
			}
			jsonReply(w, http.StatusOK, result)
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 || id > 9007199254740991 {
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": "Некорректный ID первичной вакансии."})
			return
		}
		rows, err := store.ImportHistory(ctx, id)
		if err != nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": message})
			return
		}
		jsonReply(w, http.StatusOK, map[string]any{"history": rows})
	})
}
