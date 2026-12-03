package telegramlogin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

var (
	ErrCode      = errors.New("invalid or expired verification code")
	ErrPhone     = errors.New("phone already linked")
	phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	codePattern  = regexp.MustCompile(`^[0-9]{6}$`)
)

const codeTTL = 5 * time.Minute

type Service struct {
	db               *sql.DB
	gateway          Gateway
	key              []byte
	cipher           cipher.AEAD
	budget           int
	directoryEnabled bool
}

func New(db *sql.DB, gateway Gateway, secret string, budget int) (*Service, error) {
	key, err := hex.DecodeString(secret)
	if err != nil || len(key) != 32 || db == nil || gateway == nil || budget <= 0 {
		return nil, errors.New("invalid Telegram login configuration")
	}
	derivation := hmac.New(sha256.New, key)
	derivation.Write([]byte("itmap telegram phone encryption"))
	block, err := aes.NewCipher(derivation.Sum(nil))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, gateway: gateway, key: key, cipher: aead, budget: budget}, nil
}

// UseDirectory runs before HTTP startup, once the account registry is initialized.
func (s *Service) UseDirectory() { s.directoryEnabled = true }

func (s *Service) PhoneKey(phone string) []byte {
	phone = NormalizePhone(phone)
	if phone == "" {
		return nil
	}
	return s.hash("phone", phone)
}

func (s *Service) PendingMask(ctx context.Context, login string) (string, error) {
	if !s.directoryEnabled {
		return "", nil
	}
	var suffix sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT pending_phone_suffix FROM auth_users WHERE login=? AND active=TRUE", login).Scan(&suffix)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if suffix.Valid {
		return "•••• " + suffix.String, nil
	}
	return "", nil
}

func (s *Service) checkDirectoryLink(ctx context.Context, tx *sql.Tx, login string, key []byte, bind bool) error {
	if !s.directoryEnabled {
		return nil
	}
	var pending []byte
	err := tx.QueryRowContext(ctx, "SELECT pending_phone_key FROM auth_users WHERE login=? AND active=TRUE FOR UPDATE", login).Scan(&pending)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCode
	}
	if err != nil {
		return err
	}
	if bind && len(pending) > 0 && !hmac.Equal(key, pending) {
		return ErrCode
	}
	if bind {
		var reserved bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_users WHERE active=TRUE AND pending_phone_key=? AND login<>?)", key, login).Scan(&reserved)
		if err != nil {
			return err
		}
		if reserved {
			return ErrCode
		}
	}
	return nil
}

func NormalizePhone(value string) string {
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(value))
	if !phonePattern.MatchString(value) {
		return ""
	}
	return value
}

func Token() string {
	return base64.RawURLEncoding.EncodeToString(random())
}

func random() []byte {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		panic("cannot generate Telegram login token")
	}
	return value
}

func (s *Service) hash(domain, value string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(domain + "\x00" + value))
	return mac.Sum(nil)
}

func (s *Service) lock(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var id int
	if err = tx.QueryRowContext(ctx, "SELECT id FROM telegram_login_lock WHERE id=1 FOR UPDATE").Scan(&id); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

type link struct {
	login, suffix           string
	key, encrypted, version []byte
}

func (s *Service) Mask(ctx context.Context, login string) (string, error) {
	var suffix string
	err := s.db.QueryRowContext(ctx, "SELECT phone_suffix FROM telegram_login_links WHERE login=?", login).Scan(&suffix)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return "•••• " + suffix, nil
}

func (s *Service) target(ctx context.Context, tx *sql.Tx, login, phone string, bind bool) (link, error) {
	if bind {
		key := s.hash("phone", phone)
		var owner string
		err := tx.QueryRowContext(ctx, "SELECT login FROM telegram_login_links WHERE phone_key=?", key).Scan(&owner)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return link{}, err
		}
		if owner != "" && owner != login {
			return link{}, ErrPhone
		}

		nonce := random()[:s.cipher.NonceSize()]
		encrypted := s.cipher.Seal(nonce, nonce, []byte(phone), key)
		var version []byte
		err = tx.QueryRowContext(ctx, "SELECT version FROM telegram_login_links WHERE login=?", login).Scan(&version)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return link{}, err
		}
		return link{login: login, suffix: phone[len(phone)-4:], key: key, encrypted: encrypted, version: version}, nil
	}
	query, value := "SELECT login,phone_suffix,phone_key,phone_cipher,version FROM telegram_login_links WHERE login=?", any(login)
	if phone != "" {
		query, value = "SELECT login,phone_suffix,phone_key,phone_cipher,version FROM telegram_login_links WHERE phone_key=?", s.hash("phone", phone)
	}
	var target link
	err := tx.QueryRowContext(ctx, query, value).Scan(&target.login, &target.suffix, &target.key, &target.encrypted, &target.version)
	return target, err
}

// Begin reserves a send before contacting Gateway. A timeout is counted against
// the budget because Gateway may have accepted the send before disconnecting.
func (s *Service) Begin(ctx context.Context, login, phone, browser, peer string, bind bool) (string, error) {
	id := Token()
	if bind && !phonePattern.MatchString(phone) {
		return id, ErrCode
	}
	now := time.Now()
	tx, err := s.lock(ctx)
	if err != nil {
		return id, err
	}
	defer tx.Rollback()
	target, err := s.target(ctx, tx, login, phone, bind)
	if errors.Is(err, sql.ErrNoRows) {
		return id, nil
	}
	if err != nil {
		return id, err
	}
	if err = s.checkDirectoryLink(ctx, tx, target.login, target.key, bind); err != nil {
		if !bind && errors.Is(err, ErrCode) {
			return id, nil
		}
		return id, err
	}
	purpose := "login"
	if bind {
		purpose = "bind"
	}
	browserKey, peerKey := s.hash("browser", browser), s.hash("peer", peer)
	if _, err = tx.ExecContext(ctx, "DELETE FROM telegram_login_attempts WHERE created_at<=?", now.Add(-24*time.Hour).Unix()); err != nil {
		return id, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM telegram_login_sessions WHERE expires_at<=?", now.Unix()); err != nil {
		return id, err
	}
	var daily, recentPhone, recentPeer, recentUser, cooldown int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*),
		COALESCE(SUM(phone_key=? AND created_at>?),0),
		COALESCE(SUM(peer=? AND created_at>?),0),
		COALESCE(SUM(login=? AND created_at>?),0),
		COALESCE(SUM((phone_key=? OR login=?) AND created_at>?),0)
		FROM telegram_login_attempts WHERE reserved=TRUE`,
		target.key, now.Add(-15*time.Minute).Unix(), peerKey, now.Add(-15*time.Minute).Unix(),
		target.login, now.Add(-15*time.Minute).Unix(), target.key, target.login, now.Add(-time.Minute).Unix()).
		Scan(&daily, &recentPhone, &recentPeer, &recentUser, &cooldown)
	if err != nil {
		return id, err
	}
	if daily >= s.budget || recentPhone >= 3 || recentPeer >= 10 || recentUser >= 3 || cooldown > 0 {
		return id, nil
	}

	digest := s.hash("attempt", id)
	if _, err = tx.ExecContext(ctx, `UPDATE telegram_login_attempts SET superseded=TRUE
		WHERE purpose=? AND login=? AND browser=? AND spent=FALSE AND expires_at>?`, purpose, target.login, browserKey, now.Unix()); err != nil {
		return id, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO telegram_login_attempts
		(id,browser,peer,phone_key,phone_cipher,phone_suffix,login,binding,purpose,created_at,expires_at,reserved)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,TRUE)`, digest, browserKey, peerKey, target.key,
		target.encrypted, target.suffix, target.login, target.version, purpose, now.Unix(), now.Add(codeTTL).Unix()); err != nil {
		return id, err
	}
	if err = tx.Commit(); err != nil {
		return id, err
	}

	go s.deliver(digest, target)
	return id, nil
}

func (s *Service) deliver(id []byte, target link) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	size := s.cipher.NonceSize()
	if len(target.encrypted) < size+s.cipher.Overhead() {
		return
	}
	plain, err := s.cipher.Open(nil, target.encrypted[:size], target.encrypted[size:], target.key)
	if err != nil {
		return
	}
	requestID, err := s.gateway.Send(ctx, string(plain))
	clear(plain)
	if err != nil {
		return
	}
	// The reservation is never sent twice, including after process restart.
	_, _ = s.db.ExecContext(ctx, `UPDATE telegram_login_attempts SET request_id=? WHERE id=? AND superseded=FALSE`, requestID, id)
}

type attempt struct {
	link
	requestID string
}

func (s *Service) Verify(ctx context.Context, id, browser, code, login string, bind bool, ttl time.Duration) (string, error) {
	if !codePattern.MatchString(code) {
		return "", ErrCode
	}
	digest, browserKey := s.hash("attempt", id), s.hash("browser", browser)
	purpose := "login"
	if bind {
		purpose = "bind"
	}
	tx, err := s.lock(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var a attempt
	var requestID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT login,phone_key,phone_cipher,phone_suffix,binding,request_id
		FROM telegram_login_attempts WHERE id=? AND browser=? AND purpose=?
		AND expires_at>? AND tries<5 AND superseded=FALSE AND spent=FALSE`, digest, browserKey, purpose, time.Now().Unix()).
		Scan(&a.login, &a.key, &a.encrypted, &a.suffix, &a.version, &requestID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!requestID.Valid || bind && a.login != login)) {
		return "", ErrCode
	}
	if err != nil {
		return "", err
	}
	a.requestID = requestID.String
	if _, err = tx.ExecContext(ctx, "UPDATE telegram_login_attempts SET tries=tries+1 WHERE id=?", digest); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	ok, err := s.gateway.Verify(ctx, a.requestID, code)
	if err != nil || !ok {
		return "", ErrCode
	}
	return s.finish(ctx, digest, a, bind, ttl)
}

func (s *Service) finish(ctx context.Context, digest []byte, a attempt, bind bool, ttl time.Duration) (string, error) {
	tx, err := s.lock(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := time.Now()
	result, err := tx.ExecContext(ctx, `UPDATE telegram_login_attempts SET spent=TRUE,phone_cipher=NULL,request_id=NULL
		WHERE id=? AND expires_at>? AND superseded=FALSE AND spent=FALSE`, digest, now.Unix())
	if err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return "", ErrCode
	}

	var current []byte
	err = tx.QueryRowContext(ctx, "SELECT version FROM telegram_login_links WHERE login=?", a.login).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if !hmac.Equal(a.version, current) || !bind && len(current) == 0 {
		return "", ErrCode
	}

	if err = s.checkDirectoryLink(ctx, tx, a.login, a.key, bind); err != nil {
		return "", err
	}
	var token string
	if bind {
		var owner string
		err = tx.QueryRowContext(ctx, "SELECT login FROM telegram_login_links WHERE phone_key=?", a.key).Scan(&owner)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if owner != "" && owner != a.login {
			return "", ErrPhone
		}
		if err = RevokeLinkTx(ctx, tx, a.login); err != nil {
			return "", err
		}
		if s.directoryEnabled {
			if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET pending_phone_key=NULL,pending_phone_suffix=NULL WHERE login=?", a.login); err != nil {
				return "", err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO telegram_login_links (login,phone_key,phone_cipher,phone_suffix,version,consent_at)
			VALUES (?,?,?,?,?,?)`, a.login, a.key, a.encrypted, a.suffix, random(), now.Unix())
	} else {
		token = "tg." + Token()
		_, err = tx.ExecContext(ctx, `INSERT INTO telegram_login_sessions (id,login,binding,expires_at) VALUES (?,?,?,?)`,
			s.hash("session", token), a.login, current, now.Add(ttl).Unix())
	}
	if err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// RevokeLinkTx requires the Telegram login lock held by the caller.
func RevokeLinkTx(ctx context.Context, tx *sql.Tx, login string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM telegram_login_sessions WHERE login=?", login); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE telegram_login_attempts SET superseded=TRUE,phone_cipher=NULL,request_id=NULL WHERE login=? AND spent=FALSE", login); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM telegram_login_links WHERE login=?", login)
	return err
}

func (s *Service) Unlink(ctx context.Context, login string) error {
	tx, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = RevokeLinkTx(ctx, tx, login); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) Session(ctx context.Context, token string, now time.Time) (string, bool) {
	var login string
	err := s.db.QueryRowContext(ctx, `SELECT s.login FROM telegram_login_sessions s JOIN telegram_login_links l
		ON l.login=s.login AND l.version=s.binding WHERE s.id=? AND s.expires_at>?`, s.hash("session", token), now.Unix()).Scan(&login)
	return login, err == nil
}

func (s *Service) Revoke(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM telegram_login_sessions WHERE id=?", s.hash("session", token))
	return err
}
