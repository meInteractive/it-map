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
	Login string `json:"login"`
	Name  string `json:"name"`
	Role  string `json:"role"`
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
	tx, initialized, err := d.lock(ctx)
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

func (d *Directory) lock(ctx context.Context) (*sql.Tx, bool, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, ErrDirectory
	}
	var initialized bool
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
	rows, err := tx.QueryContext(ctx, "SELECT login,name,role FROM auth_users WHERE active=TRUE ORDER BY login")
	if err != nil {
		return nil, ErrDirectory
	}
	defer rows.Close()
	users := []DirectoryUser{}
	for rows.Next() {
		var user DirectoryUser
		if rows.Scan(&user.Login, &user.Name, &user.Role) != nil {
			return nil, ErrDirectory
		}
		users = append(users, user)
	}
	if rows.Err() != nil || rows.Close() != nil || tx.Commit() != nil {
		return nil, ErrDirectory
	}
	return users, nil
}

func validDirectoryPassword(password string) bool {
	return len(password) >= 12 && len(password) <= 256
}

func (d *Directory) Create(ctx context.Context, actor, login, role, password string) error {
	login = normalizeLogin(login)
	if !loginPattern.MatchString(login) || role != "user" && role != "admin" || !validDirectoryPassword(password) {
		return ErrUserInput
	}
	hash, err := bcrypt.GenerateFromPassword(passwordInput(password), bcrypt.DefaultCost)
	if err != nil {
		return ErrDirectory
	}
	tx, _, err := d.lock(ctx)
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

func (d *Directory) SetPassword(ctx context.Context, actor, login, password string) error {
	login = normalizeLogin(login)
	if !loginPattern.MatchString(login) || !validDirectoryPassword(password) {
		return ErrUserInput
	}
	hash, err := bcrypt.GenerateFromPassword(passwordInput(password), bcrypt.DefaultCost)
	if err != nil {
		return ErrDirectory
	}
	tx, _, err := d.lock(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = adminRole(ctx, tx, actor); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE auth_users SET password_hash=? WHERE login=? AND active=TRUE", hash, login)
	if err != nil {
		return ErrDirectory
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return ErrDirectory
	}
	if updated == 0 {
		return ErrUserMissing
	}
	return saveAudit(ctx, tx, actor, login, "password_set")
}

func (d *Directory) Delete(ctx context.Context, actor, login string) error {
	login = normalizeLogin(login)
	tx, _, err := d.lock(ctx)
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
	if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET active=FALSE,password_hash='' WHERE login=?", login); err != nil {
		return ErrDirectory
	}
	return saveAudit(ctx, tx, actor, login, "delete")
}
