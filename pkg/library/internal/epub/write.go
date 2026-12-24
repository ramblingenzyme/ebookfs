package epub

import (
	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

func (epubFormat) Rewrite(path string, e book.Edits) (*book.Bib, error) {
	f, err := epubfile.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if e.HasCoverEdit() {
		if err := f.SetCover(*e.Cover); err != nil {
			return nil, err
		}
	}

	write(f, e.Apply(read(f)))

	// Checked before Save, so a refused edit leaves the file alone.
	if err := usable(f); err != nil {
		return nil, err
	}

	// Save loads the rewritten file into f, so bib reads what it now holds.
	if err := f.Save(); err != nil {
		return nil, err
	}

	return bib(f)
}

func write(f *epubfile.Book, b book.Bib) {
	f.Title = b.Title
	f.SortTitle = b.SortTitle
	f.Description = b.Description
	f.Language = b.Language
	f.Publisher = b.Publisher
	f.Rights = b.Rights
	f.Authors = sliceutil.Map(b.Authors, func(a book.Author) epubfile.Author { return epubfile.Author{Name: a.Name, SortName: a.SortName} })
	f.Subjects = b.Subjects
	f.Contributors = sliceutil.Map(b.Contributors, func(c book.Contributor) epubfile.Contributor { return epubfile.Contributor(c) })

	f.Series = nil
	if b.Series != nil {
		f.Series = &epubfile.Series{Name: b.Series.Name, Index: b.Series.Index}
	}
}
