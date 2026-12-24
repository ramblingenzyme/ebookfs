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

// FixPosition sets the position of s to 1 if valid does not match it. s may be
// nil.
func FixPosition(s *book.SeriesRef, valid *regexp.Regexp) {
	if s != nil && !valid.MatchString(s.Index) {
		s.Index = "1"
	}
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
