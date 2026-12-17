package index

import (
	"testing"
	"time"
)

// A date column holds RFC3339 whenever this package wrote the row. Anything
// else came from a hand edit, a restored backup or an older schema, and reads
// as the zero time, since a plausible wrong date would misplace the book in
// every date ordering.
func TestParseDateFieldRejectsUnparseable(t *testing.T) {
	for in, want := range map[string]time.Time{
		"2024-03-01T12:00:00Z": time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC),
		"":                     {},
		"2024-03-01":           {},
		"1709294400":           {},
		"yesterday":            {},
	} {
		if got := parseDateField(in, "date_added"); !got.Equal(want) {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}
