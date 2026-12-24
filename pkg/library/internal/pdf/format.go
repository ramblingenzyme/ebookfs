package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"

	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

type pdfFormat struct{}

// NewFormat returns the PDF format implementation.
func NewFormat() formats.Format { return pdfFormat{} }

func (pdfFormat) Format() book.Format { return book.FormatPDF }

func (pdfFormat) OptionalFields() []book.Field {
	return []book.Field{book.FieldSortTitle, book.FieldRights, book.FieldAuthorSort, book.FieldContributors}
}

// seriesIndexPattern is a single number, which is all calibre reads from
// calibre:series_index.
var seriesIndexPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func (pdfFormat) Check(e book.Edits) []book.FieldError {
	var faults []book.FieldError

	if e.SeriesIndex != nil && !seriesIndexPattern.MatchString(*e.SeriesIndex) {
		faults = append(faults, book.FieldError{
			Field:   "series_index",
			Message: fmt.Sprintf("invalid series index %q: must be a number such as 2 or 2.5", *e.SeriesIndex),
		})
	}

	if e.Authors != nil {
		if s := joinSort(*e.Authors); s != "" && !slices.Equal(splitSort(names(*e.Authors), s), withoutEchoes(*e.Authors)) {
			faults = append(faults, book.FieldError{
				Field:   string(book.FieldAuthorSort),
				Message: fmt.Sprintf("a name holding %q cannot be told apart from two names", sortSep),
			})
		}
	}

	return faults
}

func (pdfFormat) Filing(b *book.Bib) formats.Filing {
	return formats.FilingByAuthor(b)
}

func (pdfFormat) Identity(b *book.Bib) string { return formats.IdentityByAuthor(b) }

// Detect looks only for the header, since pkg/pdf reports a broken PDF and a
// file of another format alike. Like pkg/pdf, it takes one anywhere in the first
// KiB.
func (pdfFormat) Detect(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	head := make([]byte, 1024)

	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}

	return bytes.Contains(head[:n], []byte("%PDF-")), nil
}

// Open ignores coverPath, since a PDF has no cover.
func (pdfFormat) Open(path, _ string) (formats.Reader, error) {
	f, err := pdffile.OpenFile(path)
	if err != nil {
		return nil, err
	}

	return formats.NewReader(f, nil), nil
}

func (pdfFormat) TempPattern() string { return pdffile.SaveTempPattern }
