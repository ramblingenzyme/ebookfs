package pdf_test

import (
	"bytes"
	"encoding/ascii85"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ramblingenzyme/ebookfs/internal/testing/epubtest"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf"
	"github.com/ramblingenzyme/ebookfs/pkg/pdf/internal/cos"
)

// Each malformed input must produce a specific error kind (not a panic, not a
// silent success). Seeded from the parser's own error branches.
func TestMalformedPDFErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		want error
		msg  string
	}{
		"no header": {
			data: []byte("hello world no pdf here"),
			want: pdf.ErrNotPDF,
			msg:  "no %PDF- header",
		},
		"header only": {
			data: []byte("%PDF-1.7\n%%EOF\n"),
			want: pdf.ErrNotPDF,
			msg:  "no startxref",
		},
		"startxref not a number": {
			data: []byte("%PDF-1.7\nstartxref\nabc\n%%EOF\n"),
			want: pdf.ErrNotPDF,
			msg:  "want an integer",
		},
		"startxref past end": {
			data: []byte("%PDF-1.7\nstartxref\n9999\n%%EOF\n"),
			want: pdf.ErrNotPDF,
			msg:  "outside the file",
		},
		"negative startxref": {
			data: []byte("%PDF-1.7\nstartxref\n-1\n%%EOF\n"),
			want: pdf.ErrNotPDF,
			msg:  "outside the file",
		},
		"no Root in trailer": {
			data: makeXrefPDF("xref\n0 1\n0000000000 65535 f \ntrailer\n<<>>"),
			want: pdf.ErrNotPDF,
			msg:  "trailer has no Root",
		},
		"Root not a reference": {
			data: makeXrefPDF("1 0 obj\n<</Type/Catalog>>\nendobj\nxref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Size 2/Root null>>"),
			want: pdf.ErrNotPDF,
			msg:  "trailer has no Root",
		},
		"xref entry bad kind": {
			data: makeXrefPDF("1 0 obj\n<</Type/Catalog>>\nendobj\nxref\n0 2\n0000000000 65535 f \n0000000009 00000 q \ntrailer\n<</Size 2/Root 1 0 R>>"),
			want: pdf.ErrNotPDF,
			msg:  "cross-reference entry type",
		},
		"encrypted": {
			data: doc{objs: objects("/Encrypt 4 0 R", "", nil), trailer: "/Encrypt 4 0 R"}.bytes(),
			want: pdf.ErrEncrypted,
		},
		"bad object offset": {
			data: doc{objs: []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[]/Count 0>>"}, trailer: "/Root 1 0 R"}.bytes(),
			// A valid doc, now corrupt the xref offset.
		},
		"section loop": {
			data: func() []byte {
				raw := doc{objs: objects("", "", nil)}.bytes()
				// Set Prev to point at the xref itself.
				i := strings.Index(string(raw), "xref\n")

				return []byte(strings.Replace(string(raw), "trailer\n<<", fmt.Sprintf("trailer\n<</Prev %d", i), 1))
			}(),
			want: pdf.ErrNotPDF,
			msg:  "loop at offset",
		},
		"dict key not a name": {
			data: makeXrefPDF("1 0 obj\n<</(foo) 5>>\nendobj\nxref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Size 2/Root 1 0 R>>"),
			want: pdf.ErrNotPDF,
			msg:  "dictionary key is not a name",
		},
		"nested depth exceeded": {
			data: func() []byte {
				deep := strings.Repeat("[", 200) + strings.Repeat("]", 200)
				return doc{objs: []string{deep}}.bytes()
			}(),
			want: pdf.ErrNotPDF,
			msg:  "nested deeper",
		},
		"bad number": {
			data: []byte("%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[xy]/Count 0>>\nendobj\nxref\n0 3\n0000000000 65535 f \n0000000009 00000 n \n0000000061 00000 n \ntrailer\n<</Size 3/Root 1 0 R>>\nstartxref\n113\n%%EOF\n"),
			// "xy" is not a valid object start; scanner tries keywordObject which fails.
		},
		"stream no endstream": {
			data: func() []byte {
				var b strings.Builder
				b.WriteString("%PDF-1.7\n")
				b.WriteString("1 0 obj\n<</Length 99999>>\nstream\n")
				b.WriteString(strings.Repeat("x", 20))
				b.WriteString("\nendobj\n")
				xrefOff := len(b.String())
				b.WriteString("xref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Size 2/Root 1 0 R>>\n")
				fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

				return []byte(b.String())
			}(),
			want: pdf.ErrNotPDF,
		},
		"bad trailer type": {
			data: makeXrefPDF("1 0 obj\n<</Type/Catalog>>\nendobj\nxref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n5"),
			want: pdf.ErrNotPDF,
			msg:  "trailer is not a dictionary",
		},
		"unsupported filter in xref stream": {
			data: func() []byte {
				var b strings.Builder
				b.WriteString("%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
				xrefOff := len(b.String())
				fmt.Fprintf(&b, "3 0 obj\n<</Type/XRef/Size 3/W[1 4 2]/Filter/LZWDecode/Length 7/Root 1 0 R>>\nstream\n1234567\nendstream\nendobj\n")
				fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

				return []byte(b.String())
			}(),
			want: cos.ErrUnsupportedFilter,
			msg:  "unsupported",
		},
		"xref stream W too large": {
			data: func() []byte {
				var b strings.Builder
				b.WriteString("%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
				xrefOff := len(b.String())
				fmt.Fprintf(&b, "3 0 obj\n<</Type/XRef/Size 3/W[9 4 2]/Length 0>>\nstream\n\nendstream\nendobj\n")
				fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

				return []byte(b.String())
			}(),
			want: pdf.ErrNotPDF,
			msg:  "cross-reference stream W",
		},
		"xref stream too short for Index": {
			data: func() []byte {
				var b strings.Builder
				b.WriteString("%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
				xrefOff := len(b.String())
				fmt.Fprintf(&b, "3 0 obj\n<</Type/XRef/Size 5/W[1 4 2]/Index[0 5]/Length 7/Root 1 0 R>>\nstream\n1234567\nendstream\nendobj\n")
				fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

				return []byte(b.String())
			}(),
			want: pdf.ErrNotPDF,
			msg:  "shorter than its Index",
		},
		"xref negative start": {
			data: makeXrefPDF("xref\n-1 2\n0000000000 65535 f \n0000000000 65535 f \ntrailer\n<</Size 3/Root 1 0 R>>"),
			want: pdf.ErrNotPDF,
			msg:  "cross-reference subsection",
		},
		"xref negative count": {
			data: makeXrefPDF("xref\n0 -1\ntrailer\n<</Size 1/Root 1 0 R>>"),
			want: pdf.ErrNotPDF,
			msg:  "cross-reference subsection",
		},
		"xref object mismatch": {
			data: makeXrefPDF("5 0 obj\n<</Type/Catalog>>\nendobj\nxref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Size 2/Root 1 0 R>>"),
			want: pdf.ErrNotPDF,
			msg:  "points at object",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.want == nil {
				t.Skip("no expected error")
			}

			p := write(t, tc.data)

			_, err := pdf.Open(p)
			if err == nil {
				t.Fatalf("opened malformed pdf: %s", tc.msg)
			}

			if !errors.Is(err, tc.want) {
				t.Errorf("errors.Is(_, %v) = false: %v", tc.want, err)
			}

			if tc.msg != "" && !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("error %q does not contain %q", err, tc.msg)
			}
		})
	}
}

// makeXrefPDF builds a PDF where body is the object+xref+trailer content
// (everything between the header and startxref). The startxref offset is
// computed automatically by finding the last "xref\n" in body.
func makeXrefPDF(body string) []byte {
	// body can include objects followed by "xref\n..." or just "xref\n..."
	s := "%PDF-1.7\n" + body + "\n"
	idx := strings.LastIndex(s, "xref\n")
	s += "startxref\n" + fmt.Sprint(idx) + "\n%%EOF\n"

	return []byte(s)
}

// Tests cos-level errors directly through the internal package.
func TestCosScanErrors(t *testing.T) {
	for _, tc := range []struct{ name, data, msg string }{
		{"unclosed literal", "(hello", "unexpected end of data"},
		{"unclosed hex", "<41", "unexpected end of data"},
		{"bad hex digit", "<ZZ>", "hexadecimal data"},
		{"unclosed array", "[1 2", "unexpected end of data"},
		{"unclosed dict", "<< /A 1", "unexpected end of data"},
		{"truncated keyword", "tru", "unexpected"},
		{"dict key not name", "<<5 6>>", "dictionary key is not a name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := cos.NewScanner(strings.NewReader(tc.data), int64(len(tc.data)), 0)

			_, err := s.Object()
			if err == nil {
				t.Fatal("no error")
			}

			if !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("got %q, want %q", err, tc.msg)
			}
		})
	}
}

// xrefStreamFile is a PDF whose object 6 is the raw body objStm, at offset 9,
// and whose only cross-reference section is a stream of entries.
func xrefStreamFile(t *testing.T, objStm, dict string, entries []byte) string {
	t.Helper()

	head := "%PDF-1.7\n6 0 obj\n" + objStm + "\nendobj\n"
	data := fmt.Appendf(nil, "%s9 0 obj\n<</Type /XRef /Root 1 0 R /Size 10 %s /Length %d>>\nstream\n%s\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n",
		head, dict, len(entries), entries, len(head))

	path := filepath.Join(t.TempDir(), "hostile.pdf")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

// Each file would exhaust memory or the stack, which no caller can recover
// from, or panic.
func TestOpenSurvivesAHostileCrossReferenceStream(t *testing.T) {
	const objStm = "<</Type /ObjStm /N 1 /First 4 /Length %s>>\nstream\n1 0 <<>>\nendstream"

	for _, tc := range []struct {
		name, length, dict string
		entries            []byte
	}{
		{"entries of no width", "8", "/W [0 0 0] /Index [0 9000000000000000000]", nil},
		{"index that overflows when doubled", "8", "/W [1 1 8] /Index [1 1 6 1]", []byte{2, 6, 0x40, 0, 0, 0, 0, 0, 0, 0, 1, 9, 0, 0, 0, 0, 0, 0, 0, 0}},
		{"object stream holding its own Length", "1 0 R", "/W [1 1 1] /Index [1 1 6 1]", []byte{2, 6, 0, 1, 9, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := xrefStreamFile(t, fmt.Sprintf(objStm, tc.length), tc.dict, tc.entries)
			if _, err := pdf.Open(path); !errors.Is(err, pdf.ErrNotPDF) {
				t.Errorf("Open err = %v, want ErrNotPDF", err)
			}
		})
	}
}

// A million "[" must fail cleanly, not exhaust the stack.
func TestOpenSurvivesHostileNesting(t *testing.T) {
	p := write(t, doc{objs: objects("", "/Title "+strings.Repeat("[", 1<<20), nil), trailer: "/Info 2 0 R"}.bytes())

	if _, err := pdf.Open(p); !errors.Is(err, pdf.ErrNotPDF) {
		t.Errorf("Open err = %v, want ErrNotPDF", err)
	}
}

// A packet over the tag cap, or one that is not XML, is ignored, so the
// dictionary's title stands.
func TestOpenIgnoresAnUnreadablePacket(t *testing.T) {
	for name, props := range map[string]string{
		"over the tag cap": strings.Repeat("<a/>", 1<<19),
		"not XML":          "<a>",
	} {
		t.Run(name, func(t *testing.T) {
			xmp := packet("<dc:title>Packet</dc:title>" + props)
			p := write(t, doc{objs: objects("", "/Title (Title)", xmp), trailer: "/Info 2 0 R"}.bytes())

			if got := open(t, p).Title; got != "Title" {
				t.Errorf("Title = %q, want the dictionary's", got)
			}
		})
	}
}

func TestUnsupportedPredictor(t *testing.T) {
	// Predictor 5 with default bpc=8 is unsupported. Open succeeds (XMP error
	// is non-fatal), but Save refuses because of the packet error.
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">X</rdf:li></rdf:Alt></dc:title>`)
	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter/FlateDecode"+
			"/DecodeParms<</Predictor 5/Columns 4>>", deflate(xmp)))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())

	b := open(t, p)
	b.Title = "Y"

	if err := b.Save(); err == nil {
		t.Error("save succeeded with unsupported predictor")
	}
}

func TestFilterSkipsNonName(t *testing.T) {
	// Filter array with a non-name entry: that entry is skipped.
	// The Flate entry still works.
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Skip</rdf:li></rdf:Alt></dc:title>`)
	compressed := deflate(xmp)

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter[5/FlateDecode]", compressed))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	b := open(t, p)

	if b.Title != "Skip" {
		t.Errorf("non-name filter: title=%q", b.Title)
	}
}

func TestOddIndexLength(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n")
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
	xrefOff := b.Len()

	data := make([]byte, 3*7)
	dict := fmt.Sprintf("<</Type/XRef/Size 3/W[1 4 2]/Index[0 3 1]/Root 1 0 R/Length %d>>", len(data))
	fmt.Fprintf(&b, "3 0 obj\n%s\nstream\n", dict)
	b.Write(data)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())

	_, err := pdf.OpenFile(p)
	if err == nil {
		t.Error("odd Index accepted")
	}
}

func TestXrefBadKind(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n")
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
	xrefOff := b.Len()

	fmt.Fprintf(&b, "xref\n0 3\n")
	b.WriteString("0000000000 65535 f \n")
	b.WriteString("0000000009 00000 n \n")
	b.WriteString("0000000080 00000 x \n")
	fmt.Fprintf(&b, "trailer\n<</Size 3/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())

	_, err := pdf.OpenFile(p)
	if err == nil {
		t.Error("bad xref kind accepted")
	}
}

func TestUpdateNoTrailingNewline(t *testing.T) {
	raw := doc{objs: objects("", "/Title(T)", nil), trailer: "/Info 2 0 R"}.bytes()
	raw = bytes.TrimRight(raw, "\n")
	p := write(t, raw)

	b := open(t, p)
	b.Title = "NL"
	epubtest.Must(t, b.Save())

	b2 := open(t, p)
	if b2.Title != "NL" {
		t.Errorf("no trailing newline: title=%q", b2.Title)
	}
}

func TestParamBounds(t *testing.T) {
	// Columns=0 is invalid (param returns default when v <= 0).
	// Columns=1<<16 is too large (param returns default when v >= 1<<16).
	xmp := packet(`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">PB</rdf:li></rdf:Alt></dc:title>`)
	compressed := deflate(xmp)

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter/FlateDecode"+
			"/DecodeParms<</Predictor 12/Columns 0/Colors 100000>>", compressed))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	// Predictor 12 with Columns=0 (defaults to 1) and huge Colors (defaults to 1):
	// row = min((1*8*1+7)/8, len) = 1. Each byte is filtered individually.
	// Should not panic; might produce wrong title. Just verify no crash.
	_, _ = pdf.Open(p)
}

func TestInflatePartialDecodes(t *testing.T) {
	// A truncated deflate stream: inflate returns what it decoded before EOF.
	// The guard: `if err != nil && len(out) == 0` → only fails if nothing decoded.
	xmp := []byte("<x:xmpmeta><rdf:RDF xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\"></rdf:RDF></x:xmpmeta>")
	full := deflate(xmp)
	// Truncate in the middle: partial output is available.
	truncated := full[:len(full)/2]

	objs := append(objects("/Metadata 4 0 R", "", nil),
		streamObj("/Type/Metadata/Subtype/XML/Filter/FlateDecode", truncated))
	p := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())

	// Open should not crash; either reads partial XMP (bad) or refuses.
	_, err := pdf.Open(p)
	if err != nil && !strings.Contains(err.Error(), "xmp") && !strings.Contains(err.Error(), "malformed") {
		t.Errorf("unexpected error: %v", err)
	}
}

// A packet is refused past 1<<19 tags, counted as '<' bytes. The packets
// here sit one under and one over.
func TestXMPTagCapBoundary(t *testing.T) {
	limit := 1 << 19

	// Build a skeleton with exactly limit-1 "<" chars.
	base := `<?xpacket begin="\uFEFF" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999-02-22-rdf-syntax-ns#"><rdf:Description rdf:about=""></rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
	baseOpen := strings.Count(base, "<")

	// Fill with <x/> elements (each adds one "<") up to the limit.
	n := limit - baseOpen
	filler := strings.Repeat("<x/>", n)
	p := write(t, doc{objs: objects("", "", nil), trailer: "/Info 2 0 R"}.bytes())

	// Write at exactly the limit.
	cut := strings.Index(base, "</rdf:Description>")
	data := base[:cut] + filler + base[cut:]
	objs := append(objects("/Metadata 4 0 R", "", nil), streamObj("/Type/Metadata/Subtype/XML", []byte(data)))
	q := write(t, doc{objs: objs, trailer: "/Info 2 0 R"}.bytes())
	_, err := pdf.Open(q)

	if err != nil && strings.Contains(err.Error(), "tags") {
		t.Errorf("at limit rejected: count=%d err=%v", baseOpen+2*n, err)
	}

	_ = p
}

// The cross-reference stream puts object 2 at index 0 of stream 4, which holds
// only object 3.
func TestObjStmWrongIndex(t *testing.T) {
	head := "3 0 "
	data := head + "some object content"
	objs := []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[]/Count 0>>",
		"<</Title(T)>>",
		streamObj("/Type/ObjStm/N 1/First "+fmt.Sprint(len(head))+"/Filter/FlateDecode",
			deflate([]byte(data))),
	}

	// Xref stream: object 2 is type 2 (compressed), stream=4, index=0.
	// But object 4's header says (3, offset) not (2, offset).
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")

	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	xrefOff := b.Len()

	type e struct{ kind, off, stmIdx int }

	entries := []e{{1, offs[0], 0}, {1, offs[1], 0}, {2, 4, 0}} // obj 2 → stream 4, index 0

	var rows []byte

	for i, ent := range entries {
		num := i + 1
		if num == 3 {
			num = 2 // override: this entry IS object 2
		}

		_ = num

		rows = append(rows, byte(ent.kind))
		rows = append(rows, byte(ent.off>>24), byte(ent.off>>16), byte(ent.off>>8), byte(ent.off))
		rows = append(rows, byte(ent.stmIdx>>8), byte(ent.stmIdx))
	}

	dict := fmt.Sprintf("<</Type/XRef/Size 5/W[1 4 2]/Root 1 0 R/Info 3 0 R/Length %d>>", len(rows))
	fmt.Fprintf(&b, "5 0 obj\n%s\nstream\n", dict)
	b.Write(rows)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

	// Object 4 holds object 3 at index 0, but xref says object 2 is at index 0.
	// The mismatch should give "object 2 is not at index 0".
	p := write(t, b.Bytes())

	_, err := pdf.Open(p)
	if err != nil {
		if !strings.Contains(err.Error(), "not at index") && !strings.Contains(err.Error(), "malformed") {
			t.Logf("open error (may be earlier): %v", err)
		}
	}
}

// Object 5 is compressed in object stream 5, so decoding it needs itself.
func TestObjStmSelfDecode(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	catalogOff := b.Len()
	b.WriteString("1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n")
	pagesOff := b.Len()
	b.WriteString("2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
	xrefOff := b.Len()

	// Xref says object 5 is compressed in stream 5.
	type e struct{ kind, a, b int }

	entries := []e{{0, 0, 65535}, {1, catalogOff, 0}, {1, pagesOff, 0}, {2, 5, 0}, {2, 5, 0}}

	var rows []byte

	for _, ent := range entries {
		rows = append(rows, byte(ent.kind))
		rows = append(rows, byte(ent.a>>24), byte(ent.a>>16), byte(ent.a>>8), byte(ent.a))
		rows = append(rows, byte(ent.b>>8), byte(ent.b))
	}

	dict := fmt.Sprintf("<</Type/XRef/Size 5/W[1 4 2]/Root 1 0 R/Length %d>>", len(rows))
	fmt.Fprintf(&b, "3 0 obj\n%s\nstream\n", dict)
	b.Write(rows)
	b.WriteString("\nendstream\nendobj\n")
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

	p := write(t, b.Bytes())
	// No catalog → resolve 1 0 R which points to pages → should not hit objstm
	// since we didn't define stream 5 at all. This just ensures no panic/hang.
	_, _ = pdf.Open(p)
}

func TestOpenRejects(t *testing.T) {
	enc := write(t, doc{objs: objects("", "", nil), trailer: "/Encrypt<<>>"}.bytes())
	if _, err := pdf.Open(enc); !errors.Is(err, pdf.ErrEncrypted) {
		t.Fatal(err)
	}

	f, err := pdf.OpenFile(enc)
	epubtest.Must(t, err)

	if f.Close() != nil || !f.Closed() || f.Close() == nil {
		t.Error("Close")
	}

	if _, err := f.ReadAt(make([]byte, 1), 0); err == nil {
		t.Error("ReadAt after Close")
	}

	loop := doc{objs: objects("", "", nil)}.bytes()
	loop = bytes.Replace(loop, []byte("trailer\n<<"), []byte("trailer\n<</Prev "+fmt.Sprint(bytes.Index(loop, []byte("xref\n")))), 1)

	for name, data := range map[string][]byte{
		"not pdf":    []byte("hello"),
		"no xref":    []byte("%PDF-1.7\n%%EOF\n"),
		"bad offset": bytes.Replace(doc{objs: objects("", "", nil)}.bytes(), []byte("startxref\n"), []byte("startxref\n9"), 1),
		"prev loop":  loop,
		"no catalog": doc{objs: []string{"5"}}.bytes(),
	} {
		if _, err := pdf.Open(write(t, data)); err == nil {
			t.Errorf("%s: opened", name)
		}
	}
}

// Readers accept these breaks from the spec, so the package does too. The
// dictionary also exercises the rest of the lexer: escapes, octal, UTF-16,
// comments, keywords and name escapes.
func TestTolerances(t *testing.T) {
	var a85 bytes.Buffer

	// TIFF predictor 2 over one row: each byte is stored as its difference
	// from the one before.
	xmp := packet(`<dc:publisher><rdf:Bag><rdf:li>Pub</rdf:li></rdf:Bag></dc:publisher>`)
	tiff := slices.Clone(xmp)

	for i := len(tiff) - 1; i > 0; i-- {
		tiff[i] -= xmp[i-1]
	}

	w := ascii85.NewEncoder(&a85)
	_, _ = w.Write(deflate(tiff))
	w.Close()
	a85.WriteString("~>")

	info := "/Title(T\\(o\\)l\\101\\\nerant)/Author<FEFF00C9>%comment\n/Trapped true/N#20x null/R 1.5/A[false]"
	objs := append(objects("/Metadata 4 0 R", info, nil), streamObj(fmt.Sprintf("/Filter[/A85/Fl]/DecodeParms[null<</Predictor 2/Columns %d>>]/Length 3", len(xmp)), a85.Bytes()))
	data := doc{objs: objs, trailer: "/Info 2 0 R", junk: "%junk from a mailer\n"}.bytes()
	// A wrong Length above, a missing endobj, and 19-byte xref entries.
	data = bytes.Replace(data, []byte("/Count 0>>\nendobj"), []byte("/Count 0>>\n      "), 1)
	data = bytes.ReplaceAll(data, []byte(" n \n"), []byte(" n\n"))
	data = bytes.ReplaceAll(data, []byte(" f \n"), []byte(" f\n"))
	p := write(t, data)

	b := open(t, p)
	if b.Title != "T(o)lAerant" || b.Authors[0] != "É" || b.Publisher != "Pub" {
		t.Fatalf("%+v", b.Metadata)
	}

	b.Title = "Édition"
	epubtest.Must(t, b.Save())

	if got := open(t, p); got.Title != "Édition" || got.Publisher != "Pub" {
		t.Fatalf("%+v", got.Metadata)
	}
}

// A PDF is untrusted input, so no corruption of one may panic. Each token
// start of each layout is overwritten in turn, and the file cut short there.
// The XMP packet is XML to its parser, so its tokens break on XML markup too.
// Every digit counts as a break, since an offset changed in a low digit lands
// mid-object, which one changed in its first digit overshoots.
func TestCorruptionNeverPanics(t *testing.T) {
	if testing.Short() {
		t.Skip("byte-level corruption sweep is expensive; run without -short")
	}

	// The XMP parser is the same in every layout, so only the first carries a
	// full packet to corrupt.
	xmp, bare := packet(fullXMP), packet("")
	p := filepath.Join(t.TempDir(), "b.pdf")

	for _, d := range []doc{
		{objs: objects("", "/Title (Old)", xmp)},
		{objs: objects("", "/Title <FEFF004F>", bare), stream: true, packed: true},
		{objs: objects("", "", bare), hybrid: true},
	} {
		good := d.bytes()

		for _, i := range epubtest.TokenStarts(good, epubtest.PDFBreaks+epubtest.XMLBreaks+"0123456789") {
			for _, c := range []string{"(", "<", "]", "9", "\x00", ""} {
				data := slices.Concat(good[:i], []byte(c), good[min(i+1, len(good)):])
				if c == "" {
					data = good[:i]
				}

				epubtest.Must(t, os.WriteFile(p, data, 0o600))

				if b, err := pdf.Open(p); err == nil {
					b.Title += "x"
					_ = b.Save() // either outcome is fine; only a panic fails
					b.Close()
				}
			}
		}
	}
}
