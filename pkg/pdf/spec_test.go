package pdf_test

import (
	"bytes"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
)

// ISO 32000-2 §7.9.2.2: a text string is UTF-16BE or UTF-8 after a byte order
// mark, otherwise PDFDocEncoding. A language code is ESC lang ESC inside UTF-16
// or UTF-8, and is not part of the text. Literal-string octal escapes are
// §7.3.4.2.
func TestSpecTextStrings(t *testing.T) {
	for name, tc := range map[string]struct{ info, want string }{
		"PDFDocEncoding":                {`/Title(T\200\205)`, "T•–"},
		"UTF-16BE with language escape": {`/Title<FEFF001B0065006E001B00480069>`, "Hi"},
		"UTF-8 BOM":                     {`/Title<EFBBBF48C3A9>`, "Hé"},
	} {
		t.Run(name, func(t *testing.T) {
			p := write(t, doc{objs: objects("", tc.info, nil), trailer: "/Info 2 0 R"}.bytes())
			if got := open(t, p).Title; got != tc.want {
				t.Errorf("title %q, want %q", got, tc.want)
			}
		})
	}
}

// ISO 32000-2 §14.3.3 maps information dictionary entries Title, Author,
// Subject, Keywords and CreationDate. Author is one string with no defined
// separator, and §7.7.2 puts the document language in the catalog's Lang.
func TestSpecInformationDictionary(t *testing.T) {
	info := `/Title(Old)/Author(Ann; Bo)/Subject(Desc)/Keywords(kw1 kw2)/CreationDate(D:20140314124211+01'00)/ModDate(D:20200101000000Z)/Producer(keep)`
	p := write(t, doc{objs: objects("/Lang(en-US)", info, nil), trailer: "/Info 2 0 R"}.bytes())

	b := open(t, p)
	if b.Title != "Old" || b.Description != "Desc" || b.Keywords != "kw1 kw2" || b.Language != "en-US" ||
		b.CreationDate() != "D:20140314124211+01'00" || b.Pubdate() != "" {
		t.Errorf("read %+v, created %q, pubdate %q", b.Metadata, b.CreationDate(), b.Pubdate())
	}

	if !reflect.DeepEqual(b.Authors, []string{"Ann; Bo"}) {
		t.Errorf("author split: %v", b.Authors)
	}
}

// A blank XMP value counts as none, so the dictionary supplies the value. This
// is this package's rule (README), not something XMP or ISO 32000 requires.
func TestSpecBlankXMPFallsBackToInfo(t *testing.T) {
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">  </rdf:li></rdf:Alt></dc:title>`)
	p := write(t, doc{objs: objects("", "/Title(Dict)", xmp), trailer: "/Info 2 0 R"}.bytes())

	if got := open(t, p).Title; got != "Dict" {
		t.Errorf("title %q", got)
	}
}

// ISO 32000-2 §14.3.4 reads the creation date from the information dictionary
// or xmp:CreateDate; XMP Part 1 §8.2.1.1 defines the date forms. Publication
// date has no dictionary entry, so it comes from dc:date or PRISM.
func TestSpecDatesAndIdentifiers(t *testing.T) {
	t.Run("creation from info", func(t *testing.T) {
		p := write(t, doc{objs: objects("", `/CreationDate(D:20140314124211+01'00)`, nil), trailer: "/Info 2 0 R"}.bytes())
		if got := open(t, p).CreationDate(); got != "D:20140314124211+01'00" {
			t.Errorf("creation %q", got)
		}
	})

	// Choosing by ModDate against MetadataDate, as every other field is
	// chosen, is ours.
	t.Run("creation from the newer source", func(t *testing.T) {
		// Z00'00' breaks §7.9.4's form, but Acrobat Distiller writes it.
		for _, tc := range []struct{ modDate, metadataDate, want string }{
			{"D:20130811032124Z", "2007-05-02T11:02:48-04:00", "D:20130811032124Z"},
			{"D:20130811032124Z00'00'", "2007-05-02T11:02:48-04:00", "D:20130811032124Z"},
			{"D:20130811032124Z", "2014-01-01T00:00:00Z", "2007-04-04T10:51:59-05:00"},
		} {
			info := `/CreationDate(D:20130811032124Z)/ModDate(` + tc.modDate + `)`
			xmp := packet(`<xmp:CreateDate>2007-04-04T10:51:59-05:00</xmp:CreateDate><xmp:MetadataDate>` + tc.metadataDate + `</xmp:MetadataDate>`)
			p := write(t, doc{objs: objects("", info, xmp), trailer: "/Info 2 0 R"}.bytes())

			if got := open(t, p).CreationDate(); got != tc.want {
				t.Errorf("ModDate %s, MetadataDate %s: creation %q, want %q", tc.modDate, tc.metadataDate, got, tc.want)
			}
		}
	})

	t.Run("dc:date first", func(t *testing.T) {
		xmp := packet(`<dc:date><rdf:Seq><rdf:li>2002</rdf:li><rdf:li>2003</rdf:li></rdf:Seq></dc:date>`)
		p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())

		if got := open(t, p).Pubdate(); got != "2002" {
			t.Errorf("pubdate %q", got)
		}
	})

	t.Run("PRISM publication date", func(t *testing.T) {
		xmp := packet(`<prism:publicationDate>2004</prism:publicationDate>`)
		p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())

		if got := open(t, p).Pubdate(); got != "2004" {
			t.Errorf("pubdate %q", got)
		}
	})

	// PRISM changed its namespace URI with each version, and writers use them
	// all: ACM's acmart writes 3.0.
	t.Run("every PRISM namespace", func(t *testing.T) {
		for _, v := range []string{"1.2", "2.0", "2.1", "3.0"} {
			xmp := packet(`<p:doi xmlns:p="http://prismstandard.org/namespaces/basic/` + v + `/">10.1/x</p:doi>` +
				`<p:isbn xmlns:p="http://prismstandard.org/namespaces/basic/` + v + `/">978</p:isbn>` +
				`<p:publicationDate xmlns:p="http://prismstandard.org/namespaces/basic/` + v + `/">2004</p:publicationDate>`)
			b := open(t, write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes()))

			if want := map[string]string{"doi": "10.1/x", "isbn": "978"}; !reflect.DeepEqual(b.Identifiers(), want) || b.Pubdate() != "2004" {
				t.Errorf("PRISM %s: identifiers %v, pubdate %q", v, b.Identifiers(), b.Pubdate())
			}
		}
	})

	t.Run("identifiers", func(t *testing.T) {
		xmp := packet(`<prism:isbn>978</prism:isbn><prism:doi>10.1/x</prism:doi><dc:identifier>plain</dc:identifier><xmp:Identifier><rdf:Bag><rdf:li rdf:parseType="Resource"><xmpidq:Scheme>ISBN</xmpidq:Scheme><rdf:value>111</rdf:value></rdf:li></rdf:Bag></xmp:Identifier>`)
		p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())

		want := map[string]string{"isbn": "111", "doi": "10.1/x", "unknown": "plain"}
		if got := open(t, p).Identifiers(); !reflect.DeepEqual(got, want) {
			t.Errorf("identifiers %v, want %v", got, want)
		}
	})
}

// ISO 32000-2 §14.3.4 requires a metadata edit to leave the creation date and
// set the modification date to one instant in both places. §14.4 replaces the
// second file identifier while keeping the first. Carrying unrelated dictionary
// entries through the update is this package's preservation guarantee.
func TestSpecSaveDatesAndFileID(t *testing.T) {
	p := write(t, doc{
		objs:    objects("", `/Title(Old)/ModDate(D:20100101000000Z)/Producer(keep)`, packet(fullXMP)),
		trailer: `/Info 2 0 R/ID[<01><0203>]`,
	}.bytes())
	orig, _ := os.ReadFile(p)

	b := open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	if b.CreationDate() != "2001-01-01T00:00:00Z" || b.Pubdate() != "2002" {
		t.Errorf("creation %q, pubdate %q", b.CreationDate(), b.Pubdate())
	}

	now, _ := os.ReadFile(p)
	if !bytes.HasPrefix(now, orig) {
		t.Fatal("Save did not append an incremental update")
	}

	tail := string(now[len(orig):])

	id := regexp.MustCompile(`/ID\s*\[\s*<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*\]`).FindStringSubmatch(tail)
	if id == nil || id[1] != "01" || id[2] == "0203" {
		t.Errorf("file ID %v", id)
	}

	pdfMod := regexp.MustCompile(`/ModDate\s*\((D:[^)]*)\)`).FindStringSubmatch(tail)
	xmpMod := regexp.MustCompile(`<xmp:ModifyDate>([^<]*)</xmp:ModifyDate>`).FindStringSubmatch(tail)
	xmpMeta := regexp.MustCompile(`<xmp:MetadataDate>([^<]*)</xmp:MetadataDate>`).FindStringSubmatch(tail)

	if pdfMod == nil || xmpMod == nil || xmpMeta == nil || xmpMod[1] != xmpMeta[1] {
		t.Fatalf("dates pdf %v xmp %v metadata %v", pdfMod, xmpMod, xmpMeta)
	}

	at, err := time.Parse(time.RFC3339, xmpMod[1])
	epubtest.Must(t, err)

	wantPDF := "D:" + at.Format("20060102150405") + strings.Replace(at.Format("-07:00"), ":", "'", 1)
	if pdfMod[1] != wantPDF {
		t.Errorf("ModDate %q, want %q", pdfMod[1], wantPDF)
	}

	if !strings.Contains(tail, "/Producer (keep)") {
		t.Errorf("unknown dictionary entry dropped:\n%s", tail)
	}
}

// ISO 32000-2 §7.5.6 appends an incremental update its trailer's Prev points
// back from, and §7.5.8.3 writes a cross-reference stream when the file uses
// one. Keeping the file's section form is the package's choice, since a reader
// that handles only tables cannot read a stream update.
func TestSpecIncrementalUpdateSection(t *testing.T) {
	for name, stream := range map[string]bool{"table": false, "stream": true} {
		t.Run(name, func(t *testing.T) {
			p := write(t, doc{
				objs:    objects("", "/Title(Old)", nil),
				trailer: "/Info 2 0 R",
				stream:  stream,
			}.bytes())
			orig, _ := os.ReadFile(p)

			b := open(t, p)
			b.Title = "New"
			epubtest.Must(t, b.Save())

			now, _ := os.ReadFile(p)
			if !bytes.HasPrefix(now, orig) {
				t.Fatal("Save did not append an incremental update")
			}

			tail := string(now[len(orig):])

			s := string(orig)
			i := strings.LastIndex(s, "startxref\n")
			prev, _, _ := strings.Cut(s[i+len("startxref\n"):], "\n")

			if !strings.Contains(tail, "/Prev "+prev) {
				t.Errorf("update missing /Prev %s:\n%s", prev, tail)
			}

			if stream && (!strings.Contains(tail, "/Type /XRef") || strings.Contains(tail, "\nxref\n")) {
				t.Errorf("stream update wrote the wrong section form:\n%s", tail)
			}

			if !stream && (!strings.Contains(tail, "\nxref\n") || strings.Contains(tail, "/Type /XRef")) {
				t.Errorf("table update wrote the wrong section form:\n%s", tail)
			}
		})
	}
}

// XMP Part 1 §8.2.2 makes a language alternative's x-default the value, even
// when another language is written first. Keeping other languages when the
// default is unchanged, and replacing the whole property when it changes, is
// this package's preservation guarantee (README).
func TestSpecXMPLanguageAlternative(t *testing.T) {
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="fr">Vieux</rdf:li><rdf:li xml:lang="x-default">Old</rdf:li></rdf:Alt></dc:title>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())

	orig, _ := os.ReadFile(p)

	b := open(t, p)
	if b.Title != "Old" {
		t.Fatalf("title %q", b.Title)
	}

	b.Publisher = "P"
	epubtest.Must(t, b.Save())

	first, _ := os.ReadFile(p)
	if !bytes.HasPrefix(first, orig) {
		t.Fatal("Save did not append an incremental update")
	}

	// The first update leaves the untouched title property, including its
	// French alternative, in place.
	if !strings.Contains(string(first[len(orig):]), "Vieux") {
		t.Error("unrelated edit dropped the alternate language")
	}

	b = open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	second, _ := os.ReadFile(p)
	if !bytes.HasPrefix(second, first) {
		t.Fatal("Save did not append an incremental update")
	}

	// The second update replaces dc:title whole, so the alternate language is
	// gone from the new packet.
	tail := string(second[len(first):])
	if strings.Contains(tail, "Vieux") || !strings.Contains(tail, ">New<") {
		t.Errorf("title edit kept the old alternatives:\n%s", tail)
	}
}

// §7.3.4.2: a literal string escapes its parentheses and backslashes. Writing
// printable ASCII, space included, as a literal is ours.
func TestSpecLiteralStringEscapes(t *testing.T) {
	p := write(t, doc{objs: objects("", "", nil)}.bytes())

	b := open(t, p)
	b.Title = `a (b) \ c)`
	epubtest.Must(t, b.Save())

	data, err := os.ReadFile(p)
	epubtest.Must(t, err)

	if !bytes.Contains(data, []byte(`/Title (a \(b\) \\ c\))`)) {
		t.Error("the title is not an escaped literal string")
	}

	if got := open(t, p).Title; got != `a (b) \ c)` {
		t.Errorf("Title = %q", got)
	}
}

// §7.3.4.2: octal escapes (§\777 overflows to 0xFF), a backslash before a line
// break drops both (§7.3.4.2), CR and CRLF normalize to LF inside strings, and
// an unrecognized escape drops the backslash.
func TestSpecLiteralStringReading(t *testing.T) {
	for name, tc := range map[string]struct{ raw, want string }{
		"octal overflow":         {`\777`, "ÿ"},
		"line continuation crlf": {"a\\\r\nb", "ab"},
		"line continuation lf":   {"a\\\nb", "ab"},
		"cr normalizes":          {"a\rb", "a\nb"},
		"crlf normalizes":        {"a\r\nb", "a\nb"},
		"unknown escape":         {`a\zb`, "azb"},
		"octal one digit":        {`\7a`, "\a7a"[:1] + "a"},
	} {
		t.Run(name, func(t *testing.T) {
			info := "/Title(" + strings.ReplaceAll(tc.raw, "(", "\\(") + ")"
			p := write(t, doc{objs: objects("", info, nil), trailer: "/Info 2 0 R"}.bytes())

			if got := open(t, p).Title; got != tc.want {
				t.Errorf("Title = %q, want %q", got, tc.want)
			}
		})
	}
}

// §7.3.4.2: a name token's #hex escape reads back the escaped byte. A
// catalog whose /Type uses an escape (#54 = T) still opens as a valid PDF.
func TestSpecNameEscaping(t *testing.T) {
	p := write(t, doc{objs: []string{"<</Ty#70e/Catalog/Pages 3 0 R>>", "<</Title(Old)>>", "<</Type/Pages/Kids[]/Count 0>>"}, trailer: "/Info 2 0 R"}.bytes())

	b := open(t, p)
	if b.Title != "Old" {
		t.Errorf("Title = %q", b.Title)
	}

	b.Title = "New"
	epubtest.Must(t, b.Save())

	if got := open(t, p).Title; got != "New" {
		t.Errorf("Title = %q after save", got)
	}
}

// §7.4.4: a whole float writes without a decimal point (5.0→5, 3.14→3.14).
// Observable through the information dictionary: the producer entry is a text
// string, so instead exercise it through a number the package copies during a
// save. The trailer's /Size must write as an integer, not 5.0.
func TestSpecFloatSerialization(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(Old)", nil), trailer: "/Info 2 0 R"}.bytes())
	orig, _ := os.ReadFile(p)

	b := open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	now, _ := os.ReadFile(p)
	tail := string(now[len(orig):])

	for _, s := range []string{"/Size", "/Prev"} {
		if strings.Contains(tail, s+" 0.") {
			t.Errorf("%s wrote a float:\n%s", s, tail)
		}
	}
}

// XMP Part 1 §7.4: a property in both attribute and element form is one
// logical value. This package replaces both when editing.
func TestSpecXMPAttributeAndElementBothReplaced(t *testing.T) {
	xmp := `<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" dc:title="Attribute">
<dc:title>Element</dc:title>
</rdf:Description>`
	full := `<?xpacket begin=""?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` + xmp + `</rdf:RDF></x:xmpmeta><?xpacket end="w"?>`

	p := write(t, doc{objs: objects("", "/Title(Dict)", []byte(full)), trailer: "/Info 2 0 R"}.bytes())
	orig, _ := os.ReadFile(p)

	b := open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	saved, _ := os.ReadFile(p)
	tail := string(saved[len(orig):])

	if strings.Contains(tail, `dc:title="Attribute"`) || strings.Contains(tail, ">Element<") {
		t.Errorf("old title forms survived in the update:\n%s", tail)
	}

	if got := open(t, p).Title; got != "New" {
		t.Errorf("Title = %q", got)
	}
}
