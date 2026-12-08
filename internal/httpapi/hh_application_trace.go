package httpapi

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"itmap/internal/auth"
)

var hhTraceCommandID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var hhTraceVersion = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,5}){1,3}$`)

var hhTraceStages = map[string]bool{
	"prepared": true, "already_reserved": true, "handoff_sent": true, "handoff_no_ack": true,
	"handoff_runtime_unavailable": true, "handoff_open_failed": true, "worker_received": true,
	"worker_tab_create_failed": true, "worker_draft_store_failed": true, "worker_tab_navigate_failed": true,
	"bridge_received": true, "tab_opened": true, "tab_open_failed": true, "hh_script_ready": true,
	"profile_unverified": true, "login_required": true, "vacancy_unavailable": true, "challenge": true, "button_missing": true,
	"already_delivered": true, "ready_to_click": true, "claim_accepted": true, "claim_denied": true,
	"clicked": true, "action_blocked": true, "resume_delivered": true, "letter_opener_clicked": true,
	"application_letter_dialog": true, "application_letter_submit_clicked": true,
	"letter_filled": true, "letter_send_clicked": true, "letter_timeout": true, "letter_stopped": true,
}

func hhApplicationTraceHandler(manager *auth.Manager, db *sql.DB) http.HandlerFunc {
	return RequireSession(manager, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user, ok := sessionFromRequest(manager, r)
		if !ok || !writeSameOrigin(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		id := r.PathValue("commandID")
		stage, version, mode := r.URL.Query().Get("stage"), r.URL.Query().Get("version"), r.URL.Query().Get("mode")
		if !hhTraceCommandID.MatchString(id) || !hhTraceStages[stage] ||
			(version != "" && !hhTraceVersion.MatchString(version)) ||
			(mode != "" && mode != "with_letter" && mode != "without_letter") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if db == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var vacancy string
		if err := db.QueryRowContext(ctx, "SELECT hh_vacancy_id FROM hh_application_commands WHERE id=? AND user_name=?", id, user.Name).Scan(&vacancy); err != nil {
			if err == sql.ErrNoRows {
				w.WriteHeader(http.StatusNotFound)
			} else {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			return
		}
		slog.InfoContext(ctx, "hh application trace", "command_id", id, "hh_vacancy_id", vacancy,
			"stage", stage, "extension_version", version, "mode", mode)
		w.WriteHeader(http.StatusNoContent)
	})
}
