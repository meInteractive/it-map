package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"itmap/internal/auth"
	"itmap/internal/roles"
)

type RoleWriter interface {
	Create(context.Context, roles.Patch) (roles.Catalog, error)
	Update(context.Context, int64, roles.Patch) (roles.Catalog, error)
	Delete(context.Context, int64) (roles.Catalog, error)
}

var roleWritePath = regexp.MustCompile(`^/api/vacancy-roles/([0-9]+)$`)
var errRoleBody = &roles.RoleInputError{Message: "Некорректные данные роли."}

func readRolePatch(w http.ResponseWriter, r *http.Request) (roles.Patch, error) {
	var fields map[string]json.RawMessage
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	if err := decoder.Decode(&fields); err != nil {
		return roles.Patch{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF || fields == nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return roles.Patch{}, err
		}
		return roles.Patch{}, errRoleBody
	}
	var patch roles.Patch
	for key, value := range fields {
		switch key {
		case "name":
			if json.Unmarshal(value, &patch.Name) != nil || patch.Name == nil {
				return roles.Patch{}, errRoleBody
			}
		case "parentId":
			patch.ParentSet = true
			if string(value) != `""` && json.Unmarshal(value, &patch.ParentID) != nil {
				return roles.Patch{}, errRoleBody
			}
		case "sortOrder":
			if r.Method == http.MethodPost || json.Unmarshal(value, &patch.SortOrder) != nil || patch.SortOrder == nil {
				return roles.Patch{}, errRoleBody
			}
		default:
			return roles.Patch{}, errRoleBody
		}
	}
	return patch, nil
}

func vacancyRoleWriteHandler(manager *auth.Manager, writer RoleWriter) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		user, _ := sessionFromRequest(manager, r)
		if !user.IsAdmin || !writeSameOrigin(r) {
			jsonReply(w, http.StatusForbidden, map[string]string{"error": "Доступно только администратору."})
			return
		}
		var id int64
		if r.Method == http.MethodPost {
			if r.URL.EscapedPath() != "/api/vacancy-roles" {
				http.NotFound(w, r)
				return
			}
		} else {
			match := roleWritePath.FindStringSubmatch(r.URL.EscapedPath())
			if match != nil {
				id, _ = strconv.ParseInt(match[1], 10, 64)
			}
			if id < 1 || id > roles.MaxRoleID {
				jsonReply(w, http.StatusNotFound, map[string]string{"error": "Роль не найдена."})
				return
			}
		}
		if writer == nil {
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Хранилище ролей пока не подключено."})
			return
		}
		var patch roles.Patch
		if r.Method != http.MethodDelete {
			var err error
			patch, err = readRolePatch(w, r)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					jsonReply(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Запрос слишком большой."})
				} else {
					jsonReply(w, http.StatusBadRequest, map[string]string{"error": errRoleBody.Message})
				}
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		var catalog roles.Catalog
		var err error
		status := http.StatusOK
		switch r.Method {
		case http.MethodPost:
			catalog, err = writer.Create(ctx, patch)
			status = http.StatusCreated
		case http.MethodPut:
			catalog, err = writer.Update(ctx, id, patch)
		case http.MethodDelete:
			catalog, err = writer.Delete(ctx, id)
		}
		var invalid *roles.RoleInputError
		switch {
		case errors.Is(err, roles.ErrRoleMissing):
			jsonReply(w, http.StatusNotFound, map[string]string{"error": "Роль не найдена."})
		case errors.As(err, &invalid):
			jsonReply(w, http.StatusBadRequest, map[string]string{"error": invalid.Message})
		case err != nil:
			jsonReply(w, http.StatusServiceUnavailable, map[string]string{"error": "Не удалось сохранить справочник ролей."})
		default:
			jsonReply(w, status, catalog)
		}
	})
}
