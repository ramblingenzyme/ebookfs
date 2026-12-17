package index

import (
	"testing"
	"time"
)

func TestRoundTripUnixNano(t *testing.T) {
	times := []time.Time{
		{},
		time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 12, 25, 23, 59, 59, 0, time.UTC),
	}
	for _, ts := range times {
		got := fromUnixNano(toUnixNano(ts))
		if !got.Equal(ts) {
			t.Errorf("%v → %d → %v", ts, toUnixNano(ts), got)
		}
	}
}
