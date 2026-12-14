package index

import (
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// One index taken from empty, to two books, to a book that drops a tag. The
// last step checks a replaced tag is no longer counted.
func TestStats(t *testing.T) {
	idx := openTestIndex(t)

	s, err := idx.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if s.Books != 0 || s.Authors != 0 || s.Series != 0 || s.Tags != 0 || s.TotalSize != 0 {
		t.Errorf("Stats on empty index = %+v, want all zero", s)
	}

	if !s.LastAdded.IsZero() || !s.LastModified.IsZero() {
		t.Errorf("Stats on empty index = %+v, want zero timestamps", s)
	}

	b1 := book.NewBook(
		book.Bib{
			Title:   "First",
			Authors: []book.Author{{Name: "Alice", SortName: "Alice"}},
			Series:  &book.SeriesRef{Name: "EPIC", Index: "1"},
		},
		book.Meta{ID: 1, Tags: []string{"sci-fi", "space"}},
		book.File{Path: "A/First (1)/book.epub"},
	)
	b2 := book.NewBook(
		book.Bib{
			Title:   "Second",
			Authors: []book.Author{{Name: "Alice", SortName: "Alice"}, {Name: "Bob", SortName: "Bob"}},
			Series:  &book.SeriesRef{Name: "EPIC", Index: "2"},
		},
		book.Meta{ID: 2, Tags: []string{"sci-fi"}},
		book.File{Path: "A/Second (2)/book.epub"},
	)

	storeInIndexSized(t, idx, b1, 100)
	storeInIndexSized(t, idx, b2, 250)

	s, err = idx.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if s.Books != 2 {
		t.Errorf("Books = %d, want 2", s.Books)
	}

	if s.Authors != 2 {
		t.Errorf("Authors = %d, want 2 (Alice, Bob)", s.Authors)
	}

	if s.Series != 1 {
		t.Errorf("Series = %d, want 1 (EPIC)", s.Series)
	}

	if s.Tags != 2 {
		t.Errorf("Tags = %d, want 2 (sci-fi, space)", s.Tags)
	}

	if s.TotalSize != 350 {
		t.Errorf("TotalSize = %d, want 350", s.TotalSize)
	}

	if s.LastAdded.IsZero() || s.LastModified.IsZero() {
		t.Errorf("Stats = %+v, want non-zero timestamps", s)
	}

	b1.Meta.Tags = []string{"sci-fi"}
	storeInIndexSized(t, idx, b1, 100)

	s, err = idx.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if s.Tags != 1 {
		t.Errorf("Tags = %d, want 1 (space should be swept)", s.Tags)
	}
}

// The sort names here are the reverse of the display names, so an authors
// listing ordered by the wrong column fails.
//
// A value nothing points at is absent rather than a zero-count row, since the
// listings join through the book tables. Every write path prunes orphans, so
// these are inserted directly.
func TestFacetListings(t *testing.T) {
	idx := openTestIndex(t)

	b1 := makeAuthoredBook(1, "First", book.Author{Name: "Alice Zeta", SortName: "Zeta, Alice"})
	b1.Series = &book.SeriesRef{Name: "EPIC", Index: "1"}
	b1.Meta.Tags = []string{"space", "sci-fi"}

	b2 := makeAuthoredBook(2, "Second",
		book.Author{Name: "Alice Zeta", SortName: "Zeta, Alice"},
		book.Author{Name: "Bob Alpha", SortName: "Alpha, Bob"})
	b2.Meta.Tags = []string{"sci-fi"}

	storeInIndex(t, idx, b1)
	storeInIndex(t, idx, b2)

	for _, stmt := range []string{
		"INSERT INTO series (name) VALUES ('Lost')",
	} {
		if _, err := idx.db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	tests := []struct {
		name string
		list func() ([]Facet, error)
		want []Facet
	}{
		{"authors", idx.ListAuthors, []Facet{{"Bob Alpha", 1}, {"Alice Zeta", 2}}},
		{"series", idx.ListSeries, []Facet{{"EPIC", 1}}},
		{"tags", idx.ListTags, []Facet{{"sci-fi", 2}, {"space", 1}}},
	}
	for _, tt := range tests {
		got, err := tt.list()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if !slices.Equal(got, tt.want) {
			t.Errorf("%s = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Two books may file one author differently. Each keeps its own sort name, and
// the facet lists the author once, sorted by the least of them whichever book
// was written first.
func TestAuthorSortNamesArePerBook(t *testing.T) {
	idx := openTestIndex(t)

	first := makeAuthoredBook(1, "First", book.Author{Name: "Terry Pratchett", SortName: "Pratchett, Terry"})
	second := makeAuthoredBook(2, "Second", book.Author{Name: "Terry Pratchett", SortName: "Discworld, Terry"})
	other := makeAuthoredBook(3, "Third", book.Author{Name: "Neil Gaiman", SortName: "Gaiman, Neil"})

	for _, b := range []*book.Book{first, second, other} {
		storeInIndex(t, idx, b)
	}

	for _, want := range []*book.Book{first, second} {
		got, err := idx.Get(want.Meta.ID)
		if err != nil {
			t.Fatalf("Get(%d): %v", want.Meta.ID, err)
		}

		if !slices.Equal(got.Authors, want.Authors) {
			t.Errorf("book %d authors = %v, want %v", want.Meta.ID, got.Authors, want.Authors)
		}
	}

	got, err := idx.ListAuthors()
	if err != nil {
		t.Fatalf("ListAuthors: %v", err)
	}

	if want := []Facet{{"Terry Pratchett", 2}, {"Neil Gaiman", 1}}; !slices.Equal(got, want) {
		t.Errorf("ListAuthors = %v, want %v (Discworld sorts before Gaiman)", got, want)
	}
}
