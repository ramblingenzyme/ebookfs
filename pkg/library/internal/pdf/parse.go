// Package pdf translates between pkg/pdf and the library's book model. It also
// applies rules of ebookfs's own:
//
//   - A PDF needs a title, though many have none. Ingest gives one its upload's
//     name. One with no author is allowed.
//   - A series position that is not a single number is read as 1. The file is
//     not changed.
//   - Changing a book's title clears its sort title, which described the old
//     title.
//   - The file's one author sort string is split into a sort name per author,
//     and joined again on write. splitSort and joinSort say how.
package pdf

import (
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

func (pdfFormat) Parse(path string) (*book.Bib, error) {
	b, err := pdffile.Open(path)
	if err != nil {
		return nil, err
	}
	defer b.Close()

	return bib(b)
}

func bib(b *pdffile.Book) (*book.Bib, error) {
	if b.Title == "" {
		return nil, formats.ErrNoTitle
	}

	bib := &book.Bib{
		Title:       b.Title,
		SortTitle:   b.SortTitle,
		Authors:     splitSort(b.Authors, b.AuthorSort),
		Description: b.Description,
		Language:    b.Language,
		Publisher:   b.Publisher,
		Rights:      b.Rights,
		Pubdate:     b.Pubdate(),
		Subjects:    b.Subjects,
		Series:      formats.ReadSeries(b.Series, seriesIndexPattern),
		Identifiers: b.Identifiers(),
	}
	for _, name := range b.Contributors {
		bib.Contributors = append(bib.Contributors, book.Contributor{Name: name})
	}

	return bib, nil
}
