package epub_test

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/epub"
)

// A position D.3.7 disallows is read as 1, but only an edit of it changes the
// file.
func TestInvalidPositionSurvivesOtherEdits(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", `<dc:title>T</dc:title><dc:creator>A</dc:creator>
<meta name="calibre:series" content="S"/><meta name="calibre:series_index" content="1a"/>`), nil))

	for _, step := range []struct {
		e          book.Edits
		read, held string
	}{
		{book.Edits{Publisher: new("P")}, "1", "1a"},
		{book.Edits{Series: new("R")}, "1", "1a"},
		{book.Edits{SeriesIndex: new("2")}, "2", "2"},
	} {
		bib, err := epub.NewFormat().Rewrite(p, step.e)
		epubtest.Must(t, err)

		f, err := epubfile.Open(p)
		epubtest.Must(t, err)

		if held := f.Series.Index; bib.Series.Index != step.read || held != step.held {
			t.Errorf("position read as %q, held as %q; want %q, %q", bib.Series.Index, held, step.read, step.held)
		}

		f.Close()
	}
}
