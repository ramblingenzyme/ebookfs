// Package cbz translates between pkg/cbz and the library's book model. It also
// applies rules of ebookfs's own:
//
//   - The writers are the authors, the genres are the subjects, and the issue
//     number is the position in the series. One with no writer is allowed.
//   - A comic with no title is titled from its series and number, as
//     "Saga #12". The title is not saved unless an edit sets a different one.
//     Without those too, ingest gives it its upload's name (ADR-0043).
//   - A volume that is not a whole number, or an issue number too long for a
//     file name, is read as none. The file is not changed.
package cbz

import (
	"fmt"
	"regexp"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	cbzfile "github.com/ramblingenzyme/ebookfs/pkg/cbz"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// maxNumber bounds an issue number, in bytes, since a file name holds it uncut.
const maxNumber = 64

var volumePattern = regexp.MustCompile(`^[0-9]{1,9}$`)

func (cbzFormat) Parse(path string) (*book.Bib, error) {
	f, err := cbzfile.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return bib(f)
}

func bib(f *cbzfile.Book) (*book.Bib, error) {
	b := read(f)

	if v := b.Fields[string(book.FieldVolume)]; len(v) > 0 && !volumePattern.MatchString(v[0]) {
		b.Fields = nil
	}

	if b.Series != nil && len(b.Series.Index) > maxNumber {
		b.Series.Index = ""
	}

	if b.Title == "" {
		b.Title = issueTitle(&b)
	}

	if b.Title == "" {
		return nil, formats.ErrNoTitle
	}

	return &b, nil
}

// issueTitle is the title of an untitled comic, or "" if it has no series and
// number.
func issueTitle(b *book.Bib) string {
	if !numbered(b) {
		return ""
	}

	return b.Series.Name + " #" + b.Series.Index
}

// read returns what the file holds, an invalid volume included, so that write
// can put back what an edit does not change.
func read(f *cbzfile.Book) book.Bib {
	b := book.Bib{
		Title:       f.Title,
		Authors:     sliceutil.Map(f.Writers, func(name string) book.Author { return book.Author{Name: name} }),
		Description: f.Summary,
		Language:    f.Language,
		Publisher:   f.Publisher,
		Pubdate:     pubdate(f.Date),
		Subjects:    f.Genres,
		CoverPath:   f.CoverPath(),
		CoverSize:   f.Size(f.CoverPath()),
	}

	if f.Series != "" {
		b.Series = &book.SeriesRef{Name: f.Series, Index: f.Number}
	}

	if f.Volume != "" {
		b.Fields = map[string][]string{string(book.FieldVolume): {f.Volume}}
	}

	return b
}

// pubdate stops at the first part the file leaves out.
func pubdate(d cbzfile.Date) string {
	switch {
	case d.Year == 0:
		return ""
	case d.Month == 0:
		return fmt.Sprintf("%04d", d.Year)
	case d.Day == 0:
		return fmt.Sprintf("%04d-%02d", d.Year, d.Month)
	}

	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}
