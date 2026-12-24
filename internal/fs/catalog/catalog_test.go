package catalog_test

import (
	"errors"
	"os"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/fs/catalog"
	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func TestCatalogFollowsTheLibrary(t *testing.T) {
	dir := t.TempDir()

	lib, err := library.Open(library.Config{Root: dir + "/lib", InboxTemp: dir + "/tmp", IndexPath: dir + "/index.db"})
	epubtest.Must(t, err)
	t.Cleanup(func() { lib.Close() })

	books := catalog.New()
	epubtest.Must(t, lib.AddHook(books))

	h, err := lib.CreateIngest("")
	epubtest.Must(t, err)

	_, err = h.WriteAt(epubtest.Bytes(epubtest.Simple("Dune", "Frank Herbert"), nil), 0)
	epubtest.Must(t, err)

	old, err := h.Ingest()
	epubtest.Must(t, err)

	want := func(title string, version uint32) {
		t.Helper()

		if e, err := books.Get(old.ID()); err != nil || e.Title() != title || e.Version != version {
			t.Errorf("got %v, %v; want %q at version %d", e, err, title, version)
		}
	}
	want("Dune", 1)

	before := books.Snapshot()
	built := 0
	titles := func(s *catalog.Snapshot) string {
		return catalog.Derive(s, "titles", func() string {
			built++
			return s.Books[0].Title()
		})
	}

	if titles(before) != "Dune" || titles(books.Snapshot()) != "Dune" || built != 1 {
		t.Errorf("derived %d times with no change between, want once", built)
	}

	title := "Arrakis"
	_, err = lib.Edit(old.ID(), library.Edits{Title: &title})
	epubtest.Must(t, err)
	want("Arrakis", 2)

	if titles(books.Snapshot()) != "Arrakis" || titles(before) != "Dune" {
		t.Error("an edit must show in a new snapshot and leave the old one alone")
	}

	// Books loaded from a search are no newer than what events delivered.
	books.Load([]*library.Book{old})
	want("Arrakis", 2)

	epubtest.Must(t, lib.Delete(old.ID()))

	if _, err := books.Get(old.ID()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("deleted book: %v", err)
	}

	if n := len(books.Snapshot().Books); n != 0 {
		t.Errorf("snapshot after the delete holds %d books", n)
	}
}
