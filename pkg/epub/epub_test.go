package epub_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/beevik/etree"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/filltest"
	"github.com/ramblingenzyme/ebookfs/pkg/epub"
)

func TestReadEditRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		version, meta string
		ids           map[string]string
	}{
		{"2.0", meta2, map[string]string{"isbn": "9780000000002", "uuid": "abc", "unknown": "plain"}},
		{"3.0", meta3, map[string]string{"isbn": "9780000000002", "doi": "10.1000/x", "unknown": "plain", "uuid": "abc"}},
	} {
		t.Run(tc.version, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(tc.version, tc.meta), nil))

			b, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			want := epub.Metadata{
				Title: "Old Title", SortTitle: "Title, Old",
				Authors:     []epub.Author{{Name: "Jane Doe", SortName: "Doe, Jane"}},
				Series:      &epub.Series{Name: "Saga", Index: "2"},
				Description: "desc", Language: "en", Publisher: "Pub", Rights: "CC0",
				Subjects:     []string{"Old", "Kept"},
				Contributors: []epub.Contributor{{Name: "Ed Itor", Role: "edt"}},
			}
			if !reflect.DeepEqual(b.Metadata, want) {
				t.Fatalf("read\n got %+v\nwant %+v", b.Metadata, want)
			}

			if !reflect.DeepEqual(b.Identifiers(), tc.ids) || b.Pubdate() != "2002-03-04" || b.CoverPath() != "OEBPS/cover.png" {
				t.Fatalf("ids %v pubdate %q cover %q", b.Identifiers(), b.Pubdate(), b.CoverPath())
			}

			// An unchanged Save leaves the file untouched.
			before, _ := os.ReadFile(p)

			epubtest.Must(t, b.Save())

			if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
				t.Fatal("no-op Save rewrote the file")
			}

			want = epub.Metadata{
				Title: "New", SortTitle: "New, The",
				Authors:     []epub.Author{{Name: "Rick Roe", SortName: "Roe, Rick"}, {Name: "Jane Doe", SortName: "Doe, J."}},
				Series:      &epub.Series{Name: "Cycle", Index: "1.5.2"},
				Description: "", Language: "fr", Publisher: "P2", Rights: "All",
				Subjects:     []string{"Kept", "New"},
				Contributors: []epub.Contributor{{Name: "Ed Itor", Role: "trl"}, {Name: "Ann", Role: ""}, {Name: "Ed Itor", Role: "edt"}},
			}
			b.Metadata = want

			epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6)))

			epubtest.Must(t, b.Save())

			if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o644 {
				t.Errorf("mode %v", fi.Mode())
			}

			b2, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b2.Close()

			if tc.version == "2.0" {
				// calibre's index holds two components; EPUB 2 has nowhere else to keep it.
				want.Series.Index = "1.5"
				want.Contributors = []epub.Contributor{{Name: "Ed Itor", Role: "trl"}, {Name: "Ann"}, {Name: "Ed Itor", Role: "edt"}}
			} else {
				want.Contributors = []epub.Contributor{{Name: "Ed Itor", Role: "trl"}, {Name: "Ed Itor", Role: "edt"}, {Name: "Ann"}}
			}

			if !reflect.DeepEqual(b2.Metadata, want) {
				t.Fatalf("reread\n got %+v\nwant %+v", b2.Metadata, want)
			}

			opf, _ := b2.ReadEntry(b2.PackagePath())
			ncx, _ := b2.ReadEntry("OEBPS/toc.ncx")
			page, _ := b2.ReadEntry("OEBPS/cover.xhtml")
			cover, _ := b2.Cover()

			for _, c := range []struct {
				in, sub string
				want    bool
			}{
				{string(opf), "survives", true},
				{string(opf), "Not An Author", true},
				{string(opf), "Subtitle Segment", false},
				{string(opf), "2000-01-01T00:00:00Z", false},
				{string(ncx), "<text>New</text>", true},
				{string(ncx), "<text>Rick Roe</text>", true},
				{string(page), `viewBox="0 0 8 6"`, true},
				{string(page), `width="8"`, true},
			} {
				if strings.Contains(c.in, c.sub) != c.want {
					t.Errorf("contains %q = %v\n%s", c.sub, !c.want, c.in)
				}
			}

			if !bytes.Equal(cover, epubtest.PNG(8, 6)) {
				t.Error("cover not replaced")
			}

			// Removing the series and sort title clears every encoding of them.
			b2.Series, b2.SortTitle = nil, ""
			epubtest.Must(t, b2.Save())

			b3, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b3.Close()

			if b3.Series != nil || b3.SortTitle != "" {
				t.Fatalf("series %v sort %q survived removal", b3.Series, b3.SortTitle)
			}
		})
	}
}

// Every Metadata field survives a save filled and a save cleared, so a field
// not wired through reading, change detection and writing fails here.
func TestEveryFieldRoundTrips(t *testing.T) {
	for _, version := range []string{"2.0", "3.0"} {
		t.Run(version, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(version, `<dc:identifier id="uid">x</dc:identifier>`), nil))

			var full epub.Metadata
			// calibre's series_index, the only EPUB 2 home for it, is a number.
			filltest.Fill(&full, map[string]any{"Series.Index": "3"})

			resave := func(m epub.Metadata) epub.Metadata {
				b, err := epub.Open(p)
				epubtest.Must(t, err)

				b.Metadata = m
				epubtest.Must(t, b.Save())
				b.Close()

				b, err = epub.Open(p)
				epubtest.Must(t, err)

				defer b.Close()

				return b.Metadata
			}

			if got := resave(full); !reflect.DeepEqual(got, full) {
				t.Errorf("filled\n got %+v\nwant %+v", got, full)
			}

			if set := filltest.Set(resave(epub.Metadata{})); len(set) > 0 {
				t.Errorf("clearing kept %v", set)
			}
		})
	}
}

func TestSpecCases(t *testing.T) {
	const id = `<dc:identifier id="uid">x</dc:identifier>`

	// EPUB 3.3 §5.5.3.1.2: a multipart title. The first dc:title is the one
	// read (adrs/0027-single-valued-dublin-core.md). An edit to another
	// field keeps every segment, and a title edit leaves "only a single
	// dc:title element", with no refinement left pointing at a removed one.
	t.Run("multipart title", func(t *testing.T) {
		meta := id + `<dc:title id="t1">Main</dc:title><meta refines="#t1" property="title-type">main</meta>
<dc:title id="t2">Sub</dc:title><meta refines="#t2" property="title-type">subtitle</meta>`

		b, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Publisher = "P" })
		if b.Title != "Main" || !strings.Contains(opf, ">Sub<") {
			t.Errorf("title %q, unrelated edit dropped a segment:\n%s", b.Title, opf)
		}

		b, opf = edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Title = "New" })
		if b.Title != "New" || strings.Count(opf, "<dc:title") != 1 || strings.Contains(opf, "#t2") {
			t.Errorf("after title edit:\n%s", opf)
		}
	})

	// EPUB 3.3 D.3.10: every role refinement of a creator counts, so a
	// creator refined as both illustrator and author is an author.
	t.Run("repeated refinements", func(t *testing.T) {
		b, _ := edit(t, "3.0", id+`<dc:title>T</dc:title><dc:creator id="c">Ann</dc:creator>
<meta refines="#c" property="role" scheme="marc:relators">ill</meta>
<meta refines="#c" property="role" scheme="marc:relators">aut</meta>`, nil, func(*epub.Book) {})
		if !reflect.DeepEqual(b.Authors, []epub.Author{{Name: "Ann"}}) {
			t.Errorf("authors %+v", b.Authors)
		}
	})

	// EPUB 3.3 §5.5.5: a rewrite sets exactly one unrefined dcterms:modified,
	// in §5.5.4's UTC form, and leaves a refined one alone. EPUB 2 has no
	// such property and gains none.
	t.Run("dcterms:modified", func(t *testing.T) {
		const refined = `<meta refines="#uid" property="dcterms:modified">1999-01-01T00:00:00Z</meta>`

		_, opf := edit(t, "3.0", id+`<dc:title>T</dc:title><meta property="dcterms:modified">2000-01-01T00:00:00Z</meta>`+refined, nil,
			func(b *epub.Book) { b.Title = "New" })

		unrefined := regexp.MustCompile(`<meta property="dcterms:modified">(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)</meta>`).FindAllStringSubmatch(opf, -1)
		if len(unrefined) != 1 || unrefined[0][1] <= "2000-01-01T00:00:00Z" || !strings.Contains(opf, refined) {
			t.Errorf("modified %v:\n%s", unrefined, opf)
		}

		if _, opf := edit(t, "2.0", id+`<dc:title>T</dc:title>`, nil, func(b *epub.Book) { b.Title = "New" }); strings.Contains(opf, "dcterms:modified") {
			t.Errorf("EPUB 2 gained dcterms:modified:\n%s", opf)
		}
	})

	// OCF 3.3 §4.2.6.3.2 lists encryption.xml entries, and Font Obfuscation
	// (OCF 3.3 §4.4) uses the same file. An obfuscated font is not protected
	// content, so it does not block an edit. TestSaveRefuses covers real
	// encryption.
	t.Run("font obfuscation", func(t *testing.T) {
		for _, algo := range []string{"http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC", "\n  http://www.idpf.org/2008/embedding\n"} {
			enc := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="` +
				algo + `"/><enc:CipherData><enc:CipherReference URI="OEBPS/font.otf"/></enc:CipherData></enc:EncryptedData></encryption>`

			b, _ := edit(t, "3.0", id+`<dc:title>T</dc:title>`, map[string]string{"META-INF/encryption.xml": enc, "OEBPS/font.otf": "obfuscated"},
				func(b *epub.Book) { b.Title = "New" })
			if b.Title != "New" {
				t.Errorf("%s: title %q", algo, b.Title)
			}
		}
	})

	// A series and sort title go where each version keeps them: EPUB 3.3 D.3.7
	// collections and §5.5.3.1.2 file-as for EPUB 3, calibre's metas for EPUB 2,
	// which has no standard home for either. Neither gains the other's form.
	t.Run("series and sort by version", func(t *testing.T) {
		set := func(b *epub.Book) { b.Series, b.SortTitle = &epub.Series{Name: "S", Index: "2"}, "Sort" }

		for _, c := range []struct{ version, has, lacks string }{
			{"3.0", `property="belongs-to-collection"`, "calibre:"},
			{"2.0", `name="calibre:series"`, "belongs-to-collection"},
		} {
			b, opf := edit(t, c.version, id+`<dc:title>T</dc:title>`, nil, set)
			if !reflect.DeepEqual(b.Series, &epub.Series{Name: "S", Index: "2"}) || b.SortTitle != "Sort" ||
				!strings.Contains(opf, c.has) || strings.Contains(opf, c.lacks) {
				t.Errorf("%s: series %+v sort %q:\n%s", c.version, b.Series, b.SortTitle, opf)
			}
		}
	})
}

// OCF §4.3.3: mimetype first, once, stored, exact, whatever the source did.
func TestSaveNormalisesMimetypeAndKeepsEntryOrder(t *testing.T) {
	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)
	raw := epubtest.Bytes(epubtest.Simple("T", "A"), map[string]string{"z/extra": "x"})
	src, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))

	for _, f := range append(src.File[1:], src.File[0], src.File[0]) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate})
		rc, _ := f.Open()

		if err == nil {
			_, err = io.Copy(w, rc)
		}

		if err == nil && f.Name == "mimetype" {
			_, err = w.Write([]byte("\n"))
		}

		if err != nil {
			t.Fatal(err)
		}
	}

	zw.Close()

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, buf.Bytes())

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.Title = "T2"
	epubtest.Must(t, b.Save())

	b.Close()

	zr, _ := zip.OpenReader(p)
	defer zr.Close()

	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}

	mt := zr.File[0]
	if mt.Name != "mimetype" || mt.Method != zip.Store || mt.UncompressedSize64 != 20 || len(mt.Extra) != 0 {
		t.Fatalf("mimetype entry %+v", mt.FileHeader)
	}

	if want := []string{"mimetype", "META-INF/container.xml", "OEBPS/content.opf", "OEBPS/cover.png", "OEBPS/toc.ncx", "OEBPS/cover.xhtml", "z/extra"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("order %v", names)
	}
}

func TestSaveRefuses(t *testing.T) {
	enc := func(uri string) string {
		return `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/><enc:CipherData><enc:CipherReference URI="` + uri + `"/></enc:CipherData></enc:EncryptedData></encryption>`
	}
	// rootedAt moves the package document to entry, which container.xml and
	// encryption.xml both name as uri.
	rootedAt := func(entry, uri string) map[string]string {
		return map[string]string{
			"OEBPS/content.opf": "", entry: epubtest.Simple("T"), "META-INF/encryption.xml": enc(uri),
			"META-INF/container.xml": `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="` +
				uri + `" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		}
	}

	for name, tc := range map[string]struct {
		extra       map[string]string
		edit        func(*epub.Book) error
		editRefuses bool
	}{
		"signed":            {map[string]string{"META-INF/signatures.xml": "<signatures/>"}, nil, false},
		"encrypted package": {map[string]string{"META-INF/encryption.xml": enc("OEBPS/content.opf")}, nil, false},
		"encrypted cover":   {map[string]string{"META-INF/encryption.xml": enc("OEBPS/cover.png")}, func(b *epub.Book) error { return b.SetCover(epubtest.PNG(1, 1)) }, false},
		"bad encryption":    {map[string]string{"META-INF/encryption.xml": "<"}, nil, false},
		// CipherReference/@URI is a URL, so a space in the entry name arrives
		// as %20. Some producers write "%20" literally in both places instead.
		"encrypted package declared as a URL": {rootedAt("OEBPS/my book.opf", "OEBPS/my%20book.opf"), nil, false},
		"encrypted package named literally":   {rootedAt("OEBPS/a%20b.opf", "OEBPS/a%20b.opf"), nil, false},
		"control character":                   {nil, func(b *epub.Book) error { b.Authors = []epub.Author{{Name: "a\x01"}}; return nil }, false},
		"cover not an image":                  {nil, func(b *epub.Book) error { return b.SetCover([]byte("nope")) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T"), tc.extra))
			before, _ := os.ReadFile(p)

			b, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			b.Title = "changed"

			var editErr error

			if tc.edit != nil {
				editErr = tc.edit(b)
			}

			if (editErr != nil) != tc.editRefuses {
				t.Fatalf("edit returned %v, want refusal %v", editErr, tc.editRefuses)
			}

			if editErr == nil && b.Save() == nil {
				t.Fatal("Save succeeded")
			}

			after, _ := os.ReadFile(p)
			left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), epub.SaveTempPattern))

			if !bytes.Equal(before, after) || len(left) != 0 {
				t.Fatal("failed Save changed the file or left a temp file")
			}
		})
	}

	if (&epub.Book{}).Save() == nil {
		t.Error("saved a Book that was never opened")
	}

	if !epubtest.EnforcesPermissions(t) {
		return
	}

	// The new zip is built beside the original, so a read-only directory
	// fails the save.
	dir := t.TempDir()
	epubtest.Write(t, filepath.Join(dir, "b.epub"), epubtest.Bytes(epubtest.Simple("T", "A"), nil))

	b, err := epub.Open(filepath.Join(dir, "b.epub"))
	epubtest.Must(t, err)

	defer b.Close()

	epubtest.Must(t, os.Chmod(dir, 0o555))
	defer os.Chmod(dir, 0o755) //nolint:errcheck // best effort, so TempDir can clean up

	b.Title = "changed"
	if b.Save() == nil {
		t.Error("saved into a read-only directory")
	}
}

// Without a declared cover, an image whose id says "cover" is taken as one,
// the last if several match (guessCover says why). A cover meta naming no item
// falls through to the guess.
func TestCoverFallbacks(t *testing.T) {
	undeclared := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), ` properties="cover-image"`, "", 1)
	thumbFirst := strings.Replace(undeclared, `<item id="cover"`, `<item id="cover-thumb" href="thumb.png" media-type="image/png"/><item id="cover"`, 1)
	dangling := strings.Replace(epubtest.OPF("2.0", "<dc:title>T</dc:title>"), `<meta name="cover" content="cover"/>`, `<meta name="cover" content="gone"/>`, 1)
	otherProperty := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `<item id="cover"`, `<item id="other" href="other.gif" media-type="image/gif" properties="mathml"/><item id="cover"`, 1)
	foreignItem := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), "<manifest>", `<manifest><x:item xmlns:x="urn:other" id="fake" href="fake.png" media-type="image/png" properties="cover-image"/>`, 1)

	for opf, want := range map[string]string{
		undeclared: "OEBPS/cover.png",
		strings.Replace(undeclared, `id="cover"`, `id="img"`, 1): "",
		thumbFirst:    "OEBPS/cover.png",
		dangling:      "OEBPS/cover.png",
		otherProperty: "OEBPS/cover.png",
		foreignItem:   "OEBPS/cover.png",
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		_, coverErr := b.Cover()
		setErr := b.SetCover(epubtest.PNG(2, 2))
		b.Close()

		if b.CoverPath() != want || (want == "") != errors.Is(coverErr, epub.ErrNoCover) || (want == "") != errors.Is(setErr, epub.ErrNoCover) {
			t.Errorf("cover %q, Cover %v, SetCover %v", b.CoverPath(), coverErr, setErr)
		}
	}
}

// D.1.5 lets a document rebind a reserved prefix. Its dcterms:modified then
// names another vocabulary, so Save declares its own prefix beside it.
func TestSaveRespectsReboundPrefixes(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title><meta property="dcterms:modified">theirs</meta>`),
		`unique-identifier="uid"`, `unique-identifier="uid" prefix="dcterms: http://example.com/ marc: http://example.com/m/"`, 1)
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, nil))

	b, _ := epub.Open(p)
	b.Authors = []epub.Author{{Name: "A"}}

	epubtest.Must(t, b.Save())

	got, _ := b.ReadEntry(b.PackagePath())
	b.Close()

	for _, want := range []string{">theirs<", "dcterms2: http://purl.org/dc/terms/", `property="dcterms2:modified"`, `scheme="marc2:relators"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// D.1.4 and D.1.5: when the document rebinds a reserved prefix to a
// different URL, this package mints a new declaration. When several prefixes
// already bind to the target URL, the alphabetically lowest one wins
// (this package's choice, not the spec's).
func TestSaveSpellsWithLowestBoundPrefix(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title><meta property="dcterms:modified">theirs</meta>`),
		`unique-identifier="uid"`, `unique-identifier="uid" prefix="dcterms: http://example.com/ zz: http://purl.org/dc/terms/ aa: http://purl.org/dc/terms/"`, 1)
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, nil))

	b, _ := epub.Open(p)
	b.Authors = []epub.Author{{Name: "A"}}
	epubtest.Must(t, b.Save())

	got, _ := b.ReadEntry(b.PackagePath())
	b.Close()

	if !strings.Contains(string(got), `property="aa:modified"`) {
		t.Errorf("spell did not pick the lowest bound prefix:\n%s", got)
	}
}

// A file with no ids on its creator elements still mints unique ids when
// writing sort names, since each file-as refinement must point at its own
// creator.
func TestSaveMintsUniqueIDsForNewRefinements(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0",
		`<dc:identifier id="uid">x</dc:identifier><dc:creator>Old</dc:creator>`), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.Authors = []epub.Author{{Name: "A", SortName: "A, First"}, {Name: "B", SortName: "B, Second"}}
	epubtest.Must(t, b.Save())

	got, _ := b.ReadEntry(b.PackagePath())
	b.Close()

	opf := string(got)
	if !strings.Contains(opf, `refines="#`) || strings.Count(opf, `refines="#`) < 2 {
		t.Fatalf("file-as refinements missing or not distinct:\n%s", opf)
	}

	if strings.Contains(opf, `refines=""`) {
		t.Errorf("a refinement has an empty refines target:\n%s", opf)
	}

	if b2, _ := epub.Open(p); len(b2.Authors) != 2 || b2.Authors[0].SortName != "A, First" || b2.Authors[1].SortName != "B, Second" {
		if b2 != nil {
			b2.Close()
		}

		t.Errorf("sort names did not survive:\n%s", opf)
	}
}

// Repeated edits must not grow the file. Elements an edit removes and another
// re-adds move to the end, so the first round may reorder. After that, two
// edits taken in turn reach the same bytes every round. synctest freezes the
// clock that stamps dcterms:modified.
func TestAlternatingEditsReachAFixedPoint(t *testing.T) {
	rebinding := strings.Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title><meta property="dcterms:modified">theirs</meta>`),
		`unique-identifier="uid"`, `unique-identifier="uid" prefix="dcterms: http://example.com/ marc: http://example.com/m/"`, 1)

	a := epub.Metadata{
		Title: "New", SortTitle: "New, The",
		Authors:     []epub.Author{{Name: "Rick Roe", SortName: "Roe, Rick"}, {Name: "Jane Doe", SortName: "Doe, J."}},
		Series:      &epub.Series{Name: "Cycle", Index: "1.5"},
		Description: "d", Language: "fr", Publisher: "P2", Rights: "All",
		Subjects:     []string{"Kept", "New"},
		Contributors: []epub.Contributor{{Name: "Ed Itor", Role: "trl"}, {Name: "Ann"}},
	}
	b := epub.Metadata{
		Title: "Other", Authors: []epub.Author{{Name: "Solo"}}, Language: "en",
		Subjects: []string{"Else"}, Contributors: []epub.Contributor{{Name: "Ed Itor", Role: "edt"}},
	}

	for name, opf := range map[string]string{
		"epub2": epubtest.OPF("2.0", meta2), "epub3": epubtest.OPF("3.0", meta3), "rebound prefix": rebinding,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := filepath.Join(t.TempDir(), "b.epub")
				epubtest.Write(t, p, epubtest.Bytes(opf, nil))

				var opfs []string

				for _, md := range []epub.Metadata{a, b, a, b, a} {
					bk, err := epub.Open(p)
					epubtest.Must(t, err)

					bk.Metadata = md
					epubtest.Must(t, bk.Save())

					got, err := bk.ReadEntry(bk.PackagePath())
					epubtest.Must(t, err)
					bk.Close()

					opfs = append(opfs, string(got))
				}

				if opfs[2] != opfs[4] {
					t.Errorf("a later round changed the file\n--- round two ---\n%s\n--- round three ---\n%s", opfs[2], opfs[4])
				}
			})
		})
	}
}

// A cover is replaced in place, so only the same format fits. The page that
// shows it takes the new size, except where it sizes by percentage.
// The page uses &nbsp;, which §6.1.2 allows in a content document.
func TestSetCoverFormats(t *testing.T) {
	var jpg bytes.Buffer
	epubtest.Must(t, jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 5, 7)), nil))

	withCover := func(name, mediaType string) []byte {
		opf := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `href="cover.png" media-type="image/png"`, `href="`+name+`" media-type="`+mediaType+`"`, 1)
		opf = strings.Replace(opf, "</package>", `<guide><reference type="cover" href="cover.xhtml"/></guide></package>`, 1)

		return epubtest.Bytes(opf, map[string]string{
			"OEBPS/cover.png":   "",
			"OEBPS/" + name:     jpg.String(),
			"OEBPS/cover.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Cover&nbsp;Page</title></head><body><img src="` + name + `" width="50%" height="9"/></body></html>`,
		})
	}

	for _, c := range []struct {
		name, mediaType string
		img             []byte
		want            error
	}{
		{"cover.jpg", "image/jpeg", jpg.Bytes(), nil},
		{"cover.jpg", "image/jpeg", epubtest.PNG(1, 1), epub.ErrInvalidValue},
		{"cover.gif", "image/gif", jpg.Bytes(), epub.ErrUneditable},
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, withCover(c.name, c.mediaType))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		if err := b.SetCover(c.img); !errors.Is(err, c.want) {
			t.Fatalf("%s: SetCover %v", c.name, err)
		}

		epubtest.Must(t, b.Save())

		page, _ := b.ReadEntry("OEBPS/cover.xhtml")
		b.Close()

		if c.want == nil && !strings.Contains(string(page), `width="50%" height="7"`) {
			t.Errorf("cover page not refitted:\n%s", page)
		}
	}
}

// An EPUB 3 file may carry EPUB 2's opf:file-as and opf:role. They are kept in
// step with the refinements, and a role list opf:role cannot hold clears it.
func TestEPUB3KeepsLegacyAttributesInStep(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", `<dc:title>T</dc:title>
<dc:creator opf:file-as="Old">Jane</dc:creator><dc:contributor opf:role="edt">Ed</dc:contributor>`), nil))

	for _, step := range []struct {
		contributors []epub.Contributor
		want, gone   string
	}{
		{[]epub.Contributor{{Name: "Ed", Role: "trl"}}, `opf:role="trl"`, `opf:role="edt"`},
		{[]epub.Contributor{{Name: "Ed", Role: "trl"}, {Name: "Ed", Role: "edt"}}, `opf:file-as="Doe, Jane"`, `opf:role`},
	} {
		b, err := epub.Open(p)
		epubtest.Must(t, err)

		b.Authors = []epub.Author{{Name: "Jane", SortName: "Doe, Jane"}}
		b.Contributors = step.contributors

		epubtest.Must(t, b.Save())

		opf, _ := b.ReadEntry(b.PackagePath())
		b.Close()

		if !strings.Contains(string(opf), step.want) || strings.Contains(string(opf), step.gone) {
			t.Errorf("want %s without %s:\n%s", step.want, step.gone, opf)
		}
	}
}

// adrs/0027-single-valued-dublin-core.md: a repeated description, language,
// publisher or rights reads as its first non-empty element, and an edit
// changes the primary one, leaving the extras.
func TestRepeatedElementsAreSingleValued(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", `<dc:title>T</dc:title>
<dc:publisher></dc:publisher><dc:publisher>First</dc:publisher><dc:publisher>Co-publisher</dc:publisher>
<dc:language>en</dc:language><dc:language>fr</dc:language>`), nil))

	b, _ := epub.Open(p)
	defer b.Close()

	if b.Publisher != "First" || b.Language != "en" {
		t.Fatalf("read %q %q", b.Publisher, b.Language)
	}

	b.Publisher = "Edited"
	epubtest.Must(t, b.Save())

	opf, _ := b.ReadEntry(b.PackagePath())
	if !strings.Contains(string(opf), ">Edited<") || !strings.Contains(string(opf), ">Co-publisher<") || strings.Contains(string(opf), ">First<") {
		t.Errorf("publishers after edit:\n%s", opf)
	}
}

// The guide is the only pointer to this cover page, since the spine opens on
// a chapter.
func TestSetCoverRefitsTheGuideCoverPage(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier></metadata>
<manifest>
<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>
<item id="ch1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
<item id="page" href="titlepage.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine><itemref idref="ch1"/><itemref idref="page"/></spine>
<guide><reference type="Cover" href="titlepage.xhtml"/></guide>
</package>`
	page := `<html xmlns="http://www.w3.org/1999/xhtml"><head><style><![CDATA[
div > img { width: 100%; }
]]></style></head><body><div><img src="cover.png" width="4" height="4" alt=""/></div></body></html>`

	b, _ := edit(t, "3.0", "", map[string]string{
		"OEBPS/content.opf":     opf,
		"OEBPS/chapter1.xhtml":  `<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`,
		"OEBPS/titlepage.xhtml": page,
	}, func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6))) })

	got := entry(t, b, "OEBPS/titlepage.xhtml")
	if !strings.Contains(got, `width="8"`) || !strings.Contains(got, `height="6"`) {
		t.Errorf("cover page img not refitted to 8×6:\n%s", got)
	}

	if !strings.Contains(got, "<![CDATA[") || strings.Contains(got, "&gt;") {
		t.Errorf("the stylesheet's CDATA was re-encoded:\n%s", got)
	}
}

// The spine is where a cover page is looked for when the guide names none. An
// encrypted cover page is left alone.
func TestSetCoverRefitsTheSpineCoverPage(t *testing.T) {
	const page = `<html xmlns="http://www.w3.org/1999/xhtml"><body><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><image width="4" height="4" href="cover.png"/></svg></body></html>`

	spine := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `href="p.xhtml"`, `href="cover.xhtml"`, 1)
	encrypted := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/><enc:CipherData><enc:CipherReference URI="OEBPS/cover.xhtml"/></enc:CipherData></enc:EncryptedData></encryption>`

	for _, tc := range []struct {
		name  string
		extra map[string]string
		refit bool
	}{
		{"plain", map[string]string{"OEBPS/content.opf": spine, "OEBPS/cover.xhtml": page}, true},
		{"encrypted", map[string]string{"OEBPS/content.opf": spine, "OEBPS/cover.xhtml": page, "META-INF/encryption.xml": encrypted}, false},
	} {
		b, _ := edit(t, "3.0", "", tc.extra, func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(10, 8))) })

		if got := strings.Contains(entry(t, b, "OEBPS/cover.xhtml"), `viewBox="0 0 10 8"`); got != tc.refit {
			t.Errorf("%s: refitted = %v, want %v", tc.name, got, tc.refit)
		}
	}
}

// The spine is where a cover page is looked for when the guide names none.
func TestSetCoverWithoutASpine(t *testing.T) {
	for name, spine := range map[string]string{"no spine": "", "empty spine": "<spine/>"} {
		t.Run(name, func(t *testing.T) {
			opf := strings.Replace(epubtest.OPF("3.0", ""), `<spine toc="ncx"><itemref idref="page"/></spine>`, spine, 1)

			b, _ := edit(t, "3.0", "", map[string]string{"OEBPS/content.opf": opf},
				func(b *epub.Book) { epubtest.Must(t, b.SetCover(epubtest.PNG(8, 6))) })

			if c, err := b.Cover(); err != nil || !bytes.Equal(c, epubtest.PNG(8, 6)) {
				t.Errorf("cover not replaced: %v", err)
			}
		})
	}
}

func TestNCXFollowsTitleAndAuthorEdits(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:title>Old</dc:title>`, nil, func(b *epub.Book) { b.Title = "New Title" })
	if got := ncxTexts(t, b, "docTitle"); !slices.Equal(got, []string{"New Title"}) {
		t.Errorf("after a title-only edit, docTitle = %q", got)
	}

	foreign := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" xmlns:x="urn:other" version="2005-1"><head/>` +
		`<x:docTitle><text>fake</text></x:docTitle><docTitle><text>old</text></docTitle><navMap/></ncx>`
	b, _ = edit(t, "3.0", `<dc:title>Old</dc:title>`, map[string]string{"OEBPS/toc.ncx": foreign}, func(b *epub.Book) { b.Title = "New Title" })

	if got := ncxTexts(t, b, "docTitle"); !slices.Equal(got, []string{"fake", "New Title"}) {
		t.Errorf("beside a docTitle in another namespace, docTitle = %q", got)
	}

	bare := `<ncx version="2005-1"><head/><docTitle><text>old</text></docTitle><docAuthor><text>old</text></docAuthor><navMap/></ncx>`
	b, _ = edit(t, "3.0", `<dc:title>Old</dc:title>`, map[string]string{"OEBPS/toc.ncx": bare}, func(b *epub.Book) {
		b.Title, b.Authors = "New Title", []epub.Author{{Name: "Ann"}}
	})

	if title, author := ncxTexts(t, b, "docTitle"), ncxTexts(t, b, "docAuthor"); !slices.Equal(title, []string{"New Title"}) || !slices.Equal(author, []string{"Ann"}) {
		t.Errorf("in an NCX without its namespace, docTitle = %q, docAuthor = %q", title, author)
	}

	b, _ = edit(t, "3.0", `<dc:creator>Old</dc:creator>`, nil, func(b *epub.Book) {
		b.Authors = []epub.Author{{Name: "Ann"}, {Name: "Bo"}, {Name: "Cy"}}
	})

	if got, want := ncxTexts(t, b, "docAuthor"), []string{"Ann", "Bo", "Cy"}; !slices.Equal(got, want) {
		t.Errorf("docAuthor = %q, want %q", got, want)
	}

	// The NCX content model puts navMap after every docAuthor.
	var tags []string
	for _, el := range ncxDoc(t, b).ChildElements() {
		tags = append(tags, el.Tag)
	}

	if want := []string{"head", "docTitle", "docAuthor", "docAuthor", "docAuthor", "navMap"}; !slices.Equal(tags, want) {
		t.Errorf("ncx children = %q, want %q", tags, want)
	}
}

// A repeat is placed once, at its first position, since placing it again
// would move it to the end.
func TestAuthorEditReusesCreatorsAndPlacesARepeatOnce(t *testing.T) {
	b, _ := edit(t, "3.0", `<dc:creator>Jane Doe</dc:creator><dc:creator>Old Coauthor</dc:creator>`, nil,
		func(b *epub.Book) {
			b.Authors = []epub.Author{{Name: "Jane Doe"}, {Name: "New Person"}, {Name: "Jane Doe"}}
		})

	var names []string
	for _, a := range b.Authors {
		names = append(names, a.Name)
	}

	if want := []string{"Jane Doe", "New Person"}; !slices.Equal(names, want) {
		t.Errorf("authors = %q, want %q", names, want)
	}
}

// An alternate-script refinement describes one name, so it stays with its
// author through a reorder and leaves with them. A renamed author is a new
// person to the writer, so the old name's script goes too. The spec is silent
// on all three, so the rule is ours.
func TestAuthorEditKeepsAnUnmanagedRefinementWithItsAuthor(t *testing.T) {
	const meta = `<dc:title>T</dc:title><dc:creator id="c1">Jane Doe</dc:creator>
<meta refines="#c1" property="alternate-script" xml:lang="ja">ドゥ・ジェーン</meta>`

	for name, tc := range map[string]struct {
		authors []epub.Author
		kept    bool
	}{
		"reorder": {[]epub.Author{{Name: "Bob Jones"}, {Name: "Jane Doe"}}, true},
		"drop":    {[]epub.Author{{Name: "Bob Jones"}}, false},
		"rename":  {[]epub.Author{{Name: "Janet Doe"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Authors = tc.authors })

			script := strings.Count(opf, `refines="#c1" property="alternate-script"`)
			if want := map[bool]int{true: 1, false: 0}[tc.kept]; script != want || (!tc.kept && strings.Contains(opf, "ドゥ")) {
				t.Errorf("alternate-script refinements on c1 = %d, want %d:\n%s", script, want, opf)
			}

			if tc.kept && !strings.Contains(opf, `<dc:creator id="c1">Jane Doe</dc:creator>`) {
				t.Errorf("Jane Doe lost the element her refinement points at:\n%s", opf)
			}
		})
	}
}

// A reorder moves each creator with the refinements directly after it, and
// leaves the indentation and a comment between creators where they stood. A
// new creator and each new refinement take the indentation of the line before.
func TestAuthorReorderMovesRefinementsAndKeepsLayout(t *testing.T) {
	b, opf := edit(t, "3.0", `  <dc:title>T</dc:title>
  <dc:creator id="a">Ann</dc:creator>
  <meta refines="#a" property="file-as">Ann, A</meta>
  <!-- between -->
  <dc:creator id="b">Bo</dc:creator>
  <meta refines="#b" property="file-as">Bo, B</meta>
  <dc:language>en</dc:language>
`, nil, func(b *epub.Book) {
		b.Authors = []epub.Author{b.Authors[1], b.Authors[0], {Name: "Cy"}}
	})

	want := `
  <dc:creator id="b">Bo</dc:creator>
  <meta refines="#b" property="file-as">Bo, B</meta>
  <meta refines="#b" property="role" scheme="marc:relators">aut</meta>
  <!-- between -->
  <dc:creator id="a">Ann</dc:creator>
  <meta refines="#a" property="file-as">Ann, A</meta>
  <meta refines="#a" property="role" scheme="marc:relators">aut</meta>
  <dc:creator id="ebookfs-creator">Cy</dc:creator>
  <meta refines="#ebookfs-creator" property="role" scheme="marc:relators">aut</meta>
  <dc:language>en</dc:language>
`
	if !strings.Contains(opf, want) {
		t.Errorf("reordered creators lost their refinements or layout:\n%s", opf)
	}

	if names := []string{b.Authors[0].SortName, b.Authors[1].SortName}; !slices.Equal(names, []string{"Bo, B", "Ann, A"}) {
		t.Errorf("sort names %q", names)
	}
}

// isAuthor reads a role-less creator as an author, but that reading is ours,
// so every author Save writes carries aut.
func TestAuthorEditGivesARolelessCreatorAut(t *testing.T) {
	for version, want := range map[string]string{
		"2.0": `opf:role="aut"`,
		"3.0": `property="role" scheme="marc:relators">aut</meta>`,
	} {
		b, opf := edit(t, version, `<dc:title>T</dc:title><dc:creator id="c1">Ann</dc:creator>`, nil,
			func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann", SortName: "A"}} })

		if !strings.Contains(opf, want) || strings.Count(opf, "<dc:creator") != 1 || len(b.Authors) != 1 {
			t.Errorf("%s: want one creator with %s, authors %+v:\n%s", version, want, b.Authors, opf)
		}
	}
}

// Save hands the Book the rewritten file, so a second save lands in the same
// file without the Book being reopened.
func TestBookStaysUsableAfterSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("Old", "A"), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	for _, title := range []string{"First", "Second"} {
		b.Title = title
		epubtest.Must(t, b.Save())
	}

	reopened, err := epub.Open(p)
	epubtest.Must(t, err)

	defer reopened.Close()

	if reopened.Title != "Second" {
		t.Errorf("title on disk = %q, want Second", reopened.Title)
	}
}

func ncxDoc(t *testing.T, b *epub.Book) *etree.Element {
	t.Helper()

	doc := etree.NewDocument()
	epubtest.Must(t, doc.ReadFromString(entry(t, b, "OEBPS/toc.ncx")))

	return doc.Root()
}

func ncxTexts(t *testing.T, b *epub.Book, tag string) []string {
	t.Helper()

	var out []string
	for _, el := range ncxDoc(t, b).SelectElements(tag) {
		out = append(out, el.SelectElement("text").Text())
	}

	return out
}

func entry(t *testing.T, b *epub.Book, name string) string {
	t.Helper()

	data, err := b.ReadEntry(name)
	epubtest.Must(t, err)

	return string(data)
}

func TestRasterCoverDetection(t *testing.T) {
	base := epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`)

	for name, tc := range map[string]struct{ item, meta string }{
		"empty media-type": {
			item: `<item id="img0" href="cover.png" media-type="" properties="cover-image"/>`,
		},
		"svg media-type": {
			item: `<item id="img1" href="cover.svg" media-type="image/svg+xml" properties="cover-image"/>`,
		},
		"xhtml media-type": {
			item: `<item id="page1" href="cover.xhtml" media-type="application/xhtml+xml" properties="cover-image"/>`,
		},
		"legacy meta wrong id": {
			item: `<item id="other" href="img.png" media-type="image/png"/>`,
			meta: `<meta name="cover" content="wrong-id"/>`,
		},
		"guessCover non-image": {
			item: `<item id="cover" href="coverpage.xhtml" media-type="application/xhtml+xml"/>`,
			meta: `<meta name="cover" content="nonexistent"/>`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			opf := strings.Replace(base, `<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>`, tc.item, 1)
			if tc.meta != "" {
				opf = strings.Replace(opf, "</metadata>", tc.meta+"</metadata>", 1)
			}

			p := filepath.Join(t.TempDir(), "b.epub")
			epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{"OEBPS/cover.svg": "<svg/>", "OEBPS/img.png": ""}))

			b, err := epub.Open(p)
			epubtest.Must(t, err)

			defer b.Close()

			if b.CoverPath() != "" {
				t.Errorf("cover detected from %s: %q", name, b.CoverPath())
			}
		})
	}
}

func TestSyncNCXOnlyOnRelevantFields(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A"), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	before, _ := b.ReadEntry("OEBPS/toc.ncx")
	b.Publisher = "Changed"
	epubtest.Must(t, b.Save())
	after, _ := b.ReadEntry("OEBPS/toc.ncx")
	b.Close()

	if !bytes.Equal(before, after) {
		t.Error("NCX touched by publisher-only edit")
	}
}

func TestElementRemoveUnbinds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>
<dc:creator id="c1">Ann</dc:creator><meta refines="#c1" property="role" scheme="marc:relators">aut</meta>`), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.Authors = nil
	epubtest.Must(t, b.Save())

	b.Authors = []epub.Author{{Name: "Bob"}}
	epubtest.Must(t, b.Save())
	got, _ := b.ReadEntry(b.PackagePath())
	b.Close()

	if !strings.Contains(string(got), ">Bob<") {
		t.Errorf("Bob not written after remove:\n%s", got)
	}

	if strings.Contains(string(got), ">Ann<") {
		t.Errorf("Ann survived:\n%s", got)
	}
}

func TestReads(t *testing.T) {
	contributors := func(b *epub.Book) any { return b.Contributors }
	doi := func(b *epub.Book) any { return b.Identifiers()["doi"] }

	for _, tc := range []struct {
		name, version, meta string
		got                 func(*epub.Book) any
		want                any
	}{
		{"opf:role", "2.0", `<dc:contributor opf:role="ill">Someone</dc:contributor>`, contributors, []epub.Contributor{{Name: "Someone", Role: "ill"}}},
		{"a repeated role once", "3.0", `<dc:contributor id="c1">Ed</dc:contributor>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>`, contributors, []epub.Contributor{{Name: "Ed", Role: "edt"}}},
		{"a calibre:series meta in another namespace", "2.0", `<x:meta xmlns:x="urn:other" name="calibre:series" content="Fake"/>`, func(b *epub.Book) any { return b.Series }, (*epub.Series)(nil)},
		{"calibre series without an index", "2.0", `<meta name="calibre:series" content="One"/>`, func(b *epub.Book) any { return b.Series.Name }, "One"},
		{"a positionless collection borrows calibre's index for the same series", "3.0", `<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta name="calibre:series" content="Saga"/><meta name="calibre:series_index" content="7"/>`, func(b *epub.Book) any { return *b.Series }, epub.Series{Name: "Saga", Index: "7"}},
		{"a positionless collection ignores calibre's index for another series", "3.0", `<meta property="belongs-to-collection" id="s">Saga</meta>
<meta refines="#s" property="collection-type">series</meta>
<meta name="calibre:series" content="Other"/><meta name="calibre:series_index" content="7"/>`, func(b *epub.Book) any { return *b.Series }, epub.Series{Name: "Saga"}},
		{"a blank creator skipped", "3.0", `<dc:creator id="c1"> </dc:creator><dc:creator id="c2">Real</dc:creator>`, func(b *epub.Book) any { return b.Authors }, []epub.Author{{Name: "Real"}}},
		{"an unnamed collection is no series", "3.0", `<meta property="belongs-to-collection" id="e"></meta>
<meta refines="#e" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="r">Real</meta>
<meta refines="#r" property="collection-type">series</meta>`, func(b *epub.Book) any { return b.Series.Name }, "Real"},
		{"a schemed collection-type is no series", "3.0", `<meta property="belongs-to-collection" id="s">Schemed</meta>
<meta refines="#s" property="collection-type" scheme="urn:example">series</meta>`, func(b *epub.Book) any { return b.Series }, (*epub.Series)(nil)},
		{"identifier-type under another scheme ignored", "3.0", `<dc:identifier id="x">other</dc:identifier>
<meta refines="#x" property="identifier-type" scheme="urn:wrong">06</meta>`, doi, ""},
		{"identifier-type without a scheme", "3.0", `<dc:identifier id="x">doi-val</dc:identifier>
<meta refines="#x" property="identifier-type">doi</meta>`, doi, "doi-val"},
		{"onix identifier-type over an unschemed one", "3.0", `<dc:identifier id="x">10.1000/y</dc:identifier>
<meta refines="#x" property="identifier-type">wrong</meta>
<meta refines="#x" property="identifier-type" scheme="onix:codelist5">06</meta>`, doi, "10.1000/y"},
		{"only empty titles", "3.0", `<dc:title></dc:title><dc:title></dc:title>`, func(b *epub.Book) any { return b.Title }, ""},
		{"an empty publication date skipped", "2.0", `<dc:date opf:event="publication"></dc:date><dc:date>2020</dc:date>`, func(b *epub.Book) any { return b.Pubdate() }, "2020"},
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF(tc.version, tc.meta), nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		if got := tc.got(b); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}

		b.Close()
	}
}

// Each row edits a file, checks the package document it saves, and checks
// that the reopened book reads back what was set. A pattern in has or lacks
// is a regular expression.
func TestEdits(t *testing.T) {
	series := func(name, index string) func(*epub.Book) {
		return func(b *epub.Book) { b.Series = &epub.Series{Name: name, Index: index} }
	}
	contributors := func(cs ...epub.Contributor) func(*epub.Book) {
		return func(b *epub.Book) { b.Contributors = cs }
	}
	withPackage := func(attr string) map[string]string {
		return map[string]string{"OEBPS/content.opf": strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `unique-identifier="uid"`, `unique-identifier="uid" `+attr, 1)}
	}
	unbound := strings.Replace(epubtest.OPF("3.0", ""), ` xmlns:dc="http://purl.org/dc/elements/1.1/"`, "", 1)
	dPrefix := strings.NewReplacer(`xmlns:dc=`, `xmlns:d=`, "<dc:", "<d:", "</dc:", "</d:").Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title><dc:identifier id="uid">x</dc:identifier>`))
	keepFirst := func(m *epub.Metadata) { m.Authors = m.Authors[:1] }
	retitle := func(b *epub.Book) { b.Title = "New" }
	paddedVersion := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `version="3.0"`, `version="  3.0  "`, 1)
	oebps1 := strings.NewReplacer(` xmlns="http://www.idpf.org/2007/opf"`, "", "elements/1.1/", "elements/1.0/").Replace(epubtest.OPF("2.0", "<dc:title>Old</dc:title>"))

	for _, tc := range []struct {
		name, version, meta string
		extra               map[string]string
		change              func(*epub.Book)
		has, lacks          []string
		count               map[string]int
		// reread adjusts what the reopened book should hold, for a write that
		// drops a repeat.
		reread func(*epub.Metadata)
	}{
		{
			name: "a minted id skips a taken one", version: "3.0",
			meta: `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="ebookfs-series"></meta>
<meta refines="#ebookfs-series" property="collection-type">series</meta>`,
			change: series("New", "1"), has: []string{`id="ebookfs-series-2"`},
		},
		{
			name: "series into a collection in a 2.0 file", version: "2.0",
			meta: `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s">Existing</meta>
<meta refines="#s" property="collection-type">series</meta>`,
			change: series("Updated", "3"), has: []string{">Updated<"},
		},
		{
			name: "series into calibre meta in a 3.0 file", version: "3.0",
			meta:   `<dc:title>T</dc:title><meta name="calibre:series" content="Calibre"/><meta name="calibre:series_index" content="1"/>`,
			change: series("New", "2"), has: []string{`calibre:series" content="New"`},
		},
		{
			name: "series inside x-metadata", version: "2.0",
			meta: `<dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title></dc-metadata>
<x-metadata><meta name="calibre:series" content="Old"/><meta name="calibre:series_index" content="9"/></x-metadata>`,
			change: series("New", "1"), has: []string{`(?s)<x-metadata.*content="New"`},
		},
		{
			name: "a padded 3.0 is EPUB 3", version: "3.0", extra: map[string]string{"OEBPS/content.opf": paddedVersion},
			change: series("S", "1"), has: []string{"belongs-to-collection"},
		},
		{
			name: "clearing the series drops every collection", version: "3.0",
			meta: `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s1">A</meta>
<meta refines="#s1" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="s2">B</meta>
<meta refines="#s2" property="collection-type">series</meta>`,
			change: func(b *epub.Book) { b.Series = nil }, lacks: []string{"belongs-to-collection"},
		},
		{
			name: "one element per person", version: "3.0", meta: `<dc:title>T</dc:title>`,
			change: contributors(epub.Contributor{Name: "Ann", Role: "aut"}, epub.Contributor{Name: "Ann", Role: "ill"}),
			has:    []string{">aut<", ">ill<"}, count: map[string]int{">Ann<": 1},
		},
		{
			name: "EPUB 2 has one element per role", version: "2.0", meta: `<dc:title>T</dc:title>`,
			change: contributors(epub.Contributor{Name: "A", Role: "aut"}, epub.Contributor{Name: "A", Role: "ill"}, epub.Contributor{Name: "B", Role: "aut"}),
			count:  map[string]int{"<dc:contributor": 3},
		},
		{
			name: "swapped roles keep their order", version: "2.0",
			meta:   `<dc:title>T</dc:title><dc:contributor id="c1" opf:role="edt">Ed</dc:contributor><dc:contributor id="c2" opf:role="trl">Ed</dc:contributor>`,
			change: contributors(epub.Contributor{Name: "Ed", Role: "trl"}, epub.Contributor{Name: "Ed", Role: "edt"}),
		},
		{
			name: "role refinements replaced", version: "3.0",
			meta: `<dc:title>T</dc:title><dc:contributor id="c1">Ed</dc:contributor>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
<meta refines="#c1" property="role" scheme="marc:relators">trl</meta>
<meta refines="#c1" property="role" scheme="marc:relators">ill</meta>`,
			change: contributors(epub.Contributor{Name: "Ed", Role: "aut"}),
			has:    []string{">aut<"}, count: map[string]int{`property="role"`: 1},
		},
		{
			name: "opf:role cleared for a role list", version: "3.0",
			meta:   `<dc:title>T</dc:title><dc:contributor opf:role="edt">Ed</dc:contributor>`,
			change: contributors(epub.Contributor{Name: "Ed", Role: "aut"}, epub.Contributor{Name: "Ed", Role: "ill"}),
			lacks:  []string{`opf:role="edt"`},
		},
		{
			name: "opf:file-as updated in place", version: "2.0",
			meta:   `<dc:title>T</dc:title><dc:creator opf:file-as="Old, Name" opf:role="aut">Ann</dc:creator>`,
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann", SortName: "New, Name"}} },
			has:    []string{`opf:file-as="New, Name"`}, count: map[string]int{"file-as": 1},
		},
		{
			// The read matches file-as by local name, so an opf:file-as added
			// beside a bare one would leave the stale one for the next read.
			name: "bare file-as updated in place", version: "2.0",
			meta:   `<dc:creator opf:role="aut" file-as="Stale, Name">Ann Rand</dc:creator>`,
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann Rand", SortName: "Rand, Ann"}} },
			count:  map[string]int{"file-as=": 1},
		},
		{
			name: "file-as refinement updated", version: "3.0",
			meta:   `<dc:title id="t">T</dc:title><meta refines="#t" property="file-as">T, The</meta>`,
			change: func(b *epub.Book) { b.SortTitle = "Updated" }, has: []string{">Updated<"},
		},
		{
			name: "file-as refinement removed", version: "3.0",
			meta:   `<dc:title id="t">T</dc:title><meta refines="#t" property="file-as">T, The</meta>`,
			change: func(b *epub.Book) { b.SortTitle = "" }, lacks: []string{"file-as"},
		},
		{
			name: "title segments and their refinements dropped", version: "3.0",
			meta: `<dc:title id="t1">Main</dc:title><meta refines="#t1" property="title-type">main</meta>
<dc:title id="t2">Sub</dc:title><meta refines="#t2" property="title-type">subtitle</meta>
<dc:title id="t3">Another</dc:title>`,
			change: func(b *epub.Book) { b.Title = "Only" },
			lacks:  []string{"#t2", "#t3"}, count: map[string]int{"<dc:title": 1},
		},
		{
			name: "empty titles replaced by one", version: "3.0", meta: `<dc:title></dc:title><dc:title></dc:title>`,
			change: func(b *epub.Book) { b.Title = "Set" }, count: map[string]int{"<dc:title": 1},
		},
		{
			// §5.5.2 makes an empty value invalid and says no more. Writing
			// into the first empty element, rather than adding one, is ours.
			name: "empty element written in place", version: "3.0",
			meta:   `<dc:description>   </dc:description><dc:description></dc:description>`,
			change: func(b *epub.Book) { b.Description = "New." }, count: map[string]int{"<dc:description": 2},
		},
		{
			name: "a prefix other than dc reused", version: "3.0", extra: map[string]string{"OEBPS/content.opf": dPrefix},
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "New"}} }, has: []string{"<d:creator"},
		},
		{
			name: "dc bound on package", version: "3.0",
			extra:  map[string]string{"OEBPS/content.opf": strings.Replace(unbound, `unique-identifier="uid"`, `unique-identifier="uid" xmlns:dcx="http://purl.org/dc/elements/1.1/"`, 1)},
			change: retitle, has: []string{"<dcx:title>New</dcx:title>"},
		},
		{
			name: "dc bound nowhere", version: "3.0", extra: map[string]string{"OEBPS/content.opf": unbound},
			change: retitle, has: []string{"<dc:title>New</dc:title>"},
		},
		{name: "a prefix attribute with an odd token count", version: "3.0", extra: withPackage(`prefix="broken"`), change: retitle},
		{name: "a prefix attribute with a bare colon", version: "3.0", extra: withPackage(`prefix=": http://example.com/ valid: http://example.com/v/"`), change: retitle},
		{name: "dcterms:modified", version: "3.0", meta: `<dc:title>T</dc:title>`, change: retitle, has: []string{`property="dcterms:modified"`}},
		{name: "an unknown prefix kept", version: "3.0", meta: `<dc:title>T</dc:title><meta property="custom:thing">val</meta>`, change: retitle, has: []string{`property="custom:thing"`}},
		{
			name: "EPUB 2 authors get opf:role", version: "2.0", meta: `<dc:title>T</dc:title>`,
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann"}} }, has: []string{`opf:role="aut"`},
		},
		{
			name: "a repeated new author placed once", version: "3.0", meta: `<dc:title>T</dc:title>`,
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann"}, {Name: "Ann"}} },
			count:  map[string]int{"<dc:creator": 1}, reread: keepFirst,
		},
		{
			name: "a repeat of a replacing author placed once", version: "3.0", meta: `<dc:title>T</dc:title><dc:creator id="c1">Ann</dc:creator>`,
			change: func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Bob"}, {Name: "Bob"}} },
			count:  map[string]int{">Bob<": 1}, reread: keepFirst,
		},
		{
			name: "a repeated subject placed once", version: "3.0", meta: `<dc:title>T</dc:title>`,
			change: func(b *epub.Book) { b.Subjects = []string{"Alpha", "Alpha", "Beta"} },
			count:  map[string]int{">Alpha<": 1}, reread: func(m *epub.Metadata) { m.Subjects = []string{"Alpha", "Beta"} },
		},
		{
			name: "an existing subject reused", version: "3.0", meta: `<dc:title>T</dc:title><dc:subject>Keep</dc:subject>`,
			change: func(b *epub.Book) { b.Subjects = []string{"Keep", "New", "Keep"} },
			count:  map[string]int{">Keep<": 1}, reread: func(m *epub.Metadata) { m.Subjects = []string{"Keep", "New"} },
		},
		{
			name: "a new series replaces every collection", version: "3.0",
			meta: `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s1">First</meta>
<meta refines="#s1" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="s2">Second</meta>
<meta refines="#s2" property="collection-type">series</meta>`,
			change: series("New", "1"), lacks: []string{"First", "Second"},
		},
		{
			name: "calibre's index keeps two parts", version: "2.0", meta: `<dc:title>T</dc:title>`,
			change: series("S", "1.2.3"), has: []string{`calibre:series_index" content="1.2"`},
			reread: func(m *epub.Metadata) { m.Series = &epub.Series{Name: "S", Index: "1.2"} },
		},
		{name: "group-position keeps every part", version: "3.0", meta: `<dc:title>T</dc:title>`, change: series("S", "1.2.3"), has: []string{">1.2.3<"}},
		{
			name: "clearing the series drops calibre meta", version: "2.0",
			meta:   `<dc:title>T</dc:title><meta name="calibre:series" content="Old"/><meta name="calibre:series_index" content="5"/>`,
			change: func(b *epub.Book) { b.Series = nil }, lacks: []string{"calibre:series"},
		},
		{
			name: "comments and CDATA in a field stay", version: "3.0",
			meta: `<dc:title><!-- keep -->Old</dc:title><dc:publisher>Old<!-- mid -->Tail</dc:publisher>
<dc:description><![CDATA[<p>Old</p>]]></dc:description><dc:rights><![CDATA[Old]]></dc:rights>`,
			change: func(b *epub.Book) {
				b.Title, b.Publisher, b.Description, b.Rights = "New", "New", "<p>New</p>", "a]]>b"
			},
			has: []string{`<!-- keep -->New<`, `>New<!-- mid --></dc:publisher>`, `<!\[CDATA\[<p>New</p>\]\]>`},
		},
		{
			name: "a look-alike in another namespace is left alone", version: "3.0",
			meta:   `<dc:title>T</dc:title><x:title xmlns:x="urn:other">Fake</x:title>`,
			change: retitle, has: []string{`<x:title xmlns:x="urn:other">Fake</x:title>`},
		},
		{
			name: "no OPF namespace, and DC 1.0", version: "2.0",
			extra:  map[string]string{"OEBPS/content.opf": oebps1},
			change: retitle, count: map[string]int{"<dc:title": 1, "<dc:title>New</dc:title>": 1},
		},
		{
			name: "only the dropped subject goes", version: "3.0",
			meta:   `<dc:title>T</dc:title><dc:subject>Keep</dc:subject><dc:subject>Drop</dc:subject>`,
			change: func(b *epub.Book) { b.Subjects = []string{"Keep"} }, has: []string{">Keep<"}, lacks: []string{">Drop<"},
		},
	} {
		var want epub.Metadata

		b, opf := edit(t, tc.version, tc.meta, tc.extra, func(b *epub.Book) {
			tc.change(b)
			want = b.Metadata
		})

		if tc.reread != nil {
			tc.reread(&want)
		}

		if !reflect.DeepEqual(b.Metadata, want) {
			t.Errorf("%s: reread %+v, want %+v", tc.name, b.Metadata, want)
		}

		for _, re := range tc.has {
			if !regexp.MustCompile(re).MatchString(opf) {
				t.Errorf("%s: no %s in\n%s", tc.name, re, opf)
			}
		}

		for _, re := range tc.lacks {
			if regexp.MustCompile(re).MatchString(opf) {
				t.Errorf("%s: %s in\n%s", tc.name, re, opf)
			}
		}

		for sub, n := range tc.count {
			if got := strings.Count(opf, sub); got != n {
				t.Errorf("%s: %d of %s, want %d, in\n%s", tc.name, got, sub, n, opf)
			}
		}
	}
}

// The NCX holds as many docAuthors as there are authors, before the navMap, and
// gains none if it had none.
func TestNCXFollowsAuthorEdits(t *testing.T) {
	docAuthors := func(names ...string) string {
		var s strings.Builder
		for _, n := range names {
			s.WriteString("<docAuthor><text>" + n + "</text></docAuthor>")
		}

		return s.String()
	}

	for _, tc := range []struct {
		name, opf, ncx string
		authors        []string
	}{
		{"one grows to three", epubtest.Simple("T", "Old"), docAuthors("Old"), []string{"A", "B", "C"}},
		{"two grow to four", epubtest.Simple("T", "Orig"), docAuthors("1", "2"), []string{"A", "B", "C", "D"}},
		{"three shrink to one", epubtest.Simple("T", "A", "B", "C"), docAuthors("A", "B", "C"), []string{"Only"}},
		{"none stay none", epubtest.Simple("T"), "", nil},
	} {
		ncx := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head/><docTitle><text>old</text></docTitle>` +
			tc.ncx + `<navMap><navPoint id="p1"><navLabel><text>Ch</text></navLabel><content src="a.xhtml"/></navPoint></navMap></ncx>`

		authors := tc.authors
		if authors == nil {
			authors = []string{"X"}
		}

		b, _ := edit(t, "3.0", "", map[string]string{"OEBPS/content.opf": tc.opf, "OEBPS/toc.ncx": ncx}, func(b *epub.Book) {
			b.Authors = nil
			for _, n := range authors {
				b.Authors = append(b.Authors, epub.Author{Name: n})
			}
		})

		if got := ncxTexts(t, b, "docAuthor"); !slices.Equal(got, tc.authors) {
			t.Errorf("%s: docAuthor = %q, want %q", tc.name, got, tc.authors)
		}

		root := ncxDoc(t, b)
		if kids := root.ChildElements(); kids[len(kids)-1].Tag != "navMap" || root.FindElement("//navPoint[@id='p1']") == nil {
			t.Errorf("%s: navMap moved or lost:\n%s", tc.name, entry(t, b, "OEBPS/toc.ncx"))
		}
	}
}
