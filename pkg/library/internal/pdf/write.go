package pdf

import (
	"slices"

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

	apply(f, e)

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

func apply(f *pdffile.Book, e book.Edits) {
	for _, field := range []struct {
		changed bool
		set     func()
	}{
		// Title runs before SortTitle, since a new title clears the sort title
		// that a SortTitle edit then sets.
		{e.Title != nil && *e.Title != f.Title, func() { f.Title, f.SortTitle = *e.Title, "" }},
		{e.SortTitle != nil, func() { f.SortTitle = *e.SortTitle }},
		{e.Description != nil, func() { f.Description = *e.Description }},
		{e.Language != nil, func() { f.Language = *e.Language }},
		{e.Publisher != nil, func() { f.Publisher = *e.Publisher }},
		{e.Rights != nil, func() { f.Rights = *e.Rights }},
		// Unchanged authors keep the file's sort string, which an edit would
		// otherwise clear if it did not split.
		{
			e.Authors != nil && !slices.Equal(*e.Authors, splitSort(f.Authors, f.AuthorSort)),
			func() { f.Authors, f.AuthorSort = names(*e.Authors), joinSort(*e.Authors) },
		},
		{e.Series != nil || e.SeriesIndex != nil, func() { f.Series = formats.EditSeries(f.Series, e) }},
		{e.Subjects != nil, func() { f.Subjects = *e.Subjects }},
		{e.Contributors != nil, func() { f.Contributors = contributors(*e.Contributors) }},
	} {
		if field.changed {
			field.set()
		}
	}
}

func contributors(cs []book.Contributor) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}

	return out
}
