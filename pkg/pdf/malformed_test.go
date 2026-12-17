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
		"encrypted inline": {
			data: doc{objs: objects("", "", nil), trailer: "/Encrypt<<>>"}.bytes(),
			want: pdf.ErrEncrypted,
		},
		"no catalog": {
			data: doc{objs: []string{"5"}}.bytes(),
			want: pdf.ErrNotPDF,
		},
		"xref stream with an odd Index": {
			data: func() []byte {
				var b strings.Builder
				b.WriteString("%PDF-1.7\n1 0 obj\n<</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj\n<</Type/Pages/Kids[]/Count 0>>\nendobj\n")
				xrefOff := len(b.String())
				fmt.Fprintf(&b, "3 0 obj\n<</Type/XRef/Size 3/W[1 4 2]/Index[0 3 1]/Root 1 0 R/Length 21>>\nstream\n%s\nendstream\nendobj\n", make([]byte, 21))
				fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)

				return []byte(b.String())
			}(),
			want: pdf.ErrNotPDF,
			msg:  "cross-reference stream Index",
		},
		"encrypted": {
			data: doc{objs: objects("/Encrypt 4 0 R", "", nil), trailer: "/Encrypt 4 0 R"}.bytes(),
			want: pdf.ErrEncrypted,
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

// A packet is refused past 1<<19 tags, counted as '<' bytes, or when it is
// not XML. The dictionary's title then stands.
func TestOpenIgnoresAnUnreadablePacket(t *testing.T) {
	title := "<dc:title>Packet</dc:title>"
	room := 1<<19 - bytes.Count(packet(title), []byte("<"))

	for _, tc := range []struct{ name, props, want string }{
		{"at the tag cap", strings.Repeat("<a/>", room), "Packet"},
		{"one past the tag cap", strings.Repeat("<a/>", room+1), "Title"},
		{"not XML", "<a>", "Title"},
	} {
		p := write(t, doc{objs: objects("", "/Title (Title)", packet(title+tc.props)), trailer: "/Info 2 0 R"}.bytes())

		if got := open(t, p).Title; got != tc.want {
			t.Errorf("%s: Title = %q, want %q", tc.name, got, tc.want)
		}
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
