//go:build mariadb && rolewrites

package roles

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestMariaDBRoleWritesDisposable(t *testing.T) {
	dsn, expected := os.Getenv("ITMAP_TEST_MARIADB_WRITE_DSN"), os.Getenv("ITMAP_TEST_DISPOSABLE_GENERATION")
	if dsn == "" || expected == "" {
		t.Fatal("нужна одноразовая MariaDB с идентификатором поколения")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var generation string
	if err := db.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&generation); err != nil || generation != expected {
		t.Fatal("одноразовое поколение не подтверждено")
	}
	repo := Repository{DB: db}
	find := func(catalog Catalog, name string) Role {
		t.Helper()
		for _, role := range catalog.Roles {
			if role.Name == name {
				return role
			}
		}
		t.Fatalf("не найдена роль %q", name)
		return Role{}
	}
	rootName, childName := "Тест  Родитель", "Тест Потомок"
	catalog, err := repo.Create(ctx, Patch{Name: &rootName})
	if err != nil {
		t.Fatal(err)
	}
	root := find(catalog, "Тест Родитель")
	if !strings.HasPrefix(root.StableKey, "role-") || root.SortOrder != 10 {
		t.Fatalf("некорректные поля новой роли: %+v", root)
	}
	duplicate := "тест родитель"
	if _, err = repo.Create(ctx, Patch{Name: &duplicate}); err == nil {
		t.Fatal("дубликат имени принят")
	}
	catalog, err = repo.Create(ctx, Patch{Name: &childName, ParentSet: true, ParentID: &root.ID})
	if err != nil {
		t.Fatal(err)
	}
	child := find(catalog, childName)
	if _, err := repo.Update(ctx, root.ID, Patch{ParentSet: true, ParentID: &child.ID}); err == nil {
		t.Fatal("цикл в дереве принят")
	}
	if _, err := repo.Delete(ctx, root.ID); err == nil {
		t.Fatal("роль с потомком удалена")
	}
	newName, order := "Тест Переименована", int64(37)
	catalog, err = repo.Update(ctx, child.ID, Patch{Name: &newName, SortOrder: &order, ParentSet: true})
	if err != nil {
		t.Fatal(err)
	}
	updated := find(catalog, newName)
	if updated.ID != child.ID || updated.ParentID != nil || updated.SortOrder != order || updated.StableKey != child.StableKey {
		t.Fatalf("некорректно обновлённая роль: %+v", updated)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO vacancy_role_classification(role_id,markdown,parsing_enabled) VALUES(?,'Проверка',1)", root.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Delete(ctx, root.ID); err == nil {
		t.Fatal("роль с активным промтом удалена")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM vacancy_role_classification WHERE role_id=?", root.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Delete(ctx, root.ID); err != nil {
		t.Fatal(err)
	}
	catalog, err = repo.Delete(ctx, child.ID)
	if err != nil || len(catalog.Roles) != 0 {
		t.Fatalf("некорректный каталог после удаления: %+v, %v", catalog, err)
	}
}
