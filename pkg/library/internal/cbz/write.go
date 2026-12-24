package cbz

import (
	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	cbzfile "github.com/ramblingenzyme/ebookfs/pkg/cbz"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

func (cbzFormat) Rewrite(path string, e book.Edits) (*book.Bib, error) {
	f, err := cbzfile.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	held := read(f)
	if f.Title == "" && e.Title != nil && *e.Title == issueTitle(&held) {
		e.Title = nil
	}

	write(f, e.Apply(held))

	// Checked before Save, so a refused edit leaves the file alone.
	if _, err := bib(f); err != nil {
		return nil, err
	}

	// Save loads the rewritten file into f, so bib reads what it now holds.
	if err := f.Save(); err != nil {
		return nil, err
	}

	return bib(f)
}

func write(f *cbzfile.Book, b book.Bib) {
	f.Title = b.Title
	f.Writers = names(b.Authors)
	f.Summary = b.Description
	f.Language = b.Language
	f.Publisher = b.Publisher
	f.Genres = b.Subjects

	switch {
	case b.Series != nil:
		f.Series, f.Number = b.Series.Name, b.Series.Index
	case f.Series != "":
		// A number with no series was never shown, so only an edit that removes
		// the series clears it.
		f.Series, f.Number = "", ""
	}

	f.Volume = ""
	if v := b.Fields[string(book.FieldVolume)]; len(v) > 0 {
		f.Volume = v[0]
	}
}

func names(authors []book.Author) []string {
	return sliceutil.Map(authors, func(a book.Author) string { return a.Name })
}
