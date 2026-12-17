package pdf_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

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
		streamObj("/Type/XRef/W[1 4 2]/Size 6/Root 1 0 R/Info 2 0 R/Filter/FlateDecode/DecodeParms<</Predictor 12/Columns 7>>", deflate(pngRows(rows))), xref)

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
