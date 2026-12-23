package epub_test

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/epub"
)

// The index can name a series the file lacks, as after a hand edit. An
// index-only edit then has no name to carry over, so it adds no series.
func TestSeriesIndexEditWithoutASeriesInTheFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A"), nil))

	bib, err := epub.Rewrite(p, book.Edits{SeriesIndex: new("4")})
	epubtest.Must(t, err)

	if bib.Series != nil {
		t.Errorf("series = %+v, want none", bib.Series)
	}
}
