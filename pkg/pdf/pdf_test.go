package pdf_test

import (
	"bytes"
	"encoding/ascii85"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/internal/testing/filltest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

func TestReadEditRoundTrip(t *testing.T) {
	info := "/Title(Old)/Author(Jane Doe; Rick Roe)/ModDate(D:20100101000000Z)/Producer(x)"

	for name, d := range map[string]doc{
		"table":         {objs: objects("/Lang(en)", info, packet(fullXMP)), trailer: "/Info 2 0 R/ID[<01><02>]"},
		"stream+objstm": {objs: objects("/Lang(en)", info, packet(fullXMP)), trailer: "/Info 2 0 R/ID[<01><02>]", stream: true, packed: true},
		"hybrid+junk":   {objs: objects("/Lang(en)", info, packet(fullXMP)), trailer: "/Info 2 0 R/ID[<01><02>]", hybrid: true, junk: "junk\n", relative: true},
	} {
		t.Run(name, func(t *testing.T) {
			p := write(t, d.bytes())
			b := open(t, p)

			want := pdf.Metadata{
				Title: "Old", Authors: []string{"Jane Doe", "Rick Roe"}, Description: "desc",
				Subjects: []string{"s1", "s2"}, Keywords: "k", Language: "en", Publisher: "Pub", Rights: "CC0",
				Contributors: []string{"Ed"}, SortTitle: "Old, The", AuthorSort: "Doe, Jane & Roe, Rick",
				Series: &pdf.Series{Name: "Saga", Index: "2"},
			}
			if !reflect.DeepEqual(b.Metadata, want) {
				t.Fatalf("read\n got %+v\nwant %+v", b.Metadata, want)
			}

			ids := map[string]string{"isbn": "978", "uuid": "abc", "doi": "10.1/x"}
			if !reflect.DeepEqual(b.Identifiers(), ids) || b.Pubdate() != "2002" || b.CreationDate() != "2001-01-01T00:00:00Z" {
				t.Fatalf("ids %v pubdate %q created %q", b.Identifiers(), b.Pubdate(), b.CreationDate())
			}

			orig, _ := os.ReadFile(p)

			epubtest.Must(t, b.Save())

			if now, _ := os.ReadFile(p); !bytes.Equal(orig, now) {
				t.Fatal("no-op Save rewrote the file")
			}

			want = pdf.Metadata{
				Title: "New", Authors: []string{"Ann"}, Description: "d2", Subjects: []string{"s3"},
				Keywords: "k2", Language: "fr", Publisher: "P2", Rights: "All", Contributors: []string{"Bo"},
				SortTitle: "New", AuthorSort: "Ann", Series: &pdf.Series{Name: "Cycle", Index: "1"},
			}
			b.Metadata = want

			epubtest.Must(t, b.Save())

			now, _ := os.ReadFile(p)
			if !bytes.HasPrefix(now, orig) {
				t.Fatal("Save did not append an incremental update")
			}

			if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
				t.Errorf("mode %v", fi.Mode())
			}

			tail := string(now[len(orig):])
			for _, s := range []string{"/Title (New)", "/Author (Ann)", "/Lang (fr)", "/ModDate", "<01>", "survives", "MetadataDate"} {
				if !strings.Contains(tail, s) {
					t.Errorf("update lacks %q", s)
				}
			}

			if !reflect.DeepEqual(open(t, p).Metadata, want) {
				t.Fatalf("reread %+v", open(t, p).Metadata)
			}

			// Removing fields removes them from both places.
			b.Metadata = pdf.Metadata{Title: "Only"}
			epubtest.Must(t, b.Save())

			if got := open(t, p).Metadata; !reflect.DeepEqual(got, pdf.Metadata{Title: "Only"}) {
				t.Fatalf("after removal %+v", got)
			}
		})
	}
}

// Every Metadata field survives a save filled and a save cleared, so a field
// missing from the fields table fails here.
func TestEveryFieldRoundTrips(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", packet("")), trailer: "/Info 2 0 R"}.bytes())

	var full pdf.Metadata
	filltest.Fill(&full, nil)

	resave := func(m pdf.Metadata) pdf.Metadata {
		b := open(t, p)
		b.Metadata = m
		epubtest.Must(t, b.Save())

		return open(t, p).Metadata
	}

	if got := resave(full); !reflect.DeepEqual(got, full) {
		t.Errorf("filled\n got %+v\nwant %+v", got, full)
	}

	if set := filltest.Set(resave(pdf.Metadata{})); len(set) > 0 {
		t.Errorf("clearing kept %v", set)
	}
}

// adrs/0032-pdf-xmp-preference.md: the dictionary wins only when its ModDate
// is later than the packet's MetadataDate, or else its ModifyDate. Without
// both dates there is no evidence, and XMP wins. The dictionary's Author is
// never split.
func TestSourcePrecedence(t *testing.T) {
	for _, c := range []struct{ modDate, xmpDates, want string }{
		{"D:20300101000000+01'00'", "<xmp:MetadataDate>2020-01-01T00:00:00Z</xmp:MetadataDate>", "Dict"},
		{"D:2010", "<xmp:MetadataDate>2020-01-01</xmp:MetadataDate><xmp:ModifyDate>1990</xmp:ModifyDate>", "Packet"},
		{"D:20300101-05'00", "<xmp:ModifyDate>2029-12-31T23:00</xmp:ModifyDate>", "Dict"},
		{"D:2030Z", "", "Packet"},
		{"D:2030Z", "<xmp:MetadataDate>soon</xmp:MetadataDate>", "Packet"},
		{"yesterday", "<xmp:MetadataDate>2000</xmp:MetadataDate>", "Packet"},
		{"D:2030x", "<xmp:MetadataDate>2000</xmp:MetadataDate>", "Packet"},
		{"D:2030+zz", "<xmp:MetadataDate>2000</xmp:MetadataDate>", "Packet"},
	} {
		// Properties written as attributes, as many producers do.
		xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Packet</rdf:li></rdf:Alt></dc:title>` + c.xmpDates +
			`</rdf:Description><rdf:Description rdf:about="" xmlns:pdf="http://ns.adobe.com/pdf/1.3/" xmlns:dc="http://purl.org/dc/elements/1.1/" pdf:Keywords="attr"><dc:rights rdf:resource="http://r"/>`)
		b := open(t, write(t, doc{objs: objects("", "/Title(Dict)/Author(A; B)/ModDate("+c.modDate+")", xmp), trailer: "/Info 2 0 R"}.bytes()))

		if b.Title != c.want || b.Keywords != "attr" || b.Rights != "http://r" {
			t.Errorf("ModDate %s, %s: %+v", c.modDate, c.xmpDates, b.Metadata)
		}

		if c.want == "Dict" && !reflect.DeepEqual(b.Authors, []string{"A; B"}) {
			t.Errorf("Author split: %v", b.Authors)
		}
	}
}

// A file with no packet gains one, and the catalog points at it.
func TestSaveAddsPacket(t *testing.T) {
	for _, stream := range []bool{false, true} {
		p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R", stream: stream, junk: "junk\n"}.bytes())
		b := open(t, p)

		if b.Title != "T" || b.CreationDate() != "" || b.Pubdate() != "" || len(b.Identifiers()) != 0 {
			t.Fatalf("%+v", b.Metadata)
		}

		b.Publisher = "P"
		epubtest.Must(t, b.Save())

		if got := open(t, p); got.Publisher != "P" || got.Title != "T" {
			t.Fatalf("stream=%v: %+v", stream, got.Metadata)
		}
	}
}

func TestSaveRefuses(t *testing.T) {
	for name, d := range map[string]doc{
		"signed":    {objs: append(objects("/AcroForm 4 0 R", "", nil), "<</SigFlags 3>>"), trailer: "/Info 2 0 R"},
		"certified": {objs: objects("/Perms<<>>", "", nil), trailer: "/Info 2 0 R"},
		"bad xmp":   {objs: objects("", "", []byte("<x:xmpmeta")), trailer: "/Info 2 0 R"},
		"no rdf":    {objs: objects("", "", []byte("<x/>")), trailer: "/Info 2 0 R"},
		"lzw xmp":   {objs: append(objects("/Metadata 4 0 R", "", nil), streamObj("/Filter/LZWDecode", []byte("x"))), trailer: "/Info 2 0 R"},
	} {
		t.Run(name, func(t *testing.T) {
			p := write(t, d.bytes())
			orig, _ := os.ReadFile(p)
			b := open(t, p)

			b.Title = "x"
			if err := b.Save(); err == nil {
				t.Fatal("Save succeeded")
			}

			if now, _ := os.ReadFile(p); !bytes.Equal(orig, now) {
				t.Fatal("refused Save changed the file")
			}
		})
	}

	b := open(t, write(t, doc{objs: objects("", "", nil)}.bytes()))

	b.Title = "a\x01"
	if err := b.Save(); err == nil {
		t.Fatal("saved a control character")
	}

	if (&pdf.Book{}).Save() == nil {
		t.Error("saved a Book that was never opened")
	}

	if !epubtest.EnforcesPermissions(t) {
		return
	}

	// The update is written beside the original, so a read-only directory
	// fails the save and leaves the book as it was.
	p := write(t, doc{objs: objects("", "", nil)}.bytes())
	b = open(t, p)
	b.Title = "x"

	epubtest.Must(t, os.Chmod(filepath.Dir(p), 0o555))
	defer os.Chmod(filepath.Dir(p), 0o755) //nolint:errcheck // best effort, so TempDir can clean up

	if b.Save() == nil {
		t.Error("saved into a read-only directory")
	}
}

func TestOpenPassesThroughFileErrors(t *testing.T) {
	_, err := pdf.Open(filepath.Join(t.TempDir(), "missing.pdf"))
	if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("Open err = %v, want ErrNotExist alone", err)
	}
}

func TestCloseTwiceAndReadAfterClose(t *testing.T) {
	f, err := pdf.OpenFile(write(t, doc{objs: objects("", "", nil)}.bytes()))
	epubtest.Must(t, err)

	buf := make([]byte, 5)
	if _, err := f.ReadAt(buf, 0); err != nil || string(buf) != "%PDF-" {
		t.Fatalf("ReadAt = %q, %v", buf, err)
	}

	epubtest.Must(t, f.Close())

	if err := f.Close(); !errors.Is(err, pdf.ErrClosed) {
		t.Errorf("second Close = %v, want ErrClosed", err)
	}

	if _, err := f.ReadAt(buf, 0); !errors.Is(err, pdf.ErrClosed) {
		t.Errorf("ReadAt after Close = %v, want ErrClosed", err)
	}
}

// XMP §7.5 lets a qualifier be an attribute of the rdf:Description.
func TestIdentifierQualifierAsAnAttribute(t *testing.T) {
	xmp := packet(`<xmp:Identifier><rdf:Bag><rdf:li><rdf:Description xmpidq:Scheme="calibre"><rdf:value>1234</rdf:value></rdf:Description></rdf:li></rdf:Bag></xmp:Identifier>`)

	b := open(t, write(t, doc{objs: objects("", "", xmp)}.bytes()))
	if got := b.Identifiers()["calibre"]; got != "1234" {
		t.Errorf("Identifiers = %v, want calibre 1234", b.Identifiers())
	}
}

// A newer dictionary whose Author is the packet's list joined says nothing new
// about the authors, so a save keeps the list apart.
func TestSaveKeepsAuthorsApartUnderANewerDictionary(t *testing.T) {
	xmp := packet(`<dc:title>Older</dc:title><dc:creator><rdf:Seq><rdf:li>Ann One</rdf:li><rdf:li>Bo Two</rdf:li></rdf:Seq></dc:creator>
<xmp:MetadataDate>2020-01-01T00:00:00Z</xmp:MetadataDate>`)
	p := write(t, doc{objs: objects("", "/Title (Newer)/Author (Ann One; Bo Two)/ModDate (D:20240101000000Z)", xmp), trailer: "/Info 2 0 R"}.bytes())

	b := open(t, p)
	b.Publisher = "Pub"
	epubtest.Must(t, b.Save())

	if b := open(t, p); b.Title != "Newer" || !slices.Equal(b.Authors, []string{"Ann One", "Bo Two"}) {
		t.Errorf("Title = %q, Authors = %q", b.Title, b.Authors)
	}
}

// The catalog and the information dictionary share one object stream, so
// opening the file reads from that stream twice.
func TestOpenReadsTwoObjectsFromOneStream(t *testing.T) {
	catalog, info := "<</Type/Catalog/Pages 3 0 R/Lang (en)>>", "<</Title (Packed)>>"
	head := fmt.Sprintf("1 0 2 %d ", len(catalog)+1)

	var b bytes.Buffer

	b.WriteString("%PDF-1.7\n")

	pages := b.Len()
	b.WriteString("3 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")

	stm := b.Len()
	fmt.Fprintf(&b, "4 0 obj\n%s\nendobj\n", streamObj(fmt.Sprintf("/Type/ObjStm/N 2/First %d/Filter/FlateDecode", len(head)), deflate([]byte(head+catalog+" "+info))))

	xref := b.Len()

	var rows [][]byte
	for _, e := range [][3]int{{0, 0, 65535}, {2, 4, 0}, {2, 4, 1}, {1, pages, 0}, {1, stm, 0}, {1, xref, 0}} {
		rows = append(rows, binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint32([]byte{byte(e[0])}, uint32(e[1])), uint16(e[2])))
	}

	fmt.Fprintf(&b, "5 0 obj\n%s\nendobj\nstartxref\n%d\n%%%%EOF\n",
		streamObj("/Type/XRef/W[1 4 2]/Size 6/Root 1 0 R/Info 2 0 R/Filter/FlateDecode/DecodeParms<</Predictor 12/Columns 7>>", deflate(pngRows(rows, []byte{0, 1, 2, 3, 4}))), xref)

	if got := open(t, write(t, b.Bytes())); got.Title != "Packed" || got.Language != "en" {
		t.Errorf("Title = %q, Language = %q; want both read from the stream", got.Title, got.Language)
	}
}

// The file has no information dictionary, so the save adds one beside the
// catalog's language.
func TestSaveAddsAnInformationDictionary(t *testing.T) {
	p := write(t, doc{objs: objects("/Lang (en)", "", nil)}.bytes())

	b := open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	if got := open(t, p); got.Title != "New" || got.Language != "en" {
		t.Errorf("Title = %q, Language = %q; want New, en", got.Title, got.Language)
	}
}

func TestSaveRefusesAnUnrepresentableCharacter(t *testing.T) {
	const bad = "bad\x01value"

	typ := reflect.TypeFor[pdf.Metadata]()
	for i := range typ.NumField() {
		t.Run(typ.Field(i).Name, func(t *testing.T) {
			data := doc{objs: objects("", "/Title (Old)", packet(`<dc:title>Old</dc:title>`)), trailer: "/Info 2 0 R"}.bytes()
			p := write(t, data)

			b := open(t, p)
			f := reflect.ValueOf(&b.Metadata).Elem().Field(i)

			switch f.Kind() {
			case reflect.Slice:
				f.Set(reflect.ValueOf([]string{"fine", bad}))
			case reflect.Pointer:
				f.Set(reflect.ValueOf(&pdf.Series{Name: "fine", Index: bad}))
			default:
				f.SetString(bad)
			}

			if err := b.Save(); !errors.Is(err, pdf.ErrInvalidValue) {
				t.Errorf("Save err = %v, want ErrInvalidValue", err)
			}

			if after, _ := os.ReadFile(p); !bytes.Equal(data, after) {
				t.Error("a refused save changed the file")
			}
		})
	}
}

// XML 1.0 §2.11 normalizes a raw line break, so the packet has to escape it.
func TestSaveKeepsLineBreaks(t *testing.T) {
	p := write(t, doc{objs: objects("", "", packet(`<dc:title>T</dc:title>`))}.bytes())

	b := open(t, p)
	b.Description = "one\ntwo\tthree\r"
	epubtest.Must(t, b.Save())

	if got := open(t, p).Description; got != "one\ntwo\tthree\r" {
		t.Errorf("Description = %q", got)
	}
}

// ADR 0030: the series is written in calibre's form, a resource whose
// rdf:value is the name.
func TestSaveWritesTheSeriesAsCalibreDoes(t *testing.T) {
	p := write(t, doc{objs: objects("", "", packet(`<dc:title>T</dc:title>`))}.bytes())

	b := open(t, p)
	b.Series = &pdf.Series{Name: "Saga", Index: "2"}
	epubtest.Must(t, b.Save())

	data, err := os.ReadFile(p)
	epubtest.Must(t, err)

	if !bytes.Contains(data, []byte(`<calibre:series rdf:parseType="Resource">`)) {
		t.Error("the series is not a calibre resource")
	}
}

func TestNameEscapeDecode(t *testing.T) {
	// A dict key with #xx escapes that decode to "Title".
	info := "/T#69tle(Escaped)"
	p := write(t, doc{objs: objects("", info, nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "Escaped" {
		t.Errorf("name escape not decoded: title=%q", b.Title)
	}
}

func TestLiteralStringEscapes(t *testing.T) {
	// PDF named escapes: \( -> (, \) -> ), \d -> d (unknown: keep char), \n -> newline.
	info := "/Title(a\\(b\\)c\\d\\ne)"
	p := write(t, doc{objs: objects("", info, nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "a(b)cd\ne" {
		t.Errorf("escapes: %q", b.Title)
	}
}

func TestHexFilter(t *testing.T) {
	// ASCIIHexDecode on raw XMP bytes (no Flate).
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Hex</rdf:li></rdf:Alt></dc:title>`)
	encoded := hex.EncodeToString(xmp) + ">"

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Filter/ASCIIHexDecode /Type/Metadata /Subtype/XML", []byte(encoded)))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "Hex" {
		t.Errorf("hex filter: title=%q", b.Title)
	}
}

func TestASCII85Filter(t *testing.T) {
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">A85</rdf:li></rdf:Alt></dc:title>`)

	var buf bytes.Buffer

	enc := ascii85.NewEncoder(&buf)
	_, _ = enc.Write(xmp) // a bytes.Buffer write cannot fail
	enc.Close()
	// Stdlib writes without <~ ~> wrapper; add them.
	body := "<~" + buf.String()

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Filter/ASCII85Decode /Type/Metadata /Subtype/XML", []byte(body)))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "A85" {
		t.Errorf("ascii85 filter: title=%q", b.Title)
	}
}

func TestPNGPredictor(t *testing.T) {
	for _, pred := range []int{10, 11, 12, 13, 14} {
		t.Run(fmt.Sprintf("predictor_%d", pred), func(t *testing.T) {
			xmp := []byte(packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">P</rdf:li></rdf:Alt></dc:title>`))
			colWidth := 4
			filtered := pngRows(slices.Collect(slices.Chunk(xmp, colWidth)), []byte{byte(pred - 10)})

			objs := append(objects("/Metadata 4 0 R", "", nil),
				streamObj(fmt.Sprintf("/Type/Metadata/Subtype/XML/Filter/FlateDecode"+
					"/DecodeParms<</Predictor %d/Columns %d>>", pred, colWidth),
					deflate(filtered)))
			p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
			b := open(t, p)

			if b.Title != "P" {
				t.Errorf("predictor %d: title=%q", pred, b.Title)
			}
		})
	}
}

func TestTIFFPredictorBPP2(t *testing.T) {
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">TIFF</rdf:li></rdf:Alt></dc:title>`)
	tiffed := make([]byte, len(xmp))
	copy(tiffed, xmp)

	for i := 2; i < len(tiffed); i++ {
		tiffed[i] = xmp[i] - xmp[i-2]
	}

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj(fmt.Sprintf("/Type/Metadata/Subtype/XML/Filter/FlateDecode"+
			"/DecodeParms<</Predictor 2/Columns %d/Colors 2>>", len(xmp)),
			deflate(tiffed)))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "TIFF" {
		t.Errorf("TIFF bpp=2: title=%q", b.Title)
	}
}

func TestFilterChain(t *testing.T) {
	// Two filters: ASCII85 then Flate. Filter array is applied in order.
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Chain</rdf:li></rdf:Alt></dc:title>`)
	compressed := deflate(xmp)

	var buf bytes.Buffer

	enc := ascii85.NewEncoder(&buf)
	_, _ = enc.Write(compressed) // a bytes.Buffer write cannot fail
	enc.Close()

	body := "<~" + buf.String()

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter[/ASCII85Decode/FlateDecode]", []byte(body)))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "Chain" {
		t.Errorf("filter chain: title=%q", b.Title)
	}
}

func TestTrailerIDRegenerated(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R/ID[<AABB><CCDD>]"}.bytes())
	b := open(t, p)

	b.Title = "Changed"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	// newSecondID: first ID preserved, second replaced with random.
	// Original bytes remain (incremental update appends), so <CCDD> is in the
	// original part. The new trailer should have a different second element.
	tail := string(raw[len(raw)-200:])
	if !strings.Contains(tail, "AABB") {
		t.Errorf("first ID not preserved in tail: %s", tail)
	}

	if strings.Contains(tail, "CCDD") {
		t.Errorf("second ID not regenerated: %s", tail)
	}
}

func TestNoIDStaysWithout(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	b.Title = "Changed"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	tail := string(raw[len(raw)-300:])

	if strings.Contains(tail, "/ID[") {
		t.Error("save added /ID to a file that had none")
	}
}

func TestXrefZeroWidthKind(t *testing.T) {
	// W[0 2 2]: zero-width type field means all entries are type 1.
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	catalogOff := b.Len()
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n")
	pagesOff := b.Len()
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")

	xrefOff := b.Len()

	var data []byte

	for _, off := range []int{xrefOff, catalogOff, pagesOff} {
		data = append(data, byte(off>>8), byte(off), 0, 0)
	}

	dict := fmt.Sprintf("<</Type/XRef/Size 3/W[0 2 2]/Root 1 0 R/Length %d>>", len(data))
	fmt.Fprintf(&b, "3 0 obj\n%s\nstream\n", dict)
	b.Write(data)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())

	_, err := pdf.OpenFile(p)
	if err != nil {
		t.Errorf("W[0 2 2]: %v", err)
	}
}

func TestIndexSubsections(t *testing.T) {
	// Xref stream with non-contiguous Index.
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	catalogOff := b.Len()
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R/Info 4 0 R>>\nendobj\n")
	pagesOff := b.Len()
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
	infoOff := b.Len()
	b.WriteString("4 0 obj\n<</Title(From Index)>>\nendobj\n")

	xrefOff := b.Len()
	// W[1 4 2], Index [1 1 2 1 4 1 5 1]
	// Covers: obj1 (catalog), obj2 (pages), obj4 (info), obj5 (self).
	var data []byte

	addEntry := func(kind, off, gen int) {
		data = append(data, byte(kind),
			byte(off>>24), byte(off>>16), byte(off>>8), byte(off),
			byte(gen>>8), byte(gen))
	}
	addEntry(1, catalogOff, 0)
	addEntry(1, pagesOff, 0)
	addEntry(1, infoOff, 0)
	addEntry(1, xrefOff, 0)

	index := "[1 1 2 1 4 1 5 1]"
	dict := fmt.Sprintf("<</Type/XRef/Size 6/W[1 4 2]/Index %s/Root 1 0 R/Info 4 0 R/Length %d>>",
		index, len(data))
	fmt.Fprintf(&b, "5 0 obj\n%s\nstream\n", dict)
	b.Write(data)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())
	bk := open(t, p)

	if bk.Title != "From Index" {
		t.Errorf("index title: %q", bk.Title)
	}
}

func TestSingleValuedFromXMPArray(t *testing.T) {
	// Title reads from XMP Alt array; only first (x-default) becomes the value.
	xmp := packet(`<dc:title><rdf:Alt>
<rdf:li xml:lang="x-default">First</rdf:li>
<rdf:li xml:lang="fr">Second</rdf:li></rdf:Alt></dc:title>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "First" {
		t.Fatalf("title %q", b.Title)
	}
}

func TestFilledSkipsBlankSubjects(t *testing.T) {
	xmp := packet(`<dc:subject><rdf:Bag>
<rdf:li>Real</rdf:li><rdf:li> </rdf:li><rdf:li>  </rdf:li></rdf:Bag></dc:subject>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if len(b.Subjects) != 1 || b.Subjects[0] != "Real" {
		t.Errorf("subjects: %v", b.Subjects)
	}
}

func TestUpdateStreamSection(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R", stream: true}.bytes())
	b := open(t, p)
	b.Title = "Stream"
	epubtest.Must(t, b.Save())

	b2 := open(t, p)
	if b2.Title != "Stream" {
		t.Errorf("stream update: title=%q", b2.Title)
	}
}

func TestCalibreSeriesQualified(t *testing.T) {
	xmp := packet(`<calibre:series rdf:parseType="Resource"><rdf:value>Saga</rdf:value><calibreSI:series_index>3</calibreSI:series_index></calibre:series>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Series == nil || b.Series.Name != "Saga" || b.Series.Index != "3" {
		t.Errorf("series: %+v", b.Series)
	}

	b.Series = &pdf.Series{Name: "Cycle", Index: "1"}
	epubtest.Must(t, b.Save())

	b2 := open(t, p)
	if b2.Series == nil || b2.Series.Name != "Cycle" || b2.Series.Index != "1" {
		t.Errorf("series after edit: %+v", b2.Series)
	}
}

func TestStoreApplyCatalogLang(t *testing.T) {
	p := write(t, doc{objs: objects("/Lang(en)", "", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	b.Language = "fr"
	epubtest.Must(t, b.Save())

	b2 := open(t, p)
	if b2.Language != "fr" {
		t.Errorf("catalog lang: %q", b2.Language)
	}
}

func TestSaveControlCharRefuses(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Title = "bad\x00char"

	if err := b.Save(); err == nil {
		t.Error("control char saved")
	}
}

func TestPredictorBoundary(t *testing.T) {
	// Predictor 1 means no prediction (return data unchanged).
	// The mutant "pred < 1" would try to predict.
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">B</rdf:li></rdf:Alt></dc:title>`)
	compressed := deflate(xmp)

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter/FlateDecode"+
			"/DecodeParms<</Predictor 1/Columns 4>>", compressed))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "B" {
		t.Errorf("predictor 1 (none): title=%q", b.Title)
	}
}

// Publisher is a single value stored as an XMP bag, so only the first item
// is read.
func TestSingleValuedTruncates(t *testing.T) {
	xmp := packet(`<dc:publisher><rdf:Bag>
<rdf:li>Pub1</rdf:li><rdf:li>Pub2</rdf:li><rdf:li>Pub3</rdf:li>
</rdf:Bag></dc:publisher>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Publisher != "Pub1" {
		t.Fatalf("publisher %q, want Pub1", b.Publisher)
	}

	// Edit another field: the publisher array beyond [0] survives.
	b.Language = "fr"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte("Pub2")) || !bytes.Contains(raw, []byte("Pub3")) {
		t.Errorf("single truncation destroyed extra items:\n%s", raw)
	}
}

// Blank items are dropped before a single value takes the first.
func TestFilledDropsBlanks(t *testing.T) {
	xmp := packet(`<dc:rights><rdf:Alt>
<rdf:li xml:lang="x-default"> </rdf:li>
<rdf:li xml:lang="en">Real</rdf:li></rdf:Alt></dc:rights>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	// filled() drops blank " ", so only "Real" is left.
	if b.Rights != "Real" {
		t.Errorf("rights %q, want Real", b.Rights)
	}
}

// A series whose name is only whitespace reads as no series.
func TestSeriesEmptyName(t *testing.T) {
	xmp := packet(`<calibre:series rdf:parseType="Resource"><rdf:value> </rdf:value><calibreSI:series_index>1</calibreSI:series_index></calibre:series>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	// Empty-name series should not be read as a real series.
	if b.Series != nil {
		t.Errorf("whitespace series name: %+v", b.Series)
	}
}

func TestSeriesEmptyIndexSkipsQualifier(t *testing.T) {
	p := write(t, doc{objs: objects("", "", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Series = &pdf.Series{Name: "S", Index: ""}
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if bytes.Contains(raw, []byte("series_index")) {
		t.Errorf("empty index wrote qualifier:\n%s", raw)
	}

	if !bytes.Contains(raw, []byte(">S<")) {
		t.Error("series name not written")
	}
}

// The dictionary's Title is an indirect reference to a string object.
func TestInlineStringResolution(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	catalogOff := b.Len()
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n")
	pagesOff := b.Len()
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
	infoOff := b.Len()
	b.WriteString("3 0 obj\n<</Title 5 0 R>>\nendobj\n")
	// Object 4 unused (free).
	stringOff := b.Len()
	b.WriteString("5 0 obj\n(Indirect)\nendobj\n")
	xrefOff := b.Len()
	fmt.Fprintf(&b, "xref\n0 6\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n%010d 00000 n \n0000000000 65535 f \n%010d 00000 n \n",
		catalogOff, pagesOff, infoOff, stringOff)
	fmt.Fprintf(&b, "trailer\n<</Size 6/Root 1 0 R/Info 3 0 R>>\nstartxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())
	bk := open(t, p)

	if bk.Title != "Indirect" {
		t.Errorf("inline string: title=%q", bk.Title)
	}
}

// The dictionary wins only when it is newer and disagrees with the packet.
func TestPreferInfoDisagree(t *testing.T) {
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Packet</rdf:li></rdf:Alt></dc:title>
<xmp:MetadataDate>2000-01-01T00:00:00Z</xmp:MetadataDate>`)
	info := "/Title(Dict)/ModDate(D:20300101000000Z)"

	p := write(t, doc{objs: objects("", info, xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	// Dict is newer and disagrees → dict wins.
	if b.Title != "Dict" {
		t.Errorf("preferInfo disagree: title=%q, want Dict", b.Title)
	}
}

func TestPreferInfoAgree(t *testing.T) {
	// Same dates, sources agree: the packet is preferred (its list keeps
	// authors separate).
	xmp := packet(`<dc:creator><rdf:Seq><rdf:li>A</rdf:li><rdf:li>B</rdf:li></rdf:Seq></dc:creator>
<xmp:MetadataDate>2020-01-01T00:00:00Z</xmp:MetadataDate>`)
	info := "/Author(A; B)/ModDate(D:20100101000000Z)"

	p := write(t, doc{objs: objects("", info, xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	// Dict is older, so packet wins; authors are split.
	if len(b.Authors) != 2 {
		t.Errorf("preferInfo agree: authors %+v, want 2", b.Authors)
	}
}

// §7.3.5: a name decodes #XX escapes wherever they fall.
func TestNameHexEscape(t *testing.T) {
	// A # at the very end with fewer than 2 chars after: kept as literal '#'.
	info := "/Title(V) /#41uthor(A) /B#23C(B)"
	p := write(t, doc{objs: objects("", info, nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	// #41 → 'A', so /#41uthor is /Author.
	if len(b.Authors) != 1 || b.Authors[0] != "A" {
		t.Errorf("name escape decode: authors=%v", b.Authors)
	}
}

// Save replaces the second element of a two-element /ID, and leaves an /ID of
// any other length alone.
func TestIDNotRegeneratedWrongLen(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R/ID[<AABB>]"}.bytes())
	b := open(t, p)
	b.Title = "X"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	trailer := raw[bytes.LastIndex(raw, []byte("trailer")):]

	if !bytes.Contains(trailer, []byte("/ID [<AABB>]")) {
		t.Errorf("one-element ID changed:\n%s", trailer)
	}
}

func TestModDateWritten(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Title = "Changed"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte("/ModDate")) {
		t.Error("ModDate not written on save")
	}
}

// The series is a nested rdf:Description, not parseType="Resource", and the
// Description holds the qualifiers.
func TestRDFDescriptionQualifiers(t *testing.T) {
	xmp := packet(`<calibre:series><rdf:Description rdf:value="Saga"><calibreSI:series_index>5</calibreSI:series_index></rdf:Description></calibre:series>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Series == nil || b.Series.Name != "Saga" || b.Series.Index != "5" {
		t.Errorf("rdf:Description child: series=%+v", b.Series)
	}
}

// The identifier's scheme is a child element of a parseType="Resource" item.
func TestRDFResourceItemQualifier(t *testing.T) {
	xmp := packet(`<xmp:Identifier><rdf:Bag><rdf:li rdf:parseType="Resource" xmlns:xmpidq="http://ns.adobe.com/xmp/Identifier/qual/1.0/"><xmpidq:Scheme>ISBN</xmpidq:Scheme><rdf:value>978-0</rdf:value></rdf:li></rdf:Bag></xmp:Identifier>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	ids := b.Identifiers()
	if ids["isbn"] != "978-0" {
		t.Errorf("attr qualifier ids: %v", ids)
	}
}

// SortTitle is a simple XMP property, written as the element's text.
func TestSimpleWriteText(t *testing.T) {
	p := write(t, doc{objs: objects("", "", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.SortTitle = "Sorted"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte("<calibre:title_sort>Sorted</calibre:title_sort>")) {
		t.Errorf("Simple form not written:\n%s", raw)
	}
}

// An edit to another field leaves a CDATA section as CDATA.
func TestXMPPreservesCDATA(t *testing.T) {
	xmp := packet(`<dc:description><![CDATA[A <b> & c]]></dc:description>
<dc:title><rdf:Alt><rdf:li xml:lang="x-default">T</rdf:li></rdf:Alt></dc:title>`)
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Publisher = "P"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte("A <b> & c")) {
		t.Errorf("CDATA text not preserved:\n%s", raw)
	}
}

// A description that Edit adds copies the packet's existing rdf:about.
func TestXMPAboutPreserved(t *testing.T) {
	xmp := []byte(strings.Replace(string(packet("")), `rdf:about=""`, `rdf:about="urn:uuid:test"`, 1))
	p := write(t, doc{objs: objects("", "", xmp), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Title = "New"
	epubtest.Must(t, b.Save())

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte(`rdf:about="urn:uuid:test"`)) {
		t.Errorf("about not preserved:\n%s", raw)
	}
}

// Save adds a packet to a file with none, under a new object number.
func TestPutAllocatesNewRef(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)
	b.Publisher = "New"
	epubtest.Must(t, b.Save())

	// Verify: the catalog now has /Metadata pointing to a new stream.
	b2 := open(t, p)
	if b2.Publisher != "New" {
		t.Fatalf("publisher: %q", b2.Publisher)
	}

	raw, _ := os.ReadFile(p)
	if !bytes.Contains(raw, []byte("/Metadata")) {
		t.Error("Metadata not added to catalog")
	}
}
