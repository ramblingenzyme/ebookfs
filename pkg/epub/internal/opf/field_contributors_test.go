package opf

import (
	"reflect"
	"testing"
)

func TestPeople(t *testing.T) {
	for _, tc := range []struct {
		in   []Contributor
		want []person
	}{
		{
			[]Contributor{{Name: "A", Role: "ill"}, {Name: "B", Role: "cov"}, {Name: "A", Role: "cov"}, {Name: "A", Role: "ill"}},
			[]person{{name: "A", roles: []string{"ill", "cov"}}, {name: "B", roles: []string{"cov"}}},
		},
		{[]Contributor{{Name: "A"}, {Name: "A"}}, []person{{name: "A"}}},
	} {
		if got := people(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("people(%v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}
