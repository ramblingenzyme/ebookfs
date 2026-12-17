package identifier_test

import (
	"reflect"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/identifier"
)

func TestAdd(t *testing.T) {
	s := identifier.Set{}
	s.Add("", "fallback")

	if len(s) != 0 {
		t.Fatalf("empty value stored: %v", s)
	}

	s.Add("a", "fallback", " ISBN ")
	s.Add("b", "fallback", "URN", "DOI")
	s.Add("c", "fallback", "")

	if want := (identifier.Set{"isbn": "a", "doi": "b", "fallback": "c"}); !reflect.DeepEqual(s, want) {
		t.Errorf("%v, want %v", s, want)
	}

	s.Add("urn:isbn:978", "")
	s.Add("URN:UUID:abc", "")
	s.Add("urn:custom:val", "")
	s.Add("urn:isbn:111", "")
	s.Add("ustated", "", "Other")

	want := identifier.Set{
		"isbn": "a", "uuid": "abc", "custom": "val", "other": "ustated", "fallback": "c", "doi": "b",
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("%v, want %v", s, want)
	}

	// A URN under a different stated scheme keeps its prefix.
	s = identifier.Set{}
	s.Add("urn:isbn:978", "", "custom")

	if got := s["custom"]; got != "urn:isbn:978" {
		t.Errorf("under custom scheme: %q", got)
	}

	// Malformed or empty URNs fall back rather than splitting.
	for value, fallbackKey := range map[string]string{
		"urn:":      "k1",
		"urn:isbn:": "k2",
		"urn::x":    "k3",
		"urn":       "k4",
		"URN:isbn":  "k5",
	} {
		s := identifier.Set{}
		s.Add(value, fallbackKey)

		if got := s[fallbackKey]; got != value {
			t.Errorf("%q: got key %q value %q", value, fallbackKey, got)
		}
	}

	// Fallback is normalised, and unnamed identifiers number from unknown-2.
	s = identifier.Set{}
	s.Add("a", "")
	s.Add("b", "  MY-ID ")
	s.Add("c", "")
	s.Add("d", "")

	want = identifier.Set{"unknown": "a", "my-id": "b", "unknown-2": "c", "unknown-3": "d"}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("%v, want %v", s, want)
	}

	// Unnamed numbering skips taken slots.
	s = identifier.Set{"unknown": "x", "unknown-2": "y"}
	s.Add("z", "")

	if got := s["unknown-3"]; got != "z" {
		t.Errorf("numbered %v", s)
	}
}
