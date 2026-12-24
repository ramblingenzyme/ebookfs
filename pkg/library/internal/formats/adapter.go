package formats

import (
	"io"
	"regexp"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// FilingByAuthor files a book by its authors and title. A book with no author
// goes under book.UnknownAuthor, which its file name leaves out.
func FilingByAuthor(b *book.Bib) Filing {
	f := Filing{Group: book.JoinAuthors(b.Authors, book.AuthorSep), Name: b.Title}
	if len(b.Authors) > 0 {
		f.Credit = f.Group
	}

	return f
}

type series struct{ Name, Index string }

// fileSeries is the Series type of any file format's package.
type fileSeries interface{ ~struct{ Name, Index string } }

// ReadSeries converts the series a file records, nil for none. A position that
// valid does not match is read as 1.
func ReadSeries[S fileSeries](s *S, valid *regexp.Regexp) *book.SeriesRef {
	if s == nil {
		return nil
	}

	ref := series(*s)
	if !valid.MatchString(ref.Index) {
		ref.Index = "1"
	}

	return &book.SeriesRef{Name: ref.Name, Index: ref.Index}
}

// EditSeries applies a series edit to cur, the series the file records. An
// edit may set only the name or only the index, and the other is kept from
// cur. It returns nil, clearing the series, when the result has no name. That
// includes an index edit on a book in no series.
func EditSeries[S fileSeries](cur *S, e book.Edits) *S {
	var s series
	if cur != nil {
		s = series(*cur)
	}

	if e.Series != nil {
		s.Name = *e.Series
	}

	if e.SeriesIndex != nil {
		s.Index = *e.SeriesIndex
	}

	if s.Name == "" {
		return nil
	}

	return new(S(s))
}

type file interface {
	io.ReaderAt
	io.Closer
	Closed() bool
}

type reader struct {
	file
	cover func() ([]byte, error)
}

// NewReader returns a Reader of f that reports ErrClosed once f is closed. A
// nil cover means the book has none.
func NewReader(f file, cover func() ([]byte, error)) Reader { return reader{f, cover} }

func (r reader) ReadAt(p []byte, off int64) (int, error) {
	if r.Closed() {
		return 0, ErrClosed
	}

	return r.file.ReadAt(p, off)
}

func (r reader) Close() error {
	if r.Closed() {
		return ErrClosed
	}

	return r.file.Close()
}

func (r reader) Cover() ([]byte, error) {
	switch {
	case r.Closed():
		return nil, ErrClosed
	case r.cover == nil:
		return nil, ErrNoCover
	}

	return r.cover()
}
