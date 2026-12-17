package epub

import (
	"testing"
)

func TestSeriesValues(t *testing.T) {
	if got := seriesValues(nil); got != nil {
		t.Errorf("nil = %v, want nil", got)
	}

	s := &Series{Name: "Myth", Index: "1.2"}
	got := seriesValues(s)

	if len(got) != 2 || got[0] != "Myth" || got[1] != "1.2" {
		t.Errorf("got %v", got)
	}
}

func TestContributorValues(t *testing.T) {
	cs := []Contributor{{Name: "X", Role: "ill"}, {Name: "Y", Role: ""}}
	got := contributorValues(cs)
	want := []string{"X", "ill", "Y", ""}

	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}

	for i, v := range want {
		if got[i] != v {
			t.Errorf("[%d] = %q, want %q", i, got[i], v)
		}
	}
}

func TestSameSeries(t *testing.T) {
	a := &Series{Name: "S", Index: "1"}
	b := &Series{Name: "S", Index: "1"}
	c := &Series{Name: "S", Index: "2"}

	if !sameSeries(a, b) {
		t.Error("identical series not equal")
	}

	if sameSeries(a, c) {
		t.Error("different index not detected")
	}

	if !sameSeries(nil, nil) {
		t.Error("both nil should be equal")
	}

	if sameSeries(a, nil) {
		t.Error("nil vs non-nil should differ")
	}

	if sameSeries(nil, a) {
		t.Error("non-nil vs nil should differ")
	}
}
