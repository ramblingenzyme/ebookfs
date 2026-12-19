package epub_test

import (
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

// OPF 2.0 §2.2 puts Dublin Core elements in <dc-metadata> and every other
// metadata element in <x-metadata>: "all other metadata elements, if any, must
// go into x-metadata". The package has to read both and write each into its
// own wrapper.
func TestSpecOPF2MetadataWrappers(t *testing.T) {
	meta := `<dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
<dc:title>Wrapped</dc:title><dc:creator opf:role="aut">Ann</dc:creator>
</dc-metadata>
<x-metadata>
<meta name="calibre:series" content="Old"/>
<meta name="calibre:series_index" content="1"/>
</x-metadata>`

	b, opf := edit(t, "2.0", meta, nil, func(b *epub.Book) {
		b.Series = &epub.Series{Name: "New", Index: "2"}
	})
	if b.Title != "Wrapped" || !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "Ann"}}) || b.Series == nil || *b.Series != (epub.Series{Name: "New", Index: "2"}) {
		t.Fatalf("read %+v", b.Metadata)
	}

	dc := between(t, opf, "<dc-metadata", "</dc-metadata>")
	x := between(t, opf, "<x-metadata", "</x-metadata>")

	if !strings.Contains(dc, ">Wrapped<") || !strings.Contains(x, `name="calibre:series" content="New"`) {
		t.Errorf("metadata left its wrapper:\n%s", opf)
	}

	// With no x-metadata wrapper, a meta write creates one.
	_, opf = edit(t, "2.0", `<dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title></dc-metadata>`, nil, func(b *epub.Book) {
		b.Series = &epub.Series{Name: "S", Index: "1"}
	})
	if x := between(t, opf, "<x-metadata", "</x-metadata>"); !strings.Contains(x, `name="calibre:series"`) {
		t.Errorf("series meta not inside a new x-metadata wrapper:\n%s", opf)
	}
}

func between(t *testing.T, s, start, end string) string {
	t.Helper()

	i := strings.Index(s, start)
	if i < 0 {
		t.Fatalf("missing %s in\n%s", start, s)
	}

	j := strings.Index(s[i:], end)
	if j < 0 {
		t.Fatalf("missing %s in\n%s", end, s)
	}

	return s[i : i+j]
}

// EPUB 3.3 §5.5.2 allows only whitespace collapsing and requires non-empty
// values. XML 1.0 §3.3.3 fixes the collapsing rule.
func TestSpecWhitespaceAndNonEmptyValues(t *testing.T) {
	meta := `<dc:title>
	The   Hobbit
</dc:title>
<dc:creator>  J. R. R.   Tolkien </dc:creator>
<dc:creator> </dc:creator>
<dc:creator>Ann</dc:creator>`

	b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})
	if b.Title != "The Hobbit" {
		t.Errorf("title %q", b.Title)
	}

	want := []epub.Author{{Name: "J. R. R. Tolkien"}, {Name: "Ann"}}
	if !reflect.DeepEqual(b.Authors, want) {
		t.Errorf("authors %+v, want %+v", b.Authors, want)
	}

	// An empty dc:title is skipped for the next non-empty one (§5.5.2), and
	// recovering a book with an empty primary title is ours.
	b, _ = edit(t, "3.0", `<dc:title> </dc:title><dc:title>Real</dc:title>`, nil, func(*epub.Book) {})
	if b.Title != "Real" {
		t.Errorf("title with empty first element %q", b.Title)
	}
	// XML 1.0 §3.3.3 turns a newline inside an attribute into a space without
	// trimming, so a wrapped opf:role or rootfile media-type arrives padded.
	container := `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles>
<rootfile full-path="OEBPS/content.opf" media-type="
  application/oebps-package+xml
"/></rootfiles></container>`

	b, _ = edit(t, "2.0", `<dc:title>T</dc:title><dc:creator opf:role="
 aut ">Lewis Carroll</dc:creator><dc:creator opf:role="ill">John Tenniel</dc:creator>`,
		map[string]string{"META-INF/container.xml": container}, func(*epub.Book) {})
	if !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "Lewis Carroll"}}) {
		t.Errorf("authors under a padded role %+v", b.Authors)
	}

	// A padded series is still the series, so a rename replaces it.
	padded := `<dc:title>T</dc:title><meta property="belongs-to-collection" id="c">
  Old
</meta><meta refines="#c" property="collection-type">
  series
</meta><meta refines="#c" property="group-position">
  2
</meta>`

	b, opf := edit(t, "3.0", padded, nil, func(b *epub.Book) { b.Series = &epub.Series{Name: "New", Index: b.Series.Index} })
	if *b.Series != (epub.Series{Name: "New", Index: "2"}) || strings.Count(opf, "belongs-to-collection") != 1 {
		t.Errorf("series %+v after renaming a padded one:\n%s", b.Series, opf)
	}

	// Collapsing is the only change allowed, so a slash stays. Adding an author
	// makes Save write AC/DC back.
	b, opf = edit(t, "3.0", `<dc:title>Either/Or</dc:title><dc:creator>AC/DC</dc:creator>`, nil, func(b *epub.Book) {
		b.Authors = append(b.Authors, epub.Author{Name: "Bon Scott"})
	})
	if b.Title != "Either/Or" || !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "AC/DC"}, {Name: "Bon Scott"}}) || !strings.Contains(opf, ">AC/DC<") {
		t.Errorf("title %q, authors %+v:\n%s", b.Title, b.Authors, opf)
	}
}

// EPUB 3.3 §5.3.6 makes refines "a path-relative-scheme-less-URL string,
// optionally followed by U+0023 (#) and a URL-fragment string", so
// refines="content.opf#c1" is conformant. D.3.6 gives file-as "Cardinality:
// zero or one", so an edit replaces the path-qualified one.
func TestSpecPathQualifiedRefines(t *testing.T) {
	meta := `<dc:title id="t1">The Title</dc:title>
<meta refines="content.opf#t1" property="file-as">Title, The</meta>
<dc:creator id="c1">Lewis Carroll</dc:creator>
<meta refines="content.opf#c1" property="role" scheme="marc:relators">aut</meta>
<meta refines="content.opf#c1" property="file-as">Carroll, Lewis</meta>
<dc:creator id="c2">John Tenniel</dc:creator>
<meta refines="content.opf#c2" property="role" scheme="marc:relators">ill</meta>
<meta property="belongs-to-collection" id="s">Alice</meta>
<meta refines="content.opf#s" property="collection-type">series</meta>
<meta refines="content.opf#s" property="group-position">2</meta>`

	b, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.SortTitle = "New, The" })

	// Tenniel would count as an author if his role refinement did not bind.
	if !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "Lewis Carroll", SortName: "Carroll, Lewis"}}) ||
		b.SortTitle != "New, The" || *b.Series != (epub.Series{Name: "Alice", Index: "2"}) {
		t.Errorf("authors %+v, sort title %q, series %+v", b.Authors, b.SortTitle, b.Series)
	}

	if n := regexp.MustCompile(`refines="[^"]*#t1" property="file-as"`).FindAllString(opf, -1); len(n) != 1 {
		t.Errorf("title file-as refinements %q, want one:\n%s", n, opf)
	}
}

// EPUB 3.3 §5.5.3.2.3 fixes creator display order as document order, and
// D.3.10 allows zero or more roles per creator. Counting a role-less creator as
// an author is our reading; keeping other roles when an author is written is
// required by D.3.10's zero-or-more allowance.
func TestSpecCreatorOrderAndRoles(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<dc:creator id="c1">First</dc:creator>
<meta refines="#c1" property="role" scheme="marc:relators">aut</meta>
<dc:creator id="c2">Ill</dc:creator>
<meta refines="#c2" property="role" scheme="marc:relators">ill</meta>
<dc:creator id="c3">Roleless</dc:creator>
<dc:creator id="c4">Second</dc:creator>
<meta refines="#c4" property="role" scheme="marc:relators">aut</meta>
<dc:creator id="c5"> </dc:creator>
<meta refines="#c5" property="role" scheme="marc:relators">aut</meta>`

	b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})
	want := []epub.Author{{Name: "First"}, {Name: "Roleless"}, {Name: "Second"}}

	if !reflect.DeepEqual(b.Authors, want) {
		t.Errorf("authors %+v, want %+v", b.Authors, want)
	}

	// Writing Ill as an author adds aut without dropping the existing ill role.
	b, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Authors = []epub.Author{{Name: "Ill"}}
	})
	if !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "Ill"}}) {
		t.Errorf("authors after write %+v", b.Authors)
	}

	if !strings.Contains(opf, ">ill<") || !strings.Contains(opf, ">aut<") {
		t.Errorf("roles lost on write:\n%s", opf)
	}
}

// EPUB 3.3 §5.5.3.2.4 forbids more than one dc:date. OPF 2.0 records the
// publication date with opf:event="publication". Reporting an untagged date on
// its own is ours; returning none for an ambiguous pair rather than picking one
// is also ours.
func TestSpecPublicationDate(t *testing.T) {
	for name, tc := range map[string]struct {
		version, meta, want string
	}{
		"epub2 publication event":     {version: "2.0", meta: `<dc:date opf:event="creation">2001</dc:date><dc:date opf:event="publication">2002-03-04</dc:date>`, want: "2002-03-04"},
		"epub2 non-publication event": {version: "2.0", meta: `<dc:date opf:event="creation">2001</dc:date>`},
		"epub3 untagged":              {version: "3.0", meta: `<dc:date>2002-03-04</dc:date>`, want: "2002-03-04"},
		"epub3 several untagged":      {version: "3.0", meta: `<dc:date>2001</dc:date><dc:date>2002</dc:date>`},
		"epub3 none":                  {version: "3.0", meta: ``},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(tc.version, `<dc:title>T</dc:title>`+tc.meta), nil))

			b, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			if got := b.Pubdate(); got != tc.want {
				t.Errorf("pubdate %q, want %q", got, tc.want)
			}
		})
	}
}

// EPUB 3.3 §5.5.3.1.1 defines dc:identifier and D.3.8 gives
// identifier-type/onix:codelist5. Keying by scheme and the unknown numbering
// are ADR-0024's rules.
func TestSpecIdentifiers(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<dc:identifier id="a">urn:isbn:9780000000002</dc:identifier>
<dc:identifier id="b">10.1000/x</dc:identifier>
<meta refines="#b" property="identifier-type" scheme="onix:codelist5">06</meta>
<dc:identifier id="c">urn:custom:xyz</dc:identifier>
<dc:identifier id="d">urn:isbn:111</dc:identifier>
<dc:identifier>plain</dc:identifier>
<dc:identifier>plain2</dc:identifier>`

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", meta), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	want := map[string]string{
		"isbn":      "9780000000002",
		"doi":       "10.1000/x",
		"custom":    "xyz",
		"unknown":   "plain",
		"unknown-2": "plain2",
	}
	if !reflect.DeepEqual(b.Identifiers(), want) {
		t.Errorf("identifiers %v, want %v", b.Identifiers(), want)
	}

	// EPUB 2 states the scheme in opf:scheme.
	p2 := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p2, epubtest.Bytes(epubtest.OPF("2.0", `<dc:title>T</dc:title>
<dc:identifier id="uid" opf:scheme="ISBN">9780000000002</dc:identifier>
<dc:identifier id="doi" opf:scheme="DOI">10.1000/x</dc:identifier>`), nil))

	b2, err := epub.Open(p2)
	epubtest.Must(t, err)

	defer b2.Close()

	want2 := map[string]string{"isbn": "9780000000002", "doi": "10.1000/x"}
	if !reflect.DeepEqual(b2.Identifiers(), want2) {
		t.Errorf("EPUB 2 identifiers %v, want %v", b2.Identifiers(), want2)
	}
}

// EPUB 3.3 D.3.7 defines belongs-to-collection, group-position and series
// positions such as "2.2.1"; D.3.4 defines collection-type "when no scheme is
// specified". A set collection and a schemed collection are not series and
// must survive an edit.
func TestSpecCollectionKinds(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">2.2.1</meta>
<meta property="belongs-to-collection" id="o">Other</meta>
<meta refines="#o" property="collection-type">set</meta>
<meta refines="#o" property="group-position">9</meta>
<meta property="belongs-to-collection" id="q">Schemed</meta>
<meta refines="#q" property="collection-type" scheme="urn:example">series</meta>`

	b, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Publisher = "P" })
	if b.Series == nil || *b.Series != (epub.Series{Name: "Saga", Index: "2.2.1"}) {
		t.Fatalf("series %+v", b.Series)
	}

	for _, survives := range []string{"Other", `id="o"`, "Schemed", `id="q"`, `>2.2.1<`} {
		if !strings.Contains(opf, survives) {
			t.Errorf("unrelated collection or position lost %q:\n%s", survives, opf)
		}
	}

	// Clearing the series removes its collection and refinements only.
	b, opf = edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Series = nil })
	if b.Series != nil || strings.Contains(opf, "Saga") || strings.Contains(opf, `#s`) {
		t.Errorf("series survived clearing:\n%s", opf)
	}

	for _, survives := range []string{"Other", "Schemed"} {
		if !strings.Contains(opf, survives) {
			t.Errorf("clearing series removed %q:\n%s", survives, opf)
		}
	}

	// A package with only a set collection has no series.
	onlySet := `<dc:title>T</dc:title><meta property="belongs-to-collection" id="o">Other</meta>
<meta refines="#o" property="collection-type">set</meta>`
	b, _ = edit(t, "3.0", onlySet, nil, func(*epub.Book) {})

	if b.Series != nil {
		t.Errorf("set collection read as series %+v", b.Series)
	}

	// D.3.3 lets a collection refine another. A series inside a set is still
	// the series, and a rename leaves it inside the set.
	nested := `<dc:title>T</dc:title><meta property="belongs-to-collection" id="o">Works</meta>
<meta refines="#o" property="collection-type">set</meta>
<meta property="belongs-to-collection" id="s" refines="#o">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">2</meta>`

	b, opf = edit(t, "3.0", nested, nil, func(b *epub.Book) {
		if b.Series == nil || *b.Series != (epub.Series{Name: "Saga", Index: "2"}) {
			t.Errorf("nested series read as %+v", b.Series)
		}

		b.Series = &epub.Series{Name: "Renamed", Index: "3"}
	})

	if b.Series == nil || *b.Series != (epub.Series{Name: "Renamed", Index: "3"}) ||
		!regexp.MustCompile(`<meta [^>]*refines="#o"[^>]*>Renamed</meta>`).MatchString(opf) || !strings.Contains(opf, ">Works<") {
		t.Errorf("series %+v after renaming a nested series:\n%s", b.Series, opf)
	}

	// D.3.7 counts levels, so "1.10" is volume 1, issue 10, and never 1.1.
	tenth := `<dc:title>T</dc:title><meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta refines="#s" property="group-position">1.10</meta>`

	b, opf = edit(t, "3.0", tenth, nil, func(b *epub.Book) { b.Publisher = "P" })
	if b.Series == nil || b.Series.Index != "1.10" || !strings.Contains(opf, ">1.10<") {
		t.Errorf("series %+v:\n%s", b.Series, opf)
	}
}

// EPUB 3.3 §5.9.1 makes properties "a space-separated list of property values",
// so cover-image is a token, not a substring. §5.9.3 keeps the legacy
// <meta name="cover"> pointer. Preferring cover-image over the legacy meta is
// ours, since §5.9.3 is a fallback.
func TestSpecCoverIdentification(t *testing.T) {
	base := epubtest.OPF("3.0", "<dc:title>T</dc:title>")

	open := func(t *testing.T, opf string, extra map[string]string) *epub.Book {
		t.Helper()

		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, extra))

		b, err := epub.Open(p)
		epubtest.Must(t, err)
		t.Cleanup(func() { b.Close() })

		return b
	}

	t.Run("token", func(t *testing.T) {
		item := `<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>`
		opf := strings.Replace(base, item,
			`<item id="other" href="other.png" media-type="image/png" properties="my-cover-image"/>`+"\n"+item, 1)

		b := open(t, opf, nil)
		if b.CoverPath() != "OEBPS/cover.png" {
			t.Errorf("cover %q", b.CoverPath())
		}
	})

	t.Run("legacy meta", func(t *testing.T) {
		opf := strings.Replace(base, ` properties="cover-image"`, "", 1)
		opf = strings.Replace(opf, `</metadata>`, `<meta name="cover" content="legacy"/></metadata>`, 1)
		opf = strings.Replace(opf, `</manifest>`, `<item id="legacy" href="legacy.png" media-type="image/png"/></manifest>`, 1)

		b := open(t, opf, nil)
		if b.CoverPath() != "OEBPS/legacy.png" {
			t.Errorf("cover %q", b.CoverPath())
		}
	})

	t.Run("cover-image wins", func(t *testing.T) {
		opf := strings.Replace(base, `</metadata>`, `<meta name="cover" content="legacy"/></metadata>`, 1)
		opf = strings.Replace(opf, `<item id="cover" href="cover.png"`, `<item id="legacy" href="legacy.png" media-type="image/png"/>`+"\n"+`<item id="cover" href="cover.png"`, 1)

		b := open(t, opf, nil)
		if b.CoverPath() != "OEBPS/cover.png" {
			t.Errorf("cover %q", b.CoverPath())
		}
	})
}

// EPUB 3.3 §5.9.1 resolves a manifest item's href against the package
// document's URL. Percent-encoding and relative paths are URL syntax.
func TestSpecManifestHrefResolution(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title></metadata>
<manifest><item id="cover" href="../Images/my%20cover.png" media-type="image/png" properties="cover-image"/></manifest>
<spine/>
</package>`

	container := `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OPS/pkg/package.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{
		"META-INF/container.xml":  container,
		"OPS/pkg/package.opf":     opf,
		"OPS/Images/my cover.png": string(epubtest.PNG(3, 5)),
	}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if b.CoverPath() != "OPS/Images/my cover.png" {
		t.Errorf("cover path %q", b.CoverPath())
	}

	img, err := b.Cover()
	if err != nil || string(img) != string(epubtest.PNG(3, 5)) {
		t.Errorf("Cover %v", err)
	}
}

// OPF 2.0 §2.4.1.2 fixes the NCX media type, and EPUB 3.3 §5.9.5 keeps the NCX
// as a legacy feature. Finding it by media type rather than the deprecated
// spine toc attribute is required; keeping docTitle and docAuthor in step with
// the package document is ours, since neither spec requires the copies to
// agree.
func TestSpecLegacyNCX(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("2.0", `<dc:title>T</dc:title><dc:creator>Old Author</dc:creator>`),
		`<spine toc="ncx">`, `<spine>`, 1)
	opf = strings.Replace(opf, `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`,
		`<item id="toc" href="nav/toc.ncx" media-type="application/x-dtbncx+xml"/>`, 1)
	ncx := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head/><docTitle><text>old</text></docTitle><docAuthor><text>old</text></docAuthor><navMap><navPoint id="p1"><navLabel><text>Chapter</text></navLabel><content src="a.xhtml"/></navPoint></navMap></ncx>`

	b, err := epub.Open(writeSpecEpub(t, opf, map[string]string{"OEBPS/nav/toc.ncx": ncx}))
	epubtest.Must(t, err)

	defer b.Close()

	b.Title = "New"
	b.Authors = []epub.Author{{Name: "First"}, {Name: "Second"}}
	epubtest.Must(t, b.Save())

	got, err := b.ReadEntry("OEBPS/nav/toc.ncx")
	epubtest.Must(t, err)

	for _, want := range []string{"<text>New</text>", "<text>First</text>", "<text>Second</text>", `id="p1"`, "Chapter"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("NCX missing %q:\n%s", want, got)
		}
	}
}

// ADR-0025 makes the package report what the file says rather than reject a
// book for its metadata. EPUB 3.3 §5.5 requires title, language and identifier
// elements, so an empty metadata block is malformed; opening it is still our
// rule. So is returning Subjects and Contributors as empty slices, not nil.
func TestSpecOpenReportsEmptyMetadata(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"></metadata>
<manifest/><spine/>
</package>`
	p := writeSpecEpub(t, opf, nil)

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if b.Title != "" || b.Description != "" || b.Language != "" || b.Publisher != "" || b.Rights != "" ||
		len(b.Authors) != 0 || len(b.Subjects) != 0 || len(b.Contributors) != 0 || b.Series != nil ||
		b.Pubdate() != "" || len(b.Identifiers()) != 0 || b.CoverPath() != "" {
		t.Errorf("non-zero metadata %+v", b.Metadata)
	}

	if b.Subjects == nil || b.Contributors == nil {
		t.Errorf("Subjects %#v, Contributors %#v, want empty slices", b.Subjects, b.Contributors)
	}
}

// XML 1.0 §2.7 makes CDATA a spelling of a value, and namespaces let foreign
// metadata carry its own prefixes. Preserving unknown elements, declarations,
// CDATA spelling, xml:lang and dir when writing another field is this
// package's guarantee (README), not a spec requirement.
func TestSpecPreservesForeignMetadata(t *testing.T) {
	meta := `<dc:title>Old</dc:title>
<dc:description><![CDATA[A <b> & c]]></dc:description>
<foo:custom xmlns:foo="urn:example">keep</foo:custom>
<meta property="unknown:thing">survives</meta>
<dc:publisher xml:lang="ar" dir="rtl">ناشر</dc:publisher>`

	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Title = "New" })

	for _, want := range []string{`<![CDATA[A <b> & c]]>`, `xmlns:foo="urn:example"`, `foo:custom`, `survives`, `>New<`, `<dc:publisher xml:lang="ar" dir="rtl">`} {
		if !strings.Contains(opf, want) {
			t.Errorf("missing %q in\n%s", want, opf)
		}
	}
}

func writeSpecEpub(t *testing.T, opf string, extra map[string]string) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, extra))

	return p
}

// OPF 2.0 §2.2: "If the dc-metadata element is used, all dc elements must go
// in dc-metadata and all other metadata elements, if any, must go into
// x-metadata." Adding no wrappers to a file without them is ours.
func TestSpecEditsLandInTheLegacyWrappers(t *testing.T) {
	wrapped := strings.Replace(epubtest.OPF("2.0", ""), "</metadata>",
		`<dc-metadata><dc:title>T</dc:title></dc-metadata><x-metadata/></metadata>`, 1)

	_, opf := edit(t, "2.0", "", map[string]string{"OEBPS/content.opf": wrapped}, func(b *epub.Book) {
		b.Description = "New."
		b.Series = &epub.Series{Name: "Wonderland", Index: "3"}
	})

	md := metadata(t, opf)
	if d := md.FindElement("dc-metadata/description"); d == nil || d.Text() != "New." {
		t.Errorf("description is not inside dc-metadata:\n%s", opf)
	}

	if md.FindElement("x-metadata/meta[@name='calibre:series']") == nil {
		t.Errorf("calibre:series is not inside x-metadata:\n%s", opf)
	}

	for _, p := range []string{"description", "meta[@name='calibre:series']"} {
		if md.FindElement(p) != nil {
			t.Errorf("%s was written loose under <metadata>:\n%s", p, opf)
		}
	}

	_, opf = edit(t, "3.0", "", nil, func(b *epub.Book) { b.Series = &epub.Series{Name: "Wonderland", Index: "3"} })
	if strings.Contains(opf, "x-metadata") {
		t.Errorf("a file without wrappers gained one:\n%s", opf)
	}
}

// XML Namespaces §6.2: default namespaces do not apply to attributes, so
// opf:role and opf:file-as need the prefix declared.
func TestSpecEPUB2AttributesGetADeclaredPrefix(t *testing.T) {
	bare := strings.Replace(epubtest.OPF("2.0", ""), ` xmlns:opf="http://www.idpf.org/2007/opf"`, "", 1)

	b, opf := edit(t, "2.0", "", map[string]string{"OEBPS/content.opf": bare},
		func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann Rand", SortName: "Rand, Ann"}} })

	if !strings.Contains(opf, `xmlns:opf="http://www.idpf.org/2007/opf"`) {
		t.Errorf("no xmlns:opf declaration for the prefixed attributes:\n%s", opf)
	}

	if len(b.Authors) != 1 || b.Authors[0].SortName != "Rand, Ann" {
		t.Errorf("authors = %+v, want one sorting as Rand, Ann", b.Authors)
	}
}

// §5.5.3.2.5: once an authority names the scheme, "EPUB creators MUST associate
// a subject code using the term property", so a reused subject keeps both.
// Placing a repeat once, at its first position, is ours.
func TestSpecSubjectsReconcilePreservesRefinements(t *testing.T) {
	b, opf := edit(t, "3.0", `<dc:subject id="s1">Fiction</dc:subject>
<meta refines="#s1" property="authority">LCSH</meta>
<meta refines="#s1" property="term">fs2009027477</meta>
<dc:subject>Science Fiction</dc:subject>`, nil, func(b *epub.Book) {
		b.Subjects = []string{"Space Opera", "Fiction", "Science Fiction", "Space Opera"}
	})

	if want := []string{"Space Opera", "Fiction", "Science Fiction"}; !slices.Equal(b.Subjects, want) {
		t.Errorf("subjects = %q, want %q", b.Subjects, want)
	}

	md := metadata(t, opf)

	fiction := md.FindElement("subject[text()='Fiction']")
	if fiction == nil || fiction.SelectAttrValue("id", "") == "" {
		t.Fatalf("Fiction lost its element or id:\n%s", opf)
	}

	ref := "#" + fiction.SelectAttrValue("id", "")
	for prop, want := range map[string]string{"authority": "LCSH", "term": "fs2009027477"} {
		if m := md.FindElement("meta[@refines='" + ref + "'][@property='" + prop + "']"); m == nil || m.Text() != want {
			t.Errorf("Fiction's %s refinement lost:\n%s", prop, opf)
		}
	}
}

func metadata(t *testing.T, opf string) *etree.Element {
	t.Helper()

	doc := etree.NewDocument()
	epubtest.Must(t, doc.ReadFromString(opf))

	return doc.Root().SelectElement("metadata")
}
