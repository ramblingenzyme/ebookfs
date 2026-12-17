package epub_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/epub"
)

// Library.Edit validates first, so only a caller that skips it reaches this
// check.
func TestRewriteValidatesBeforeWriting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A"), nil))

	before, err := os.Stat(p)
	epubtest.Must(t, err)

	if _, err := epub.Rewrite(p, &book.Book{File: book.File{Path: p}}, book.Edits{Title: new("   ")}); err == nil {
		t.Fatal("Rewrite accepted a blank title")
	}

	if after, err := os.Stat(p); err != nil || !os.SameFile(before, after) {
		t.Error("a refused edit rewrote the epub")
	}
}

// The index can name a series the file lacks, as after a hand edit. An
// index-only edit then has no name to carry over, so it adds no series.
func TestSeriesIndexEditWithoutASeriesInTheFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A"), nil))

	b := &book.Book{File: book.File{Path: p}, Bib: book.Bib{Series: &book.SeriesRef{Name: "Saga", Index: "1"}}}

	bib, err := epub.Rewrite(p, b, book.Edits{SeriesIndex: new("4")})
	epubtest.Must(t, err)

	if bib.Series != nil {
		t.Errorf("series = %+v, want none", bib.Series)
	}
}
