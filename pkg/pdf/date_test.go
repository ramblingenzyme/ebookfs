package pdf

import (
	"testing"
	"time"
)

func TestParsePDFDate(t *testing.T) {
	tests := []struct {
		input   string
		want    time.Time
		wantErr bool
	}{
		// Full date with timezone.
		{"D:20240115120000+05'30'", time.Date(2024, 1, 15, 12, 0, 0, 0, time.FixedZone("", 5*3600+30*60)), false},
		// Full UTC.
		{"D:20240115120000Z", time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), false},
		// Year only (defaults: month=1, day=1, time=0).
		{"D:2024", time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), false},
		// Year + month.
		{"D:202406", time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC), false},
		// Year + month + day.
		{"D:20240115", time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC), false},
		// No D: prefix still works (spec NOTE 1).
		{"20240115120000", time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), false},
		// Hour only.
		{"D:2024011512", time.Date(2024, 1, 15, 12, 0, 0, 0, time.UTC), false},
		// Minute.
		{"D:202401151230", time.Date(2024, 1, 15, 12, 30, 0, 0, time.UTC), false},
		// Second.
		{"D:20240115123045", time.Date(2024, 1, 15, 12, 30, 45, 0, time.UTC), false},
		// Negative timezone.
		{"D:20240115120000-03'00'", time.Date(2024, 1, 15, 12, 0, 0, 0, time.FixedZone("", -(3*3600))), false},
		// Zone without minutes.
		{"D:20240115120000+05", time.Date(2024, 1, 15, 12, 0, 0, 0, time.FixedZone("", 5*3600)), false},
		// Odd digit count (13 — invalid).
		{"D:2024011512345", time.Time{}, true},
		// Too short (3 digits).
		{"D:202", time.Time{}, true},
		// Too long (15 digits).
		{"D:202401151234567", time.Time{}, true},
		// Empty.
		{"D:", time.Time{}, true},
		// Garbage.
		{"D:notadate", time.Time{}, true},
		// Zone with no time digits after sign.
		{"D:20240115120000+", time.Time{}, true},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, err := parsePDFDate(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Errorf("expected error, got %v", got)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !got.Equal(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDateRoundTrip(t *testing.T) {
	// A formatted PDF date should parse back to the same time.
	original := time.Date(2024, 7, 4, 15, 30, 0, 0, time.FixedZone("", 5*3600))
	formatted := formatPDFDate(original)

	parsed, err := parsePDFDate(formatted)
	if err != nil {
		t.Fatal(err)
	}

	if !parsed.Equal(original) {
		t.Errorf("round-trip: %v -> %q -> %v", original, formatted, parsed)
	}
}
