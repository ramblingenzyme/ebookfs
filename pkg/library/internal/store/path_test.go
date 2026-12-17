package store

import (
	"testing"
)

func TestIDFromPath(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		want  int64
		found bool
	}{
		{"simple", "A/Title (42)", 42, true},
		{"single digit", "A/Title (1)", 1, true},
		{"large number", "A/Title (9999999999)", 9999999999, true},
		{"nested dirs", "Author/Book (7)", 7, true},
		{"no paren suffix", "A/Title", 0, false},
		{"no open paren", "A/Title42)", 0, false},
		{"non-numeric id", "A/Title (abc)", 0, false},
		{"zero id", "A/Title (0)", 0, false},
		{"negative id", "A/Title (-1)", 0, false},
		{"empty parens", "A/Title ()", 0, false},
		{"just parens no space", "A/Title(42)", 0, false},
		{"trailing chars after paren", "A/Title (42)x", 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, found := IDFromPath(tc.path)
			if found != tc.found {
				t.Errorf("found = %v, want %v", found, tc.found)
			}

			if got != tc.want {
				t.Errorf("id = %d, want %d", got, tc.want)
			}
		})
	}
}
