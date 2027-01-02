package yandexlogin

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"time"
)

const AttemptTTL = 10 * time.Minute
const SessionPrefix = "ya."

type Provider interface {
	Authorize(state, verifier string) string
	Subject(ctx context.Context, code, verifier string) (string, error)
}

type Service struct {
	DB       *sql.DB
	Provider Provider
}

func (s *Service) Linked(ctx context.Context, login string) (bool, error) {
	var linked bool
	err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM yandex_login_links WHERE login=?)", login).Scan(&linked)
	return linked, err
}

func (s *Service) Begin(ctx context.Context, state, login, session string) (string, error) {
	verifier := Token()
	now := time.Now()
	if _, err := s.DB.ExecContext(ctx, "DELETE FROM yandex_login_attempts WHERE expires_at<=? LIMIT 100", now.UnixMilli()); err != nil {
		return "", err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO yandex_login_attempts(state_hash,verifier,login,session_hash,expires_at)
		VALUES(?,?,?,?,?)`, digest(state), verifier, login, digest(session), now.Add(AttemptTTL).UnixMilli())
	if err != nil {
		return "", err
	}
	return s.Provider.Authorize(state, verifier), nil
}

func (s *Service) Complete(ctx context.Context, state, code, login, session string, now time.Time, ttl time.Duration) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", ErrLogin
	}
	defer tx.Rollback()
	var verifier, target string
	var bound []byte
	var expires int64
	if err := tx.QueryRowContext(ctx, `SELECT verifier,login,session_hash,expires_at
		FROM yandex_login_attempts WHERE state_hash=? FOR UPDATE`, digest(state)).Scan(&verifier, &target, &bound, &expires); err != nil ||
		expires <= now.UnixMilli() || (target != "" && (target != login || subtle.ConstantTimeCompare(bound, digest(session)) != 1)) {
		return "", ErrLogin
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM yandex_login_attempts WHERE state_hash=?", digest(state)); err != nil || tx.Commit() != nil {
		return "", ErrLogin
	}
	subject, err := s.Provider.Subject(ctx, code, verifier)
	if err != nil || !subjectPattern.MatchString(subject) {
		return "", ErrLogin
	}
	if target != "" {
		_, err := s.DB.ExecContext(ctx, "INSERT INTO yandex_login_links(login,subject) VALUES(?,?)", target, subject)
		return "", err
	}
	token := SessionPrefix + Token()
	if _, err := s.DB.ExecContext(ctx, "DELETE FROM yandex_login_sessions WHERE expires_at<=? LIMIT 100", now.UnixMilli()); err != nil {
		return "", ErrLogin
	}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO yandex_login_sessions(token_hash,login,expires_at)
		SELECT ?,login,? FROM yandex_login_links WHERE subject=?`, digest(token), now.Add(ttl).UnixMilli(), subject)
	if err != nil {
		return "", ErrLogin
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return "", ErrLogin
	}
	return token, nil
}

func (s *Service) Unlink(ctx context.Context, login string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM yandex_login_links WHERE login=?", login)
	return err
}

func (s *Service) Session(ctx context.Context, token string, now time.Time) (string, bool) {
	var login string
	err := s.DB.QueryRowContext(ctx, "SELECT login FROM yandex_login_sessions WHERE token_hash=? AND expires_at>?", digest(token), now.UnixMilli()).Scan(&login)
	return login, err == nil
}

func (s *Service) Revoke(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM yandex_login_sessions WHERE token_hash=?", digest(token))
	return err
}
