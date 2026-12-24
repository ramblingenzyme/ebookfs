package epub

import (
	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// Rewrite applies e to the epub at epubPath and returns the book's metadata
// as read back from the file.
func Rewrite(epubPath string, e book.Edits) (*book.Bib, error) {
	f, err := epubfile.Open(epubPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if err := edit(f, e); err != nil {
		return nil, err
	}

	// Save loads the rewritten file into f, so bib reads what it now holds.
	if err := f.Save(); err != nil {
		return nil, err
	}

	return bib(f)
}

// edit applies e to f in memory.
func edit(f *epubfile.Book, e book.Edits) error {
	if e.HasCoverEdit() {
		if err := f.SetCover(*e.Cover); err != nil {
			return err
		}
	}

	if !e.HasBibEdits() {
		return nil
	}

	apply(f, e)
	// Checked before Save, since setting a sort title on a package with no
	// dc:title adds an empty title element.
	return usable(f)
}

func apply(f *epubfile.Book, e book.Edits) {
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
		{e.Authors != nil, func() { f.Authors = authors(*e.Authors) }},
		{e.Series != nil || e.SeriesIndex != nil, func() { f.Series = formats.EditSeries(f.Series, e) }},
		{e.Subjects != nil, func() { f.Subjects = *e.Subjects }},
		{e.Contributors != nil, func() { f.Contributors = contributors(*e.Contributors) }},
	} {
		if field.changed {
			field.set()
		}
	}
}

func authors(as []book.Author) []epubfile.Author {
	out := make([]epubfile.Author, len(as))
	for i, a := range as {
		out[i] = epubfile.Author{Name: a.Name, SortName: a.SortName}
	}

	return out
}

func contributors(cs []book.Contributor) []epubfile.Contributor {
	out := make([]epubfile.Contributor, len(cs))
	for i, c := range cs {
		out[i] = epubfile.Contributor{Name: c.Name, Role: c.Role}
	}

	return out
}
