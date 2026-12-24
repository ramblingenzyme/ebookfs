package epub

import (
	"errors"
	"fmt"

	epubfile "github.com/ramblingenzyme/ebookfs/pkg/epub"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

// epubFormat implements formats.Format for EPUB files.
type epubFormat struct{}

// NewFormat returns the EPUB format implementation.
func NewFormat() formats.Format { return epubFormat{} }

func (epubFormat) Format() book.Format { return book.FormatEPUB }

func (epubFormat) OptionalFields() []book.Field {
	return []book.Field{
		book.FieldSortTitle, book.FieldRights, book.FieldAuthorSort,
		book.FieldContributors, book.FieldContributorRole, book.FieldCover,
	}
}

func (epubFormat) Check(e book.Edits) []book.FieldError {
	var faults []book.FieldError

	// EPUB 3.3 §5.5.3.1 and OPF 2.0 §2.2.12 both require a dc:language.
	if e.Language != nil && *e.Language == "" {
		faults = append(faults, book.FieldError{Field: "language", Message: "language must not be empty"})
	}

	if e.SeriesIndex != nil && !seriesIndexPattern.MatchString(*e.SeriesIndex) {
		faults = append(faults, book.FieldError{
			Field:   "series_index",
			Message: fmt.Sprintf("invalid series index %q: must be a number, or decimal-separated numbers such as 2.2.1", *e.SeriesIndex),
		})
	}

	return faults
}

func (epubFormat) Filing(b *book.Bib) formats.Filing {
	return formats.FilingByAuthor(b)
}

func (epubFormat) Detect(path string) (bool, error) {
	f, err := epubfile.OpenFile(path)
	switch {
	case err == nil:
		f.Close()
		return true, nil
	case errors.Is(err, epubfile.ErrNotEpub):
		return false, nil
	case formats.IsIO(err):
		return false, err
	default:
		return true, nil
	}
}

func (epubFormat) Parse(path string) (*book.Bib, error) {
	return Parse(path)
}

func (epubFormat) Rewrite(path string, e book.Edits) (*book.Bib, error) {
	return Rewrite(path, e)
}

// Open takes the cover's path from the index so that it never parses the
// package document. The 9P read path opens a reader for every fid.
func (epubFormat) Open(path, coverPath string) (formats.Reader, error) {
	f, err := epubfile.OpenFile(path)
	if err != nil {
		return nil, err
	}

	if coverPath == "" {
		return formats.NewReader(f, nil), nil
	}

	return formats.NewReader(f, func() ([]byte, error) { return f.ReadEntry(coverPath) }), nil
}

func (epubFormat) TempPattern() string { return epubfile.SaveTempPattern }
