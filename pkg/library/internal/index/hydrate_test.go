package index

import (
	"maps"
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/drift"
)

func TestQueryBatchLoadsMultipleBooks(t *testing.T) {
	idx := openTestIndex(t)

	// Three books with distinct authors, tags, and identifiers: the batch loading
	// path must hydrate each book correctly from the same three batch queries, not
	// misattribute rows between books.
	books := []*book.Book{
		book.NewBook(
			book.Bib{
				Title:       "Alpha",
				Authors:     []book.Author{{Name: "Alice", SortName: "Alice"}, {Name: "Ariel", SortName: "Ariel"}},
				Identifiers: map[string]string{"isbn": "111"},
			},
			book.Meta{ID: 1, Tags: []string{"fiction", "sci-fi"}},
			book.File{Path: "A/Alpha (1)/alpha.epub"},
		),
		book.NewBook(
			book.Bib{
				Title:       "Beta",
				Authors:     []book.Author{{Name: "Bob", SortName: "Bob"}},
				Identifiers: map[string]string{"isbn": "222", "doi": "10.1234/beta"},
			},
			book.Meta{ID: 2, Tags: []string{"non-fiction"}},
			book.File{Path: "B/Beta (2)/beta.epub"},
		),
		book.NewBook(
			book.Bib{
				Title:       "Gamma",
				Authors:     []book.Author{{Name: "Carol", SortName: "Carol"}, {Name: "Charlie", SortName: "Charlie"}, {Name: "Cecil", SortName: "Cecil"}},
				Identifiers: map[string]string{},
			},
			book.Meta{ID: 3},
			book.File{Path: "C/Gamma (3)/gamma.epub"},
		),
	}
	for _, b := range books {
		storeInIndex(t, idx, b)
	}

	got, err := idx.Search(Query{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}

	for _, b := range got {
		switch b.Meta.ID {
		case int64(1):
			if len(b.Authors) != 2 || b.Authors[0].Name != "Alice" || b.Authors[1].Name != "Ariel" {
				t.Errorf("book 1 authors = %v, want [Alice, Ariel]", b.Authors)
			}

			if !slices.Equal(b.Meta.Tags, []string{"fiction", "sci-fi"}) {
				t.Errorf("book 1 tags = %v, want [fiction, sci-fi]", b.Meta.Tags)
			}

			if b.Identifiers["isbn"] != "111" {
				t.Errorf("book 1 isbn = %q, want 111", b.Identifiers["isbn"])
			}

			if len(b.Identifiers) != 1 {
				t.Errorf("book 1 identifiers = %v, want 1 entry", b.Identifiers)
			}
		case int64(2):
			if len(b.Authors) != 1 || b.Authors[0].Name != "Bob" {
				t.Errorf("book 2 authors = %v, want [Bob]", b.Authors)
			}

			if !slices.Equal(b.Meta.Tags, []string{"non-fiction"}) {
				t.Errorf("book 2 tags = %v, want [non-fiction]", b.Meta.Tags)
			}

			if b.Identifiers["isbn"] != "222" || b.Identifiers["doi"] != "10.1234/beta" {
				t.Errorf("book 2 identifiers = %v", b.Identifiers)
			}
		case int64(3):
			if len(b.Authors) != 3 || b.Authors[0].Name != "Carol" || b.Authors[2].Name != "Cecil" {
				t.Errorf("book 3 authors = %v, want [Carol, Charlie, Cecil]", b.Authors)
			}

			if len(b.Meta.Tags) != 0 {
				t.Errorf("book 3 tags = %v, want empty", b.Meta.Tags)
			}

			if len(b.Identifiers) != 0 {
				t.Errorf("book 3 identifiers = %v, want empty", b.Identifiers)
			}
		default:
			t.Errorf("unexpected book id %d", b.Meta.ID)
		}
	}
}

// Fields are written by both Rebuild and Put, so each path is checked. Values
// keep their order, a Put replaces the whole set, and a delete cascades. The
// book's own fields share book_fields but come back on the book, not in
// Fields; tags and subjects in their source order, which is not alphabetical.
func TestFieldsRoundTrip(t *testing.T) {
	idx := openTestIndex(t)

	rebuilt := newBook(1, "Rebuilt")
	rebuilt.Fields = map[string][]string{
		"keywords":   {"zeta", "alpha", "mu"},
		"page_count": {"312"},
	}
	rebuilt.Rights = "CC BY 4.0"
	rebuilt.CoverPath = "OEBPS/cover.jpg"
	rebuilt.CoverSize = 48213
	rebuilt.Meta.Tags = []string{"to-read", "classic"}
	rebuilt.Subjects = []string{"Science Fiction", "Robots"}
	bare := newBook(2, "Bare")

	if err := idx.Rebuild(bookPaths(rebuilt, bare), nil, 2); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	got := wantFields(t, idx, 1, rebuilt.Fields)
	if got.Rights != rebuilt.Rights || got.CoverPath != rebuilt.CoverPath || got.CoverSize != rebuilt.CoverSize {
		t.Errorf("book 1 rights, cover = %q, %q, %d; want %q, %q, %d",
			got.Rights, got.CoverPath, got.CoverSize, rebuilt.Rights, rebuilt.CoverPath, rebuilt.CoverSize)
	}

	if !slices.Equal(got.Meta.Tags, rebuilt.Meta.Tags) || !slices.Equal(got.Subjects, rebuilt.Subjects) {
		t.Errorf("book 1 tags, subjects = %v, %v; want %v, %v", got.Meta.Tags, got.Subjects, rebuilt.Meta.Tags, rebuilt.Subjects)
	}

	wantFields(t, idx, 2, nil)

	put := newBook(1, "Rebuilt")
	put.Fields = map[string][]string{"page_count": {"320"}}
	storeInIndex(t, idx, put)

	if got := wantFields(t, idx, 1, put.Fields); got.Rights != "" || got.CoverPath != "" || got.CoverSize != 0 {
		t.Errorf("book 1 kept rights, cover = %q, %q, %d after a Put without them", got.Rights, got.CoverPath, got.CoverSize)
	}

	collides := newBook(1, "Rebuilt")
	collides.Fields = map[string][]string{fieldTags: {"mine"}}

	if err := mustMarkPending(t, idx).Put(collides, drift.PathInfo{}); err == nil {
		t.Error("Put with a format field named like a book field succeeded, want error")
	}

	if err := mustMarkPending(t, idx).Delete(1); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	var n int
	if err := idx.db.QueryRow("SELECT COUNT(*) FROM book_fields").Scan(&n); err != nil {
		t.Fatalf("count book_fields: %v", err)
	}

	if n != 0 {
		t.Errorf("book_fields has %d rows after delete, want 0", n)
	}
}

func wantFields(t *testing.T, idx *Index, id int64, want map[string][]string) *book.Book {
	t.Helper()

	b, err := idx.Get(id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}

	if !maps.EqualFunc(b.Fields, want, slices.Equal) {
		t.Errorf("book %d fields = %v, want %v", id, b.Fields, want)
	}

	return b
}
