package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"itmap/internal/auth"
	"itmap/internal/profiles"
)

type relevanceRulesStore interface {
	Generation(context.Context) (string, error)
	RelevanceRules(context.Context) (profiles.RelevanceRules, error)
	SaveRelevanceRules(context.Context, string, profiles.RelevanceRules) (profiles.RelevanceRules, error)
}

func relevanceRulesHandler(manager *auth.Manager, store relevanceRulesStore) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user, ok := sessionFromRequest(manager, r)
		if !ok || !user.IsAdmin {
			jsonReply(w, 403, map[string]string{"error": "Доступно только администратору."})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPut {
			w.Header().Set("Allow", "GET, PUT")
			jsonReply(w, 405, map[string]string{"error": "Метод не поддерживается."})
			return
		}
		unavailable := func() {
			jsonReply(w, 503, map[string]string{"error": "Не удалось загрузить или сохранить формулу релевантности."})
		}
		if store == nil {
			unavailable()
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if r.Method == http.MethodGet {
			rules, err := store.RelevanceRules(ctx)
			if err != nil {
				unavailable()
				return
			}
			jsonReply(w, 200, rules)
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
		body, err := profileInputBody(w, r, 4096)
		if err != nil {
			profileInputError(w, err)
			return
		}
		input, err := profiles.ParseRelevanceRules(body, r.ContentLength)
		if err != nil {
			profileInputError(w, err)
			return
		}
		saved, err := store.SaveRelevanceRules(ctx, generation, input)
		switch {
		case errors.Is(err, profiles.ErrConflict), errors.Is(err, profiles.ErrGeneration):
			jsonReply(w, 409, map[string]string{"error": "Формула изменилась. Обновите настройки и повторите сохранение."})
		case err != nil:
			unavailable()
		default:
			jsonReply(w, 200, saved)
		}
	})
}
