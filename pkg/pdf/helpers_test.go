package pdf_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
)

// doc is a PDF to build. objs[i] is the body of object i+1; object 1 is the
// catalog.
type doc struct {
	objs     []string
	stream   bool   // a cross-reference stream instead of a table
	hybrid   bool   // a table whose trailer also names a stream (§7.5.8.4)
	packed   bool   // object 2 sits in an object stream; needs stream
	trailer  string // extra trailer entries
	junk     string // bytes before the header
	relative bool   // offsets count from the header, not the file's start
}

func deflate(b []byte) []byte {
	var out bytes.Buffer

	zw := zlib.NewWriter(&out)
	_, _ = zw.Write(b) // a bytes.Buffer write cannot fail
	zw.Close()

	return out.Bytes()
}

// streamObj adds a correct Length unless dict states one.
func streamObj(dict string, data []byte) string {
	if !strings.Contains(dict, "/Length") {
		dict += fmt.Sprintf("/Length %d", len(data))
	}

	return fmt.Sprintf("<<%s>>\nstream\n%s\nendstream", dict, data)
}

// pngRows encodes rows with each PNG filter type in turn (§7.4.4.4), one byte
// per pixel.
func pngRows(rows [][]byte) []byte {
	paeth := func(a, b, c byte) byte {
		p := int(a) + int(b) - int(c)
		pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))

		switch {
		case pa <= pb && pa <= pc:
			return a
		case pb <= pc:
			return b
		default:
			return c
		}
	}

	var out []byte

	prev := make([]byte, len(rows[0]))
	for r, row := range rows {
		kind := byte(r % 5)
		out = append(out, kind)

		for i, x := range row {
			var a, c byte
			if i > 0 {
				a, c = row[i-1], prev[i-1]
			}

			out = append(out, x-[]byte{0, a, prev[i], byte((int(a) + int(prev[i])) / 2), paeth(a, prev[i], c)}[kind])
		}

		prev = row
	}

	return out
}

func abs(n int) int { return max(n, -n) }

func (d doc) bytes() []byte {
	var b bytes.Buffer

	b.WriteString(d.junk)
	b.WriteString("%PDF-1.7\n")

	base := 0
	if d.relative {
		base = len(d.junk)
	}

	type entry struct{ kind, a, c int }

	entries := []entry{{0, 0, 65535}}
	n := len(d.objs) + 1

	for i, o := range d.objs {
		if d.packed && i == 1 {
			entries = append(entries, entry{2, n, 0})
			continue
		}

		entries = append(entries, entry{1, b.Len() - base, 0})
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	if d.packed {
		head := "2 0 "

		entries = append(entries, entry{1, b.Len() - base, 0})
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, streamObj(fmt.Sprintf("/Type/ObjStm/N 1/First %d/Filter/FlateDecode", len(head)), deflate([]byte(head+d.objs[1]))))
		n++
	}

	trailer := fmt.Sprintf("/Size %d/Root 1 0 R%s", n+1, d.trailer)
	xref := b.Len() - base

	if d.stream || d.hybrid {
		entries = append(entries, entry{1, xref, 0})

		var rows [][]byte
		for _, e := range entries {
			rows = append(rows, binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint32([]byte{byte(e.kind)}, uint32(e.a)), uint16(e.c)))
		}

		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, streamObj("/Type/XRef/W[1 4 2]/Filter/FlateDecode/DecodeParms<</Predictor 12/Columns 7>>"+trailer, deflate(pngRows(rows))))
	}

	if !d.stream {
		if d.hybrid {
			trailer += fmt.Sprintf("/XRefStm %d", xref)
			xref = b.Len() - base
		}

		fmt.Fprintf(&b, "xref\n0 %d\n", len(entries))

		for _, e := range entries {
			fmt.Fprintf(&b, "%010d %05d %s \n", e.a, e.c, map[int]string{0: "f", 1: "n"}[e.kind])
		}

		fmt.Fprintf(&b, "trailer\n<<%s>>\n", trailer)
	}

	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xref)

	return b.Bytes()
}

func packet(props string) []byte {
	return []byte(`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""
 xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
 xmlns:xmpidq="http://ns.adobe.com/xmp/Identifier/qual/1.0/" xmlns:prism="http://prismstandard.org/namespaces/basic/2.0/"
 xmlns:calibre="http://calibre-ebook.com/xmp-namespace" xmlns:calibreSI="http://calibre-ebook.com/xmp-namespace-series-index"
 xmlns:u="http://example.com/">` + props + `</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`)
}

// objects returns a catalog, an information dictionary, a page tree and, when
// xmp is not nil, a metadata stream.
func objects(catalog, info string, xmp []byte) []string {
	objs := []string{"<</Type/Catalog/Pages 3 0 R" + catalog + ">>", "<<" + info + ">>", "<</Type/Pages/Kids[]/Count 0>>"}
	if xmp != nil {
		objs[0] = strings.Replace(objs[0], ">>", "/Metadata 4 0 R>>", 1)
		objs = append(objs, streamObj("/Type/Metadata/Subtype/XML", xmp))
	}

	return objs
}

func write(t *testing.T, data []byte) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "b.pdf")
	epubtest.Must(t, os.WriteFile(p, data, 0o640))

	return p
}

func open(t *testing.T, p string) *pdf.Book {
	t.Helper()

	b, err := pdf.Open(p)
	epubtest.Must(t, err)

	t.Cleanup(func() { b.Close() })

	return b
}
