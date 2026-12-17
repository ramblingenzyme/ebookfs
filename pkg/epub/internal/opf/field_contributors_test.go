package opf

import "testing"

func TestPeople(t *testing.T) {
	cs := []Contributor{
		{Name: "A", Role: "ill"},
		{Name: "B", Role: "cov"},
		{Name: "A", Role: "cov"}, // A gets both roles
		{Name: "A", Role: "ill"}, // duplicate role ignored
	}

	got := people(cs)
	if len(got) != 2 {
		t.Fatalf("people count = %d, want 2", len(got))
	}

	// A should have two roles.
	if len(got[0].roles) != 2 {
		t.Errorf("A roles = %v, want 2", got[0].roles)
	}

	if got[0].name != "A" {
		t.Errorf("name[0] = %q", got[0].name)
	}

	// B should have one role.
	if len(got[1].roles) != 1 || got[1].roles[0] != "cov" {
		t.Errorf("B roles = %v", got[1].roles)
	}
}

func TestPeopleNoRoles(t *testing.T) {
	cs := []Contributor{
		{Name: "A"},
		{Name: "A"},
	}
	got := people(cs)

	if len(got) != 1 {
		t.Fatalf("people count = %d, want 1", len(got))
	}

	if len(got[0].roles) != 0 {
		t.Errorf("roles = %v, want empty", got[0].roles)
	}
}
