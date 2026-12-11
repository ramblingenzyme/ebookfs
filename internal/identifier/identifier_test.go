package identifier

import (
	"maps"
	"testing"
)

func TestAdd(t *testing.T) {
	type id struct {
		value, fallback string
		stated          []string
	}

	for name, tc := range map[string]struct {
		ids  []id
		want Set
	}{
		"stated scheme wins":            {[]id{{"urn:uuid:A1", "pub-id", []string{" Calibre "}}}, Set{"calibre": "urn:uuid:A1"}},
		"blank stated scheme skipped":   {[]id{{"10.1/x", "", []string{"", "DOI"}}}, Set{"doi": "10.1/x"}},
		"urn defers to the next":        {[]id{{"978", "", []string{"URN", "ISBN"}}}, Set{"isbn": "978"}},
		"urn defers to the value":       {[]id{{"URN:ISBN:978", "pub-id", []string{"URN"}}}, Set{"isbn": "978"}},
		"fallback":                      {[]id{{"978", "Pub-ID", nil}}, Set{"pub-id": "978"}},
		"unnamed are numbered":          {[]id{{"a", "", nil}, {"b", "", nil}, {"c", "", nil}}, Set{"unknown": "a", "unknown-2": "b", "unknown-3": "c"}},
		"first wins":                    {[]id{{"a", "", []string{"isbn"}}, {"b", "", []string{"isbn"}}}, Set{"isbn": "a"}},
		"empty value ignored":           {[]id{{"", "pub-id", []string{"isbn"}}}, Set{}},
		"urn with no rest is not a URN": {[]id{{"urn:isbn:", "pub-id", nil}}, Set{"pub-id": "urn:isbn:"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := Set{}
			for _, i := range tc.ids {
				got.Add(i.value, i.fallback, i.stated...)
			}

			if !maps.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
