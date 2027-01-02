package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/profiles"
)

type vacancyDirectionStore interface {
	VacancyDirection(context.Context, string) (string, error)
	SaveVacancyDirection(context.Context, string, string) error
}

func vacancyDirectionHandler(manager *auth.Manager, store vacancyDirectionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			jsonReply(w, http.StatusUnauthorized, map[string]string{"error": "Требуется авторизация."})
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodPut {
			w.Header().Set("Allow", "GET, PUT")
			jsonReply(w, http.StatusMethodNotAllowed, map[string]string{"error": "Метод не поддерживается."})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		unavailable := func() {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось загрузить или сохранить направление вакансий."})
		}
		if store == nil {
			unavailable()
			return
		}
		if r.Method == http.MethodGet {
			direction, err := store.VacancyDirection(ctx, user.Name)
			if err != nil {
				unavailable()
				return
			}
			jsonReply(w, http.StatusOK, map[string]string{"direction": direction})
			return
		}
		if !writeSameOrigin(r) {
			jsonReply(w, http.StatusForbidden, map[string]string{"error": "Недопустимый источник запроса."})
			return
		}
		body, err := profileInputBody(w, r, 1024)
		if err != nil {
			profileInputError(w, err)
			return
		}
		var fields map[string]json.RawMessage
		var direction string
		if json.Unmarshal(body, &fields) != nil || len(fields) != 1 ||
			json.Unmarshal(fields["direction"], &direction) != nil || !profiles.ValidVacancyDirection(direction) {
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": "Выберите IT Manager или Журналист."})
			return
		}
		if err := store.SaveVacancyDirection(ctx, user.Name, direction); err != nil {
			unavailable()
			return
		}
		jsonReply(w, http.StatusOK, map[string]string{"direction": direction})
	}
}
