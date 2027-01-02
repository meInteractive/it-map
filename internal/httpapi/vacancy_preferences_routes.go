package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"itmap/internal/auth"
	"itmap/internal/profiles"
)

type vacancyPreferenceStore interface {
	Generation(context.Context) (string, error)
	VacancyPreferences(context.Context, string) (profiles.VacancyPreferences, error)
	SaveVacancyPreferences(context.Context, string, string, profiles.VacancyPreferenceInput) (profiles.VacancyPreferences, error)
	RecentVacancyHistory(context.Context, string, int64) (profiles.VacancyHistory, error)
}

func vacancyPreferencesHandler(manager *auth.Manager, store vacancyPreferenceStore, history bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user, ok := sessionFromRequest(manager, r)
		if !ok {
			jsonReply(w, 401, map[string]string{"error": "Требуется авторизация."})
			return
		}
		if r.Method != http.MethodGet && (history || r.Method != http.MethodPut) {
			if history {
				w.Header().Set("Allow", "GET")
			} else {
				w.Header().Set("Allow", "GET, PUT")
			}
			jsonReply(w, 405, map[string]string{"error": "Метод не поддерживается."})
			return
		}
		unavailable := func() {
			jsonReply(w, 503, map[string]string{"error": "Не удалось загрузить или сохранить настройки релевантности."})
		}
		if store == nil {
			unavailable()
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if history {
			var exclude int64
			if raw := r.URL.Query().Get("vacancyId"); raw != "" {
				var err error
				exclude, err = strconv.ParseInt(raw, 10, 64)
				if err != nil || exclude < 1 || exclude > profiles.MaxSafeRevision {
					jsonReply(w, 400, map[string]string{"error": "Некорректная вакансия."})
					return
				}
			}
			result, err := store.RecentVacancyHistory(ctx, user.Name, exclude)
			if err != nil {
				unavailable()
				return
			}
			jsonReply(w, 200, result)
			return
		}
		if r.Method == http.MethodGet {
			result, err := store.VacancyPreferences(ctx, user.Name)
			if err != nil {
				unavailable()
				return
			}
			jsonReply(w, 200, result)
			return
		}
		if !writeSameOrigin(r) {
			jsonReply(w, 403, map[string]string{"error": "Недопустимый источник запроса."})
			return
		}
		generation, err := store.Generation(ctx)
		if err != nil {
			unavailable()
			return
		}
		body, err := profileInputBody(w, r, 128<<10)
		if err != nil {
			profileInputError(w, err)
			return
		}
		input, err := profiles.ParseVacancyPreferenceInput(body)
		if err != nil {
			profileInputError(w, err)
			return
		}
		saved, err := store.SaveVacancyPreferences(ctx, user.Name, generation, input)
		switch {
		case errors.Is(err, profiles.ErrConflict), errors.Is(err, profiles.ErrGeneration):
			jsonReply(w, 409, map[string]string{"error": "Пожелания изменились. Скопируйте свой текст и обновите страницу."})
		case err != nil:
			unavailable()
		default:
			jsonReply(w, 200, saved)
		}
	}
}
