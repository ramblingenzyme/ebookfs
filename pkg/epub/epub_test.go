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
// missing from any step of docs/adding-a-field.md fails here.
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
		for _, algo := range []string{"http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC"} {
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

// OCF §4.3.3: mimetype first, stored, exact, whatever the source did.
func TestSaveNormalisesMimetypeAndKeepsEntryOrder(t *testing.T) {
	var buf bytes.Buffer

	zw := zip.NewWriter(&buf)
	raw := epubtest.Bytes(epubtest.Simple("T", "A"), map[string]string{"z/extra": "x"})
	src, _ := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))

	for _, f := range append(src.File[1:], src.File[0]) {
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

	for name, tc := range map[string]struct {
		extra       map[string]string
		edit        func(*epub.Book) error
		editRefuses bool
	}{
		"signed":             {map[string]string{"META-INF/signatures.xml": "<signatures/>"}, nil, false},
		"encrypted package":  {map[string]string{"META-INF/encryption.xml": enc("OEBPS/content.opf")}, nil, false},
		"encrypted cover":    {map[string]string{"META-INF/encryption.xml": enc("OEBPS/cover.png")}, func(b *epub.Book) error { return b.SetCover(epubtest.PNG(1, 1)) }, false},
		"bad encryption":     {map[string]string{"META-INF/encryption.xml": "<"}, nil, false},
		"control character":  {nil, func(b *epub.Book) error { b.Authors = []epub.Author{{Name: "a\x01"}}; return nil }, false},
		"cover not an image": {nil, func(b *epub.Book) error { return b.SetCover([]byte("nope")) }, true},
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

// Without a declared cover, an image whose id says "cover" is taken as one.
func TestCoverFallbacks(t *testing.T) {
	undeclared := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), ` properties="cover-image"`, "", 1)

	for opf, want := range map[string]string{
		undeclared: "OEBPS/cover.png",
		strings.Replace(undeclared, `id="cover"`, `id="img"`, 1): "",
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		_, coverErr := b.Cover()
		setErr := b.SetCover(epubtest.PNG(2, 2))
		b.Close()

		if b.CoverPath() != want || (want == "") != errors.Is(coverErr, epub.ErrNoCover) || (want == "") != (setErr != nil) {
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

// A cover is replaced in place, so only the same format fits. The page that
// shows it takes the new size, except where it sizes by percentage.
func TestSetCoverFormats(t *testing.T) {
	var jpg bytes.Buffer
	epubtest.Must(t, jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 5, 7)), nil))

	withCover := func(name, mediaType string) []byte {
		opf := strings.Replace(epubtest.OPF("3.0", "<dc:title>T</dc:title>"), `href="cover.png" media-type="image/png"`, `href="`+name+`" media-type="`+mediaType+`"`, 1)
		opf = strings.Replace(opf, "</package>", `<guide><reference type="cover" href="cover.xhtml"/></guide></package>`, 1)

		return epubtest.Bytes(opf, map[string]string{
			"OEBPS/cover.png":   "",
			"OEBPS/" + name:     jpg.String(),
			"OEBPS/cover.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><img src="` + name + `" width="50%" height="9"/></body></html>`,
		})
	}

	for _, c := range []struct {
		name, mediaType string
		img             []byte
		ok              bool
	}{
		{"cover.jpg", "image/jpeg", jpg.Bytes(), true},
		{"cover.jpg", "image/jpeg", epubtest.PNG(1, 1), false},
		{"cover.gif", "image/gif", jpg.Bytes(), false},
	} {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, withCover(c.name, c.mediaType))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		if err := b.SetCover(c.img); (err == nil) != c.ok {
			t.Fatalf("%s: SetCover %v", c.name, err)
		}

		epubtest.Must(t, b.Save())

		page, _ := b.ReadEntry("OEBPS/cover.xhtml")
		b.Close()

		if c.ok && !strings.Contains(string(page), `width="50%" height="7"`) {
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

// §5.5.2 makes an empty value invalid and says no more. Writing into the first
// empty element, rather than adding one, is ours.
func TestEmptyElementIsWrittenInPlace(t *testing.T) {
	b, opf := edit(t, "3.0", `<dc:description>   </dc:description><dc:description></dc:description>`, nil,
		func(b *epub.Book) { b.Description = "New." })

	if n := strings.Count(opf, "<dc:description"); n != 2 {
		t.Errorf("description elements = %d, want the two the file had:\n%s", n, opf)
	}

	if b.Description != "New." {
		t.Errorf("description = %q, want New.", b.Description)
	}
}

// The read matches file-as by local name, so a write that added opf:file-as
// beside a bare file-as would leave the stale one for the next read.
func TestUnprefixedFileAsIsUpdatedNotDuplicated(t *testing.T) {
	b, opf := edit(t, "2.0", `<dc:creator opf:role="aut" file-as="Stale, Name">Ann Rand</dc:creator>`, nil,
		func(b *epub.Book) { b.Authors = []epub.Author{{Name: "Ann Rand", SortName: "Rand, Ann"}} })

	if n := strings.Count(opf, "file-as="); n != 1 {
		t.Errorf("file-as attributes = %d, want 1:\n%s", n, opf)
	}

	if len(b.Authors) != 1 || b.Authors[0].SortName != "Rand, Ann" {
		t.Errorf("authors = %+v, want one sorting as Rand, Ann", b.Authors)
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

func TestRefineSchemeNarrowing(t *testing.T) {
	t.Run("only schemed collection-type=series is not a series", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s">Schemed</meta>
<meta refines="#s" property="collection-type" scheme="urn:example">series</meta>`
		b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})

		if b.Series != nil {
			t.Errorf("schemed collection-type read as series: %+v", b.Series)
		}
	})

	t.Run("identifier-type with wrong scheme is ignored", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<dc:identifier id="uid" opf:scheme="ISBN">111</dc:identifier>
<dc:identifier id="x">other</dc:identifier>
<meta refines="#x" property="identifier-type" scheme="urn:wrong">06</meta>`
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", meta), nil))
		b, err := epub.Open(p)
		epubtest.Must(t, err)

		defer b.Close()

		ids := b.Identifiers()
		if _, has := ids["doi"]; has {
			t.Errorf("wrong scheme mapped as doi: %v", ids)
		}
	})

	t.Run("identifier-type unschemed is used directly", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<dc:identifier id="uid" opf:scheme="ISBN">111</dc:identifier>
<dc:identifier id="x">doi-val</dc:identifier>
<meta refines="#x" property="identifier-type">doi</meta>`
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", meta), nil))
		b, err := epub.Open(p)
		epubtest.Must(t, err)

		defer b.Close()

		if b.Identifiers()["doi"] != "doi-val" {
			t.Errorf("unschemed identifier-type not used: %v", b.Identifiers())
		}
	})

	t.Run("onix scheme wins over unschemed", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<dc:identifier id="uid" opf:scheme="ISBN">111</dc:identifier>
<dc:identifier id="x">10.1000/y</dc:identifier>
<meta refines="#x" property="identifier-type">wrong</meta>
<meta refines="#x" property="identifier-type" scheme="onix:codelist5">06</meta>`
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", meta), nil))
		b, err := epub.Open(p)
		epubtest.Must(t, err)

		defer b.Close()

		if b.Identifiers()["doi"] != "10.1000/y" {
			t.Errorf("onix schemed did not win: %v", b.Identifiers())
		}
	})
}

func TestNamespacePrefixLookup(t *testing.T) {
	t.Run("non-standard dc prefix is reused", func(t *testing.T) {
		opf := strings.Replace(epubtest.OPF("3.0", `<d:title>T</d:title><d:identifier id="uid">x</d:identifier><d:language>en</d:language>`),
			`xmlns:dc="http://purl.org/dc/elements/1.1/"`,
			`xmlns:d="http://purl.org/dc/elements/1.1/"`, 1)
		opf = strings.ReplaceAll(opf, "<dc:", "<d:")
		opf = strings.ReplaceAll(opf, "</dc:", "</d:")
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		b.Authors = []epub.Author{{Name: "New"}}
		epubtest.Must(t, b.Save())
		got, _ := b.ReadEntry(b.PackagePath())
		b.Close()

		if !strings.Contains(string(got), `<d:creator`) {
			t.Errorf("new creator used wrong prefix:\n%s", got)
		}
	})
}

func TestVocabPrefixParsing(t *testing.T) {
	t.Run("odd number of tokens in prefix", func(t *testing.T) {
		opf := strings.Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title>`),
			`unique-identifier="uid"`,
			`unique-identifier="uid" prefix="broken"`, 1)
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		defer b.Close()

		b.Title = "New"
		if err := b.Save(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("bare colon in prefix", func(t *testing.T) {
		opf := strings.Replace(epubtest.OPF("3.0", `<dc:title>T</dc:title>`),
			`unique-identifier="uid"`,
			`unique-identifier="uid" prefix=": http://example.com/ valid: http://example.com/v/"`, 1)
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(opf, nil))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		defer b.Close()

		b.Title = "New"
		if err := b.Save(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("spell returns ours for unprefixed name", func(t *testing.T) {
		_, opf := edit(t, "3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`, nil,
			func(b *epub.Book) { b.Title = "New" })
		if !strings.Contains(opf, `property="dcterms:modified"`) {
			t.Errorf("dcterms:modified not written:\n%s", opf)
		}
	})

	t.Run("spell returns ours for unknown prefix", func(t *testing.T) {
		meta := `<dc:title>T</dc:title><meta property="custom:thing">val</meta>`
		_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Title = "New" })

		if !strings.Contains(opf, `property="custom:thing"`) {
			t.Errorf("unknown prefix property not preserved:\n%s", opf)
		}
	})
}

func TestAuthorRoleSurvivors(t *testing.T) {
	t.Run("empty-name creator is skipped", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<dc:creator id="c1"> </dc:creator>
<dc:creator id="c2">Real</dc:creator>`
		b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})

		if len(b.Authors) != 1 || b.Authors[0].Name != "Real" {
			t.Errorf("empty creator not skipped: %+v", b.Authors)
		}
	})

	t.Run("EPUB2 sets opf:role=aut on write", func(t *testing.T) {
		_, opf := edit(t, "2.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
			b.Authors = []epub.Author{{Name: "Ann"}}
		})
		if !strings.Contains(opf, `opf:role="aut"`) {
			t.Errorf("EPUB2 author missing opf:role=aut:\n%s", opf)
		}
	})

	t.Run("duplicate name in authors list places once", func(t *testing.T) {
		_, opf := edit(t, "3.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
			b.Authors = []epub.Author{{Name: "Ann"}, {Name: "Ann"}}
		})
		if n := strings.Count(opf, "<dc:creator"); n != 1 {
			t.Errorf("duplicate name created %d elements, want 1:\n%s", n, opf)
		}
	})

	t.Run("new creator registered in byName", func(t *testing.T) {
		meta := `<dc:title>T</dc:title><dc:creator id="c1">Ann</dc:creator>`
		_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
			b.Authors = []epub.Author{{Name: "Bob"}, {Name: "Bob"}}
		})

		if n := strings.Count(opf, ">Bob<"); n != 1 {
			t.Errorf("Bob appears %d times, want 1:\n%s", n, opf)
		}
	})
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

func TestSeriesSurvivors(t *testing.T) {
	t.Run("empty-named collection is not the series", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="e"></meta>
<meta refines="#e" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="r">Real</meta>
<meta refines="#r" property="collection-type">series</meta>`
		b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})

		if b.Series == nil || b.Series.Name != "Real" {
			t.Errorf("series %+v, want Real", b.Series)
		}
	})

	t.Run("dropCollections removes duplicates", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s1">First</meta>
<meta refines="#s1" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="s2">Second</meta>
<meta refines="#s2" property="collection-type">series</meta>`
		_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
			b.Series = &epub.Series{Name: "New", Index: "1"}
		})

		if strings.Contains(opf, "First") || strings.Contains(opf, "Second") {
			t.Errorf("old collections survived:\n%s", opf)
		}
	})

	t.Run("calibreIndex truncates three parts", func(t *testing.T) {
		_, opf := edit(t, "2.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
			b.Series = &epub.Series{Name: "S", Index: "1.2.3"}
		})
		if !strings.Contains(opf, `calibre:series_index" content="1.2"`) {
			t.Errorf("calibreIndex not truncated:\n%s", opf)
		}

		_, opf3 := edit(t, "3.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
			b.Series = &epub.Series{Name: "S", Index: "1.2.3"}
		})
		if !strings.Contains(opf3, ">1.2.3<") {
			t.Errorf("EPUB3 group-position truncated:\n%s", opf3)
		}
	})

	t.Run("clearing series removes calibre idx too", func(t *testing.T) {
		_, opf := edit(t, "2.0", `<dc:title>T</dc:title>
<meta name="calibre:series" content="Old"/>
<meta name="calibre:series_index" content="5"/>`, nil, func(b *epub.Book) {
			b.Series = nil
		})
		if strings.Contains(opf, "calibre:series") {
			t.Errorf("calibre metas survived clear:\n%s", opf)
		}
	})
}

func TestSubjectDedup(t *testing.T) {
	t.Run("repeated subject in list", func(t *testing.T) {
		_, opf := edit(t, "3.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
			b.Subjects = []string{"Alpha", "Alpha", "Beta"}
		})
		if n := strings.Count(opf, ">Alpha<"); n != 1 {
			t.Errorf("Alpha appears %d times, want 1:\n%s", n, opf)
		}
	})

	t.Run("existing subject reused not duplicated", func(t *testing.T) {
		meta := `<dc:title>T</dc:title><dc:subject>Keep</dc:subject>`
		_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
			b.Subjects = []string{"Keep", "New", "Keep"}
		})

		if n := strings.Count(opf, ">Keep<"); n != 1 {
			t.Errorf("Keep appears %d times, want 1:\n%s", n, opf)
		}
	})
}

func TestNCXAuthorPlacement(t *testing.T) {
	ncxTpl := func(docAuthors string) map[string]string {
		return map[string]string{"OEBPS/toc.ncx": `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><head/><docTitle><text>old</text></docTitle>` +
			docAuthors + `<navMap><navPoint id="p1"><navLabel><text>Ch</text></navLabel><content src="a.xhtml"/></navPoint></navMap></ncx>`}
	}

	t.Run("1 author grows to 3", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "Old"),
			ncxTpl(`<docAuthor><text>Old</text></docAuthor>`)))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		b.Authors = []epub.Author{{Name: "A"}, {Name: "B"}, {Name: "C"}}
		epubtest.Must(t, b.Save())
		got, _ := b.ReadEntry("OEBPS/toc.ncx")
		b.Close()

		s := string(got)
		for _, want := range []string{"<text>A</text>", "<text>B</text>", "<text>C</text>"} {
			if !strings.Contains(s, want) {
				t.Errorf("missing %q:\n%s", want, s)
			}
		}

		if !strings.Contains(s, `id="p1"`) {
			t.Errorf("navMap lost:\n%s", s)
		}

		last := strings.LastIndex(s, "</docAuthor>")
		nav := strings.Index(s, "<navMap")

		if last > nav {
			t.Errorf("docAuthor after navMap:\n%s", s)
		}
	})

	t.Run("3 authors shrink to 1", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T", "A", "B", "C"),
			ncxTpl(`<docAuthor><text>A</text></docAuthor><docAuthor><text>B</text></docAuthor><docAuthor><text>C</text></docAuthor>`)))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		b.Authors = []epub.Author{{Name: "Only"}}
		epubtest.Must(t, b.Save())
		got, _ := b.ReadEntry("OEBPS/toc.ncx")
		b.Close()

		s := string(got)
		if !strings.Contains(s, "<text>Only</text>") {
			t.Errorf("new name missing:\n%s", s)
		}

		if strings.Contains(s, ">B<") || strings.Contains(s, ">C<") {
			t.Errorf("old authors survived:\n%s", s)
		}
	})

	t.Run("no docAuthor elements means no change", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(epubtest.Simple("T"),
			ncxTpl(``)))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		b.Authors = []epub.Author{{Name: "X"}}
		epubtest.Must(t, b.Save())
		got, _ := b.ReadEntry("OEBPS/toc.ncx")
		b.Close()

		if strings.Contains(string(got), "docAuthor") {
			t.Errorf("docAuthor created when none existed:\n%s", got)
		}
	})
}

func TestRefitCoverPageGuards(t *testing.T) {
	enc := func(uri string) string {
		return `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/><enc:CipherData><enc:CipherReference URI="` + uri + `"/></enc:CipherData></enc:EncryptedData></encryption>`
	}

	t.Run("encrypted cover page is skipped", func(t *testing.T) {
		base := epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`)
		base = strings.Replace(base, "</package>", `<guide><reference type="cover" href="cover.xhtml"/></guide></package>`, 1)

		p := filepath.Join(t.TempDir(), "b.epub")
		epubtest.Write(t, p, epubtest.Bytes(base, map[string]string{
			"META-INF/encryption.xml": enc("OEBPS/cover.xhtml"),
			"OEBPS/cover.xhtml":       `<html xmlns="http://www.w3.org/1999/xhtml"><body><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><image width="4" height="4" href="cover.png"/></svg></body></html>`,
		}))

		b, err := epub.Open(p)
		epubtest.Must(t, err)

		epubtest.Must(t, b.SetCover(epubtest.PNG(10, 8)))
		epubtest.Must(t, b.Save())
		got, _ := b.ReadEntry("OEBPS/cover.xhtml")
		b.Close()

		if strings.Contains(string(got), `viewBox="0 0 10 8"`) {
			t.Error("encrypted cover page was refitted")
		}
	})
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

func TestEnsureIDMinting(t *testing.T) {
	// The existing collection has an empty name, so collection() doesn't find it
	// as the series. A new one is created with a minted id, which collides with
	// the existing "ebookfs-series".
	meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="ebookfs-series"></meta>
<meta refines="#ebookfs-series" property="collection-type">series</meta>`

	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Series = &epub.Series{Name: "New", Index: "1"}
	})
	if !strings.Contains(opf, `id="ebookfs-series-2"`) {
		t.Errorf("minted id not unique:\n%s", opf)
	}
}

func TestWriteV3WriteCalibre(t *testing.T) {
	t.Run("v2 with existing collection writes to it", func(t *testing.T) {
		meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s">Existing</meta>
<meta refines="#s" property="collection-type">series</meta>`
		_, opf := edit(t, "2.0", meta, nil, func(b *epub.Book) {
			b.Series = &epub.Series{Name: "Updated", Index: "3"}
		})

		if !strings.Contains(opf, ">Updated<") {
			t.Errorf("writeV3(present) did not write to v2 collection:\n%s", opf)
		}
	})

	t.Run("v3 with existing calibre writes to it", func(t *testing.T) {
		_, opf := edit(t, "3.0", `<dc:title>T</dc:title>
<meta name="calibre:series" content="Calibre"/>
<meta name="calibre:series_index" content="1"/>`, nil, func(b *epub.Book) {
			b.Series = &epub.Series{Name: "New", Index: "2"}
		})
		if !strings.Contains(opf, `calibre:series" content="New"`) {
			t.Errorf("writeCalibre(present) did not update v3 calibre meta:\n%s", opf)
		}
	})
}

func TestContributorPeopleGrouping(t *testing.T) {
	_, opf := edit(t, "3.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
		b.Contributors = []epub.Contributor{
			{Name: "Ann", Role: "aut"},
			{Name: "Ann", Role: "ill"},
		}
	})
	if n := strings.Count(opf, ">Ann<"); n != 1 {
		t.Errorf("Ann got %d elements, want 1:\n%s", n, opf)
	}

	if !strings.Contains(opf, ">aut<") || !strings.Contains(opf, ">ill<") {
		t.Errorf("roles lost:\n%s", opf)
	}
}

func TestContributorExactMatch(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<dc:contributor id="c1" opf:role="edt">Ed</dc:contributor>
<dc:contributor id="c2" opf:role="trl">Ed</dc:contributor>`

	b, _ := edit(t, "2.0", meta, nil, func(b *epub.Book) {
		b.Contributors = []epub.Contributor{{Name: "Ed", Role: "trl"}, {Name: "Ed", Role: "edt"}}
	})
	if len(b.Contributors) != 2 || b.Contributors[0].Role != "trl" || b.Contributors[1].Role != "edt" {
		t.Errorf("contributors reordered: %+v", b.Contributors)
	}
}

func TestContributorRoleRead(t *testing.T) {
	meta := `<dc:title>T</dc:title><dc:contributor opf:role="ill">Someone</dc:contributor>`
	b, _ := edit(t, "2.0", meta, nil, func(*epub.Book) {})

	if len(b.Contributors) != 1 || b.Contributors[0].Role != "ill" {
		t.Errorf("contributor role not read: %+v", b.Contributors)
	}
}

func TestSetCoverNoCoverPath(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title></metadata>
<manifest><item id="page" href="p.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="page"/></spine>
</package>`
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{"OEBPS/p.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body/></html>`}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if err := b.SetCover(epubtest.PNG(2, 2)); !errors.Is(err, epub.ErrNoCover) {
		t.Errorf("SetCover on coverless epub: %v", err)
	}
}

func TestSetCoverUnreplaceableFormat(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`),
		`href="cover.png" media-type="image/png"`,
		`href="cover.gif" media-type="image/gif"`, 1)

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{"OEBPS/cover.gif": "gifdata"}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if err := b.SetCover(epubtest.PNG(2, 2)); err == nil || !strings.Contains(err.Error(), "not replaceable") {
		t.Errorf("SetCover on gif cover: %v", err)
	}
}

func TestNCXInsertionOrder(t *testing.T) {
	ncxBody := `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
<head/><docTitle><text>T</text></docTitle><docAuthor><text>1</text></docAuthor>
<docAuthor><text>2</text></docAuthor><navMap>
<navPoint id="x"><navLabel><text>Keep</text></navLabel><content src="a.xhtml"/></navPoint>
</navMap></ncx>`

	p := filepath.Join(t.TempDir(), "b.epub")
	epbuf := epubtest.Bytes(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>
<dc:creator>Orig</dc:creator>`), map[string]string{"OEBPS/toc.ncx": ncxBody})
	epubtest.Write(t, p, epbuf)

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.Authors = []epub.Author{{Name: "A"}, {Name: "B"}, {Name: "C"}, {Name: "D"}}
	epubtest.Must(t, b.Save())
	got, _ := b.ReadEntry("OEBPS/toc.ncx")
	b.Close()

	s := string(got)
	if !strings.Contains(s, `id="x"`) {
		t.Errorf("navPoint lost:\n%s", s)
	}

	ci := strings.Index(s, "<text>C</text>")
	navi := strings.Index(s, "<navMap")

	if ci > navi {
		t.Errorf("docAuthor C after navMap:\n%s", s)
	}

	if n := strings.Count(s, "<docAuthor>"); n != 4 {
		t.Errorf("docAuthor count %d, want 4:\n%s", n, s)
	}
}

func TestMetadataPrimaryFallback(t *testing.T) {
	meta := `<dc:title></dc:title><dc:title></dc:title>`
	b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})

	if b.Title != "" {
		t.Fatalf("title %q", b.Title)
	}

	b2, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Title = "Set" })
	if b2.Title != "Set" {
		t.Errorf("primary fallback failed: %q", b2.Title)
	}

	if n := strings.Count(opf, "<dc:title"); n != 1 {
		t.Errorf("old empty titles not removed: %d elements:\n%s", n, opf)
	}
}

func TestEPUB3VersionPadding(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`),
		`version="3.0"`, `version="  3.0  "`, 1)
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	b.Series = &epub.Series{Name: "S", Index: "1"}
	epubtest.Must(t, b.Save())
	got, _ := b.ReadEntry(b.PackagePath())
	if !strings.Contains(string(got), "belongs-to-collection") {
		t.Errorf("padded 3.0 treated as v2:\n%s", got)
	}
}

func TestPubdateEmptySkipped(t *testing.T) {
	meta := `<dc:title>T</dc:title><dc:date opf:event="publication"></dc:date><dc:date>2020</dc:date>`
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("2.0", meta), nil))
	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if b.Pubdate() != "2020" {
		t.Errorf("pubdate %q, want 2020", b.Pubdate())
	}
}

func TestRefineSetValues(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<dc:contributor id="c1">Ed</dc:contributor>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
<meta refines="#c1" property="role" scheme="marc:relators">trl</meta>
<meta refines="#c1" property="role" scheme="marc:relators">ill</meta>`

	b, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Contributors = []epub.Contributor{{Name: "Ed", Role: "aut"}}
	})

	if n := strings.Count(opf, `property="role"`); n != 1 {
		t.Errorf("role refinements: %d, want 1:\n%s", n, opf)
	}

	if !strings.Contains(opf, ">aut<") {
		t.Errorf("new role not written:\n%s", opf)
	}

	if len(b.Contributors) != 1 || b.Contributors[0].Role != "aut" {
		t.Errorf("contributors %+v", b.Contributors)
	}
}

func TestMetadataNamedThroughXWrapper(t *testing.T) {
	meta := `<dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>T</dc:title></dc-metadata>
<x-metadata>
<meta name="calibre:series" content="Old"/>
<meta name="calibre:series_index" content="9"/>
</x-metadata>`

	_, opf := edit(t, "2.0", meta, nil, func(b *epub.Book) {
		b.Series = &epub.Series{Name: "New", Index: "1"}
	})
	if !strings.Contains(opf, `content="New"`) {
		t.Errorf("series not written in x-metadata:\n%s", opf)
	}

	xIdx := strings.Index(opf, "<x-metadata")
	contentIdx := strings.Index(opf, `content="New"`)

	if contentIdx < xIdx {
		t.Errorf("series meta not inside x-metadata:\n%s", opf)
	}
}

func TestDropSegments(t *testing.T) {
	meta := `<dc:title id="t1">Main</dc:title>
<meta refines="#t1" property="title-type">main</meta>
<dc:title id="t2">Sub</dc:title>
<meta refines="#t2" property="title-type">subtitle</meta>
<dc:title id="t3">Another</dc:title>`

	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) { b.Title = "Only" })
	if n := strings.Count(opf, "<dc:title"); n != 1 {
		t.Errorf("title segments not dropped: %d:\n%s", n, opf)
	}

	if strings.Contains(opf, "#t2") || strings.Contains(opf, "#t3") {
		t.Errorf("orphan refinements survived:\n%s", opf)
	}
}

func TestPutClearsSlot(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title id="t">T</dc:title>
<meta refines="#t" property="file-as">T, The</meta>`), nil))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	b.SortTitle = ""
	epubtest.Must(t, b.Save())
	got, _ := b.ReadEntry(b.PackagePath())
	b.Close()

	if strings.Contains(string(got), "file-as") {
		t.Errorf("file-as survived clear:\n%s", got)
	}
}

func TestOPFAttrBareMatch(t *testing.T) {
	meta := `<dc:title>T</dc:title><dc:creator opf:file-as="Old, Name" opf:role="aut">Ann</dc:creator>`
	_, opf := edit(t, "2.0", meta, nil, func(b *epub.Book) {
		b.Authors = []epub.Author{{Name: "Ann", SortName: "New, Name"}}
	})

	if !strings.Contains(opf, `opf:file-as="New, Name"`) {
		t.Errorf("opf:file-as not updated in place:\n%s", opf)
	}

	if n := strings.Count(opf, "file-as"); n != 1 {
		t.Errorf("duplicate file-as attrs: %d:\n%s", n, opf)
	}
}

func TestOPFAttrClear(t *testing.T) {
	meta := `<dc:title>T</dc:title><dc:contributor opf:role="edt">Ed</dc:contributor>`
	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Contributors = []epub.Contributor{{Name: "Ed", Role: "aut"}, {Name: "Ed", Role: "ill"}}
	})

	if strings.Contains(opf, `opf:role="edt"`) {
		t.Errorf("opf:role not cleared for multi-role:\n%s", opf)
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

func TestSameDistinguishesElements(t *testing.T) {
	meta := `<dc:title>T</dc:title><dc:subject>Keep</dc:subject><dc:subject>Drop</dc:subject>`
	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Subjects = []string{"Keep"}
	})

	if !strings.Contains(opf, ">Keep<") {
		t.Error("Keep removed (Same too permissive)")
	}

	if strings.Contains(opf, ">Drop<") {
		t.Errorf("Drop survived:\n%s", opf)
	}
}

func TestDropCollectionsNil(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<meta property="belongs-to-collection" id="s1">A</meta>
<meta refines="#s1" property="collection-type">series</meta>
<meta property="belongs-to-collection" id="s2">B</meta>
<meta refines="#s2" property="collection-type">series</meta>`

	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.Series = nil
	})
	if strings.Contains(opf, "belongs-to-collection") {
		t.Errorf("series collections survived nil-keep clear:\n%s", opf)
	}
}

func TestNamedExistsSingle(t *testing.T) {
	meta := `<dc:title>T</dc:title><meta name="calibre:series" content="One"/>`
	b, _ := edit(t, "2.0", meta, nil, func(*epub.Book) {})

	if b.Series == nil || b.Series.Name != "One" {
		t.Errorf("single calibre:series not read: %+v", b.Series)
	}
}

func TestRefineExistsSingle(t *testing.T) {
	meta := `<dc:title id="t">T</dc:title>
<meta refines="#t" property="file-as">T, The</meta>`
	_, opf := edit(t, "3.0", meta, nil, func(b *epub.Book) {
		b.SortTitle = "Updated"
	})

	if !strings.Contains(opf, ">Updated<") {
		t.Errorf("file-as not updated (Refine.Exists too strict?):\n%s", opf)
	}
}

func TestContributorEPUB2Distinct(t *testing.T) {
	b, opf := edit(t, "2.0", `<dc:title>T</dc:title>`, nil, func(b *epub.Book) {
		b.Contributors = []epub.Contributor{
			{Name: "A", Role: "aut"},
			{Name: "A", Role: "ill"},
			{Name: "B", Role: "aut"},
		}
	})
	if n := strings.Count(opf, "<dc:contributor"); n != 3 {
		t.Errorf("EPUB2 contributors: %d elements, want 3:\n%s", n, opf)
	}

	if len(b.Contributors) != 3 {
		t.Errorf("reread %+v", b.Contributors)
	}
}

func TestContributorRoleDedup(t *testing.T) {
	meta := `<dc:title>T</dc:title>
<dc:contributor id="c1">Ed</dc:contributor>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>
<meta refines="#c1" property="role" scheme="marc:relators">edt</meta>`

	b, _ := edit(t, "3.0", meta, nil, func(*epub.Book) {})
	if len(b.Contributors) != 1 {
		t.Errorf("duplicate role reported twice: %+v", b.Contributors)
	}
}

func TestVocabSameFalseForDifferent(t *testing.T) {
	opf := strings.Replace(epubtest.OPF("3.0", `<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>`),
		`<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>`,
		`<item id="other" href="other.gif" media-type="image/gif" properties="mathml"/>
<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>`, 1)
	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{"OEBPS/other.gif": "gif"}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	defer b.Close()

	if b.CoverPath() != "OEBPS/cover.png" {
		t.Errorf("Same mutant picked wrong cover: %q", b.CoverPath())
	}
}

func TestRefitFromSpine(t *testing.T) {
	opf := `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="uid">x</dc:identifier><dc:title>T</dc:title>
</metadata>
<manifest>
<item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>
<item id="page" href="cover.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine><itemref idref="page"/></spine>
</package>`

	p := filepath.Join(t.TempDir(), "b.epub")
	epubtest.Write(t, p, epubtest.Bytes(opf, map[string]string{
		"OEBPS/cover.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><image width="4" height="4" href="cover.png"/></svg></body></html>`,
	}))

	b, err := epub.Open(p)
	epubtest.Must(t, err)

	epubtest.Must(t, b.SetCover(epubtest.PNG(10, 8)))
	epubtest.Must(t, b.Save())
	got, _ := b.ReadEntry("OEBPS/cover.xhtml")
	b.Close()

	if !strings.Contains(string(got), `viewBox="0 0 10 8"`) {
		t.Errorf("cover page from spine not refitted:\n%s", got)
	}
}
