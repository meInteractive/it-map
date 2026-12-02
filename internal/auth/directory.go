package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"itmap/internal/telegramlogin"
)

var (
	ErrUserInput     = errors.New("invalid account data")
	ErrUserConflict  = errors.New("account already exists")
	ErrUserMissing   = errors.New("active account not found")
	ErrUserForbidden = errors.New("administrator required")
	ErrLastAdmin     = errors.New("last active administrator")
	ErrDirectory     = errors.New("user directory unavailable")
	loginPattern     = regexp.MustCompile(`^[a-z][a-z0-9._-]{2,31}$`)
)

type Directory struct {
	db    *sql.DB
	dummy []byte
}

type DirectoryUser struct {
	Login        string `json:"login"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Phone        string `json:"phone"`
	PendingPhone string `json:"pendingPhone"`
}

func passwordInput(password string) []byte {
	digest := sha256.Sum256([]byte("IT Map directory password\x00" + password))
	return digest[:]
}

func normalizeLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

func (m *Manager) EnableDirectory(ctx context.Context, db *sql.DB) (*Directory, error) {
	if m == nil || db == nil {
		return nil, ErrDirectory
	}
	dummy, err := bcrypt.GenerateFromPassword(passwordInput("unused comparison"), bcrypt.DefaultCost)
	if err != nil {
		return nil, ErrDirectory
	}
	d := &Directory{db: db, dummy: dummy}
	tx, initialized, err := d.lock(ctx, false)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if !initialized {
		for login, password := range m.passwords {
			user := legacyUsers[login]
			hash, err := bcrypt.GenerateFromPassword(passwordInput(password), bcrypt.DefaultCost)
			if err != nil {
				return nil, ErrDirectory
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO auth_users(login,name,role,password_hash) VALUES(?,?,?,?)", login, user.Name, user.Role, hash); err != nil {
				return nil, ErrDirectory
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE auth_user_admin_lock SET initialized=TRUE WHERE id=1"); err != nil {
			return nil, ErrDirectory
		}
	}
	var admins int
	if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_users WHERE active=TRUE AND role='admin'").Scan(&admins) != nil || admins == 0 || tx.Commit() != nil {
		return nil, ErrDirectory
	}
	m.directory = d
	return d, nil
}

func (d *Directory) lookup(ctx context.Context, login string) (User, bool) {
	var user User
	err := d.db.QueryRowContext(ctx, "SELECT name,role FROM auth_users WHERE login=? AND active=TRUE", login).Scan(&user.Name, &user.Role)
	user.IsAdmin = user.Role == "admin"
	user.CanManageUsers = user.IsAdmin
	return user, err == nil
}

func (d *Directory) authenticate(ctx context.Context, login, password string) (User, bool) {
	var user User
	var hash []byte
	err := d.db.QueryRowContext(ctx, "SELECT name,role,password_hash FROM auth_users WHERE login=? AND active=TRUE", login).
		Scan(&user.Name, &user.Role, &hash)
	if err != nil {
		hash = d.dummy
	}
	match := bcrypt.CompareHashAndPassword(hash, passwordInput(password)) == nil
	user.IsAdmin = user.Role == "admin"
	return user, err == nil && match
}

// Telegram mutations acquire the existing Telegram lock before locking the
// directory. Confirmation of a phone uses the same order.
func (d *Directory) lock(ctx context.Context, telegram bool) (*sql.Tx, bool, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, ErrDirectory
	}
	var initialized bool
	if telegram {
		var id int
		if tx.QueryRowContext(ctx, "SELECT id FROM telegram_login_lock WHERE id=1 FOR UPDATE").Scan(&id) != nil {
			tx.Rollback()
			return nil, false, ErrDirectory
		}
	}
	if tx.QueryRowContext(ctx, "SELECT initialized FROM auth_user_admin_lock WHERE id=1 FOR UPDATE").Scan(&initialized) != nil {
		tx.Rollback()
		return nil, false, ErrDirectory
	}
	return tx, initialized, nil
}

func adminRole(ctx context.Context, tx *sql.Tx, actor string) error {
	var role string
	err := tx.QueryRowContext(ctx, "SELECT role FROM auth_users WHERE login=? AND active=TRUE", normalizeLogin(actor)).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && role != "admin" {
		return ErrUserForbidden
	}
	if err != nil {
		return ErrDirectory
	}
	return nil
}

func saveAudit(ctx context.Context, tx *sql.Tx, actor, target, action string) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO auth_user_audit(actor,target,action) VALUES(?,?,?)",
		normalizeLogin(actor), target, action); err != nil || tx.Commit() != nil {
		return ErrDirectory
	}
	return nil
}

func (d *Directory) List(ctx context.Context, actor string) ([]DirectoryUser, error) {
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, ErrDirectory
	}
	defer tx.Rollback()
	if err = adminRole(ctx, tx, actor); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT u.login,u.name,u.role,COALESCE(t.phone_suffix,''),COALESCE(u.pending_phone_suffix,'')
		FROM auth_users u LEFT JOIN telegram_login_links t ON t.login=u.login WHERE u.active=TRUE ORDER BY u.login`)
	if err != nil {
		return nil, ErrDirectory
	}
	defer rows.Close()
	users := []DirectoryUser{}
	for rows.Next() {
		var user DirectoryUser
		if rows.Scan(&user.Login, &user.Name, &user.Role, &user.Phone, &user.PendingPhone) != nil {
			return nil, ErrDirectory
		}
		user.Phone = phoneMask(user.Phone)
		user.PendingPhone = phoneMask(user.PendingPhone)
		users = append(users, user)
	}
	if rows.Err() != nil || rows.Close() != nil || tx.Commit() != nil {
		return nil, ErrDirectory
	}
	return users, nil
}

func phoneMask(suffix string) string {
	if suffix == "" {
		return ""
	}
	return "•••• " + suffix
}

func (d *Directory) Create(ctx context.Context, actor, login, role, password string) error {
	login = normalizeLogin(login)
	if !loginPattern.MatchString(login) || role != "user" && role != "admin" || len(password) < 12 || len(password) > 256 {
		return ErrUserInput
	}
	hash, err := bcrypt.GenerateFromPassword(passwordInput(password), bcrypt.DefaultCost)
	if err != nil {
		return ErrDirectory
	}
	tx, _, err := d.lock(ctx, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = adminRole(ctx, tx, actor); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO auth_users(login,name,role,password_hash) VALUES(?,?,?,?)",
		login, login, role, hash); err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return ErrUserConflict
		}
		return ErrDirectory
	}
	return saveAudit(ctx, tx, actor, login, "create")
}

func (d *Directory) Delete(ctx context.Context, actor, login string) error {
	login = normalizeLogin(login)
	tx, _, err := d.lock(ctx, true)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = adminRole(ctx, tx, actor); err != nil {
		return err
	}
	var role string
	err = tx.QueryRowContext(ctx, "SELECT role FROM auth_users WHERE login=? AND active=TRUE FOR UPDATE", login).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserMissing
	}
	if err != nil {
		return ErrDirectory
	}
	if role == "admin" {
		var count int
		if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_users WHERE role='admin' AND active=TRUE").Scan(&count) != nil {
			return ErrDirectory
		}
		if count <= 1 {
			return ErrLastAdmin
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET active=FALSE,password_hash='',pending_phone_key=NULL,pending_phone_suffix=NULL WHERE login=?", login); err != nil {
		return ErrDirectory
	}
	if err = revokePhone(ctx, tx, login); err != nil {
		return err
	}
	return saveAudit(ctx, tx, actor, login, "delete")
}

func (d *Directory) ManagePhone(ctx context.Context, actor, login string, key []byte, suffix string) error {
	login = normalizeLogin(login)
	if len(key) != 0 && (len(key) != 32 || len(suffix) != 4) {
		return ErrUserInput
	}
	tx, _, err := d.lock(ctx, true)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = adminRole(ctx, tx, actor); err != nil {
		return err
	}
	var exists bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_users WHERE login=? AND active=TRUE)", login).Scan(&exists) != nil {
		return ErrDirectory
	}
	if !exists {
		return ErrUserMissing
	}
	if len(key) == 0 {
		if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET pending_phone_key=NULL,pending_phone_suffix=NULL WHERE login=?", login); err != nil {
			return ErrDirectory
		}
		if err = revokePhone(ctx, tx, login); err != nil {
			return err
		}
		return saveAudit(ctx, tx, actor, login, "phone_reset")
	}
	if tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM telegram_login_links WHERE phone_key=? AND login<>?
		UNION ALL SELECT 1 FROM auth_users WHERE active=TRUE AND pending_phone_key=? AND login<>?)`, key, login, key, login).Scan(&exists) != nil {
		return ErrDirectory
	}
	if exists {
		return ErrUserConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET pending_phone_key=?,pending_phone_suffix=? WHERE login=?", key, suffix, login); err != nil {
		return ErrDirectory
	}
	if _, err = tx.ExecContext(ctx, "UPDATE telegram_login_attempts SET superseded=TRUE,phone_cipher=NULL,request_id=NULL WHERE login=? AND purpose='bind' AND spent=FALSE", login); err != nil {
		return ErrDirectory
	}
	return saveAudit(ctx, tx, actor, login, "phone_propose")
}

func revokePhone(ctx context.Context, tx *sql.Tx, login string) error {
	if err := telegramlogin.RevokeLinkTx(ctx, tx, login); err != nil {
		return ErrDirectory
	}
	return nil
}
