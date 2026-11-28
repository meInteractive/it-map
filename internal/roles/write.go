package roles

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

const MaxRoleID = 9007199254740991

var ErrRoleMissing = errors.New("role not found")

type RoleInputError struct{ Message string }

func (e *RoleInputError) Error() string { return e.Message }

type Patch struct {
	Name      *string
	ParentID  *int64
	ParentSet bool
	SortOrder *int64
}

func cleanRoleName(name string) (string, error) {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return strings.ContainsRune("\t\n\v\f\r \u00A0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200A\u2028\u2029\u202F\u205F\u3000\uFEFF", r)
	}), " ")
	if name == "" || strings.ContainsRune(name, 0) {
		return "", &RoleInputError{"Укажите название роли."}
	}
	if len(utf16.Encode([]rune(name))) > 120 {
		return "", &RoleInputError{"Название роли не должно превышать 120 символов."}
	}
	return name, nil
}

func (r Repository) Create(ctx context.Context, patch Patch) (Catalog, error) {
	if patch.Name == nil {
		return Catalog{}, &RoleInputError{"Укажите название роли."}
	}
	return r.change(ctx, 0, patch, false)
}

func (r Repository) Update(ctx context.Context, id int64, patch Patch) (Catalog, error) {
	if id < 1 || id > MaxRoleID {
		return Catalog{}, ErrRoleMissing
	}
	return r.change(ctx, id, patch, false)
}

func (r Repository) Delete(ctx context.Context, id int64) (Catalog, error) {
	if id < 1 || id > MaxRoleID {
		return Catalog{}, ErrRoleMissing
	}
	return r.change(ctx, id, Patch{}, true)
}

func (r Repository) change(ctx context.Context, id int64, patch Patch, remove bool) (Catalog, error) {
	if r.DB == nil {
		return Catalog{}, errors.New("vacancy role database unavailable")
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Catalog{}, err
	}
	defer tx.Rollback()
	// Один порядок блокировок для изменений дерева, импорта и восстановления.
	var generation string
	if err = tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1 FOR UPDATE").Scan(&generation); err != nil {
		return Catalog{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id FROM vacancy_roles FORCE INDEX (PRIMARY) ORDER BY id FOR UPDATE")
	if err != nil {
		return Catalog{}, err
	}
	for rows.Next() {
		var lockedID int64
		if err = rows.Scan(&lockedID); err != nil {
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return Catalog{}, err
	}
	before, err := readCatalog(ctx, tx)
	if err != nil {
		return Catalog{}, err
	}
	current := Role{}
	if id != 0 {
		index := slices.IndexFunc(before.Roles, func(role Role) bool { return role.ID == id })
		if index < 0 {
			return Catalog{}, ErrRoleMissing
		}
		current = before.Roles[index]
	}
	if remove {
		err = deleteRole(ctx, tx, current)
	} else {
		err = saveRole(ctx, tx, before, current, patch)
	}
	if err != nil {
		return Catalog{}, err
	}
	after, err := readCatalog(ctx, tx)
	if err != nil {
		return Catalog{}, err
	}
	if err = tx.Commit(); err != nil {
		return Catalog{}, err
	}
	return after, nil
}

func parentValue(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func saveRole(ctx context.Context, tx *sql.Tx, catalog Catalog, current Role, patch Patch) error {
	name := current.Name
	if patch.Name != nil {
		var err error
		name, err = cleanRoleName(*patch.Name)
		if err != nil {
			return err
		}
	}
	parentID := current.ParentID
	if patch.ParentSet {
		parentID = patch.ParentID
	}
	parent := parentValue(parentID)
	if parentID != nil && (parent < 1 || parent > MaxRoleID) {
		return &RoleInputError{"Родительская роль указана некорректно."}
	}
	if parent != 0 && (parent == current.ID || slices.Contains(current.DescendantIDs, parent)) {
		return &RoleInputError{"Перемещение создаёт цикл в дереве ролей."}
	}
	parentFound := parent == 0
	var lastOrder int64
	for _, role := range catalog.Roles {
		if role.ID != current.ID && strings.ToLower(role.Name) == strings.ToLower(name) {
			return &RoleInputError{"Роль с таким названием уже существует."}
		}
		if role.ID == parent {
			parentFound = true
			if role.UsageCount != 0 {
				return &RoleInputError{"Используемая роль должна оставаться листом. Сначала перенесите вакансии на другую роль."}
			}
		}
		if parentValue(role.ParentID) == parent && role.SortOrder > lastOrder {
			lastOrder = role.SortOrder
		}
	}
	if !parentFound {
		return &RoleInputError{"Родительская роль не найдена."}
	}
	order := current.SortOrder
	if patch.SortOrder != nil {
		order = *patch.SortOrder
	} else if current.ID == 0 || parent != parentValue(current.ParentID) {
		if lastOrder > MaxRoleID-10 {
			return &RoleInputError{"Порядок роли указан некорректно."}
		}
		order = lastOrder + 10
	}
	if order < 0 || order > MaxRoleID {
		return &RoleInputError{"Порядок роли указан некорректно."}
	}
	if current.ID != 0 {
		_, err := tx.ExecContext(ctx, "UPDATE vacancy_roles SET name=?,parent_id=?,sort_order=?,updated_at=CURRENT_TIMESTAMP WHERE id=?", name, parentID, order, current.ID)
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	random[6] = random[6]&15 | 64
	random[8] = random[8]&63 | 128
	key := fmt.Sprintf("role-%x-%x-%x-%x-%x", random[:4], random[4:6], random[6:8], random[8:10], random[10:])
	_, err := tx.ExecContext(ctx, "INSERT INTO vacancy_roles(stable_key,name,parent_id,sort_order) VALUES(?,?,?,?)", key, name, parentID, order)
	return err
}

func deleteRole(ctx context.Context, tx *sql.Tx, role Role) error {
	if role.UsageCount != 0 {
		return &RoleInputError{"Роль используется в вакансиях и не может быть удалена."}
	}
	if role.ChildCount != 0 {
		return &RoleInputError{"Сначала переместите или удалите дочерние роли."}
	}
	var historical, configured bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM vacancy_classifications WHERE root_role_id=?),
		EXISTS(SELECT 1 FROM vacancy_role_classification WHERE role_id=? AND (parsing_enabled=1 OR CHAR_LENGTH(TRIM(markdown))>0))`, role.ID, role.ID).Scan(&historical, &configured)
	if err != nil {
		return err
	}
	if historical {
		return &RoleInputError{"Роль имеет историю классификаций и не может быть удалена."}
	}
	if configured {
		return &RoleInputError{"Сначала выключите парсинг и очистите промт классификации этой роли."}
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM vacancy_roles WHERE id=?", role.ID)
	return err
}
