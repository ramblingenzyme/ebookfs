package index

import (
	"os"
	"testing"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

func TestTextField(t *testing.T) {
	f := text("rights", func(b *book.Book) *string { return &b.Rights })

	b := &book.Book{Bib: book.Bib{Rights: "CC"}}
	if got := f.get(b); len(got) != 1 || got[0] != "CC" {
		t.Errorf("get = %v, want [CC]", got)
	}

	b.Bib.Rights = ""
	if got := f.get(b); got != nil {
		t.Errorf("get empty = %v, want nil", got)
	}

	b.Bib.Rights = "old"
	f.set(b, []string{"new"})

	if b.Bib.Rights != "new" {
		t.Errorf("set = %q, want new", b.Bib.Rights)
	}

	f.set(b, nil)

	if b.Bib.Rights != "" {
		t.Errorf("set nil = %q, want empty", b.Bib.Rights)
	}

	f.set(b, []string{})

	if b.Bib.Rights != "" {
		t.Errorf("set empty slice = %q, want empty", b.Bib.Rights)
	}
}

func TestIntegerField(t *testing.T) {
	f := integer("cover_size", func(b *book.Book) *int64 { return &b.CoverSize })

	b := &book.Book{Bib: book.Bib{CoverSize: 4096}}
	if got := f.get(b); len(got) != 1 || got[0] != "4096" {
		t.Errorf("get = %v, want [4096]", got)
	}

	b.Bib.CoverSize = 0
	if got := f.get(b); got != nil {
		t.Errorf("get zero = %v, want nil", got)
	}

	b.Bib.CoverSize = 1
	f.set(b, []string{"999"})

	if b.Bib.CoverSize != 999 {
		t.Errorf("set = %d, want 999", b.Bib.CoverSize)
	}

	f.set(b, nil)

	if b.Bib.CoverSize != 0 {
		t.Errorf("set nil = %d, want 0", b.Bib.CoverSize)
	}

	f.set(b, []string{"abc"})

	if b.Bib.CoverSize != 0 {
		t.Errorf("set invalid = %d, want 0", b.Bib.CoverSize)
	}
}

func TestStoredFields(t *testing.T) {
	b := &book.Book{
		Meta: book.Meta{ID: 1, Tags: []string{"scifi"}},
		Bib:  book.Bib{Rights: "MIT", Subjects: []string{"space"}, Fields: map[string][]string{"custom": {"val"}}},
	}

	m, err := storedFields(b)
	if err != nil {
		t.Fatal(err)
	}

	if m["tags"][0] != "scifi" {
		t.Errorf("tags = %v", m["tags"])
	}

	if m["subjects"][0] != "space" {
		t.Errorf("subjects = %v", m["subjects"])
	}

	if m["rights"][0] != "MIT" {
		t.Errorf("rights = %v", m["rights"])
	}

	if m["custom"][0] != "val" {
		t.Errorf("custom = %v", m["custom"])
	}
	// Zero-valued fields should be absent.
	if _, ok := m["cover_size"]; ok {
		t.Error("cover_size present for zero value")
	}
}

func TestStoredFieldsCollision(t *testing.T) {
	b := &book.Book{
		Meta: book.Meta{ID: 1},
		Bib:  book.Bib{Fields: map[string][]string{"tags": {"from-format"}}},
	}

	_, err := storedFields(b)
	if err == nil {
		t.Fatal("expected error on field collision")
	}
}

func TestTakeBookFields(t *testing.T) {
	b := &book.Book{Meta: book.Meta{ID: 1}}
	fields := map[string][]string{
		"tags":   {"a", "b"},
		"rights": {"MIT"},
		"custom": {"val"},
	}

	takeBookFields(b, fields)

	if len(b.Meta.Tags) != 2 || b.Meta.Tags[0] != "a" {
		t.Errorf("tags = %v", b.Meta.Tags)
	}

	if b.Bib.Rights != "MIT" {
		t.Errorf("rights = %q", b.Bib.Rights)
	}

	if len(b.Fields) != 1 || b.Fields["custom"][0] != "val" {
		t.Errorf("remaining fields = %v", b.Fields)
	}
}

func TestByBook(t *testing.T) {
	type row struct {
		id int64
		v  string
	}

	rows := []row{{1, "a"}, {1, "b"}, {2, "c"}}

	m, err := byBook(rows, nil, func(r row) (int64, string) { return r.id, r.v })
	if err != nil {
		t.Fatal(err)
	}

	if len(m[1]) != 2 || m[1][0] != "a" {
		t.Errorf("m[1] = %v", m[1])
	}

	if len(m[2]) != 1 || m[2][0] != "c" {
		t.Errorf("m[2] = %v", m[2])
	}

	// Propagates error.
	_, err = byBook[any, string](nil, os.ErrNotExist, nil)
	if err == nil {
		t.Error("byBook should propagate error")
	}
}

func TestOrEmpty(t *testing.T) {
	if got := orEmpty[string](nil); got == nil {
		t.Error("nil should become empty slice")
	}

	s := []int{1}
	if got := orEmpty(s); &got[0] != &s[0] {
		t.Error("non-nil should be identity")
	}
}

func TestSeriesFilterMatches(t *testing.T) {
	b := book.NewImmutableBook(&book.Book{
		Bib: book.Bib{Series: &book.SeriesRef{Name: "Foundation"}},
	})

	if !(SeriesFilter{"Foundation"}).matches(b) {
		t.Error("series match should be true")
	}

	if (SeriesFilter{"Other"}).matches(b) {
		t.Error("non-match should be false")
	}

	// No series → doesn't match non-empty filter.
	b2 := book.NewImmutableBook(&book.Book{Bib: book.Bib{Title: "Solo"}})
	if (SeriesFilter{"Any"}).matches(b2) {
		t.Error("book with no series should not match")
	}
}
