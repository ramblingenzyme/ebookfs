package pdf

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	pdffile "github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// pdfFormat implements formats.Format for PDF files.
type pdfFormat struct{}

// NewFormat returns the PDF format implementation.
func NewFormat() formats.Format { return pdfFormat{} }

func (pdfFormat) Format() book.Format { return book.FormatPDF }

// Detect looks for the header itself, since pdffile.ErrNotPDF does not tell a
// damaged PDF from a file that never was one. Readers accept the header
// anywhere in the first kilobyte, and so does pkg/pdf.
func (pdfFormat) Detect(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	head, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		return false, err
	}

	return bytes.Contains(head, []byte("%PDF-")), nil
}

func (pdfFormat) Parse(path string) (*book.Bib, error) { return Parse(path) }

func (pdfFormat) Rewrite(path string, current *book.Book, e book.Edits) (*book.Bib, error) {
	return Rewrite(path, current, e)
}

func (pdfFormat) Open(path, _ string) (formats.Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	return reader{f}, nil
}

func (pdfFormat) TempPattern() string { return pdffile.SaveTempPattern }

// reader serves the raw file without parsing it, since the 9P read path opens
// a reader for every fid.
type reader struct{ f *os.File }

func (r reader) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.f.ReadAt(p, off)

	return n, closed(err)
}

func (r reader) Close() error { return closed(r.f.Close()) }

func (r reader) Cover() ([]byte, error) {
	// Any call on a closed file reports it.
	if _, err := r.f.Stat(); err != nil {
		return nil, closed(err)
	}

	return nil, formats.ErrNoCover
}

func closed(err error) error {
	if errors.Is(err, os.ErrClosed) {
		return formats.ErrClosed
	}

	return err
}
