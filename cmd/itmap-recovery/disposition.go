package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"itmap/internal/storage"
)

func disposition(ctx context.Context, args []string, getenv func(string) string, out io.Writer) int {
	if getenv("ITMAP_RECOVERY_APPLY") != "1" || getenv("ITMAP_RECOVERY_QUIESCED") != "1" {
		fmt.Fprintln(out, "recovery_apply_not_enabled")
		return 2
	}
	cfg := storage.Settings{Host: getenv("DB_HOST"), Port: getenv("DB_PORT"), Database: getenv("DB_NAME"), User: getenv("DB_USER")}
	db, err := storage.Open(ctx, cfg, getenv("DB_PASSWORD"))
	if err == nil {
		defer db.Close()
		var generation string
		generation, err = (apifysettings.Repository{DB: db}).Generation(ctx)
		if err == nil {
			err = apifyruns.RecordRecoveryDisposition(ctx, db, generation, args[1], args[0], args[2])
		}
	}
	switch {
	case err == nil:
		fmt.Fprintln(out, "recovery_disposition_recorded")
		return 0
	case errors.Is(err, apifyruns.ErrRecoveryCommitUnknown):
		fmt.Fprintln(out, "recovery_disposition_commit_unknown")
	case errors.Is(err, apifyruns.ErrRecoveryDisposition):
		fmt.Fprintln(out, "recovery_disposition_not_applicable")
	default:
		fmt.Fprintln(out, "recovery_disposition_unavailable")
	}
	return 1
}
