// Package epub translates between pkg/epub and the library's book model. It
// also applies rules of ebookfs's own:
//
//   - A book needs a title and at least one author, because the store builds
//     every path from them.
//   - A series position the spec disallows is read as 1. The file is not
//     changed.
package epub

import (
	"errors"
	"regexp"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

func (epubFormat) Parse(path string) (*book.Bib, error) {
	b, err := epubfile.Open(path)
	if err != nil {
		return nil, err
	}
	defer b.Close()

	return bib(b)
}

func bib(b *epubfile.Book) (*book.Bib, error) {
	if err := usable(b); err != nil {
		return nil, err
	}

	bib := read(b)
	formats.FixPosition(bib.Series, seriesIndexPattern)

	return &bib, nil
}

// read returns what the file holds, invalid values included, so that write can
// put back what an edit does not change.
func read(b *epubfile.Book) book.Bib {
	bib := book.Bib{
		Title:        b.Title,
		SortTitle:    b.SortTitle,
		Authors:      sliceutil.Map(b.Authors, func(a epubfile.Author) book.Author { return book.Author{Name: a.Name, SortName: a.SortName} }),
		Description:  b.Description,
		Language:     b.Language,
		Publisher:    b.Publisher,
		Rights:       b.Rights,
		Pubdate:      b.Pubdate(),
		Subjects:     b.Subjects,
		Contributors: sliceutil.Map(b.Contributors, func(c epubfile.Contributor) book.Contributor { return book.Contributor(c) }),
		Identifiers:  b.Identifiers(),
		CoverPath:    b.CoverPath(),
		// EpubSize is left to the library, which already stats the file.
	}
	if bib.CoverPath != "" {
		bib.CoverSize = b.Size(bib.CoverPath)
	}

	if b.Series != nil {
		bib.Series = &book.SeriesRef{Name: b.Series.Name, Index: b.Series.Index}
	}

	return bib
}

// seriesIndexPattern is EPUB 3.3 Appendix D.3.7's allowed value: "A single
// xsd:unsignedInt or series of decimal-separated numbers (e.g., 1 or 2.2.1)."
var seriesIndexPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

func usable(b *epubfile.Book) error {
	if b.Title == "" {
		return errors.New("no title")
	}

	if len(b.Authors) == 0 {
		return errors.New("no authors")
	}

	return nil
}
