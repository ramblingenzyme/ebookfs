package cbz

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	cbzfile "github.com/ramblingenzyme/ebookfs/pkg/cbz"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
)

type cbzFormat struct{}

// NewFormat returns the CBZ format implementation.
func NewFormat() formats.Format { return cbzFormat{} }

func (cbzFormat) Format() book.Format { return book.FormatCBZ }

func (cbzFormat) OptionalFields() []book.Field { return []book.Field{book.FieldVolume} }

func (cbzFormat) Check(e book.Edits) []book.FieldError {
	var faults []book.FieldError

	if e.Authors != nil {
		faults = append(faults, checkCommas("authors", names(*e.Authors))...)
	}

	if e.Subjects != nil {
		faults = append(faults, checkCommas("subjects", *e.Subjects)...)
	}

	if e.SeriesIndex != nil && len(*e.SeriesIndex) > maxNumber {
		faults = append(faults, book.FieldError{Field: "series_index", Message: fmt.Sprintf("issue number is over %d bytes", maxNumber)})
	}

	if e.Fields != nil {
		if v := (*e.Fields)[string(book.FieldVolume)]; len(v) > 1 || len(v) == 1 && !volumePattern.MatchString(v[0]) {
			faults = append(faults, book.FieldError{
				Field:   string(book.FieldVolume),
				Message: fmt.Sprintf("invalid volume %q: must be one whole number, such as 2 or 2018", strings.Join(v, ", ")),
			})
		}
	}

	return faults
}

func checkCommas(field string, values []string) []book.FieldError {
	var faults []book.FieldError

	for _, v := range values {
		if strings.Contains(v, ",") {
			faults = append(faults, book.FieldError{Field: field, Message: fmt.Sprintf("%q holds a comma, which a cbz reads as two values", v)})
		}
	}

	return faults
}

// packageMarkers are entries that name a zip as another format. A Word file
// with a picture in it, or an epub too broken for pkg/epub to know, would
// otherwise pass for an untagged comic.
var packageMarkers = []string{"mimetype", "META-INF/container.xml", "META-INF/MANIFEST.MF", "[Content_Types].xml"}

func (cbzFormat) Detect(path string) (bool, error) {
	f, err := cbzfile.OpenFile(path)

	switch {
	case errors.Is(err, cbzfile.ErrNotCBZ):
		return false, nil
	case err != nil:
		return false, err
	}

	defer f.Close()

	return !slices.ContainsFunc(packageMarkers, func(name string) bool { return f.Size(name) > 0 }), nil
}

// Open ignores coverPath, since a comic always has a first page.
func (cbzFormat) Open(path, _ string) (formats.Reader, error) {
	f, err := cbzfile.OpenFile(path)
	if err != nil {
		return nil, err
	}

	return formats.NewReader(f, f.Cover), nil
}

func (cbzFormat) TempPattern() string { return cbzfile.SaveTempPattern }
