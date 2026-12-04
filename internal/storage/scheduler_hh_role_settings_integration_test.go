//go:build mariadb && schedulerwrites && schedulersettings

package storage

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"itmap/internal/parser"
)

func TestMariaDBSchedulerSettingsHHRoleSelectionsDisposable(t *testing.T) {
	requireSettingsCI(t)
	f := openSettingsSQL(t)
	f.exec("INSERT INTO vacancy_roles(id,stable_key,name,sort_order) VALUES(991801,'ci-hh-role-it','CI IT',1),(991802,'ci-hh-role-news','CI News',2)")
	t.Cleanup(func() { f.exec("DELETE FROM vacancy_roles WHERE id IN (991801,991802)") })
	repo := parser.HHRoleSettingsRepository{DB: f.db}
	initial, e := repo.Read(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	first, e := repo.Save(f.ctx, initial.Generation, 991801, 0, []string{"107", "36"})
	if e != nil || first.Revision != 1 {
		t.Fatalf("first=%+v err=%v", first, e)
	}
	second, e := repo.Save(f.ctx, initial.Generation, 991802, 0, []string{"40"})
	if e != nil || second.Revision != 1 {
		t.Fatalf("second=%+v err=%v", second, e)
	}
	if _, e = repo.Save(f.ctx, initial.Generation, 991801, 0, []string{"36"}); !errors.Is(e, parser.ErrSettingsChanged) {
		t.Fatalf("stale write=%v", e)
	}
	after, e := repo.Read(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	found := map[int64]parser.HHRoleSetting{}
	for _, v := range after.Roles {
		found[v.RoleID] = v
	}
	if !reflect.DeepEqual(found[991801].RoleIDs, []string{"36", "107"}) || !reflect.DeepEqual(found[991802].RoleIDs, []string{"40"}) {
		t.Fatalf("roles=%+v", found)
	}
	if _, e = repo.Save(f.ctx, "00000000-0000-0000-0000-000000000000", 991801, 1, []string{"36"}); !errors.Is(e, parser.ErrSettingsGeneration) {
		t.Fatalf("generation=%v", e)
	}
}

func TestMariaDBSchedulerSettingsHHKeywordsDisposable(t *testing.T) {
	requireSettingsCI(t)
	f := openSettingsSQL(t)
	repo := parser.SettingsRepository{DB: f.db}
	before, err := repo.Read(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := repo.ReadHHKeywords(f.ctx)
	if err != nil || len(initial.Directions) != 2 || len(initial.Directions["root-it-manager"].Phrases) != 0 {
		t.Fatalf("initial keywords: %+v %v", initial, err)
	}
	manager, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 0, []string{" AI ", "LLM"})
	if err != nil || manager.Revision != 1 || !reflect.DeepEqual(manager.Phrases, []string{"AI", "LLM"}) {
		t.Fatalf("manager: %+v %v", manager, err)
	}
	if _, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-journalist", 0, []string{"редактор"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 0, []string{}); !errors.Is(err, parser.ErrSettingsChanged) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if _, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 1, []string{"AI", "ai"}); !errors.Is(err, parser.ErrSettingsInput) {
		t.Fatalf("duplicates accepted: %v", err)
	}
	limit := make([]string, 30)
	for i := range limit {
		limit[i] = fmt.Sprintf("Фраза %02d", i)
	}
	if _, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 1, append(limit, "лишняя")); !errors.Is(err, parser.ErrSettingsInput) {
		t.Fatalf("over limit accepted: %v", err)
	}
	boundary, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 1, limit)
	if err != nil || boundary.Revision != 2 || !reflect.DeepEqual(boundary.Phrases, limit) {
		t.Fatalf("thirty phrases not accepted: %+v %v", boundary, err)
	}
	if _, err := repo.SaveHHKeywords(f.ctx, initial.Generation, "root-it-manager", 2, []string{}); err != nil {
		t.Fatal(err)
	}
	after, err := repo.ReadHHKeywords(f.ctx)
	if err != nil || len(after.Directions["root-it-manager"].Phrases) != 0 ||
		!reflect.DeepEqual(after.Directions["root-journalist"].Phrases, []string{"редактор"}) {
		t.Fatalf("independent directions lost: %+v %v", after, err)
	}
	public, err := repo.Read(f.ctx)
	if err != nil || string(public) != string(before) {
		t.Fatalf("unrelated scheduler settings changed: %v", err)
	}
}
