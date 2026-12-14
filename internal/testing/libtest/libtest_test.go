package libtest

import (
	"slices"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestOpenWithKeepsSeededIDAndDateAdded(t *testing.T) {
	added := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	tags := []string{"b", "a"}
	lib := OpenWith(t,
		Seed{
			ID: 42, DateAdded: added, Title: "Seeded", Authors: []string{"Alice"},
			Edits: library.Edits{Tags: &tags},
		},
		Seed{ID: 7, Title: "Undated", Authors: []string{"Bob"}},
	)

	b := Get(t, lib, 42)
	if !b.DateAdded().Equal(added) || b.Title() != "Seeded" || !slices.Equal(b.Tags(), tags) {
		t.Errorf("got %q added %v tags %q", b.Title(), b.DateAdded(), b.Tags())
	}

	if Get(t, lib, 7).DateAdded().IsZero() {
		t.Error("seed without a DateAdded has none")
	}

	if got := Ingest(t, lib, "Fresh", "Bob").ID(); got <= 42 {
		t.Errorf("ingest after seeding issued id %d, want above 42", got)
	}
}
