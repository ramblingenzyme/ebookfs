// Package pdftest builds PDFs for tests.
package pdftest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// Pubdate and ISBN are in every PDF that Bytes returns, since pkg/pdf reads
// them but cannot write them.
const (
	Pubdate = "2001-02-03"
	ISBN    = "9780000000002"
)

const packet = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:prism="http://prismstandard.org/namespaces/basic/2.0/">
<dc:date><rdf:Seq><rdf:li>` + Pubdate + `</rdf:li></rdf:Seq></dc:date><prism:isbn>` + ISBN + `</prism:isbn>
</rdf:Description></rdf:RDF></x:xmpmeta>`

// Bytes returns a PDF with no pages that holds m.
func Bytes(t testing.TB, m pdf.Metadata) []byte {
	t.Helper()

	var b bytes.Buffer

	b.WriteString("%PDF-1.7\n")

	var offsets strings.Builder

	for i, obj := range []string{
		"<</Type/Catalog/Pages 2 0 R/Metadata 3 0 R>>",
		"<</Type/Pages/Kids[]/Count 0>>",
		fmt.Sprintf("<</Type/Metadata/Subtype/XML/Length %d>>\nstream\n%s\nendstream", len(packet), packet),
	} {
		fmt.Fprintf(&offsets, "%010d 00000 n \n", b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}

	fmt.Fprintf(&b, "xref\n0 4\n0000000000 65535 f \n%strailer\n<</Size 4/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", &offsets, b.Len())

	p := filepath.Join(t.TempDir(), "build.pdf")
	epubtest.Write(t, p, b.Bytes())

	f, err := pdf.Open(p)
	epubtest.Must(t, err)

	defer f.Close()

	f.Metadata = m
	epubtest.Must(t, f.Save())

	data, err := os.ReadFile(p)
	epubtest.Must(t, err)

	return data
}
