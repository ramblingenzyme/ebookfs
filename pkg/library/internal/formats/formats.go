// Package formats defines the Format interface and a registry that dispatches
// by book.Format. Each book-file format (epub, pdf, cbz) provides an
// implementation.
package formats

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"

	"github.com/ramblingenzyme/ebookfs/internal/sliceutil"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
)

// Reader is an open book file. It shows the book as it was when opened.
type Reader interface {
	io.ReaderAt
	io.Closer
	Cover() ([]byte, error)
}

// ErrClosed is returned by every Reader method after Close.
var ErrClosed = errors.New("file is closed")

// ErrNoCover is returned by Reader.Cover when the book has no cover.
var ErrNoCover = errors.New("no cover")

// ErrUnknownFormat means no registered format detected the file.
var ErrUnknownFormat = errors.New("unrecognized file format")

// ErrInvalidBook means the format was detected but the file is corrupt or
// invalid for it.
var ErrInvalidBook = errors.New("invalid book file")

// ErrUnsupported means the format does not support this operation.
var ErrUnsupported = errors.New("format does not support this operation")

// IsIO reports whether err came from reading the file rather than from its
// contents. pkg/epub passes I/O failures through unwrapped, so they keep their
// *fs.PathError.
func IsIO(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe)
}

// Format encapsulates the operations that differ per book-file format. A
// Registry adds the rules every format shares, so an implementation only
// translates.
type Format interface {
	// Format returns the enum value that identifies this format.
	Format() book.Format

	// OptionalFields returns the fields the format writes beyond the core ones,
	// its own included.
	OptionalFields() []book.Field

	// Check returns a fault for each value the format cannot hold in a field it
	// writes.
	Check(e book.Edits) []book.FieldError

	// Detect reports whether path is a file of this format. Implementations
	// read only enough of the file to distinguish it from other formats. A
	// file of this format that is broken still reports true, so Parse can
	// name the fault. The error is for I/O only.
	//
	// ponytail: consider taking io.ReaderAt instead of a path, so the
	// registry does not open the file repeatedly. Parse must match.
	Detect(path string) (bool, error)

	// Parse reads the bibliographic metadata from the file at path. An
	// implementation may leave repeated list values in, for the Registry to
	// drop.
	Parse(path string) (*book.Bib, error)

	// Rewrite applies edits to the file at path and returns the updated Bib,
	// repeats and all. The caller has passed e through Validate, and the
	// Registry skips an edit that sets no field the file carries.
	//
	// Returns ErrUnsupported if the format does not support in-place edits.
	Rewrite(path string, current *book.Book, e book.Edits) (*book.Bib, error)

	// Open opens the file at path for content access. coverPath is
	// Bib.CoverPath, or "" if the book has no cover.
	Open(path, coverPath string) (Reader, error)

	// TempPattern returns an os.CreateTemp pattern naming the temporary file
	// a crash during Rewrite leaves beside the original. Formats that do not
	// rewrite return "".
	TempPattern() string
}

// Validate reports every fault in e, an edit of b: the library's rules, then
// those of b's format f. It does not open the file.
func Validate(f Format, e book.Edits, b *book.Book) *book.ValidationError {
	var ve book.ValidationError
	if v := book.Validate(e, b); v != nil {
		ve = *v
	}

	optional := f.OptionalFields()
	for _, field := range e.OptionalFields() {
		if !slices.Contains(optional, field) {
			ve = append(ve, book.FieldError{Field: string(field), Message: fmt.Sprintf("cannot be written to %s files", f.Format())})
		}
	}

	ve = append(ve, f.Check(e)...)

	if len(ve) == 0 {
		return nil
	}

	return &ve
}

// adapter renames Format for embedding, since a field named Format would hide
// the Format method.
type adapter = Format

// shared applies the rules common to every format around an adapter.
type shared struct{ adapter }

func (s shared) Parse(path string) (*book.Bib, error) {
	bib, err := s.adapter.Parse(path)
	if err != nil {
		return nil, err
	}

	dropRepeats(bib)

	return bib, nil
}

// Rewrite returns current's Bib without opening the file when e sets no field
// the file carries. A signed file would refuse even an edit of its tags otherwise.
func (s shared) Rewrite(path string, current *book.Book, e book.Edits) (*book.Bib, error) {
	if !e.HasCoverEdit() && !e.HasBibEdits() {
		return &current.Bib, nil
	}

	bib, err := s.adapter.Rewrite(path, current, e)
	if err != nil {
		return nil, err
	}

	dropRepeats(bib)

	return bib, nil
}

// dropRepeats keeps the first of each repeated list value (ADR-0037).
func dropRepeats(b *book.Bib) {
	b.Authors = sliceutil.FirstOf(b.Authors, func(a book.Author) string { return a.Name })
	b.Subjects = sliceutil.FirstOf(b.Subjects, func(s string) string { return s })
	b.Contributors = sliceutil.FirstOf(b.Contributors, func(c book.Contributor) book.Contributor { return c })
}

// Registry holds the ordered set of Format implementations.
type Registry struct {
	formats []Format
}

// NewRegistry creates a Registry with the given formats in priority order
// (stricter Detect checks first).
func NewRegistry(fs ...Format) *Registry {
	r := &Registry{}
	for _, f := range fs {
		r.formats = append(r.formats, shared{f})
	}

	return r
}

// ByFormat returns the Format implementation for the given enum value, or an
// error wrapping ErrUnknownFormat if none is registered.
func (r *Registry) ByFormat(bf book.Format) (Format, error) {
	for _, f := range r.formats {
		if f.Format() == bf {
			return f, nil
		}
	}

	return nil, fmt.Errorf("%w: %s", ErrUnknownFormat, bf)
}

// All returns the registered formats.
func (r *Registry) All() []Format { return r.formats }

// AllTempPatterns returns the non-empty temp patterns from all registered formats.
func (r *Registry) AllTempPatterns() []string {
	var out []string

	for _, f := range r.formats {
		if p := f.TempPattern(); p != "" {
			out = append(out, p)
		}
	}

	return out
}

// Detect returns the first registered format whose Detect accepts path.
func (r *Registry) Detect(path string) (Format, error) {
	for _, f := range r.formats {
		ok, err := f.Detect(path)
		if err != nil {
			return nil, err
		}

		if ok {
			return f, nil
		}
	}

	return nil, ErrUnknownFormat
}
