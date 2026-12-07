package parser

import (
	"errors"
	"net/url"
	"reflect"
	"testing"
)

func TestHHProfessionalRoleUnion(t *testing.T) {
	raw := []byte(`{"hhProfessionalRoles":{"1":{"revision":1,"roleIds":["107","36"]},"2":{"revision":2,"roleIds":["36","73"]},"3":{"revision":1,"roleIds":[]}}}`)
	got, e := hhProfessionalRoleUnion(raw, []int64{1, 2})
	if e != nil || !reflect.DeepEqual(got, []string{"36", "73", "107"}) {
		t.Fatalf("got %v, error %v", got, e)
	}
	for _, roots := range [][]int64{nil, {1, 3}, {1, 4}} {
		if _, e = hhProfessionalRoleUnion(raw, roots); !errors.Is(e, ErrHHRoleFilter) {
			t.Fatalf("roots %v, error %v", roots, e)
		}
	}
}

func TestHHRSSCombinedProfessionalRoles(t *testing.T) {
	settings := []byte(`{"hhProfessionalRoles":{
		"1":{"revision":1,"roleIds":["36","73","104","107","125"]},
		"2":{"revision":1,"roleIds":["2","3","10","41","55","126","134","150","165"]}
	}}`)
	ids, err := hhProfessionalRoleUnion(settings, []int64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	request, err := url.Parse(hhRSSURL("123", ids, ""))
	if err != nil {
		t.Fatal(err)
	}
	query := request.Query()
	want := []string{"2", "3", "10", "36", "41", "55", "73", "104", "107", "125", "126", "134", "150", "165"}
	if !reflect.DeepEqual(query["professional_role"], want) || query.Get("employer_id") != "123" ||
		query.Get("search_period") != "3" || query.Get("limit") != "200" || query.Has("text") {
		t.Fatalf("неожиданный RSS-запрос: %v", query)
	}
}
