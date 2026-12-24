package pdf

import (
	"slices"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

func (pdfFormat) Rewrite(path string, e book.Edits) (*book.Bib, error) {
	f, err := pdffile.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	write(f, e.Apply(read(f)))

	// Checked before Save, so a refused edit leaves the file alone.
	if f.Title == "" {
		return nil, formats.ErrNoTitle
	}

	// Save loads the rewritten file into f, so bib reads what it now holds.
	if err := f.Save(); err != nil {
		return nil, err
	}

	return bib(f)
}

func write(f *pdffile.Book, b book.Bib) {
	f.Title = b.Title
	f.SortTitle = b.SortTitle
	f.Description = b.Description
	f.Language = b.Language
	f.Publisher = b.Publisher
	f.Rights = b.Rights
	f.Subjects = b.Subjects
	f.Contributors = sliceutil.Map(b.Contributors, func(c book.Contributor) string { return c.Name })

	// Unchanged authors keep the file's sort string, which would otherwise be
	// cleared if it did not split.
	if !slices.Equal(b.Authors, splitSort(f.Authors, f.AuthorSort)) {
		f.Authors, f.AuthorSort = names(b.Authors), joinSort(b.Authors)
	}

	f.Series = nil
	if b.Series != nil {
		f.Series = &pdffile.Series{Name: b.Series.Name, Index: b.Series.Index}
	}
}
