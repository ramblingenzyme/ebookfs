package library_test

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library"
)

// Writers race on one book, two of them read-modify-writing the same field.
// The per-book lock must serialize them, or an append or a field is lost.
func TestConcurrentEditsLoseNothing(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	id := mustIngest(t, l, epubtest.Simple("Race", "A")).ID()

	const rounds = 10

	var wg sync.WaitGroup

	for w := range 2 {
		wg.Go(func() {
			for i := range rounds {
				_, _, err := l.Update(id, func(b *library.Book) *library.Edits {
					return &library.Edits{Tags: new(append(b.Tags(), fmt.Sprintf("w%d-%d", w, i)))}
				})
				if err != nil {
					t.Error(err)
				}
			}
		})
	}

	wg.Go(func() {
		for i := range rounds {
			if err := errOf(l.Edit(id, library.Edits{Publisher: new(fmt.Sprint("P", i))})); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Go(func() {
		for i := range rounds {
			if err := errOf(l.Edit(id, library.Edits{Description: new(fmt.Sprint("D", i))})); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()

	check := func(stage string) {
		b, err := l.Get(id)
		epubtest.Must(t, err)

		if n := len(b.Tags()); n != 2*rounds {
			t.Errorf("%s: %d tags, want %d: %v", stage, n, 2*rounds, b.Tags())
		}

		if b.Publisher() != fmt.Sprint("P", rounds-1) || b.Description() != fmt.Sprint("D", rounds-1) {
			t.Errorf("%s: publisher %q description %q", stage, b.Publisher(), b.Description())
		}
	}

	check("live")
	l.Close()

	l = open(t, dir)

	check("reopened")
	epubtest.Must(t, l.Reindex())
	check("reindexed")
}

// One upload sent several times at once lands once. The rest are duplicates,
// and none leaves a second directory on disk.
func TestConcurrentIngestOfOneBook(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir)
	data := epubtest.Bytes(epubtest.Simple("Twice", "A"), nil)

	errs := make([]error, 8)

	var wg sync.WaitGroup

	for i := range errs {
		wg.Go(func() { errs[i] = errOf(ingest(l, data)) })
	}

	wg.Wait()

	if ok := slices.Index(errs, nil); ok < 0 || slices.Index(errs[ok+1:], nil) >= 0 {
		t.Fatalf("want exactly one success: %v", errs)
	}

	for _, err := range errs {
		if err != nil && !errors.Is(err, library.ErrDuplicate) {
			t.Errorf("want ErrDuplicate, got %v", err)
		}
	}

	if all, _ := l.Search(library.Query{}); len(all) != 1 {
		t.Errorf("%d books indexed", len(all))
	}

	var epubs []string

	epubtest.Must(t, filepath.WalkDir(config(dir).Root, func(p string, d fs.DirEntry, err error) error {
		if filepath.Ext(p) == ".epub" {
			epubs = append(epubs, p)
		}

		return err
	}))

	if len(epubs) != 1 {
		t.Errorf("epubs on disk: %v", epubs)
	}
}
