package views

import (
	"fmt"
	"sync"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// A requery once rewrote the results listing outside the registry lock, so it
// raced registry events with concurrent map writes. Run under -race. The last
// requery must also settle on exactly the matching books.
func TestRequeryRacingRegistryEvents(t *testing.T) {
	const perTag = 20

	books := taggedBooks(t, perTag, "sci-fi", "fantasy")
	d := newSearch(t, 0, 0)
	h := d.allocateHandle()

	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range 200 {
			tag := []string{"sci-fi", "fantasy"}[i%2]
			h.executeSearch(library.Query{Tags: []string{tag}}, "tag:"+tag)
		}
	})
	wg.Go(func() {
		for i := range 200 {
			h.reg.Load(books[i%len(books)])
		}
	})
	wg.Go(func() {
		for range 200 {
			_ = h.currentQueryText()
			_ = h.lastQuery()
		}
	})
	wg.Wait()

	h.executeSearch(library.Query{Tags: []string{"sci-fi"}}, "tag:sci-fi")

	if got := len(h.results.Children()); got != perTag {
		t.Errorf("results list %d books, want %d", got, perTag)
	}
}

// taggedBooks files n books under each tag in a real library, since a Book
// can only come from one.
func taggedBooks(t *testing.T, n int, tags ...string) []*library.Book {
	t.Helper()

	dir := t.TempDir()

	l, err := library.Open(library.Config{Root: dir + "/lib", InboxTemp: dir + "/tmp", IndexPath: dir + "/index.db"})
	epubtest.Must(t, err)
	t.Cleanup(func() { l.Close() })

	var books []*library.Book

	for i := range n * len(tags) {
		h, err := l.CreateIngest("")
		epubtest.Must(t, err)

		_, err = h.WriteAt(epubtest.Stored(epubtest.Simple(fmt.Sprint("Book ", i), "A"), nil), 0)
		epubtest.Must(t, err)

		b, err := h.Ingest()
		epubtest.Must(t, err)

		b, err = l.Edit(b.ID(), library.Edits{Tags: &[]string{tags[i%len(tags)]}})
		epubtest.Must(t, err)

		books = append(books, b)
	}

	return books
}
