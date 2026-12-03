package apifysettings

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"itmap/internal/legacycrypto"
)

const MaxKeys = 5

var ErrRunKeyChanged = fmt.Errorf("ключ сохранённого запуска изменился: %w", ErrChanged)

var ErrKeyInUse = errors.New("ключ привязан к сохранённым запускам Apify")

type RotationKey struct {
	Slot         int    `json:"slot"`
	Name         string `json:"name"`
	RotationDay  int    `json:"rotationDay"`
	KeyMask      string `json:"keyMask"`
	BlockedUntil int64  `json:"blockedUntil"`
	UsageStatus  string `json:"usageStatus,omitempty"`
	hash         string
}

func (k RotationKey) Hash() string { return k.hash }

type RotationInput struct {
	Slot        int    `json:"slot"`
	Name        string `json:"name"`
	RotationDay int    `json:"rotationDay"`
	APIKey      string `json:"apiKey"`
	Revision    int64  `json:"revision"`
}

type RotationView struct {
	PrimaryConfigured   bool          `json:"-"`
	PrimaryBlockedUntil int64         `json:"-"`
	Available           bool          `json:"available"`
	Revision            int64         `json:"revision"`
	Used                int           `json:"used"`
	Keys                []RotationKey `json:"keys"`
	Legacy              []RotationKey `json:"legacy"`
}

func ParseRotationKey(body []byte) (RotationInput, error) {
	var in RotationInput
	fields, err := inputObject(body, "slot", "name", "rotationDay", "apiKey", "revision")
	if err != nil || len(fields["slot"]) == 0 || json.Unmarshal(body, &in) != nil {
		return RotationInput{}, ErrInput
	}
	in.Revision, err = revision(fields["revision"])
	if err != nil || string(fields["slot"]) == "null" {
		return RotationInput{}, ErrInput
	}
	in.Name = strings.TrimSpace(in.Name)
	in.APIKey = strings.TrimSpace(in.APIKey)
	if !validRotation(in) {
		return RotationInput{}, ErrInput
	}
	return in, nil
}

func validRotation(in RotationInput) bool {
	return in.Slot >= 0 && in.Slot <= MaxKeys+1 && in.RotationDay >= 1 && in.RotationDay <= 31 &&
		in.Name != "" && !embeddedKey.MatchString(in.Name) && utf8.RuneCountInString(in.Name) <= 100 &&
		(in.APIKey == "" || in.Slot >= 1 && in.Slot <= MaxKeys && keyPattern.MatchString(in.APIKey))
}

func KeyHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func tableMissing(err error) bool {
	var dbErr *mysql.MySQLError
	return errors.As(err, &dbErr) && dbErr.Number == 1146
}

func legacyKeyCount(s StoredSettings) int {
	count := 0
	if s.FreeEncrypted != "" {
		count++
	}
	if s.StarterEncrypted != "" {
		count++
	}
	return count
}

type rotationReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func rotationKeys(ctx context.Context, q rotationReader) ([]RotationKey, bool, error) {
	keys := []RotationKey{}
	rows, err := q.QueryContext(ctx, "SELECT slot,name,rotation_day,suffix,blocked_until,key_hash FROM apify_rotation_keys ORDER BY slot")
	if tableMissing(err) {
		return keys, false, nil
	}
	if err != nil {
		return nil, false, ErrStorage
	}
	defer rows.Close()
	for rows.Next() {
		var key RotationKey
		if rows.Scan(&key.Slot, &key.Name, &key.RotationDay, &key.KeyMask, &key.BlockedUntil, &key.hash) != nil {
			return nil, false, ErrStorage
		}
		key.KeyMask = "••••" + key.KeyMask
		keys = append(keys, key)
	}
	if rows.Err() != nil {
		return nil, false, ErrStorage
	}
	return keys, true, nil
}

func (r Repository) Rotation(ctx context.Context) (RotationView, error) {
	if r.DB == nil {
		return RotationView{}, ErrStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return RotationView{}, ErrStorage
	}
	defer tx.Rollback()
	s, err := readStored(ctx, tx, false)
	if err != nil {
		return RotationView{}, err
	}
	keys, ok, err := rotationKeys(ctx, tx)
	if err != nil {
		return RotationView{}, err
	}
	view, err := rotationView(ctx, tx, s, keys, ok)
	if err != nil {
		return RotationView{}, ErrStorage
	}
	if view.Available {
		if err := r.populateRotationUsage(ctx, tx, s, &view); err != nil {
			return RotationView{}, ErrStorage
		}
	}
	if tx.Commit() != nil {
		return RotationView{}, ErrStorage
	}
	return view, nil
}

func (r Repository) SaveRotationKey(ctx context.Context, generation string, in RotationInput) (RotationView, error) {
	if !validRotation(in) {
		return RotationView{}, ErrInput
	}
	tx, s, err := r.lock(ctx, generation)
	if err != nil {
		return RotationView{}, err
	}
	defer tx.Rollback()
	if s.Revision != in.Revision {
		return RotationView{}, ErrChanged
	}
	keys, available, err := rotationKeys(ctx, tx)
	if err != nil || !available {
		return RotationView{}, ErrStorage
	}
	if in.Slot == 0 || in.Slot == MaxKeys+1 {
		profile, encrypted, _ := legacyRotation(s, in.Slot)
		if encrypted == "" {
			return RotationView{}, ErrInput
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO apify_rotation_legacy(profile,name,rotation_day,credential_version)
			VALUES(?,?,?,?) ON DUPLICATE KEY UPDATE name=VALUES(name),blocked_until=0,
			rotation_day=VALUES(rotation_day),credential_version=VALUES(credential_version)`,
			profile, in.Name, in.RotationDay, KeyHash(encrypted)); err != nil {
			return RotationView{}, ErrStorage
		}
		return finishRotationWrite(ctx, tx, s, keys, false)
	}
	var previous RotationKey
	for _, key := range keys {
		if key.Slot == in.Slot {
			previous = key
			break
		}
	}
	if previous.Slot == 0 && (in.APIKey == "" || len(keys)+legacyKeyCount(s) >= MaxKeys) {
		return RotationView{}, ErrInput
	}
	newCredential := in.APIKey != "" && KeyHash(in.APIKey) != previous.hash
	if !newCredential {
		if _, err = tx.ExecContext(ctx, "UPDATE apify_rotation_keys SET name=?,blocked_until=IF(rotation_day=?,blocked_until,0),rotation_day=? WHERE slot=?",
			in.Name, in.RotationDay, in.RotationDay, in.Slot); err != nil {
			return RotationView{}, ErrStorage
		}
	} else {
		hash := KeyHash(in.APIKey)
		for _, key := range keys {
			if key.hash == hash {
				return RotationView{}, ErrInput
			}
		}
		codec, e := legacycrypto.New(r.secret, legacycrypto.Apify)
		if e != nil {
			return RotationView{}, ErrStorage
		}
		for _, encrypted := range []string{s.FreeEncrypted, s.StarterEncrypted} {
			if encrypted == "" {
				continue
			}
			token, e := codec.Decrypt(encrypted)
			if e != nil {
				return RotationView{}, ErrDecrypt
			}
			if KeyHash(token) == hash {
				return RotationView{}, ErrInput
			}
		}
		if previous.Slot != 0 {
			var used bool
			if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apify_runs WHERE key_hash=?)", previous.hash).Scan(&used) != nil {
				return RotationView{}, ErrStorage
			}
			if used {
				return RotationView{}, ErrKeyInUse
			}
		}
		encrypted, e := codec.Encrypt(in.APIKey)
		if e != nil {
			return RotationView{}, ErrStorage
		}
		// Вставка и замена разделены, чтобы конфликт хеша не обновил чужой слот.
		if previous.Slot == 0 {
			_, err = tx.ExecContext(ctx, "INSERT INTO apify_rotation_keys(slot,key_hash,encrypted,suffix,name,rotation_day,account_json) VALUES(?,?,?,?,?,?,'')",
				in.Slot, hash, encrypted, in.APIKey[len(in.APIKey)-4:], in.Name, in.RotationDay)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE apify_rotation_keys SET key_hash=?,encrypted=?,suffix=?,name=?,rotation_day=?,blocked_until=0,account_json='' WHERE slot=?",
				hash, encrypted, in.APIKey[len(in.APIKey)-4:], in.Name, in.RotationDay, in.Slot)
		}
		if err != nil {
			return RotationView{}, ErrStorage
		}
	}
	keys, _, err = rotationKeys(ctx, tx)
	if err != nil {
		return RotationView{}, err
	}
	return finishRotationWrite(ctx, tx, s, keys, newCredential)
}

func finishRotationWrite(ctx context.Context, tx *sql.Tx, s StoredSettings, keys []RotationKey, newCredential bool) (RotationView, error) {
	if _, err := tx.ExecContext(ctx, "UPDATE apify_settings SET revision=revision+1,paid_allowed=IF(?,0,paid_allowed) WHERE id=1", newCredential); err != nil {
		return RotationView{}, ErrStorage
	}
	s.Revision++
	view, err := rotationView(ctx, tx, s, keys, true)
	if err != nil || tx.Commit() != nil {
		return RotationView{}, ErrStorage
	}
	return view, nil
}

func legacyRotation(s StoredSettings, slot int) (profile, encrypted, suffix string) {
	if slot == 0 {
		return "free", s.FreeEncrypted, s.FreeSuffix
	}
	return "starter", s.StarterEncrypted, s.StarterSuffix
}

func legacyRotationKey(ctx context.Context, q sqlReader, s StoredSettings, slot int) (RotationKey, error) {
	profile, encrypted, suffix := legacyRotation(s, slot)
	name := "Free"
	if profile == "starter" {
		name = "Starter"
	}
	key := RotationKey{Slot: slot, Name: name, RotationDay: 1, KeyMask: "••••" + suffix}
	var version string
	err := q.QueryRowContext(ctx, "SELECT name,rotation_day,credential_version,blocked_until FROM apify_rotation_legacy WHERE profile=?", profile).
		Scan(&key.Name, &key.RotationDay, &version, &key.BlockedUntil)
	if errors.Is(err, sql.ErrNoRows) || tableMissing(err) {
		return key, nil
	}
	if err != nil {
		return RotationKey{}, ErrStorage
	}
	if version != KeyHash(encrypted) {
		key.BlockedUntil = 0
	}
	return key, nil
}

func rotationView(ctx context.Context, tx *sql.Tx, s StoredSettings, keys []RotationKey, available bool) (RotationView, error) {
	view := RotationView{Available: available, PrimaryConfigured: s.FreeEncrypted != "", Revision: s.Revision,
		Used: len(keys) + legacyKeyCount(s), Keys: keys, Legacy: []RotationKey{}}
	if !available {
		return view, nil
	}
	for _, slot := range []int{0, MaxKeys + 1} {
		_, encrypted, _ := legacyRotation(s, slot)
		if encrypted == "" {
			continue
		}
		key, err := legacyRotationKey(ctx, tx, s, slot)
		if err != nil {
			return RotationView{}, err
		}
		view.Legacy = append(view.Legacy, key)
		if slot == 0 {
			view.PrimaryBlockedUntil = key.BlockedUntil
		}
	}
	return view, nil
}

func (r Repository) resolveKey(ctx context.Context, q sqlReader, s StoredSettings, profile, hash string) (string, error) {
	encrypted := s.FreeEncrypted
	if profile == "starter" {
		encrypted = s.StarterEncrypted
	}
	codec, err := legacycrypto.New(r.secret, legacycrypto.Apify)
	if err != nil {
		return "", ErrDecrypt
	}
	if encrypted != "" {
		token, e := codec.Decrypt(encrypted)
		if e == nil && keyPattern.MatchString(token) && (hash == "" || hash == KeyHash(token)) {
			return token, nil
		}
		if hash == "" {
			return "", ErrDecrypt
		}
	}
	if hash == "" && profile != "free" {
		return "", ErrMissing
	}
	if profile != "free" {
		return "", ErrRunKeyChanged
	}
	if hash == "" {
		err = q.QueryRowContext(ctx, "SELECT encrypted,key_hash FROM apify_rotation_keys ORDER BY slot LIMIT 1").Scan(&encrypted, &hash)
		if tableMissing(err) || errors.Is(err, sql.ErrNoRows) {
			return "", ErrMissing
		}
	} else {
		err = q.QueryRowContext(ctx, "SELECT encrypted FROM apify_rotation_keys WHERE key_hash=?", hash).Scan(&encrypted)
		if tableMissing(err) || errors.Is(err, sql.ErrNoRows) {
			return "", ErrRunKeyChanged
		}
	}
	if err != nil {
		return "", ErrStorage
	}
	token, err := codec.Decrypt(encrypted)
	if err != nil || !keyPattern.MatchString(token) || KeyHash(token) != hash {
		return "", ErrDecrypt
	}
	return token, nil
}

// ResolveRunKey ищет исходный ключ известной операции. При старой ручной
// замене операторское восстановление по-прежнему проверяет владельца аккаунта.
func (r Repository) ResolveRunKey(ctx context.Context, profile, hash string) (string, error) {
	if r.DB == nil || profile != "free" && profile != "starter" {
		return "", ErrInput
	}
	s, err := readStored(ctx, r.DB, false)
	if err != nil {
		return "", err
	}
	token, err := r.resolveKey(ctx, r.DB, s, profile, hash)
	if errors.Is(err, ErrChanged) {
		return r.Resolve(ctx, profile)
	}
	return token, err
}

// BlockRotationKey откладывает только новый запуск. Продолжение сохранённых
// Run ID и чтение их Dataset не зависят от даты.
func (r Repository) BlockRotationKey(ctx context.Context, v OperationVersion, now, periodEnd time.Time) error {
	tx, s, err := r.lock(ctx, v.Generation)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Revision != v.SettingsRevision {
		return ErrChanged
	}
	if v.KeyHash == "" {
		key, err := legacyRotationKey(ctx, tx, s, 0)
		if err != nil {
			return err
		}
		until := rotationRetryAt(now, periodEnd, key.RotationDay)
		_, err = tx.ExecContext(ctx, `INSERT INTO apify_rotation_legacy(profile,name,rotation_day,credential_version,blocked_until)
			VALUES('free',?,?,?,?) ON DUPLICATE KEY UPDATE
			blocked_until=IF(credential_version=VALUES(credential_version),GREATEST(blocked_until,VALUES(blocked_until)),VALUES(blocked_until)),
			credential_version=VALUES(credential_version)`, key.Name, key.RotationDay, KeyHash(s.FreeEncrypted), until.UnixMilli())
		if err != nil || tx.Commit() != nil {
			return ErrStorage
		}
		return nil
	}
	var day int
	if tx.QueryRowContext(ctx, "SELECT rotation_day FROM apify_rotation_keys WHERE key_hash=?", v.KeyHash).Scan(&day) != nil {
		return ErrStorage
	}
	until := rotationRetryAt(now, periodEnd, day)
	if _, err = tx.ExecContext(ctx, "UPDATE apify_rotation_keys SET blocked_until=GREATEST(blocked_until,?) WHERE key_hash=?", until.UnixMilli(), v.KeyHash); err != nil {
		return ErrStorage
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

func rotationRetryAt(now, periodEnd time.Time, day int) time.Time {
	until := nextRotation(now, day)
	if periodEnd.After(now) && periodEnd.Before(until) {
		return periodEnd
	}
	return until
}

func nextRotation(now time.Time, day int) time.Time {
	moscow := time.FixedZone("MSK", 3*60*60)
	now = now.In(moscow)
	year, month, _ := now.Date()
	inMonth := func(year int, month time.Month) time.Time {
		last := time.Date(year, month+1, 0, 0, 0, 0, 0, moscow).Day()
		return time.Date(year, month, min(day, last), 0, 0, 0, 0, moscow)
	}
	next := inMonth(year, month)
	if !next.After(now) {
		next = inMonth(year, month+1)
	}
	return next
}
