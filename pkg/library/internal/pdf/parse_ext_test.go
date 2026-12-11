package pdf_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/book"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/formats"
	"github.com/ramblingenzyme/ebookfs/pkg/library/internal/pdf"
)

func assertBib(t *testing.T, got, want *book.Bib) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Errorf("bib = %+v\nwant  %+v", got, want)
	}
}

const everyProperty = `
<dc:title><rdf:Alt><rdf:li xml:lang="x-default">A Title</rdf:li></rdf:Alt></dc:title>
<dc:creator><rdf:Seq><rdf:li>Jane Doe</rdf:li><rdf:li>Rick Roe</rdf:li></rdf:Seq></dc:creator>
<dc:description><rdf:Alt><rdf:li xml:lang="x-default">About it</rdf:li></rdf:Alt></dc:description>
<dc:subject><rdf:Bag><rdf:li>Fiction</rdf:li><rdf:li>Fiction</rdf:li></rdf:Bag></dc:subject>
<dc:language><rdf:Bag><rdf:li>en</rdf:li></rdf:Bag></dc:language>
<dc:publisher><rdf:Bag><rdf:li>A Press</rdf:li></rdf:Bag></dc:publisher>
<dc:rights><rdf:Alt><rdf:li xml:lang="x-default">CC0</rdf:li></rdf:Alt></dc:rights>
<dc:contributor><rdf:Bag><rdf:li>Ed Editor</rdf:li></rdf:Bag></dc:contributor>
<dc:date><rdf:Seq><rdf:li>2024-03-01</rdf:li></rdf:Seq></dc:date>
<dc:identifier>urn:isbn:9783161484100</dc:identifier>
<calibre:title_sort xmlns:calibre="http://calibre-ebook.com/xmp-namespace">Title, A</calibre:title_sort>
<calibre:author_sort xmlns:calibre="http://calibre-ebook.com/xmp-namespace">Doe, Jane &amp; Roe, Rick</calibre:author_sort>
<calibre:series rdf:parseType="Resource" xmlns:calibre="http://calibre-ebook.com/xmp-namespace" xmlns:calibreSI="http://calibre-ebook.com/xmp-namespace-series-index"><rdf:value>The Saga</rdf:value><calibreSI:series_index>2.00</calibreSI:series_index></calibre:series>`

func TestParseReadsEveryField(t *testing.T) {
	assertBib(t, parse(t, build(t, nil, everyProperty)), &book.Bib{
		Title:        "A Title",
		SortTitle:    "Title, A",
		Authors:      []book.Author{{Name: "Jane Doe", SortName: "Doe, Jane"}, {Name: "Rick Roe", SortName: "Roe, Rick"}},
		Series:       &book.SeriesRef{Name: "The Saga", Index: "2.00"},
		Language:     "en",
		Publisher:    "A Press",
		Rights:       "CC0",
		Pubdate:      "2024-03-01",
		Description:  "About it",
		Subjects:     []string{"Fiction"},
		Contributors: []book.Contributor{{Name: "Ed Editor"}},
		Identifiers:  map[string]string{"isbn": "9783161484100"},
	})
}

func TestParseAnAuthorlessPDF(t *testing.T) {
	bib := parse(t, build(t, map[string]string{"Title": `(A\nTitle )`}, ""))
	assertBib(t, bib, &book.Bib{
		Title:       "A Title",
		Authors:     []book.Author{{Name: book.UnknownAuthor}},
		Subjects:    []string{},
		Identifiers: map[string]string{},
	})
}

func TestParseReturnsTheRecordBesideErrNoTitle(t *testing.T) {
	bib, err := pdf.Parse(build(t, map[string]string{"Author": "(Jane Doe)"}, ""))
	if !errors.Is(err, formats.ErrNoTitle) {
		t.Fatalf("err = %v, want ErrNoTitle", err)
	}

	if bib.Authors[0].Name != "Jane Doe" {
		t.Errorf("authors = %v, want Jane Doe", bib.Authors)
	}
}

// Neither "Doe, Jane & Roe, Rick" against one author nor three sort names
// against two says which is whose, so only the one-author case is usable.
func TestParseAuthorSortThatDoesNotLineUp(t *testing.T) {
	const sort = `<calibre:author_sort xmlns:calibre="http://calibre-ebook.com/xmp-namespace">A &amp; B &amp; C</calibre:author_sort>`

	for creators, want := range map[string][]book.Author{
		"<rdf:li>One</rdf:li>":                     {{Name: "One", SortName: "A & B & C"}},
		"<rdf:li>One</rdf:li><rdf:li>Two</rdf:li>": {{Name: "One"}, {Name: "Two"}},
	} {
		path := build(t, map[string]string{"Title": "(T)"}, "<dc:creator><rdf:Seq>"+creators+"</rdf:Seq></dc:creator>"+sort)
		if got := parse(t, path).Authors; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: authors = %+v, want %+v", creators, got, want)
		}
	}
}
