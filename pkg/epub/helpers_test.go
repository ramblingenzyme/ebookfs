package epub_test

import (
	"path/filepath"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// edit writes an epub of the given version and metadata, applies change, saves
// and returns the reopened book and its package document.
func edit(t *testing.T, version, meta string, extra map[string]string, change func(*epub.Book)) (*epub.Book, string) {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(version, meta), extra))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	change(b)
	epubtest.Must(t, b.Save())
	b.Close()

	b, err = epub.Open(p)
	epubtest.Must(t, err)
	t.Cleanup(func() { b.Close() })

	opf, err := b.ReadEntry(b.PackagePath())
	epubtest.Must(t, err)

	return b, string(opf)
}

const meta2 = `<dc:identifier id="uid" opf:scheme="ISBN">9780000000002</dc:identifier>
<dc:identifier>urn:uuid:abc</dc:identifier>
<dc:identifier>plain</dc:identifier>
<dc:title>Old Title</dc:title>
<dc:creator opf:role="aut" opf:file-as="Doe, Jane">Jane Doe</dc:creator>
<dc:creator opf:role="ill">Not An Author</dc:creator>
<dc:contributor opf:role="edt">Ed Itor</dc:contributor>
<dc:subject>Old</dc:subject>
<dc:subject>Kept</dc:subject>
<dc:description>desc</dc:description>
<dc:language>en</dc:language>
<dc:publisher>Pub</dc:publisher>
<dc:rights>CC0</dc:rights>
<dc:date opf:event="creation">2001</dc:date>
<dc:date opf:event="publication">2002-03-04</dc:date>
<meta name="calibre:series" content="Saga"/>
<meta name="calibre:series_index" content="2"/>
<meta name="calibre:title_sort" content="Title, Old"/>
<meta name="unknown:thing" content="survives"/>
`

const meta3 = `<dc:identifier id="uid">urn:isbn:9780000000002</dc:identifier>
<dc:identifier id="d">10.1000/x</dc:identifier>
<meta refines="#d" property="identifier-type" scheme="onix:codelist5">06</meta>
<dc:identifier>plain</dc:identifier>
<dc:identifier>urn:uuid:abc</dc:identifier>
<dc:title id="t">Old Title</dc:title>
<meta refines="#t" property="file-as">Title, Old</meta>
<dc:title>Subtitle Segment</dc:title>
<dc:creator id="a1">Jane Doe</dc:creator>
<meta refines="#a1" property="file-as">Doe, Jane</meta>
<meta refines="#a1" property="role" scheme="marc:relators">aut</meta>
<dc:creator id="i1">Not An Author</dc:creator>
<meta refines="#i1" property="role" scheme="marc:relators">ill</meta>
<dc:contributor id="c1">Ed Itor</dc:contributor>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
<dc:subject>Old</dc:subject>
<dc:subject>Kept</dc:subject>
<dc:description>desc</dc:description>
<dc:language>en</dc:language>
<dc:publisher>Pub</dc:publisher>
<dc:rights>CC0</dc:rights>
<dc:date>2002-03-04</dc:date>
<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">2</meta>
<meta property="dcterms:modified">2000-01-01T00:00:00Z</meta>
<meta property="unknown:thing">survives</meta>
`
