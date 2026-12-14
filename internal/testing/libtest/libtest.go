// Package libtest opens real libraries for the tests of packages that consume
// pkg/library. It holds what internal/testing/util cannot, since util must not
// import library.
package libtest

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ramblingenzyme/ebookfs/internal/testing/util"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

func Open(t testing.TB) *library.Library {
	t.Helper()
	return OpenWith(t)
}

// Seed is a book written to disk before the library opens, for a test that
// needs what ingest assigns: the id and the date added.
type Seed struct {
	ID        int64
	DateAdded time.Time // whole seconds; the store truncates finer ones
	Title     string
	Authors   []string
	// Tags go into meta.toml as a hand edit would, so they skip the checks
	// Library.Edit applies.
	Tags []string
	// Epub replaces the file built from Title and Authors, for a seed that
	// needs metadata that file lacks.
	Epub  []byte
	Edits library.Edits // applied through Library.Edit once the library opens
}

// OpenWith opens a library over the seeds. Its startup reindex reads them as
// it would any book directory, so each Book a test sees is one the library
// produced.
func OpenWith(t testing.TB, seeds ...Seed) *library.Library {
	t.Helper()

	cfg := util.TestConfig(t)
	for _, s := range seeds {
		writeSeed(t, cfg.Root, s)
	}

	lib, err := library.Open(library.Config(cfg))
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}

	t.Cleanup(func() { lib.Close() })

	for _, s := range seeds {
		if _, err := lib.Get(s.ID); err != nil {
			t.Fatalf("seed %d was not indexed: %v", s.ID, err)
		}

		if reflect.ValueOf(s.Edits).IsZero() {
			continue
		}

		if _, err := lib.Edit(s.ID, s.Edits); err != nil {
			t.Fatalf("seed %d: Edit: %v", s.ID, err)
		}
	}

	return lib
}

// The keys are meta.toml's on-disk names. A rename in the store fails every
// seeded test rather than passing silently, since the reindex rejects an id of
// zero.
type seedMeta struct {
	ID        int64     `toml:"id"`
	DateAdded time.Time `toml:"date_added"`
	Tags      []string  `toml:"custom_tags"`
}

func writeSeed(t testing.TB, root string, s Seed) {
	t.Helper()

	dir := filepath.Join(root, strconv.FormatInt(s.ID, 10))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	added := s.DateAdded
	if added.IsZero() {
		added = time.Now()
	}

	meta, err := toml.Marshal(seedMeta{ID: s.ID, DateAdded: added, Tags: s.Tags})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "meta.toml"), meta, 0o644); err != nil {
		t.Fatal(err)
	}

	epub := s.Epub
	if epub == nil {
		epub = util.BuildTestEpub(t, s.Title, s.Authors...)
	}

	if err := os.WriteFile(filepath.Join(dir, "book.epub"), epub, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Book returns the book a library of its own produces from s, for a test that
// needs a book but not the library it came from.
func Book(t testing.TB, s Seed) *library.Book {
	t.Helper()
	return Get(t, OpenWith(t, s), s.ID)
}

// Get fetches a book the test knows exists.
func Get(t testing.TB, lib *library.Library, id int64) *library.Book {
	t.Helper()

	b, err := lib.Get(id)
	if err != nil {
		t.Fatalf("Get(%d): %v", id, err)
	}

	return b
}

func Ingest(t testing.TB, lib *library.Library, title string, authors ...string) *library.Book {
	t.Helper()
	return IngestEpub(t, lib, util.BuildTestEpub(t, title, authors...))
}

func IngestEpub(t testing.TB, lib *library.Library, data []byte) *library.Book {
	t.Helper()

	h, err := lib.CreateIngest()
	if err != nil {
		t.Fatalf("CreateIngest: %v", err)
	}

	if _, err := h.WriteAt(data, 0); err != nil {
		t.Fatalf("WriteAt: %v", err)
	}

	b, err := h.Ingest()
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}

	return b
}
