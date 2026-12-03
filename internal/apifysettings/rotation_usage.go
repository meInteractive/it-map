package apifysettings

import (
	"context"
	"database/sql"

	"itmap/internal/legacycrypto"
)

// Match credentials to the reservation ledger within the current database generation.
// The profile and credential hash stay server-side.
func (r Repository) populateRotationUsage(ctx context.Context, tx *sql.Tx, s StoredSettings, view *RotationView) error {
	rows, err := tx.QueryContext(ctx, `SELECT profile,key_hash,state FROM apify_runs
		WHERE generation=(SELECT generation FROM app_runtime_generation WHERE id=1)
		AND (state IN ('starting','running','uncertain') OR id=(
			SELECT id FROM apify_runs
			WHERE generation=(SELECT generation FROM app_runtime_generation WHERE id=1)
			ORDER BY created_at DESC,id DESC LIMIT 1))
		ORDER BY created_at DESC,id DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()

	type credential struct{ profile, hash string }
	entries := make(map[credential]*RotationKey, len(view.Keys)+len(view.Legacy))
	for i := range view.Keys {
		key := &view.Keys[i]
		entries[credential{"free", key.hash}] = key
	}
	if len(view.Legacy) > 0 {
		codec, err := legacycrypto.New(r.secret, legacycrypto.Apify)
		if err != nil {
			return err
		}
		for i := range view.Legacy {
			key := &view.Legacy[i]
			profile, encrypted, _ := legacyRotation(s, key.Slot)
			token, err := codec.Decrypt(encrypted)
			if err == nil && keyPattern.MatchString(token) {
				entries[credential{profile, KeyHash(token)}] = key
			}
		}
	}
	for i := 0; rows.Next(); i++ {
		var key credential
		var state string
		if err := rows.Scan(&key.profile, &key.hash, &state); err != nil {
			return err
		}
		entry := entries[key]
		if entry == nil || entry.UsageStatus == "active" {
			continue
		}
		switch state {
		case "starting", "running":
			entry.UsageStatus = "active"
		case "uncertain":
			entry.UsageStatus = "uncertain"
		default:
			if i == 0 {
				entry.UsageStatus = "last"
			}
		}
	}
	return rows.Err()
}
