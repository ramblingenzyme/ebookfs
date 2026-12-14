package sliceutil

import (
	"slices"
	"strings"
	"testing"
)

func TestFirstOfKeepsFirstInOrder(t *testing.T) {
	in := []string{"b", "A", "a", "c", "B"}
	got := FirstOf(in, strings.ToLower)

	if want := []string{"b", "A", "c"}; !slices.Equal(got, want) {
		t.Errorf("FirstOf = %q, want %q", got, want)
	}

	if in[1] != "A" || len(in) != 5 {
		t.Errorf("FirstOf modified its input: %q", in)
	}
}
