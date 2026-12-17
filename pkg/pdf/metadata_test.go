package pdf

import (
	"testing"
)

func TestTextAccessor(t *testing.T) {
	a := text(func(m *Metadata) *string { return &m.Title })

	m := &Metadata{Title: "Hello"}
	got := a.get(m)

	if len(got) != 1 || got[0] != "Hello" {
		t.Errorf("get = %v", got)
	}

	m.Title = ""
	if got := a.get(m); got != nil {
		t.Errorf("empty get = %v, want nil", got)
	}

	a.set(m, []string{"World", "extra"})

	if m.Title != "World" {
		t.Errorf("set from multi: %q", m.Title)
	}

	a.set(m, nil)

	if m.Title != "" {
		t.Errorf("set nil: %q", m.Title)
	}
}

func TestSeriesAccessor(t *testing.T) {
	a := series()

	m := &Metadata{Series: &Series{Name: "Myth", Index: "1.2"}}
	got := a.get(m)

	if len(got) != 2 || got[0] != "Myth" || got[1] != "1.2" {
		t.Errorf("get = %v", got)
	}

	m.Series = nil
	if a.get(m) != nil {
		t.Error("nil series get should be nil")
	}

	m.Series = &Series{Name: "  "}
	if a.get(m) != nil {
		t.Error("blank-name series should get nil")
	}

	a.set(m, []string{"S", "3"})

	if m.Series == nil || m.Series.Name != "S" || m.Series.Index != "3" {
		t.Errorf("set = %+v", m.Series)
	}

	a.set(m, []string{"only one"})

	if m.Series != nil {
		t.Error("non-2-element set should nil the series")
	}
}

func TestStaleWhenStoreDoesNotKeep(t *testing.T) {
	st := &mockStore{holds: false}
	m := Metadata{Title: "Anything"}
	got := stale(st, &m)

	if len(got) != 0 {
		t.Error("store that keeps nothing should have no stale fields")
	}
}

type mockStore struct {
	holds bool
	val   []string
}

func (s *mockStore) keeps(f field) bool { return s.holds }
func (s *mockStore) value(f field) ([]string, bool) {
	if s.holds {
		return s.val, len(s.val) > 0
	}

	return nil, false
}
func (s *mockStore) form(v []string) []string { return v }
