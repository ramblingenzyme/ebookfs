package fs

import "testing"

func TestPadWidth(t *testing.T) {
	for _, c := range []struct {
		largest, n int64
		want       string
	}{{0, 0, "0"}, {9, 9, "9"}, {10, 9, "09"}, {99, 7, "07"}, {100, 7, "007"}} {
		if got := padFor(c.largest).format(c.n); got != c.want {
			t.Errorf("%d in a listing up to %d = %q, want %q", c.n, c.largest, got, c.want)
		}
	}
}
