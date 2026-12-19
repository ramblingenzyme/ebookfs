package epub_test

import (
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// §5.5.3.1.2: the title-type "main" segment is the title wherever it stands.
func TestMainTitleSegmentWinsOverOrder(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:title id="a">Sub</dc:title><meta refines="#a" property="title-type">subtitle</meta>
<dc:title id="b">Main</dc:title><meta refines="#b" property="title-type">main</meta>`, nil, func(*epub.Book) {})
	if b.Title != "Main" {
		t.Errorf("title %q, want Main", b.Title)
	}
}

// D.1.5: an unbound prefix is the name itself, so foo:collection-type is not
// the default vocabulary's collection-type and marks no series.
func TestUnboundPrefixPassesThrough(t *testing.T) {
	b, _ := edit(t, "3.0", `<meta property="belongs-to-collection" id="s">X</meta>
<meta refines="#s" property="foo:collection-type">series</meta>`, nil, func(*epub.Book) {})
	if b.Series != nil {
		t.Errorf("series %+v from an unbound property", b.Series)
	}
}

// An opf:role written into a document that binds the OPF namespace under
// another prefix uses that prefix and declares no second one.
func TestEPUB2AttributesReuseTheBoundPrefix(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("2.0", ""), "xmlns:opf=", "xmlns:xopf=", 1)

	b, got := edit(t, "2.0", "", map[string]string{"OEBPS/content.opf": opf},
		func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann", SortName: "A"}} })
	if !strings.Contains(got, `xopf:role="aut"`) || !strings.Contains(got, `xopf:file-as="A"`) || strings.Contains(got, "xmlns:opf=") {
		t.Errorf("attributes not under xopf:\n%s", got)
	}

	if len(b.Authors) != 1 || b.Authors[0].SortName != "A" {
		t.Errorf("authors %+v", b.Authors)
	}
}

// A non-nil Series with no name differs from nil for change detection, but
// EPUB has no unnamed series, so it is written as none.
func TestUnnamedSeriesWritesNone(t *testing.T) {
	for _, version := range []string{"2.0", "3.0"} {
		b, got := edit(t, version, `<dc:title>T</dc:title>`+meta3Series, nil, func(b *epub.Book) { b.Series = &epub.Series{} })
		if b.Series != nil || strings.Contains(got, "belongs-to-collection") || strings.Contains(got, "calibre:series") {
			t.Errorf("%s: series %+v:\n%s", version, b.Series, got)
		}
	}
}

const meta3Series = `<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta name="calibre:series" content="Saga"/>`

// A cover page that cannot be parsed is not refitted, and the cover is still
// replaced.
func TestSetCoverSkipsAnUnparseableCoverPage(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:title>T</dc:title>`, map[string]string{"OEBPS/cover.xhtml": "<html"},
		func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6))) })

	if c, err := b.Cover(); err != nil || string(c) != string(epubtest.PNG(8, 6)) {
		t.Errorf("cover not replaced: %v", err)
	}

	if page := entry(t, b, "OEBPS/cover.xhtml"); page != "<html" {
		t.Errorf("unparseable page rewritten: %q", page)
	}
}
