package fs

import (
	"fmt"
	"sync"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/fs/book"
	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// Results kept from before an edit or a new query must not outlast it. Run
// under -race.
func TestResultsFollowQueriesAndEdits(t *testing.T) {
	dir := t.TempDir()

	lib, err := library.Open(library.Config{Root: dir + "/lib", InboxTemp: dir + "/tmp", IndexPath: dir + "/index.db"})
	epubtest.Must(t, err)
	t.Cleanup(func() { lib.Close() })

	books := catalog.New()
	epubtest.Must(t, lib.AddHook(books))

	const count = 10

	for i := range count {
		h, err := lib.CreateIngest("")
		epubtest.Must(t, err)

		_, err = h.WriteAt(epubtest.Stored(epubtest.Simple(fmt.Sprint("Book ", i), "A"), nil), 0)
		epubtest.Must(t, err)

		_, err = h.Ingest()
		epubtest.Must(t, err)
	}

	d := newSearchDir(&book.Source{Catalog: books, Library: lib}, lib, 0, 0)
	h := d.allocateHandle()
	query := func(tag string) { h.setQuery(library.Query{Tags: []string{tag}}, "tag:"+tag) }

	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range 100 {
			query([]string{"a", "b"}[i%2])
		}
	})
	wg.Go(func() {
		for id := range int64(count) {
			if _, err := lib.Edit(id+1, library.Edits{Tags: &[]string{"a"}}); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Go(func() {
		for range 100 {
			if _, err := h.resultsDir().List(); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()

	for tag, want := range map[string]int{"a": count, "b": 0} {
		query(tag)

		if nodes, err := h.resultsDir().List(); err != nil || len(nodes) != want {
			t.Errorf("tag:%s lists %d books, %v; want %d", tag, len(nodes), err, want)
		}
	}

	epubtest.Must(t, lib.Delete(1))
	query("a")

	if _, err := h.resultsDir().List(); err != nil {
		t.Fatal(err)
	}

	epubtest.Must(t, lib.Delete(2))

	if nodes, _ := h.resultsDir().List(); len(nodes) != count-2 {
		t.Errorf("results list %d books after two deletes, want %d", len(nodes), count-2)
	}
}
