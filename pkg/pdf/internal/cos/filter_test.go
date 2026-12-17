package cos

import "testing"

func TestParam(t *testing.T) {
	d := Dict{"Colors": int64(3), "Columns": int64(0), "Bad": Name("x"), "Big": int64(1 << 16)}

	// Anything but an integer in [1, 1<<16) takes the default.
	for key, want := range map[Name]int{"Colors": 3, "Columns": 9, "Missing": 9, "Bad": 9, "Big": 9} {
		if got := param(d, key, 9); got != want {
			t.Errorf("%s = %d, want %d", key, got, want)
		}
	}
}
