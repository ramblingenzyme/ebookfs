package pdf_test

import (
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/internal/testing/pdftest"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/pdf"
)

func build(t *testing.T, info map[string]string, properties string) string {
	t.Helper()

	doc := pdftest.Doc{Info: info}
	if properties != "" {
		doc.XMP = pdftest.Packet(properties)
	}

	return pdftest.Build(t, doc)
}

func parse(t *testing.T, path string) *book.Bib {
	t.Helper()

	bib, err := pdf.Parse(path)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	return bib
}

// rewrite returns what Rewrite reported, after checking that a fresh parse
// says the same.
func rewrite(t *testing.T, path string, e book.Edits) *book.Bib {
	t.Helper()

	bib, err := pdf.Rewrite(path, &book.Book{Bib: *parse(t, path)}, e)
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}

	assertBib(t, bib, parse(t, path))

	return bib
}
