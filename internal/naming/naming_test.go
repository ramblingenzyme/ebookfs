package naming_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/naming"
)

// pkg/library's TestNamesAreFATSafe covers the printable characters end to
// end. These are the cases an OPF cannot carry, since XML 1.0 §2.2 bars most
// control characters.
func TestNames(t *testing.T) {
	for _, c := range []struct{ in, fat, path string }{
		{"a\x01b\tc", "abc", "a\x01b\tc"},
		{"a\x00b", "ab", "ab"},
		{"..", "_", "_"},
		{" ?. ", "-", "?"},
		{"\x7f", "\x7f", "\x7f"},
	} {
		if got := naming.ForFAT(c.in); got != c.fat {
			t.Errorf("ForFAT(%q) = %q, want %q", c.in, got, c.fat)
		}

		if got := naming.PathSafe(c.in); got != c.path {
			t.Errorf("PathSafe(%q) = %q, want %q", c.in, got, c.path)
		}
	}
}
