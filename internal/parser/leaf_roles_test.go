package parser

import (
	"encoding/json"
	"errors"
	"itmap/internal/aiproviders"
	"os"
	"reflect"
	"testing"
)

func checkLeafRolesSource(t *testing.T, raw []byte) {
	t.Helper()
	var frames []struct {
		Name, Content, Code, Message string
		OK                           bool
		Status                       int
		IDs                          []int64
	}
	if json.Unmarshal(raw, &frames) != nil || len(frames) != 15 {
		t.Fatal("source fixture")
	}
	allowed := []aiproviders.LeafRole{{ID: 2, Path: "CI / Two"}, {ID: 1, Path: "CI / One"}, {ID: 3, Path: "CI / Three"}}
	for _, f := range frames {
		t.Run(f.Name, func(t *testing.T) {
			ids, e := ValidateLeafRoleIDs(f.Content, allowed)
			if f.OK {
				if e != nil || !reflect.DeepEqual(ids, f.IDs) {
					t.Fatal("source result differs", e)
				}
				return
			}
			var typed *aiproviders.ServiceError
			if !errors.As(e, &typed) || typed.Code != f.Code || typed.Status != f.Status || typed.Message != f.Message {
				t.Fatal("source error differs", e)
			}
		})
	}
}
func TestLeafRolesSourceFixture(t *testing.T) {
	b, e := os.ReadFile("testdata/leaf-roles-contract.json")
	if e != nil {
		t.Fatal(e)
	}
	checkLeafRolesSource(t, b)
}

func TestResolveLeafRoleResult(t *testing.T) {
	allowed := []leafAllowed{{ID: 10, Path: "IT Manager / Руководитель разработки"}}
	fallback := []leafAllowed{{ID: 20, Path: "IT Manager / Другое (IT Manager)"}}
	for _, test := range []struct {
		name, content, reason string
		fallback              []leafAllowed
		want                  []int64
		wantError             bool
	}{
		{"конкретная роль", `{"role_ids":[10]}`, "", fallback, []int64{10}, false},
		{"пустой результат", `{"role_ids":[]}`, "fallback_after_empty_leaf_match", fallback, []int64{20}, false},
		{"резервная роль не настроена", `{"role_ids":[]}`, "no_leaf_match", nil, []int64{}, false},
		{"модель выбрала резервную роль", `{"role_ids":[20]}`, "", fallback, nil, true},
		{"некорректный результат", `{"role_ids":null}`, "", fallback, nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, reason, err := resolveLeafRoleResult(test.content, allowed, test.fallback)
			if (err != nil) != test.wantError || reason != test.reason || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("получено (%v, %q, %v), ожидалось (%v, %q, ошибка=%v)", got, reason, err, test.want, test.reason, test.wantError)
			}
		})
	}
}
