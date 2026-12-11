package epub

import (
	"github.com/ramblingenzyme/ebookfs/internal/book"
	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// Rewrite applies e to the epub at epubPath and returns the book's metadata
// as read back from the file. If e names no field, it returns b.Bib without
// opening the file. Every check runs before anything is written.
//
// b.Path is relative to the store root, so the caller passes the full path
// as epubPath.
func Rewrite(epubPath string, b *book.Book, e book.Edits) (book.Bib, error) {
	if !e.HasCoverEdit() && !e.HasBibEdits() {
		return b.Bib, nil
	}

	// Library.Edit validates e too. This catches a caller that skipped it.
	if v := book.Validate(e, b); v != nil {
		return book.Bib{}, v
	}

	f, err := epubfile.Open(epubPath)
	if err != nil {
		return book.Bib{}, err
	}
	defer f.Close()

	if err := edit(f, e); err != nil {
		return book.Bib{}, err
	}

	if err := f.Save(); err != nil {
		return book.Bib{}, err
	}

	// Read from the file rather than returning b, which came from the index
	// and may be out of date. Save has already loaded the rewritten file into
	// f, so this reads from memory.
	bib, err := bib(f)
	if err != nil {
		return book.Bib{}, err
	}

	return *bib, nil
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
	formats.Fields{
		Title:       &f.Title,
		SortTitle:   &f.SortTitle,
		Description: &f.Description,
		Language:    &f.Language,
		Publisher:   &f.Publisher,
		Rights:      &f.Rights,
		Subjects:    &f.Subjects,
	}.Apply(e)

	if e.Series != nil || e.SeriesIndex != nil {
		f.Series = (*epubfile.Series)((*formats.Series)(f.Series).Edit(e))
	}

	if e.Authors != nil {
		f.Authors = authors(*e.Authors)
	}

	if e.Contributors != nil {
		f.Contributors = contributors(*e.Contributors)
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
